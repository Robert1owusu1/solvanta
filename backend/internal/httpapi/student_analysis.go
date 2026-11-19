package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
	"solvanta/backend/internal/marking"
)

// Single-student analysis (parity Phase 4): one page across every term the
// school has taught, with each subject's average, attendance and position.
//
// Position is against the pupil's current class roll, because the app has no
// class-history table; a pupil who changed class keeps their own marks but
// their earlier position is measured against today's classmates. The response
// says so explicitly in `positionBasis`.

func (s *Server) studentAnalysis(c *gin.Context) {
	studentID := c.Query("studentId")
	if studentID == "" {
		studentID = c.Param("id")
	}
	st := s.db(c)
	student, ok := st.StudentByID(studentID)
	if !ok {
		fail(c, http.StatusNotFound, "Student not found")
		return
	}
	if !s.canViewStudent(currentUser(c), student) || !s.teacherCoversClass(c, currentUser(c), student.ClassID) {
		fail(c, http.StatusForbidden, "You may only analyse your own class")
		return
	}

	type termAnalysis struct {
		Term        string                      `json:"term"`
		Year        string                      `json:"year"`
		Label       string                      `json:"label"`
		Subjects    []domain.ReportCardSubject  `json:"subjects"`
		Average     float64                     `json:"average"`
		Grade       string                      `json:"grade"`
		Attendance  domain.ReportCardAttendance `json:"attendance"`
		Position    int                         `json:"position"`
		ClassSize   int                         `json:"classSize"`
		Assessments int                         `json:"assessments"`
	}

	var terms []termAnalysis
	total, count := 0.0, 0
	for _, term := range termsForTranscript(st) {
		subjects := subjectResults(st, student.ID, student.ClassID, term, false)
		if len(subjects) == 0 {
			continue
		}
		avg, grade := overallOf(subjects)
		rows := termRows(st, student.ClassID, term)
		position, size := 0, 0
		for _, r := range rows {
			if r.Assessments == 0 {
				continue
			}
			size++
			if r.StudentID == student.ID {
				position = r.Rank
			}
		}
		terms = append(terms, termAnalysis{
			Term: term.Name, Year: term.Year, Label: term.Label(),
			Subjects: subjects, Average: avg, Grade: grade,
			Attendance: attendanceSummary(st, student.ID, term),
			Position:   position, ClassSize: size,
			Assessments: gradedSubmissionsFor(st, student.ID, termAssessments(st, term, student.ClassID)),
		})
		total += avg
		count++
	}
	overall, grade := 0.0, ""
	if count > 0 {
		overall = round1(total / float64(count))
		grade = marking.GradeLetter(overall)
	}
	sendJSON(c, gin.H{
		"studentId": student.ID, "studentName": student.FullName(),
		"classId":       student.ClassID,
		"positionBasis": "current class roll",
		"terms":         terms,
		"overall": gin.H{
			"average": overall, "grade": grade, "terms": count,
		},
	})
}
