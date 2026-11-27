package httpapi

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
	"solvanta/backend/internal/store"
)

// Published report cards (parity Phase 3): a deliberate publish step, an
// immutable version per pupil + term, deterministic PDF re-download, a batch
// ZIP for a class, and a preview that publishes nothing.
//
// Publishing is versioned rather than overwriting: re-publishing after a mark
// correction creates version+1, and every earlier version stays downloadable
// so a PDF handed to a family yesterday still reproduces byte for byte.

// reportCardScopeOK keeps a teacher to their own class, as everywhere else.
func (s *Server) reportCardScopeOK(c *gin.Context, studentID string) bool {
	u := currentUser(c)
	if u.Role != domain.RoleTeacher {
		return true
	}
	st, ok := s.db(c).StudentByID(studentID)
	if !ok {
		fail(c, http.StatusNotFound, "Student not found")
		return false
	}
	if !s.teacherCoversClass(c, u, st.ClassID) {
		fail(c, http.StatusForbidden, "You may only view your own class's report cards")
		return false
	}
	return true
}

// resolveTerm finds the term a request names. An empty name means the current
// term; otherwise the current or a finished term must match its name ("Term 1")
// or its label ("Term 1 · 2026/2027").
func (s *Server) resolveTerm(c *gin.Context, name, year string) (domain.SchoolTerm, bool) {
	name = strings.TrimSpace(name)
	year = strings.TrimSpace(year)
	current := s.db(c).Term()
	if name == "" {
		if current.Name == "" {
			fail(c, http.StatusBadRequest, "The school has no current term")
			return domain.SchoolTerm{}, false
		}
		return current, true
	}
	candidates := append([]domain.SchoolTerm{current}, termsForTranscript(s.db(c))...)
	for _, t := range candidates {
		if year != "" && t.Year != year {
			continue
		}
		if t.Name == name || t.Label() == name || (t.Name+" · "+t.Year) == name {
			return t, true
		}
	}
	fail(c, http.StatusBadRequest, "Term not found: "+name)
	return domain.SchoolTerm{}, false
}

// resolveTemplate returns the requested layout, or the first active one.
func (s *Server) resolveTemplate(c *gin.Context, id string) (domain.ReportCardTemplate, bool) {
	id = strings.TrimSpace(id)
	if id != "" {
		t, ok := s.db(c).ReportCardTemplateByID(id)
		if !ok {
			fail(c, http.StatusNotFound, "Report card template not found")
			return domain.ReportCardTemplate{}, false
		}
		if !t.Active {
			fail(c, http.StatusBadRequest, "That report card template is inactive")
			return domain.ReportCardTemplate{}, false
		}
		return t, true
	}
	for _, t := range s.db(c).ReportCardTemplates() {
		if t.Active {
			return t, true
		}
	}
	// A school that has not configured a template still gets a card: the
	// terminal layout is the code-defined default.
	return domain.ReportCardTemplate{
		ID: "default", Name: "Terminal report", Layout: domain.LayoutTerminal, Active: true,
	}, true
}

type staleReportCard struct {
	CardID      string `json:"cardId"`
	StudentID   string `json:"studentId"`
	StudentName string `json:"studentName"`
	Term        string `json:"term"`
	Year        string `json:"year"`
	Version     int    `json:"version"`
	PublishedAt string `json:"publishedAt"`
}

// staleReportCards lists published cards whose frozen marks no longer match
// the live result for the same student/term. A correction after publication is
// the normal cause; the school should publish a new version.
func (s *Server) staleReportCards(c *gin.Context) {
	st := s.db(c)
	out := []staleReportCard{}
	for _, card := range st.PublishedReportCards() {
		student, ok := st.StudentByID(card.StudentID)
		if !ok {
			continue
		}
		term, ok := cardTerm(st, card.Term, card.Year)
		if !ok {
			continue
		}
		tmpl := cardTemplate(st, card.TemplateID)
		var frozen domain.ReportCardSnapshot
		if json.Unmarshal(card.Snapshot, &frozen) != nil {
			continue
		}
		live := buildReportCardSnapshot(st, student, term, tmpl)
		if reportCardMarksDiffer(frozen, live) {
			out = append(out, staleReportCard{
				CardID: card.ID, StudentID: card.StudentID, StudentName: card.StudentName,
				Term: card.Term, Year: card.Year, Version: card.Version,
				PublishedAt: card.PublishedAt,
			})
		}
	}
	sendJSON(c, out)
}

