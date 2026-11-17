package httpapi

import (
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
)

// Compliance reports (parity Phase 6e).
//
// A report is a snapshot of data the school already holds, taken when it is
// generated and stored unchanged thereafter: a return filed with the district
// must keep the enrolment it was built from, even if a pupil transfers the next
// day. Re-generating writes a new row rather than editing the old one.
//
// There is one export path. Every report stores its columns and rows, and
// `GET /api/compliance/reports/:id/download` formats exactly those as CSV. The
// GES EMIS return is the report type whose columns are the national enrolment
// form — it is not a second endpoint and does not re-read the store, so the
// file a school downloads and the snapshot the server keeps cannot disagree.
//
// The builders refuse to invent: a report with nothing to report (no pupils, no
// attendance in the window, no invoices) is refused with a message, not stored
// as a page of zeros.

// complianceManagers generate a return: it is a filing on the school's behalf.
var complianceManagers = []string{
	domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher,
}

// complianceReaders may read the filings. Support staff prepare the census and
// the education authority inspects the school, so both are included.
var complianceReaders = append([]string{
	domain.RoleStaff, domain.RoleEduAuthority,
}, complianceManagers...)

type complianceBody struct {
	ReportType string                      `json:"reportType"`
	Parameters domain.ComplianceParameters `json:"parameters"`
}

// --- routes ----------------------------------------------------------------

func (s *Server) listComplianceReports(c *gin.Context) {
	reportType := strings.ToUpper(strings.TrimSpace(c.Query("type")))
	if reportType != "" {
		if problem := domain.ComplianceTypeProblem(reportType); problem != "" {
			fail(c, http.StatusBadRequest, problem)
			return
		}
	}
	page, _ := strconv.Atoi(strings.TrimSpace(c.Query("page")))
	limit, _ := strconv.Atoi(strings.TrimSpace(c.Query("limit")))
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 25
	}
	filtered := make([]domain.ComplianceReport, 0)
	for _, r := range s.db(c).ComplianceReports() {
		if reportType != "" && r.ReportType != reportType {
			continue
		}
		filtered = append(filtered, r)
	}
	start := (page - 1) * limit
	if start > len(filtered) {
		start = len(filtered)
	}
	end := start + limit
	if end > len(filtered) {
		end = len(filtered)
	}
	sendJSON(c, gin.H{
		"data": filtered[start:end], "total": len(filtered),
		"page": page, "limit": limit,
	})
}

func (s *Server) complianceReportDetail(c *gin.Context) {
	r, ok := s.db(c).ComplianceReportByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Compliance report not found")
		return
	}
	sendJSON(c, r)
}

// downloadComplianceReport formats the stored snapshot. It never re-reads the
// school: a filed return must not change under the school's feet.
func (s *Server) downloadComplianceReport(c *gin.Context) {
	r, ok := s.db(c).ComplianceReportByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Compliance report not found")
		return
	}
	data, err := r.CSV()
	if err != nil {
		fail(c, http.StatusInternalServerError, "The snapshot has no columns")
		return
	}
	name := strings.ToLower(r.ReportType) + "-" + r.ID + ".csv"
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", `attachment; filename="`+name+`"`)
	c.Data(http.StatusOK, "text/csv; charset=utf-8", data)
}

