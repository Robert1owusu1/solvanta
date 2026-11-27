package httpapi

import (
	"encoding/csv"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
	"solvanta/backend/internal/store"
)

// Teacher reports (parity Phase 4).
//
// A paper's teacher is the account that created it: Assessment.CreatedBy holds
// the creator's name, and submissions carry no marker id. So this report is an
// attribution of papers, not a claim about who marked each script. It is a
// leaders-only view — a teacher cannot audit their colleagues' workload.

// teacherReportWindow narrows papers to an optional term. No term named means
// every paper the school holds, which is what a workload overview wants.
func teacherReportWindow(st store.Store, term *domain.SchoolTerm) []domain.Assessment {
	var out []domain.Assessment
	for _, a := range st.Assessments() {
		if term != nil && a.Date != "" && !term.Contains(a.Date) {
			continue
		}
		out = append(out, a)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Date != out[j].Date {
			return out[i].Date < out[j].Date
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// reportTerm resolves the optional ?term=&year= pair. A lookup failure has
// already written the response.
func (s *Server) reportTerm(c *gin.Context) (*domain.SchoolTerm, bool, bool) {
	if strings.TrimSpace(c.Query("term")) == "" && strings.TrimSpace(c.Query("year")) == "" {
		return nil, false, true
	}
	term, ok := s.optionalTerm(c)
	return term, ok, ok
}

// teacherClassIDs collects every class a teacher is tied to: the classes they
// are the main teacher of, their staff assignments, and the classes whose
// papers they created (the last covers a teacher with no allocation row).
func teacherClassIDs(st store.Store, u domain.User, papers []domain.Assessment) []string {
	seen := map[string]bool{}
	var out []string
	add := func(id string) {
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, cl := range st.Classes() {
		if cl.TeacherID == u.ID {
			add(cl.ID)
		}
	}
	if u.ClassID != "" {
		add(u.ClassID)
	}
	for _, a := range st.StaffAssignments() {
		if a.UserID == u.ID {
			add(a.ClassID)
		}
	}
	for _, a := range papers {
		if sameTeacher(a.CreatedBy, u.Name) {
			add(a.ClassID)
		}
	}
	sort.Strings(out)
	return out
}

// teacherSubjectIDs is the same idea for subjects.
func teacherSubjectIDs(st store.Store, u domain.User, papers []domain.Assessment) []string {
	seen := map[string]bool{}
	var out []string
	add := func(id string) {
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, a := range st.StaffAssignments() {
		if a.UserID == u.ID {
			add(a.SubjectID)
		}
	}
	for _, a := range papers {
		if sameTeacher(a.CreatedBy, u.Name) {
			add(a.SubjectID)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return domain.SubjectName(out[i]) < domain.SubjectName(out[j])
	})
	return out
}

func sameTeacher(createdBy, name string) bool {
	return createdBy != "" && strings.EqualFold(strings.TrimSpace(createdBy), strings.TrimSpace(name))
}

func reportClassLabel(st store.Store, id string) string {
	if cl, ok := st.ClassByID(id); ok {
		return cl.Name + cl.Stream
	}
	return id
}

// teacherStats aggregates a teacher's papers. Averages are weighted by the
// number of marked scripts, so a 4-entry quiz does not outweigh a 40-entry
// exam.
type teacherStats struct {
	Assessments int
	Marked      int
	Absent      int
	Average     float64
	PassRate    float64
}

func statsOfPapers(st store.Store, papers []domain.Assessment) teacherStats {
	var out teacherStats
	sum, passed := 0.0, 0
	for _, a := range papers {
		stat := assessStat(st, a)
		out.Assessments++
		out.Marked += stat.Entries
		out.Absent += stat.Absent
		sum += stat.Average * float64(stat.Entries)
		passed += int(stat.PassRate * float64(stat.Entries) / 100)
	}
	if out.Marked > 0 {
		out.Average = round1(sum / float64(out.Marked))
		out.PassRate = round1(100 * float64(passed) / float64(out.Marked))
	}
	return out
}

func papersByTeacher(st store.Store, name string, window []domain.Assessment) []domain.Assessment {
	var out []domain.Assessment
	for _, a := range window {
		if sameTeacher(a.CreatedBy, name) {
			out = append(out, a)
		}
	}
	return out
}

type teacherReportRow struct {
	UserID       string   `json:"userId"`
	Name         string   `json:"name"`
	Email        string   `json:"email"`
	ClassIDs     []string `json:"classIds"`
	ClassNames   []string `json:"classNames"`
	SubjectIDs   []string `json:"subjectIds"`
	SubjectNames []string `json:"subjectNames"`
	Assessments  int      `json:"assessments"`
	Marked       int      `json:"marked"`
	Absent       int      `json:"absent"`
	Average      float64  `json:"average"`
	PassRate     float64  `json:"passRate"`
	LastPaper    string   `json:"lastPaper,omitempty"`
}

// teacherRow builds one teacher's summary against a fixed paper window.
func teacherRow(st store.Store, u domain.User, window []domain.Assessment) teacherReportRow {
	mine := papersByTeacher(st, u.Name, window)
	stats := statsOfPapers(st, mine)
	row := teacherReportRow{
		UserID: u.ID, Name: u.Name, Email: u.Email,
		ClassIDs:    teacherClassIDs(st, u, window),
		SubjectIDs:  teacherSubjectIDs(st, u, window),
		Assessments: stats.Assessments, Marked: stats.Marked,
		Absent: stats.Absent, Average: stats.Average,
		PassRate: stats.PassRate,
	}
	for _, id := range row.ClassIDs {
		row.ClassNames = append(row.ClassNames, reportClassLabel(st, id))
	}
	for _, id := range row.SubjectIDs {
		row.SubjectNames = append(row.SubjectNames, domain.SubjectName(id))
	}
	if len(mine) > 0 {
		row.LastPaper = mine[len(mine)-1].Date
	}
	return row
}

func (s *Server) teacherReportOverview(c *gin.Context) {
	term, _, ok := s.reportTerm(c)
	if !ok {
		return
	}
	st := s.db(c)
	window := teacherReportWindow(st, term)
	var teachers []domain.User
	for _, u := range st.Users() {
		if u.Role == domain.RoleTeacher {
			teachers = append(teachers, u)
		}
	}
	stats := statsOfPapers(st, window)
	attributed := 0
	names := map[string]bool{}
	for _, u := range teachers {
		names[strings.ToLower(strings.TrimSpace(u.Name))] = true
	}
	for _, a := range window {
		if names[strings.ToLower(strings.TrimSpace(a.CreatedBy))] {
			attributed++
		}
	}
	withWork, busiest := 0, 0
	busiestName := ""
	for _, u := range teachers {
		n := len(papersByTeacher(st, u.Name, window))
		if n > 0 {
			withWork++
		}
		if n > busiest {
			busiest = n
			busiestName = u.Name
		}
	}
	out := gin.H{
		"teachers": len(teachers), "teachersWithAssessments": withWork,
		"assessments": stats.Assessments, "attributed": attributed,
		"unattributed": stats.Assessments - attributed,
		"marked":       stats.Marked, "absent": stats.Absent,
		"average": stats.Average, "passRate": stats.PassRate,
		"busiestTeacher": busiestName, "busiestCount": busiest,
	}
	if term != nil {
		out["term"] = term.Name
		out["year"] = term.Year
	}
	sendJSON(c, out)
}

func (s *Server) teacherReportTeachers(c *gin.Context) {
	term, _, ok := s.reportTerm(c)
	if !ok {
		return
	}
	st := s.db(c)
	window := teacherReportWindow(st, term)
	rows := []teacherReportRow{}
	for _, u := range st.Users() {
		if u.Role != domain.RoleTeacher {
			continue
		}
		rows = append(rows, teacherRow(st, u, window))
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Assessments != rows[j].Assessments {
			return rows[i].Assessments > rows[j].Assessments
		}
		return rows[i].Name < rows[j].Name
	})
	out := gin.H{"teachers": rows, "count": len(rows)}
	if term != nil {
		out["term"] = term.Name
		out["year"] = term.Year
	}
	sendJSON(c, out)
}

// resolveTeacher finds the ?teacherId= (or ?name=) account. Unknown names are
// a 404 rather than a silently empty report.
func (s *Server) resolveTeacher(c *gin.Context) (domain.User, bool) {
	st := s.db(c)
	if id := strings.TrimSpace(c.Query("teacherId")); id != "" {
		u, ok := st.UserByID(id)
		if !ok || u.Role != domain.RoleTeacher {
			fail(c, http.StatusNotFound, "Teacher not found")
			return domain.User{}, false
		}
		return u, true
	}
	name := strings.TrimSpace(c.Query("name"))
	if name != "" {
		for _, u := range st.Users() {
			if u.Role == domain.RoleTeacher && sameTeacher(u.Name, name) {
				return u, true
			}
		}
	}
	fail(c, http.StatusBadRequest, "teacherId query required")
	return domain.User{}, false
}

// teacherBreakdown is the per-teacher page: their papers by subject and the
// papers themselves, newest first.
func teacherBreakdown(st store.Store, u domain.User, window []domain.Assessment) (gin.H, teacherStats) {
	mine := papersByTeacher(st, u.Name, window)
	stats := statsOfPapers(st, mine)
	bySubject := map[string][]domain.Assessment{}
	for _, a := range mine {
		bySubject[a.SubjectID] = append(bySubject[a.SubjectID], a)
	}
	subjectIDs := make([]string, 0, len(bySubject))
	for id := range bySubject {
		subjectIDs = append(subjectIDs, id)
	}
	sort.SliceStable(subjectIDs, func(i, j int) bool {
		return domain.SubjectName(subjectIDs[i]) < domain.SubjectName(subjectIDs[j])
	})
	subjects := make([]gin.H, 0, len(subjectIDs))
	for _, id := range subjectIDs {
		s := statsOfPapers(st, bySubject[id])
		subjects = append(subjects, gin.H{
			"subjectId": id, "subjectName": domain.SubjectName(id),
			"assessments": s.Assessments, "marked": s.Marked,
			"average": s.Average, "passRate": s.PassRate,
		})
	}
	papers := make([]gin.H, 0, len(mine))
	for i := len(mine) - 1; i >= 0; i-- {
		a := mine[i]
		s := assessStat(st, a)
		papers = append(papers, gin.H{
			"assessmentId": a.ID, "title": a.Title, "type": a.Type,
			"classId": a.ClassID, "className": reportClassLabel(st, a.ClassID),
			"subjectId": a.SubjectID, "subjectName": domain.SubjectName(a.SubjectID),
			"date": a.Date, "entries": s.Entries, "absent": s.Absent,
			"average": s.Average, "highest": s.Highest, "lowest": s.Lowest,
			"passRate": s.PassRate,
		})
	}
	classes := []gin.H{}
	for _, id := range teacherClassIDs(st, u, window) {
		classes = append(classes, gin.H{
			"classId": id, "className": reportClassLabel(st, id),
			"students": classStudentCount(st, id),
		})
	}
	out := gin.H{
		"userId": u.ID, "name": u.Name, "email": u.Email,
		"classes": classes, "subjects": subjects, "papers": papers,
		"totals": gin.H{
			"assessments": stats.Assessments, "marked": stats.Marked,
			"absent": stats.Absent, "average": stats.Average,
			"passRate": stats.PassRate,
		},
	}
	return out, stats
}

func (s *Server) teacherReportByTeacher(c *gin.Context) {
	term, _, ok := s.reportTerm(c)
	if !ok {
		return
	}
	u, ok := s.resolveTeacher(c)
	if !ok {
		return
	}
	st := s.db(c)
	out, _ := teacherBreakdown(st, u, teacherReportWindow(st, term))
	if term != nil {
		out["term"] = term.Name
		out["year"] = term.Year
	}
	sendJSON(c, out)
}

// teacherReportExport writes the same table as CSV. The columns are fixed so
// a spreadsheet import does not depend on locale.
func (s *Server) teacherReportExport(c *gin.Context) {
	term, _, ok := s.reportTerm(c)
	if !ok {
		return
	}
	u, ok := s.resolveTeacher(c)
	if !ok {
		return
	}
	st := s.db(c)
	window := teacherReportWindow(st, term)

	var buf strings.Builder
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{
		"teacher", "class", "subject", "type", "date", "title",
		"entries", "absent", "average", "highest", "lowest", "pass_rate",
	})
	for _, a := range papersByTeacher(st, u.Name, window) {
		stat := assessStat(st, a)
		row := []string{
			u.Name, reportClassLabel(st, a.ClassID), domain.SubjectName(a.SubjectID),
			a.Type, a.Date, a.Title,
			strconv.Itoa(stat.Entries), strconv.Itoa(stat.Absent),
			formatMarks(stat.Average), formatMarks(stat.Highest),
			formatMarks(stat.Lowest), formatMarks(stat.PassRate),
		}
		for i := range row {
			row[i] = csvCell(row[i])
		}
		_ = w.Write(row)
	}
	w.Flush()
	if err := w.Error(); err != nil {
		fail(c, http.StatusInternalServerError, "Could not build the export")
		return
	}
	c.Header("Content-Disposition",
		`attachment; filename="`+sanitizeFile(u.Name+" teacher report")+`.csv"`)
	c.Data(http.StatusOK, "text/csv; charset=utf-8", []byte(buf.String()))
}
