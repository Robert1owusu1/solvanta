package httpapi

import (
	"fmt"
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
//
// A parent reaches this handler with their own child only: canViewStudent
// checks the students linked to their account, and a teacher is additionally
// limited to the classes they are assigned to.

type studentSubject struct {
	domain.ReportCardSubject
	Status      string `json:"status"`
	StatusLabel string `json:"statusLabel"`
}

type studentTermAnalysis struct {
	Term        string                      `json:"term"`
	Year        string                      `json:"year"`
	Label       string                      `json:"label"`
	Subjects    []studentSubject            `json:"subjects"`
	Average     float64                     `json:"average"`
	Grade       string                      `json:"grade"`
	Status      domain.PerformanceStatus    `json:"status"`
	Attendance  domain.ReportCardAttendance `json:"attendance"`
	Position    int                         `json:"position"`
	ClassSize   int                         `json:"classSize"`
	Assessments int                         `json:"assessments"`
	Categories  []assessmentTypeRow         `json:"categories"`
	Homework    homeworkSummary             `json:"homework"`
	Trend       []trendPoint                `json:"trend"`
	TrendDir    string                      `json:"trendDirection"`
	TrendDelta  float64                     `json:"trendDelta"`
}

type weakTopicRow struct {
	SubjectID string  `json:"subjectId"`
	Topic     string  `json:"topic"`
	Pct       float64 `json:"pct"`
	Correct   int     `json:"correct"`
	Total     int     `json:"total"`
}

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
	if !s.requireReleasedForParent(c, student, "") {
		return
	}

	var terms []studentTermAnalysis
	total, count := 0.0, 0
	for _, term := range termsForTranscript(st) {
		subjects := subjectResults(st, student.ID, student.ClassID, term, false)
		if len(subjects) == 0 {
			continue
		}
		scheme := gradingSchemeFor(st, student.ID, student.ClassID, term)
		avg, grade := overallOf(subjects, scheme)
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

		details := make([]studentSubject, 0, len(subjects))
		perfSubjects := make([]domain.PerformanceSubject, 0, len(subjects))
		for _, sub := range subjects {
			status := scheme.PerformanceLevel(sub.Average)
			details = append(details, studentSubject{
				ReportCardSubject: sub,
				Status:            status,
				StatusLabel:       domain.PerformanceLabel(status),
			})
			perfSubjects = append(perfSubjects, domain.PerformanceSubject{
				SubjectID: sub.SubjectID, SubjectName: sub.SubjectName,
				Average: sub.Average, Grade: sub.Grade, Assessments: sub.Assessments,
				HasData: true, Status: status,
			})
		}
		attendance := attendanceSummary(st, student.ID, term)
		home := homeworkFor(st, student.ClassID, term)
		termHome, mine := pupilHomework(home, student.ID)
		extra := []string{}
		if attendance.TotalDays > 0 && attendance.Percentage < 80 {
			extra = append(extra, fmt.Sprintf("Attendance is %.0f%% this term.", attendance.Percentage))
		}
		if home.Completed > 0 && mine.Assigned > 0 && mine.CompletionRate < 80 {
			extra = append(extra, fmt.Sprintf("Completed %d of %d homework assignments.", mine.Completed, mine.Assigned))
		}
		status := scheme.EvaluatePerformance(avg, len(subjects) > 0, perfSubjects, extra...)
		trend, direction, delta := pupilTrend(st, student, student.ClassID, term)

		terms = append(terms, studentTermAnalysis{
			Term: term.Name, Year: term.Year, Label: term.Label(),
			Subjects: details, Average: avg, Grade: grade, Status: status,
			Attendance: attendance, Position: position, ClassSize: size,
			Assessments: gradedSubmissionsFor(st, student.ID, termAssessments(st, term, student.ClassID)),
			Categories:  studentTypePerformance(st, student.ID, student.ClassID, term),
			Homework:    termHome, Trend: trend, TrendDir: direction, TrendDelta: delta,
		})
		total += avg
		count++
	}
	overall, grade := 0.0, ""
	if count > 0 {
		overall = round1(total / float64(count))
		grade = gradingSchemeFor(st, student.ID, student.ClassID, st.Term()).BandFor(overall).Grade
	}

	// The current term's status is the one a class teacher acts on now. Older
	// terms carry their own status inside `terms`.
	var currentStatus domain.PerformanceStatus
	var currentTerm string
	for i := len(terms) - 1; i >= 0; i-- {
		if terms[i].Term == st.Term().Name && terms[i].Year == st.Term().Year {
			currentStatus = terms[i].Status
			currentTerm = terms[i].Label
			break
		}
	}
	if currentStatus.Status == "" && len(terms) > 0 {
		currentStatus = terms[len(terms)-1].Status
		currentTerm = terms[len(terms)-1].Label
	}

	weak := []weakTopicRow{}
	for _, t := range marking.WeakTopics(student.ID, st.Assessments(), st.Submissions()) {
		weak = append(weak, weakTopicRow{
			SubjectID: t.SubjectID, Topic: t.Topic, Pct: t.Pct,
			Correct: t.Correct, Total: t.Total,
		})
		if len(weak) >= 8 {
			break
		}
	}

	sendJSON(c, gin.H{
		"studentId": student.ID, "studentName": student.FullName(),
		"classId":       student.ClassID,
		"positionBasis": "current class roll",
		"terms":         terms,
		"overall": gin.H{
			"average": overall, "grade": grade, "terms": count,
		},
		"currentTerm":   currentTerm,
		"currentStatus": currentStatus,
		"weakTopics":    weak,
	})
}
