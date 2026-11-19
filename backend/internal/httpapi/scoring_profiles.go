package httpapi

import (
	"fmt"
	"math"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
	"solvanta/backend/internal/marking"
	"solvanta/backend/internal/store"
)

// Scoring profiles (parity Phase 4): a named final-score composition with
// weighted components, a compute endpoint that shows its working, and links
// that attach a profile to a department.
//
// A profile is configuration, never a mark. Compute reads the term's existing
// submissions; a component with no marked work is reported unavailable and
// excluded from the weighted mean, so a missing exam is not a zero.

// scoringTypes lists every concrete assessment type a component may name, in
// the order the UI offers them.
var scoringTypes = []string{
	domain.TypeExercise, domain.TypeHomework, domain.TypeQuiz,
	domain.TypeClassTest, domain.TypeMidTerm, domain.TypeEndTerm,
	domain.TypeMock, domain.TypeDiagnostic, domain.TypeRemedial,
	domain.TypeVacation,
}

func validScoringSource(source string) bool {
	switch source {
	case domain.ScoringSourceAll, domain.ScoringSourceClassScore,
		domain.ScoringSourceExam, domain.ScoringSourceAttendance:
		return true
	}
	for _, t := range scoringTypes {
		if source == t {
			return true
		}
	}
	return false
}

func scoringSourceLabel(source string) string {
	switch source {
	case domain.ScoringSourceAll:
		return "All graded work"
	case domain.ScoringSourceClassScore:
		return "Continuous assessment"
	case domain.ScoringSourceExam:
		return "Examinations"
	case domain.ScoringSourceAttendance:
		return "Attendance"
	case domain.TypeExercise:
		return "Exercises"
	case domain.TypeHomework:
		return "Homework"
	case domain.TypeQuiz:
		return "Quizzes"
	case domain.TypeClassTest:
		return "Class tests"
	case domain.TypeMidTerm:
		return "Mid-term examinations"
	case domain.TypeEndTerm:
		return "End-of-term examinations"
	case domain.TypeMock:
		return "Mock examinations"
	case domain.TypeDiagnostic:
		return "Diagnostic tests"
	case domain.TypeRemedial:
		return "Remedial work"
	case domain.TypeVacation:
		return "Vacation work"
	}
	return source
}

// normaliseProfile trims and de-duplicates input and fills component defaults.
// It returns an error message for the first invalid field.
func normaliseProfile(p *domain.ScoringProfile) string {
	p.Name = strings.TrimSpace(p.Name)
	p.Description = strings.TrimSpace(p.Description)
	if p.Name == "" {
		return "Give the profile a name"
	}
	classes := make([]string, 0, len(p.ClassNames))
	seenClass := map[string]bool{}
	for _, n := range p.ClassNames {
		n = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(n), " ", ""))
		if n == "" || seenClass[n] {
			continue
		}
		seenClass[n] = true
		classes = append(classes, n)
	}
	p.ClassNames = classes
	if len(p.Components) == 0 {
		return "Add at least one weighted component"
	}
	total := 0.0
	seenKey := map[string]bool{}
	for i := range p.Components {
		c := &p.Components[i]
		c.Source = strings.TrimSpace(c.Source)
		if !validScoringSource(c.Source) {
			return "Unknown score source: " + c.Source
		}
		c.Label = strings.TrimSpace(c.Label)
		if c.Label == "" {
			c.Label = scoringSourceLabel(c.Source)
		}
		c.Key = strings.TrimSpace(c.Key)
		if c.Key == "" {
			c.Key = c.Source
		}
		if seenKey[c.Key] {
			return "Two components share the key " + c.Key
		}
		seenKey[c.Key] = true
		if c.Weight < 0 || c.Weight > 100 {
			return "Every weight must be between 0 and 100"
		}
		total += c.Weight
	}
	if math.Abs(total-100) > 0.01 {
		return fmt.Sprintf("Weights must add up to 100 (they add up to %s)", formatMarks(total))
	}
	return ""
}

func (s *Server) listScoringProfiles(c *gin.Context) {
	sendJSON(c, s.db(c).ScoringProfiles())
}