func (s *Server) generateComplianceReport(c *gin.Context) {
	var body complianceBody
	if !bind(c, &body) {
		return
	}
	reportType := strings.ToUpper(strings.TrimSpace(body.ReportType))
	if problem := domain.ComplianceTypeProblem(reportType); problem != "" {
		fail(c, http.StatusBadRequest, problem)
		return
	}
	params := body.Parameters
	params.AcademicYearID = strings.TrimSpace(params.AcademicYearID)
	params.AcademicTermID = strings.TrimSpace(params.AcademicTermID)
	params.ClassID = strings.TrimSpace(params.ClassID)
	params.From = strings.TrimSpace(params.From)
	params.To = strings.TrimSpace(params.To)
	if problem := params.Problem(); problem != "" {
		fail(c, http.StatusBadRequest, problem)
		return
	}
	if params.ClassID != "" && !s.classExists(c, params.ClassID) {
		fail(c, http.StatusBadRequest, "Unknown class "+params.ClassID)
		return
	}

	columns, rows, summary, err := s.complianceSnapshot(c, reportType, params)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	r := domain.ComplianceReport{
		ID: newID("CMP"), ReportType: reportType,
		Status: domain.ComplianceReady, Parameters: params,
		Columns: columns, Rows: rows, Summary: summary,
		GeneratedBy: currentUser(c).Name, GeneratedAt: now(),
	}
	if writeFailed(c, s.db(c).SaveComplianceReport(r)) {
		return
	}
	s.audit(c, "compliance.report.generate", r.ID,
		"Generated "+domain.ComplianceTypeLabel(r.ReportType)+
			" ("+itoa(len(r.Rows))+" rows)", "")
	sendCreated(c, r)
}

// --- snapshot builders -----------------------------------------------------

func (s *Server) complianceSnapshot(c *gin.Context, reportType string,
	p domain.ComplianceParameters) ([]string, []map[string]any,
	map[string]any, error) {
	switch reportType {
	case domain.ComplianceEnrollment:
		return s.complianceEnrollment(c, p)
	case domain.ComplianceAttendance:
		return s.complianceAttendance(c, p)
	case domain.ComplianceOutcomes:
		return s.complianceOutcomes(c, p)
	case domain.ComplianceFinancial:
		return s.complianceFinancial(c, p)
	case domain.ComplianceEMIS:
		return s.complianceEMIS(c, p)
	}
	return nil, nil, nil, errors.New("unknown report type")
}

// enrolled is the pupil set a census covers: active pupils, in the requested
// class when one is named. An empty status is the historical default (active).
func enrolled(students []domain.Student, classID string) []domain.Student {
	out := make([]domain.Student, 0, len(students))
	for _, student := range students {
		if classID != "" && student.ClassID != classID {
			continue
		}
		if student.Status != "" && !strings.EqualFold(student.Status, "active") {
			continue
		}
		out = append(out, student)
	}
	return out
}

func (s *Server) classLabels(c *gin.Context) map[string]string {
	labels := map[string]string{}
	for _, class := range s.db(c).Classes() {
		label := strings.TrimSpace(class.Name + " " + class.Stream)
		if label == "" {
			label = class.ID
		}
		labels[class.ID] = label
	}
	return labels
}

// classNames is the class without its stream, which the EMIS form carries in
// its own column.
func (s *Server) classNames(c *gin.Context) map[string]string {
	names := map[string]string{}
	for _, class := range s.db(c).Classes() {
		name := strings.TrimSpace(class.Name)
		if name == "" {
			name = class.ID
		}
		names[class.ID] = name
	}
	return names
}

func (s *Server) teacherNames(c *gin.Context) map[string]string {
	names := map[string]string{}
	for _, u := range s.db(c).Users() {
		names[u.ID] = u.Name
	}
	return names
}