func cardTerm(st store.Store, name, year string) (domain.SchoolTerm, bool) {
	candidates := append([]domain.SchoolTerm{st.Term()}, termsForTranscript(st)...)
	for _, t := range candidates {
		if t.Name == name && (year == "" || t.Year == year) {
			return t, true
		}
	}
	return domain.SchoolTerm{}, false
}

func cardTemplate(st store.Store, id string) domain.ReportCardTemplate {
	if id != "" {
		if t, ok := st.ReportCardTemplateByID(id); ok && t.Active {
			return t
		}
	}
	return domain.ReportCardTemplate{
		ID: "default", Name: "Terminal report", Layout: domain.LayoutTerminal, Active: true,
	}
}

func reportCardMarksDiffer(a, b domain.ReportCardSnapshot) bool {
	if a.Overall != b.Overall || a.OverallGrade != b.OverallGrade {
		return true
	}
	if a.Attendance != b.Attendance {
		return true
	}
	if a.TeacherRemark != b.TeacherRemark || a.HeadRemark != b.HeadRemark ||
		a.Conduct != b.Conduct || a.Attitude != b.Attitude || a.Interest != b.Interest {
		return true
	}
	if len(a.Subjects) != len(b.Subjects) {
		return true
	}
	for i := range a.Subjects {
		x, y := a.Subjects[i], b.Subjects[i]
		if x.SubjectID != y.SubjectID || x.Average != y.Average ||
			x.Grade != y.Grade || x.Remark != y.Remark ||
			x.Assessments != y.Assessments {
			return true
		}
	}
	return false
}

type publishReportCardBody struct {
	StudentID  string `json:"studentId"`
	Term       string `json:"term"`
	Year       string `json:"year"`
	TemplateID string `json:"templateId"`
}

func (s *Server) publishReportCard(c *gin.Context) {
	var body publishReportCardBody
	if !bind(c, &body) {
		return
	}
	if strings.TrimSpace(body.StudentID) == "" {
		fail(c, http.StatusBadRequest, "Choose a student")
		return
	}
	student, found := s.db(c).StudentByID(body.StudentID)
	if !found {
		fail(c, http.StatusNotFound, "Student not found")
		return
	}
	term, ok := s.resolveTerm(c, body.Term, body.Year)
	if !ok {
		return
	}
	tmpl, ok := s.resolveTemplate(c, body.TemplateID)
	if !ok {
		return
	}
	snap := buildReportCardSnapshot(s.db(c), student, term, tmpl)
	if len(snap.Subjects) == 0 {
		fail(c, http.StatusBadRequest, "This student has no graded work for that term")
		return
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		fail(c, http.StatusInternalServerError, "Could not prepare the report card")
		return
	}
	version := 0
	for _, r := range s.db(c).PublishedReportCards() {
		if r.StudentID == student.ID && r.Term == term.Name && r.Year == term.Year && r.Version > version {
			version = r.Version
		}
	}
	card := domain.PublishedReportCard{
		ID: newID("RPT"), StudentID: student.ID, StudentName: student.FullName(),
		ClassID: student.ClassID, Term: term.Name, Year: term.Year,
		Version: version + 1, TemplateID: tmpl.ID, Snapshot: raw,
		PublishedBy: currentUser(c).Name, PublishedAt: snap.PublishedAt,
	}
	if writeFailed(c, s.db(c).SavePublishedReportCard(card)) {
		return
	}
	s.audit(c, "report_card.publish", card.ID,
		"Published "+term.Label()+" report card v"+itoa(card.Version)+" for "+student.FullName(), "")
	sendCreated(c, card)
}

func (s *Server) listPublishedReportCards(c *gin.Context) {
	u := currentUser(c)
	studentID := c.Query("studentId")
	classID := c.Query("classId")
	termName := c.Query("term")
	if studentID != "" && !s.reportCardScopeOK(c, studentID) {
		return
	}
	out := make([]domain.PublishedReportCard, 0)
	for _, r := range s.db(c).PublishedReportCards() {
		if studentID != "" && r.StudentID != studentID {
			continue
		}
		if classID != "" && r.ClassID != classID {
			continue
		}
		if termName != "" && r.Term != termName && (r.Term+" · "+r.Year) != termName {
			continue
		}
		if u.Role == domain.RoleTeacher {
			student, ok := s.db(c).StudentByID(r.StudentID)
			if !ok || !s.teacherCoversClass(c, u, student.ClassID) {
				continue
			}
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].PublishedAt != out[j].PublishedAt {
			return out[i].PublishedAt > out[j].PublishedAt
		}
		return out[i].ID > out[j].ID
	})
	sendJSON(c, out)
}