func (s *Server) saveScoringProfile(c *gin.Context) {
	var body domain.ScoringProfile
	if !bind(c, &body) {
		return
	}
	u := currentUser(c)
	body.ID = strings.TrimSpace(body.ID)
	if id := c.Param("id"); id != "" {
		if _, ok := s.db(c).ScoringProfileByID(id); !ok {
			fail(c, http.StatusNotFound, "Scoring profile not found")
			return
		}
		body.ID = id
	}
	if body.ID == "" {
		body.ID = newID("SP")
		body.CreatedBy = u.Name
		body.CreatedAt = now()
	} else if existing, ok := s.db(c).ScoringProfileByID(body.ID); ok {
		body.CreatedBy = existing.CreatedBy
		body.CreatedAt = existing.CreatedAt
	}
	if msg := normaliseProfile(&body); msg != "" {
		fail(c, http.StatusBadRequest, msg)
		return
	}
	body.LastEditedBy = u.Name
	body.UpdatedAt = now()
	if writeFailed(c, s.db(c).SaveScoringProfile(body)) {
		return
	}
	s.audit(c, "scoring.profile", body.ID,
		"Saved scoring profile "+body.Name, "")
	sendJSON(c, body)
}

func (s *Server) deleteScoringProfile(c *gin.Context) {
	id := c.Param("id")
	p, ok := s.db(c).ScoringProfileByID(id)
	if !ok {
		fail(c, http.StatusNotFound, "Scoring profile not found")
		return
	}
	if writeFailed(c, s.db(c).DeleteScoringProfile(id)) {
		return
	}
	s.audit(c, "scoring.profile.delete", id, "Deleted scoring profile "+p.Name, "")
	c.Status(http.StatusNoContent)
}

// updateScoringWeights edits only the composition, keeping identity and
// provenance. The merged profile is validated as a whole.
func (s *Server) updateScoringWeights(c *gin.Context) {
	id := c.Param("id")
	p, ok := s.db(c).ScoringProfileByID(id)
	if !ok {
		fail(c, http.StatusNotFound, "Scoring profile not found")
		return
	}
	var body struct {
		Components []domain.ScoringComponent `json:"components"`
	}
	if !bind(c, &body) {
		return
	}
	p.Components = body.Components
	if msg := normaliseProfile(&p); msg != "" {
		fail(c, http.StatusBadRequest, msg)
		return
	}
	p.LastEditedBy = currentUser(c).Name
	p.UpdatedAt = now()
	if writeFailed(c, s.db(c).SaveScoringProfile(p)) {
		return
	}
	s.audit(c, "scoring.weights", id, "Updated weights for "+p.Name, "")
	sendJSON(c, p)
}

// --- Compute --------------------------------------------------------------

type computeScoringBody struct {
	ProfileID string `json:"profileId"`
	StudentID string `json:"studentId"`
	Term      string `json:"term"`
	Year      string `json:"year"`
}

// componentScore returns the component's 0–100 score, the number of marked
// papers behind it, and whether the pupil has any data for it.
func componentScore(st store.Store, studentID, classID string, term domain.SchoolTerm, source string) (float64, int, bool) {
	if source == domain.ScoringSourceAttendance {
		att := attendanceSummary(st, studentID, term)
		if att.TotalDays == 0 {
			return 0, 0, false
		}
		return att.Percentage, att.TotalDays, true
	}
	sum, count := 0.0, 0
	for _, a := range st.Assessments() {
		if a.ClassID != classID {
			continue
		}
		if a.Date != "" && !term.Contains(a.Date) {
			continue
		}
		switch source {
		case domain.ScoringSourceAll:
			// every graded paper
		case domain.ScoringSourceClassScore:
			if domain.IsExamType(a.Type) {
				continue
			}
		case domain.ScoringSourceExam:
			if !domain.IsExamType(a.Type) {
				continue
			}
		default:
			if a.Type != source {
				continue
			}
		}
		sub, ok := st.SubmissionFor(a.ID, studentID)
		if !ok || sub.Absent {
			continue
		}
		total := a.EffectiveTotal()
		if total <= 0 {
			continue
		}
		sum += 100 * sub.Earned / total
		count++
	}
	if count == 0 {
		return 0, 0, false
	}
	return sum / float64(count), count, true
}

