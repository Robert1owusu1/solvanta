package httpapi

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
	"solvanta/backend/internal/marking"
)

// studentResults returns each assessment's result for a student, mirroring
// reporting_service.subjectPerformance (doc §28).
func (s *Server) studentResults(c *gin.Context) {
	st, ok := s.db(c).StudentByID(c.Param("studentId"))
	if !ok {
		fail(c, http.StatusNotFound, "Student not found")
		return
	}
	if !s.canViewStudent(currentUser(c), st) {
		fail(c, http.StatusForbidden, "You may only view your own records")
		return
	}
	if !s.teacherCoversClass(c, currentUser(c), st.ClassID) {
		fail(c, http.StatusForbidden, "You may only analyse your own class")
		return
	}
	type result struct {
		Assessment domain.Assessment `json:"assessment"`
		Subject    string            `json:"subject"`
		Marks      float64           `json:"marks"`
		Total      float64           `json:"total"`
		Percent    float64           `json:"percent"`
		Grade      string            `json:"grade"`
		Absent     bool              `json:"absent"`
	}
	var out []result
	for _, a := range s.db(c).Assessments() {
		if a.ClassID != st.ClassID {
			continue
		}
		sub, found := s.db(c).SubmissionFor(a.ID, st.ID)
		if !found || sub.ClassID != st.ClassID {
			continue
		}
		if !s.resultsReleased(c, st, a.Date) {
			continue
		}
		total := a.EffectiveTotal()
		if sub.Absent {
			out = append(out, result{Assessment: a, Subject: domain.SubjectName(a.SubjectID),
				Total: total, Absent: true})
			continue
		}
		pct := 0.0
		if total > 0 {
			pct = 100 * sub.Earned / total
		}
		term := termForDate(s.db(c), st.SchoolID, a.Date)
		scheme := gradingSchemeFor(s.db(c), st.ID, st.ClassID, term)
		out = append(out, result{
			Assessment: a, Subject: domain.SubjectName(a.SubjectID),
			Marks: sub.Earned, Total: total, Percent: pct, Grade: scheme.BandFor(pct).Grade,
		})
	}
	sendJSON(c, out)
}

// studentWeakTopics returns topic-level accuracy (<100% listed) for prep and
// vacation features (doc §44–45).
func (s *Server) studentWeakTopics(c *gin.Context) {
	st, ok := s.db(c).StudentByID(c.Param("studentId"))
	if !ok {
		fail(c, http.StatusNotFound, "Student not found")
		return
	}
	if !s.canViewStudent(currentUser(c), st) {
		fail(c, http.StatusForbidden, "You may only view your own records")
		return
	}
	if !s.teacherCoversClass(c, currentUser(c), st.ClassID) {
		fail(c, http.StatusForbidden, "You may only analyse your own class")
		return
	}
	if !s.resultsReleased(c, st, "") {
		// The release policy hides unreleased work; an empty list is safer than
		// leaking a weak-topic profile ahead of the report card.
		sendJSON(c, []map[string]any{})
		return
	}
	subs := s.db(c).Submissions()
	topics := marking.WeakTopics(st.ID, s.db(c).Assessments(), subs)
	out := make([]map[string]any, 0, len(topics))
	for _, t := range topics {
		out = append(out, map[string]any{
			"subjectId": t.SubjectID,
			"topic":     t.Topic,
			"pct":       t.Pct,
			"correct":   t.Correct,
			"total":     t.Total,
		})
	}
	sendJSON(c, out)
}

// classGaps returns the per-question learning gaps for an assessment, sorted
// worst-first (doc §29–30).
func (s *Server) classGaps(c *gin.Context) {
	assessmentID := c.Query("assessmentId")
	if assessmentID == "" {
		fail(c, http.StatusBadRequest, "assessmentId query required")
		return
	}
	a, ok := s.db(c).AssessmentByID(assessmentID)
	if !ok {
		fail(c, http.StatusNotFound, "Assessment not found")
		return
	}
	if !s.teacherCoversClass(c, currentUser(c), a.ClassID) {
		fail(c, http.StatusForbidden, "You may only analyse your own class")
		return
	}
	cp := marking.ClassPerformance{Assessments: s.db(c).Assessments(), Subs: s.db(c).Submissions(), Students: s.db(c).Students()}
	gaps := cp.Gaps(a)
	sendJSON(c, gin.H{"assessmentId": a.ID, "subjectId": a.SubjectID, "gaps": gaps})
}

// atRisk lists students averaging below the threshold with suggested
// interventions (doc §27). A teacher is scoped to their own class; leaders may
// name a class or read the whole school.
func (s *Server) atRisk(c *gin.Context) {
	u := currentUser(c)
	classID := c.Query("classId")
	if u.Role == domain.RoleTeacher {
		if classID == "" {
			classID = u.ClassID
		}
		if classID == "" {
			fail(c, http.StatusBadRequest, "classId query required")
			return
		}
		if !s.teacherCoversClass(c, u, classID) {
			fail(c, http.StatusForbidden, "You may only analyse your own class")
			return
		}
	} else if classID != "" {
		if _, ok := s.db(c).ClassByID(classID); !ok {
			fail(c, http.StatusNotFound, "Class not found")
			return
		}
	}
	threshold := 0.0
	if classID != "" {
		term := s.db(c).Term()
		threshold = gradingSchemeFor(s.db(c), "", classID, term).PerformanceThresholds().OnTrackAt
	} else {
		cfg, ok := s.db(c).GradingConfig(s.userSchool(u))
		if !ok {
			cfg = domain.DefaultGradingConfig(s.userSchool(u))
		}
		threshold = cfg.DefaultScheme().PerformanceThresholds().OnTrackAt
	}
	if v := c.Query("threshold"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			threshold = f
		}
	}
	students := []domain.Student{}
	for _, st := range s.db(c).Students() {
		if st.Status != "" && st.Status != "active" {
			continue
		}
		if classID != "" && st.ClassID != classID {
			continue
		}
		students = append(students, st)
	}
	cp := marking.ClassPerformance{
		Assessments: s.db(c).Assessments(),
		Subs:        s.db(c).Submissions(),
		Students:    students,
	}
	sendJSON(c, cp.AtRisk(threshold))
}