func (s *Server) getPublishedReportCard(c *gin.Context) {
	r, ok := s.db(c).PublishedReportCardByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Report card not found")
		return
	}
	if !s.reportCardScopeOK(c, r.StudentID) {
		return
	}
	sendJSON(c, r)
}

func (s *Server) publishedReportCardPDF(c *gin.Context) {
	r, ok := s.db(c).PublishedReportCardByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Report card not found")
		return
	}
	if !s.reportCardScopeOK(c, r.StudentID) {
		return
	}
	var snap domain.ReportCardSnapshot
	if err := json.Unmarshal(r.Snapshot, &snap); err != nil {
		fail(c, http.StatusInternalServerError, "This report card's snapshot is unreadable")
		return
	}
	c.Header("Content-Disposition",
		`attachment; filename="`+sanitizeFile(r.StudentName+" report card "+r.Term)+`"`)
	c.Data(http.StatusOK, "application/pdf", renderReportCardPDF(snap))
}

type reportCardBatchBody struct {
	ClassID    string `json:"classId"`
	Term       string `json:"term"`
	Year       string `json:"year"`
	TemplateID string `json:"templateId"`
}

// batchReportCardPDF zips the latest published card for every pupil in a
// class. Cards must be published first: a batch export is a distribution
// step, so exporting unpublished live data would bypass the release decision.
func (s *Server) batchReportCardPDF(c *gin.Context) {
	var body reportCardBatchBody
	if !bind(c, &body) {
		return
	}
	if strings.TrimSpace(body.ClassID) == "" {
		fail(c, http.StatusBadRequest, "Choose a class")
		return
	}
	term, ok := s.resolveTerm(c, body.Term, body.Year)
	if !ok {
		return
	}
	latest := map[string]domain.PublishedReportCard{}
	for _, r := range s.db(c).PublishedReportCards() {
		if r.ClassID != body.ClassID || r.Term != term.Name || r.Year != term.Year {
			continue
		}
		if cur, ok := latest[r.StudentID]; !ok || r.Version > cur.Version {
			latest[r.StudentID] = r
		}
	}
	if len(latest) == 0 {
		fail(c, http.StatusConflict,
			"No report cards have been published for that class and term yet")
		return
	}
	ids := make([]string, 0, len(latest))
	for id := range latest {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var entries []zipEntry
	for _, id := range ids {
		r := latest[id]
		var snap domain.ReportCardSnapshot
		if json.Unmarshal(r.Snapshot, &snap) != nil {
			continue
		}
		entries = append(entries, zipEntry{
			name: r.StudentName + " report card.pdf",
			data: renderReportCardPDF(snap),
		})
	}
	if len(entries) == 0 {
		fail(c, http.StatusInternalServerError, "Could not render the published report cards")
		return
	}
	s.audit(c, "report_card.batch", body.ClassID,
		"Downloaded "+itoa(len(entries))+" published report cards for "+term.Label(), "")
	c.Header("X-Report-Cards", itoa(len(entries)))
	c.Header("Content-Disposition",
		`attachment; filename="`+sanitizeFile("report cards "+body.ClassID+" "+term.Name)+`"`)
	c.Data(http.StatusOK, "application/zip", zipFiles(entries))
}

// previewReportCardPDF renders a card that has not been published. It is a
// read: nothing is written, so a leader can check the layout and marks first.
func (s *Server) previewReportCardPDF(c *gin.Context) {
	studentID := c.Query("studentId")
	if studentID == "" {
		fail(c, http.StatusBadRequest, "studentId is required")
		return
	}
	student, found := s.db(c).StudentByID(studentID)
	if !found {
		fail(c, http.StatusNotFound, "Student not found")
		return
	}
	if !s.reportCardScopeOK(c, studentID) {
		return
	}
	term, ok := s.resolveTerm(c, c.Query("term"), c.Query("year"))
	if !ok {
		return
	}
	tmpl, ok := s.resolveTemplate(c, c.Query("templateId"))
	if !ok {
		return
	}
	snap := buildReportCardSnapshot(s.db(c), student, term, tmpl)
	if len(snap.Subjects) == 0 {
		fail(c, http.StatusBadRequest, "This student has no graded work for that term")
		return
	}
	c.Header("Content-Disposition",
		`attachment; filename="`+sanitizeFile(student.FullName()+" preview report card")+`"`)
	c.Data(http.StatusOK, "application/pdf", renderReportCardPDF(snap))
}