func (s *Server) computeScoringProfile(c *gin.Context) {
	var body computeScoringBody
	if !bind(c, &body) {
		return
	}
	st := s.db(c)
	p, ok := st.ScoringProfileByID(strings.TrimSpace(body.ProfileID))
	if !ok {
		fail(c, http.StatusNotFound, "Scoring profile not found")
		return
	}
	if !p.Active {
		fail(c, http.StatusBadRequest, "That scoring profile is inactive")
		return
	}
	student, ok := st.StudentByID(strings.TrimSpace(body.StudentID))
	if !ok {
		fail(c, http.StatusNotFound, "Student not found")
		return
	}
	if !s.canViewStudent(currentUser(c), student) || !s.teacherCoversClass(c, currentUser(c), student.ClassID) {
		fail(c, http.StatusForbidden, "You may only compute scores for your own class")
		return
	}
	cl, ok := st.ClassByID(student.ClassID)
	if ok && !p.AppliesTo(classLevel(cl)) {
		fail(c, http.StatusBadRequest, "This profile does not apply to the student's class")
		return
	}
	term, ok := s.resolveTerm(c, body.Term, body.Year)
	if !ok {
		return
	}

	res := domain.ScoringResult{
		ProfileID: p.ID, ProfileName: p.Name, StudentID: student.ID,
		StudentName: student.FullName(), ClassID: student.ClassID,
		Term: term.Name, Year: term.Year,
	}
	availableWeight, weighted := 0.0, 0.0
	for _, comp := range p.Components {
		score, n, ok := componentScore(st, student.ID, student.ClassID, term, comp.Source)
		line := domain.ScoringBreakdown{
			Key: comp.Key, Label: comp.Label, Source: comp.Source,
			Weight: comp.Weight, Assessments: n, Available: ok,
		}
		if ok {
			line.Score = round1(score)
			line.Contribution = round1(score * comp.Weight / 100)
			availableWeight += comp.Weight
			weighted += score * comp.Weight / 100
		}
		res.Components = append(res.Components, line)
	}
	res.Coverage = round1(availableWeight)
	if availableWeight > 0 {
		res.FinalScore = round1(weighted / (availableWeight / 100))
		res.Grade = marking.GradeLetter(res.FinalScore)
	}
	res.Complete = availableWeight >= 99.99
	sendJSON(c, res)
}

// --- Department links -----------------------------------------------------

func (s *Server) listScoringLinks(c *gin.Context) {
	sendJSON(c, s.db(c).ScoringProfileLinks())
}

type scoringLinkBody struct {
	ProfileID      string `json:"profileId"`
	DepartmentID   string `json:"departmentId"`
	AcademicYearID string `json:"academicYearId"`
}

func (s *Server) saveScoringLink(c *gin.Context) {
	var body scoringLinkBody
	if !bind(c, &body) {
		return
	}
	st := s.db(c)
	body.ProfileID = strings.TrimSpace(body.ProfileID)
	body.DepartmentID = strings.TrimSpace(body.DepartmentID)
	body.AcademicYearID = strings.TrimSpace(body.AcademicYearID)
	if _, ok := st.ScoringProfileByID(body.ProfileID); !ok {
		fail(c, http.StatusBadRequest, "Choose an existing scoring profile")
		return
	}
	if _, ok := st.DepartmentByID(body.DepartmentID); !ok {
		fail(c, http.StatusBadRequest, "Choose an existing department")
		return
	}
	if body.AcademicYearID != "" {
		if _, ok := st.AcademicYearByID(body.AcademicYearID); !ok {
			fail(c, http.StatusBadRequest, "Academic year not found")
			return
		}
	}
	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		id = newID("SPL")
	} else if _, ok := st.ScoringProfileLinkByID(id); !ok {
		fail(c, http.StatusNotFound, "Department link not found")
		return
	}
	for _, l := range st.ScoringProfileLinks() {
		if l.ID == id {
			continue
		}
		if l.ProfileID == body.ProfileID && l.DepartmentID == body.DepartmentID &&
			l.AcademicYearID == body.AcademicYearID {
			fail(c, http.StatusBadRequest, "That department is already linked to this profile")
			return
		}
	}
	link := domain.ScoringProfileLink{
		ID: id, ProfileID: body.ProfileID, DepartmentID: body.DepartmentID,
		AcademicYearID: body.AcademicYearID, CreatedAt: now(),
	}
	if existing, ok := st.ScoringProfileLinkByID(id); ok {
		link.CreatedAt = existing.CreatedAt
	}
	if writeFailed(c, st.SaveScoringProfileLink(link)) {
		return
	}
	s.audit(c, "scoring.link", link.ID,
		"Linked profile "+body.ProfileID+" to department "+body.DepartmentID, "")
	sendJSON(c, link)
}

func (s *Server) deleteScoringLink(c *gin.Context) {
	id := c.Param("id")
	if _, ok := s.db(c).ScoringProfileLinkByID(id); !ok {
		fail(c, http.StatusNotFound, "Department link not found")
		return
	}
	if writeFailed(c, s.db(c).DeleteScoringProfileLink(id)) {
		return
	}
	s.audit(c, "scoring.link.delete", id, "Removed a department scoring link", "")
	c.Status(http.StatusNoContent)
}