// classGroups groups pupils by class id, in a stable order.
func classGroups(students []domain.Student) ([]string, map[string][]domain.Student) {
	groups := map[string][]domain.Student{}
	ids := make([]string, 0, 4)
	for _, student := range students {
		if _, seen := groups[student.ClassID]; !seen {
			ids = append(ids, student.ClassID)
		}
		groups[student.ClassID] = append(groups[student.ClassID], student)
	}
	sort.SliceStable(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids, groups
}

func (s *Server) complianceEnrollment(c *gin.Context,
	p domain.ComplianceParameters) ([]string, []map[string]any, map[string]any, error) {
	students := enrolled(s.db(c).Students(), p.ClassID)
	if len(students) == 0 {
		return nil, nil, nil, errors.New(
			"There are no active pupils to report" +
				mapClassSuffix(p.ClassID))
	}
	labels := s.classLabels(c)
	teachers := s.teacherNames(c)
	classes := s.db(c).Classes()
	teacherOf := map[string]string{}
	for _, class := range classes {
		if name, ok := teachers[class.TeacherID]; ok {
			teacherOf[class.ID] = name
		}
	}

	ids, groups := classGroups(students)
	// Order by the human label so the return reads like the register.
	sort.SliceStable(ids, func(i, j int) bool {
		return labelOrID(labels, ids[i]) < labelOrID(labels, ids[j])
	})
	columns := []string{"class", "teacher", "male", "female", "total"}
	rows := make([]map[string]any, 0, len(ids))
	totalMale, totalFemale := 0, 0
	for _, id := range ids {
		male, female := 0, 0
		for _, student := range groups[id] {
			switch strings.ToUpper(strings.TrimSpace(student.Gender)) {
			case "M", "MALE":
				male++
			case "F", "FEMALE":
				female++
			}
		}
		totalMale += male
		totalFemale += female
		rows = append(rows, map[string]any{
			"class":   labelOrID(labels, id),
			"teacher": teacherOf[id],
			"male":    male, "female": female, "total": male + female,
		})
	}
	summary := map[string]any{
		"students": len(students), "classes": len(ids),
		"male": totalMale, "female": totalFemale,
	}
	return columns, rows, summary, nil
}

func (s *Server) complianceAttendance(c *gin.Context,
	p domain.ComplianceParameters) ([]string, []map[string]any, map[string]any, error) {
	to := p.To
	if to == "" {
		to = today()
	}
	from := p.From
	if from == "" {
		// A term is about 90 days; defaulting to it covers the register a
		// school actually holds without inventing a start date it never set.
		at, err := time.Parse("2006-01-02", to)
		if err == nil {
			from = at.AddDate(0, 0, -90).Format("2006-01-02")
		}
	}
	labels := s.classLabels(c)
	counts := map[string][4]int{} // present, late, absent, excused
	records := 0
	first, last := "", ""
	for _, a := range s.db(c).Attendance() {
		if p.ClassID != "" && a.ClassID != p.ClassID {
			continue
		}
		if a.Date < from || a.Date > to {
			continue
		}
		count := counts[a.ClassID]
		switch a.Status {
		case domain.AttPresent:
			count[0]++
		case domain.AttLate:
			count[1]++
		case domain.AttExcused:
			count[3]++
		default:
			count[2]++
		}
		counts[a.ClassID] = count
		records++
		if first == "" || a.Date < first {
			first = a.Date
		}
		if a.Date > last {
			last = a.Date
		}
	}
	if records == 0 {
		return nil, nil, nil, errors.New(
			"No attendance was recorded between " + from + " and " + to +
				mapClassSuffix(p.ClassID))
	}
	columns := []string{"class", "present", "late", "absent", "excused",
		"records", "attendanceRatePct"}
	ids := make([]string, 0, len(counts))
	for id := range counts {
		ids = append(ids, id)
	}
	sort.SliceStable(ids, func(i, j int) bool {
		return labelOrID(labels, ids[i]) < labelOrID(labels, ids[j])
	})
	rows := make([]map[string]any, 0, len(ids))
	present, late, absent, excused := 0, 0, 0, 0
	for _, id := range ids {
		c := counts[id]
		present += c[0]
		late += c[1]
		absent += c[2]
		excused += c[3]
		total := c[0] + c[1] + c[2] + c[3]
		rows = append(rows, map[string]any{
			"class": labelOrID(labels, id), "present": c[0], "late": c[1],
			"absent": c[2], "excused": c[3], "records": total,
			"attendanceRatePct": domain.ComplianceRate(c[0]+c[1], total),
		})
	}
	summary := map[string]any{
		"from": first, "to": last, "records": records,
		"present": present, "late": late, "absent": absent,
		"excused":           excused,
		"attendanceRatePct": domain.ComplianceRate(present+late, records),
	}
	return columns, rows, summary, nil
}

func (s *Server) complianceOutcomes(c *gin.Context,
	p domain.ComplianceParameters) ([]string, []map[string]any, map[string]any, error) {
	labels := s.classLabels(c)
	type paper struct {
		class, subject, title, date string
		marked, absent, passed      int
		sum                         float64
	}
	papers := map[string]*paper{}
	order := make([]string, 0)
	submissions := 0
	for _, a := range s.db(c).Assessments() {
		if p.ClassID != "" && a.ClassID != p.ClassID {
			continue
		}
		total := a.EffectiveTotal()
		if total <= 0 {
			continue
		}
		for _, sub := range s.db(c).Submissions() {
			if sub.AssessmentID != a.ID {
				continue
			}
			entry, ok := papers[a.ID]
			if !ok {
				entry = &paper{
					class:   labelOrID(labels, a.ClassID),
					subject: domain.SubjectName(a.SubjectID),
					title:   a.Title, date: a.Date,
				}
				papers[a.ID] = entry
				order = append(order, a.ID)
			}
			if sub.Absent {
				entry.absent++
				continue
			}
			pct := 100 * sub.Earned / total
			entry.marked++
			entry.sum += pct
			if pct >= 50 {
				entry.passed++
			}
			submissions++
		}
	}
	if submissions == 0 {
		return nil, nil, nil, errors.New(
			"No marks have been recorded for this scope yet")
	}
	columns := []string{"class", "subject", "assessment", "date", "marked",
		"absent", "averagePct", "passRatePct"}
	rows := make([]map[string]any, 0, len(order))
	marked, absent, passed := 0, 0, 0
	sumPct := 0.0
	for _, id := range order {
		entry := papers[id]
		marked += entry.marked
		absent += entry.absent
		passed += entry.passed
		average := 0.0
		if entry.marked > 0 {
			average = entry.sum / float64(entry.marked)
			sumPct += entry.sum
		}
		rows = append(rows, map[string]any{
			"class": entry.class, "subject": entry.subject,
			"assessment": entry.title, "date": entry.date,
			"marked": entry.marked, "absent": entry.absent,
			"averagePct":  round1(average),
			"passRatePct": domain.ComplianceRate(entry.passed, entry.marked),
		})
	}
	summary := map[string]any{
		"assessments": len(order), "marked": marked, "absent": absent,
		"averagePct":  round1(sumPct / float64(marked)),
		"passRatePct": domain.ComplianceRate(passed, marked),
	}
	return columns, rows, summary, nil
}

func (s *Server) complianceFinancial(c *gin.Context,
	p domain.ComplianceParameters) ([]string, []map[string]any, map[string]any, error) {
	type term struct {
		invoiced, collected, outstanding, invoices, fullyPaid int
	}
	// A class-scoped money summary follows the same pupils as the roster, so
	// the parameter cannot be silently ignored.
	inClass := map[string]bool{}
	if p.ClassID != "" {
		for _, student := range enrolled(s.db(c).Students(), p.ClassID) {
			inClass[student.ID] = true
		}
	}
	terms := map[string]*term{}
	for _, inv := range s.db(c).Invoices() {
		if inv.Voided {
			continue
		}
		if p.ClassID != "" && !inClass[inv.StudentID] {
			continue
		}
		entry, ok := terms[inv.Term]
		if !ok {
			entry = &term{}
			terms[inv.Term] = entry
		}
		total := inv.Total()
		entry.invoices++
		entry.invoiced += total
		entry.collected += inv.AmountPaid
		if inv.AmountPaid >= total {
			entry.fullyPaid++
		}
	}
	if len(terms) == 0 {
		return nil, nil, nil, errors.New("No invoices have been raised yet")
	}
	ids := make([]string, 0, len(terms))
	for id := range terms {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	columns := []string{"term", "invoices", "fullyPaid", "invoiced",
		"collected", "outstanding", "collectionRatePct"}
	rows := make([]map[string]any, 0, len(ids))
	invoiced, collected, outstanding, count := 0, 0, 0, 0
	for _, id := range ids {
		entry := terms[id]
		owed := entry.invoiced - entry.collected
		if owed < 0 {
			owed = 0
		}
		invoiced += entry.invoiced
		collected += entry.collected
		outstanding += owed
		count += entry.invoices
		rows = append(rows, map[string]any{
			"term": id, "invoices": entry.invoices,
			"fullyPaid": entry.fullyPaid, "invoiced": entry.invoiced,
			"collected": entry.collected, "outstanding": owed,
			"collectionRatePct": domain.ComplianceRate(entry.collected, entry.invoiced),
		})
	}
	summary := map[string]any{
		"invoices": count, "invoiced": invoiced, "collected": collected,
		"outstanding":       outstanding,
		"collectionRatePct": domain.ComplianceRate(collected, invoiced),
	}
	return columns, rows, summary, nil
}

func (s *Server) complianceEMIS(c *gin.Context,
	p domain.ComplianceParameters) ([]string, []map[string]any, map[string]any, error) {
	students := enrolled(s.db(c).Students(), p.ClassID)
	if len(students) == 0 {
		return nil, nil, nil, errors.New(
			"There are no active pupils for the EMIS return" +
				mapClassSuffix(p.ClassID))
	}
	asOf := p.To
	if asOf == "" {
		asOf = today()
	}
	school := s.db(c).School()
	labels := s.classNames(c)
	teachers := s.teacherNames(c)
	teacherOf := map[string]string{}
	for _, class := range s.db(c).Classes() {
		if name, ok := teachers[class.TeacherID]; ok {
			teacherOf[class.ID] = name
		}
	}
	streams := map[string]string{}
	for _, class := range s.db(c).Classes() {
		streams[class.ID] = class.Stream
	}

	ids, groups := classGroups(students)
	sort.SliceStable(ids, func(i, j int) bool {
		return labelOrID(labels, ids[i]) < labelOrID(labels, ids[j])
	})
	rows := make([]map[string]any, 0, len(ids))
	male, female, unknown := 0, 0, 0
	for _, id := range ids {
		m, f := 0, 0
		under12, band1214, over15, ageUnknown := 0, 0, 0, 0
		for _, student := range groups[id] {
			switch strings.ToUpper(strings.TrimSpace(student.Gender)) {
			case "M", "MALE":
				m++
			case "F", "FEMALE":
				f++
			}
			switch domain.EmisAgeBand(student.DateOfBirth, asOf) {
			case "under12":
				under12++
			case "12to14":
				band1214++
			case "15plus":
				over15++
			default:
				ageUnknown++
			}
		}
		male += m
		female += f
		unknown += ageUnknown
		rows = append(rows, map[string]any{
			"school": school.Name, "schoolId": school.ID,
			"region": school.Region, "academicYear": p.AcademicYearID,
			"class": labelOrID(labels, id), "stream": streams[id],
			"teacher": teacherOf[id], "male": m, "female": f, "total": m + f,
			"ageUnder12": under12, "age12to14": band1214,
			"age15Plus": over15, "ageUnknown": ageUnknown,
		})
	}
	summary := map[string]any{
		"students": len(students), "classes": len(ids),
		"male": male, "female": female, "ageUnknown": unknown,
		"asOf": asOf,
	}
	return append([]string(nil), domain.EMISColumns...), rows, summary, nil
}

func labelOrID(labels map[string]string, id string) string {
	if label, ok := labels[id]; ok && label != "" {
		return label
	}
	return id
}

func mapClassSuffix(classID string) string {
	if classID == "" {
		return ""
	}
	return " for class " + classID
}
