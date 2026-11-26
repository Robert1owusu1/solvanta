package httpapi

import (
	"archive/zip"
	"bytes"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
	"solvanta/backend/internal/marking"
	"solvanta/backend/internal/store"
)

// Records, report cards & transcripts (parity Phase 3) — the shared side:
// turning marks already in the ledger into a frozen snapshot, and rendering a
// snapshot into an official PDF.

// termsForTranscript returns every term the school has taught, oldest first:
// the finished terms plus the current one. Duplicates are dropped by start
// date, so a term that has just been finished appears once.
func termsForTranscript(st store.Store) []domain.SchoolTerm {
	current := st.Term()
	out := []domain.SchoolTerm{}
	if current.Name != "" || current.Start != "" {
		out = append(out, current)
	}
	school := st.School()
	for _, ft := range st.FinishedTerms(school.ID) {
		if ft.Start == "" {
			continue
		}
		dup := false
		for _, t := range out {
			if t.Start == ft.Start || (t.Name == ft.Name && t.Year == ft.Year) {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, ft.SchoolTerm)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Start != out[j].Start {
			return out[i].Start < out[j].Start
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// subjectResults aggregates a student's graded work for one term. When
// classScoped is true the assessment must belong to the student's current
// class (the report card's rule); a transcript instead follows the student's
// own submissions, so a pupil who changed class keeps their earlier marks.
// Absences are not zeros and never drag an average down.
//
// The total is the school's weighted total: the mean of class work and the
// mean of end-of-term examinations, split by the grading scheme's
// classWeight/examWeight. With only one side present, that side is the total —
// the same rule the app's report card uses. Grades and remarks come from the
// school's configured bands, never a hard-coded scale.
func subjectResults(st store.Store, studentID, classID string, term domain.SchoolTerm, classScoped bool) []domain.ReportCardSubject {
	type acc struct {
		classSum, examSum float64
		classN, examN     int
	}
	bySubject := map[string]*acc{}
	for _, a := range st.Assessments() {
		if a.Date != "" && !term.Contains(a.Date) {
			continue
		}
		if classScoped && a.ClassID != classID {
			continue
		}
		sub, ok := st.SubmissionFor(a.ID, studentID)
		if !ok || sub.Absent {
			continue
		}
		total := a.EffectiveTotal()
		if total <= 0 {
			continue
		}
		pct := 100 * sub.Earned / total
		x := bySubject[a.SubjectID]
		if x == nil {
			x = &acc{}
			bySubject[a.SubjectID] = x
		}
		if a.Type == domain.TypeEndTerm {
			x.examSum += pct
			x.examN++
		} else {
			x.classSum += pct
			x.classN++
		}
	}
	scheme := gradingSchemeFor(st, studentID, classID, term)

	order := make([]string, 0, len(bySubject))
	seen := map[string]bool{}
	for _, s := range domain.Subjects {
		if bySubject[s.ID] != nil {
			order = append(order, s.ID)
			seen[s.ID] = true
		}
	}
	extra := make([]string, 0)
	for id := range bySubject {
		if !seen[id] {
			extra = append(extra, id)
		}
	}
	sort.Strings(extra)
	order = append(order, extra...)

	out := make([]domain.ReportCardSubject, 0, len(order))
	for _, id := range order {
		x := bySubject[id]
		classPct, examPct := 0.0, 0.0
		if x.classN > 0 {
			classPct = x.classSum / float64(x.classN)
		}
		if x.examN > 0 {
			examPct = x.examSum / float64(x.examN)
		}
		total := classPct
		switch {
		case x.classN > 0 && x.examN > 0:
			total = classPct*scheme.ClassWeight/100 + examPct*scheme.ExamWeight/100
		case x.examN > 0:
			total = examPct
		}
		band := scheme.BandFor(total)
		out = append(out, domain.ReportCardSubject{
			SubjectID:   id,
			SubjectName: domain.SubjectName(id),
			Average:     round1(total),
			Grade:       band.Grade,
			Remark:      band.Remark,
			Assessments: x.classN + x.examN,
		})
	}
	return out
}

// resultsReleased reports whether the current caller may see a student's
// result. Staff always may. A parent is gated by the school's release policy:
// under "published", a report card must exist for the term containing the
// result (or the current term when date is empty).
func (s *Server) resultsReleased(c *gin.Context, st domain.Student, date string) bool {
	if currentUser(c).Role != domain.RoleParent {
		return true
	}
	if !s.db(c).School().ParentsWaitForPublication() {
		return true
	}
	term := termForDate(s.db(c), st.SchoolID, date)
	for _, card := range s.db(c).PublishedReportCards() {
		if card.StudentID == st.ID && card.Term == term.Name && card.Year == term.Year {
			return true
		}
	}
	return false
}

func (s *Server) requireReleasedForParent(c *gin.Context, st domain.Student, date string) bool {
	if s.resultsReleased(c, st, date) {
		return true
	}
	fail(c, http.StatusForbidden, "These results have not been released yet. They appear after the school publishes the report card.")
	return false
}

// notifyReportCardStale warns the person who corrected marks that a report
// card already exists for that term. Published cards are frozen; the school
// has to publish a new version to include the correction.
func (s *Server) notifyReportCardStale(c *gin.Context, st domain.Student, term domain.SchoolTerm, userID string) {
	if userID == "" {
		return
	}
	for _, card := range s.db(c).PublishedReportCards() {
		if card.StudentID != st.ID || card.Term != term.Name || card.Year != term.Year {
			continue
		}
		s.notify(c, userID, domain.NotifMarking, "Report card is out of date",
			"Marks for "+st.FullName()+" changed after the "+term.Label()+
				" report card was published. Republish it to include the correction.", st.ID)
		return
	}
}

// gradingSchemeFor finds the scheme in force for a student's class. A finished
// term carries the grading set-up it ended under, so old results are always
// read the way they were awarded; the current term uses the school's live
// configuration, falling back to the GES default when none was saved.
func gradingSchemeFor(st store.Store, studentID, classID string, term domain.SchoolTerm) domain.GradingScheme {
	schoolID := st.School().ID
	if student, ok := st.StudentByID(studentID); ok && student.SchoolID != "" {
		schoolID = student.SchoolID
	}
	for _, ft := range st.FinishedTerms(schoolID) {
		if ft.Name == term.Name && ft.Year == term.Year {
			return ft.Grading.SchemeFor(classID, st.Classes())
		}
	}
	cfg, ok := st.GradingConfig(schoolID)
	if !ok {
		cfg = domain.DefaultGradingConfig(schoolID)
	}
	return cfg.SchemeFor(classID, st.Classes())
}

// termForDate returns the current term when the date belongs to it, otherwise
// the finished term that contains the date. Grading an old assessment must use
// the policy in force when it was sat.
func termForDate(st store.Store, schoolID, date string) domain.SchoolTerm {
	current := st.Term()
	if date == "" || current.Contains(date) {
		return current
	}
	for _, ft := range st.FinishedTerms(schoolID) {
		if ft.Contains(date) {
			return ft.SchoolTerm
		}
	}
	return current
}

// buildSubjectRows builds the ordered subject list from raw aggregates. Kept
// separate so the report-card and transcript builders share one ordering:
// the curriculum order first, then any subject the school added.
func buildSubjectRows(sum map[string]float64, count map[string]int) []domain.ReportCardSubject {
	order := make([]string, 0, len(count))
	seen := map[string]bool{}
	for _, s := range domain.Subjects {
		if count[s.ID] > 0 {
			order = append(order, s.ID)
			seen[s.ID] = true
		}
	}
	extra := make([]string, 0)
	for id := range count {
		if !seen[id] {
			extra = append(extra, id)
		}
	}
	sort.Strings(extra)
	order = append(order, extra...)

	out := make([]domain.ReportCardSubject, 0, len(order))
	for _, id := range order {
		avg := 0.0
		if count[id] > 0 {
			avg = sum[id] / float64(count[id])
		}
		out = append(out, domain.ReportCardSubject{
			SubjectID:   id,
			SubjectName: domain.SubjectName(id),
			Average:     round1(avg),
			Grade:       marking.GradeLetter(avg),
			Assessments: count[id],
		})
	}
	return out
}

// attendanceSummary counts a student's attendance records inside one term.
func attendanceSummary(st store.Store, studentID string, term domain.SchoolTerm) domain.ReportCardAttendance {
	counts := map[string]int{}
	total := 0
	for _, r := range st.Attendance() {
		if r.StudentID != studentID || !term.Contains(r.Date) {
			continue
		}
		counts[r.Status]++
		total++
	}
	att := domain.ReportCardAttendance{
		Present: counts[domain.AttPresent], Late: counts[domain.AttLate],
		Absent: counts[domain.AttAbsent], Excused: counts[domain.AttExcused],
		TotalDays: total,
	}
	if total > 0 {
		att.Percentage = round1(100 * float64(att.Present+att.Late) / float64(total))
	}
	return att
}

func overallOf(subjects []domain.ReportCardSubject, scheme domain.GradingScheme) (float64, string) {
	if len(subjects) == 0 {
		return 0, ""
	}
	sum := 0.0
	for _, s := range subjects {
		sum += s.Average
	}
	avg := sum / float64(len(subjects))
	return round1(avg), scheme.BandFor(avg).Grade
}

func gradeSchoolName(st store.Store) (name, motto string) {
	sc := st.School()
	return sc.Name, sc.Motto
}

// reportForTerm finds the saved term report that matches this term (year and
// term name), regardless of whether it was approved: the snapshot carries the
// remarks as they stood when the card was published.
func reportForTerm(st store.Store, studentID string, term domain.SchoolTerm) termReportFields {
	for _, r := range st.Records(domain.RecordTermReports) {
		if r.StudentID != studentID {
			continue
		}
		f := termReportOf(r)
		if f.Year == term.Year && f.Term == term.Name {
			return f
		}
	}
	return termReportFields{}
}

// buildReportCardSnapshot (re)computes one card for a term. Published cards
// are frozen copies of this, so a later mark correction cannot rewrite a PDF
// the family already holds.
func buildReportCardSnapshot(st store.Store, student domain.Student, term domain.SchoolTerm, tmpl domain.ReportCardTemplate) domain.ReportCardSnapshot {
	subjects := subjectResults(st, student.ID, student.ClassID, term, true)
	scheme := gradingSchemeFor(st, student.ID, student.ClassID, term)
	overall, overallGrade := overallOf(subjects, scheme)
	report := reportForTerm(st, student.ID, term)
	for i := range subjects {
		if remark := strings.TrimSpace(report.SubjectRemarks[subjects[i].SubjectID]); remark != "" {
			subjects[i].Remark = remark
		}
	}
	name, motto := gradeSchoolName(st)
	return domain.ReportCardSnapshot{
		SchoolName:        name,
		SchoolMotto:       motto,
		StudentID:         student.ID,
		StudentName:       student.FullName(),
		ClassID:           student.ClassID,
		Term:              term.Name,
		Year:              term.Year,
		Subjects:          subjects,
		Overall:           overall,
		OverallGrade:      overallGrade,
		Attendance:        attendanceSummary(st, student.ID, term),
		TeacherRemark:     report.TeacherRemark,
		HeadRemark:        report.HeadRemark,
		Conduct:           report.Conduct,
		Attitude:          report.Attitude,
		Interest:          report.Interest,
		TemplateID:        tmpl.ID,
		TemplateName:      tmpl.Name,
		Layout:            tmpl.Layout,
		GradingSchemeID:   scheme.ID,
		GradingSchemeName: scheme.Name,
		ClassWeight:       scheme.ClassWeight,
		ExamWeight:        scheme.ExamWeight,
		PublishedAt:       now(),
	}
}

// buildTranscriptSnapshot freezes every finished term plus the current one.
// Terms with no graded work are omitted — a transcript lists the terms the
// student actually sat.
func buildTranscriptSnapshot(st store.Store, student domain.Student) (domain.TranscriptSnapshot, bool) {
	name, motto := gradeSchoolName(st)
	snap := domain.TranscriptSnapshot{
		SchoolName:  name,
		SchoolMotto: motto,
		StudentID:   student.ID,
		StudentName: student.FullName(),
		ClassID:     student.ClassID,
		Year:        st.Term().Year,
		GeneratedAt: now(),
	}
	for _, term := range termsForTranscript(st) {
		subjects := subjectResults(st, student.ID, student.ClassID, term, false)
		if len(subjects) == 0 {
			continue
		}
		scheme := gradingSchemeFor(st, student.ID, student.ClassID, term)
		avg, grade := overallOf(subjects, scheme)
		att := attendanceSummary(st, student.ID, term)
		rows := make([]domain.TranscriptSubject, 0, len(subjects))
		for _, s := range subjects {
			rows = append(rows, domain.TranscriptSubject{
				SubjectID: s.SubjectID, SubjectName: s.SubjectName,
				Average: s.Average, Grade: s.Grade, Assessments: s.Assessments,
			})
		}
		snap.Terms = append(snap.Terms, domain.TranscriptTerm{
			Year: term.Year, Name: term.Name, Subjects: rows,
			Average: avg, Grade: grade,
			AttendancePercent: att.Percentage, TotalDays: att.TotalDays,
		})
	}
	if len(snap.Terms) == 0 {
		return snap, false
	}
	return snap, true
}

func round1(v float64) float64 {
	return float64(int(v*10+0.5)) / 10
}

// --- PDF rendering --------------------------------------------------------

func pdfRule(d *pdfDoc) {
	d.text(strings.Repeat("-", 92))
}

// renderReportCardPDF turns a frozen card into the server's official copy.
func renderReportCardPDF(s domain.ReportCardSnapshot) []byte {
	d := newPDF()
	writeReportCard(d, s)
	return d.bytes()
}

// renderReportCardsPDF prints several cards into one document (the
// independent CSV generator, where the caller has a sheet rather than a term).
func renderReportCardsPDF(cards []domain.ReportCardSnapshot) []byte {
	d := newPDF()
	for i, card := range cards {
		if i > 0 {
			d.page()
		}
		writeReportCard(d, card)
	}
	return d.bytes()
}

func writeReportCard(d *pdfDoc, s domain.ReportCardSnapshot) {
	d.heading(s.SchoolName)
	if s.SchoolMotto != "" {
		d.text(s.SchoolMotto)
	}
	d.blank()
	d.heading("ACADEMIC REPORT CARD")
	d.line("%s  |  %s", s.Term, s.Year)
	pdfRule(d)
	d.line("Student: %s    (%s)", s.StudentName, s.StudentID)
	d.line("Class: %s", s.ClassID)
	if s.TemplateName != "" {
		d.line("Template: %s", s.TemplateName)
	}
	d.blank()
	d.subheading("SUBJECT RESULTS")
	d.mono(fmt.Sprintf("%-40s %6s %6s %12s", "SUBJECT", "AVG", "GRADE", "ASSESSMENTS"))
	for _, sub := range s.Subjects {
		remark := ""
		if sub.Remark != "" {
			remark = "  " + sub.Remark
		}
		d.mono(fmt.Sprintf("%-40s %6.1f %6s %12d%s", truncateASCII(sub.SubjectName, 40),
			sub.Average, sub.Grade, sub.Assessments, truncateASCII(remark, 30)))
	}
	d.blank()
	d.line("Overall average: %.1f%%   Grade: %s", s.Overall, s.OverallGrade)
	att := s.Attendance
	if att.TotalDays > 0 {
		d.line("Attendance: %.1f%%  (%d present, %d late, %d absent, %d excused of %d days)",
			att.Percentage, att.Present, att.Late, att.Absent, att.Excused, att.TotalDays)
	}
	d.blank()
	if s.Conduct != "" {
		d.line("Conduct: %s", s.Conduct)
	}
	if s.Attitude != "" {
		d.line("Attitude: %s", s.Attitude)
	}
	if s.Interest != "" {
		d.line("Interest: %s", s.Interest)
	}
	if s.TeacherRemark != "" {
		d.blank()
		d.subheading("CLASS TEACHER'S REMARK")
		d.text(s.TeacherRemark)
	}
	if s.HeadRemark != "" {
		d.blank()
		d.subheading("HEADTEACHER'S REMARK")
		d.text(s.HeadRemark)
	}
	d.blank()
	pdfRule(d)
	if s.PublishedAt != "" {
		d.line("Published: %s", s.PublishedAt)
	}
	d.text("This is an official copy generated by the school. Re-downloading it reproduces this document exactly.")
}

// renderTranscriptPDF turns a frozen transcript snapshot into an official
// transcript, one block per term.
func renderTranscriptPDF(s domain.TranscriptSnapshot) []byte {
	d := newPDF()
	d.heading(s.SchoolName)
	if s.SchoolMotto != "" {
		d.text(s.SchoolMotto)
	}
	d.blank()
	d.heading("ACADEMIC TRANSCRIPT")
	pdfRule(d)
	d.line("Student: %s    (%s)", s.StudentName, s.StudentID)
	d.line("Class: %s", s.ClassID)
	d.line("Academic year: %s", s.Year)
	d.line("Generated: %s", s.GeneratedAt)
	d.blank()
	for _, term := range s.Terms {
		d.subheading(fmt.Sprintf("%s  |  %s", term.Name, term.Year))
		d.mono(fmt.Sprintf("%-46s %6s %6s %12s", "SUBJECT", "AVG", "GRADE", "ASSESSMENTS"))
		for _, sub := range term.Subjects {
			d.mono(fmt.Sprintf("%-46s %6.1f %6s %12d", truncateASCII(sub.SubjectName, 46),
				sub.Average, sub.Grade, sub.Assessments))
		}
		d.line("Term average: %.1f%%   Grade: %s   Attendance: %.1f%% of %d days",
			term.Average, term.Grade, term.AttendancePercent, term.TotalDays)
		d.blank()
	}
	pdfRule(d)
	d.text("This transcript is an official record of the school. It can be verified by its transcript number.")
	d.line("Transcript number: %s", s.TranscriptID)
	return d.bytes()
}

func truncateASCII(s string, n int) string {
	s = pdfASCII(s)
	if len(s) <= n {
		return s
	}
	if n <= 3 {
		return s[:n]
	}
	return s[:n-3] + "..."
}

// --- ZIP batches ----------------------------------------------------------

type zipEntry struct {
	name string
	data []byte
}

// zipFiles packs generated PDFs into one archive. Names are de-duplicated so
// two pupils with the same name never overwrite each other.
func zipFiles(entries []zipEntry) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	used := map[string]bool{}
	for _, e := range entries {
		name := sanitizeFile(e.name)
		base, ext := name, ".pdf"
		if i := strings.LastIndex(name, "."); i > 0 {
			base, ext = name[:i], name[i:]
		}
		candidate := base + ext
		for n := 2; used[strings.ToLower(candidate)]; n++ {
			candidate = fmt.Sprintf("%s (%d)%s", base, n, ext)
		}
		used[strings.ToLower(candidate)] = true
		w, err := zw.Create(candidate)
		if err != nil {
			continue
		}
		_, _ = w.Write(e.data)
	}
	_ = zw.Close()
	return buf.Bytes()
}

func sanitizeFile(name string) string {
	name = pdfASCII(name)
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '-', r == '_', r == ' ', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		out = "document"
	}
	if !strings.HasSuffix(strings.ToLower(out), ".pdf") {
		out += ".pdf"
	}
	return out
}
