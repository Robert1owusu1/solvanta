package httpapi

import (
	"net/http"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
)

// Assessment analytics (parity Phase 4): how often a class is assessed, how
// each subject is progressing, and two drill-downs on one paper. All of it is
// read from the existing assessments/submissions; nothing is stored twice.

// analyticPapers resolves the class/term window shared by the frequency and
// progress reports. A teacher is always scoped to their own class; a leader or
// support-staff account may ask for one class or the whole school.
func (s *Server) analyticPapers(c *gin.Context) ([]domain.Assessment, domain.SchoolTerm, string, bool) {
	st := s.db(c)
	classID := strings.TrimSpace(c.Query("classId"))
	u := currentUser(c)
	if classID == "" && u.Role == domain.RoleTeacher {
		classID = u.ClassID
	}
	if classID != "" {
		if _, ok := st.ClassByID(classID); !ok {
			fail(c, http.StatusNotFound, "Class not found")
			return nil, domain.SchoolTerm{}, "", false
		}
		if !s.teacherCoversClass(c, u, classID) {
			fail(c, http.StatusForbidden, "You may only analyse your own class")
			return nil, domain.SchoolTerm{}, "", false
		}
	}
	term, ok := s.resolveTerm(c, c.Query("term"), c.Query("year"))
	if !ok {
		return nil, domain.SchoolTerm{}, "", false
	}
	return termAssessments(st, term, classID), term, classID, true
}

func (s *Server) assessmentFrequency(c *gin.Context) {
	papers, term, classID, ok := s.analyticPapers(c)
	if !ok {
		return
	}
	byType := map[string]int{}
	byMonth := map[string]int{}
	bySubject := map[string]int{}
	items := make([]gin.H, 0, len(papers))
	for _, a := range papers {
		byType[a.Type]++
		bySubject[a.SubjectID]++
		if len(a.Date) >= 7 {
			byMonth[a.Date[:7]]++
		}
		items = append(items, gin.H{
			"assessmentId": a.ID, "title": a.Title, "type": a.Type,
			"subjectId": a.SubjectID, "subjectName": domain.SubjectName(a.SubjectID),
			"classId": a.ClassID, "date": a.Date,
		})
	}
	type row struct {
		Key   string `json:"key"`
		Label string `json:"label"`
		Count int    `json:"count"`
	}
	var types []row
	for _, t := range scoringTypes {
		if byType[t] > 0 {
			types = append(types, row{t, scoringSourceLabel(t), byType[t]})
		}
	}
	months := make([]string, 0, len(byMonth))
	for m := range byMonth {
		months = append(months, m)
	}
	sort.Strings(months)
	monthRows := make([]gin.H, 0, len(months))
	for _, m := range months {
		monthRows = append(monthRows, gin.H{"month": m, "count": byMonth[m]})
	}
	subjectRows := make([]gin.H, 0, len(bySubject))
	for _, sub := range domain.Subjects {
		if bySubject[sub.ID] == 0 {
			continue
		}
		subjectRows = append(subjectRows, gin.H{
			"subjectId": sub.ID, "subjectName": sub.Name, "count": bySubject[sub.ID],
		})
	}
	sendJSON(c, gin.H{
		"classId": classID, "term": term.Name, "year": term.Year,
		"total": len(papers), "byType": types, "byMonth": monthRows,
		"bySubject": subjectRows, "items": items,
	})
}

// assessmentScoreProgress groups each subject's papers chronologically and
// shows every pupil's first-to-latest move. A pupil with fewer than two marked
// papers has no trend — an invented slope would be a fabricated claim.
func (s *Server) assessmentScoreProgress(c *gin.Context) {
	papers, term, classID, ok := s.analyticPapers(c)
	if !ok {
		return
	}
	st := s.db(c)
	bySubject := map[string][]domain.Assessment{}
	for _, a := range papers {
		bySubject[a.SubjectID] = append(bySubject[a.SubjectID], a)
	}
	subjects := make([]string, 0, len(bySubject))
	for id := range bySubject {
		subjects = append(subjects, id)
	}
	sort.SliceStable(subjects, func(i, j int) bool {
		return domain.SubjectName(subjects[i]) < domain.SubjectName(subjects[j])
	})

	out := make([]gin.H, 0, len(subjects))
	for _, subjectID := range subjects {
		list := bySubject[subjectID]
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].Date != list[j].Date {
				return list[i].Date < list[j].Date
			}
			return list[i].ID < list[j].ID
		})
		classPoints := make([]gin.H, 0, len(list))
		for _, a := range list {
			stat := assessStat(st, a)
			classPoints = append(classPoints, gin.H{
				"assessmentId": a.ID, "title": a.Title, "date": a.Date,
				"average": stat.Average, "entries": stat.Entries,
			})
		}
		students := []gin.H{}
		for _, student := range st.Students() {
			if student.ClassID != classID || (student.Status != "" && student.Status != "active") {
				continue
			}
			points := []gin.H{}
			first, latest := 0.0, 0.0
			n := 0
			for _, a := range list {
				sub, ok := st.SubmissionFor(a.ID, student.ID)
				if !ok || sub.Absent {
					continue
				}
				total := a.EffectiveTotal()
				if total <= 0 {
					continue
				}
				pct := 100 * sub.Earned / total
				scheme := gradingSchemeFor(st, student.ID, classID, termForDate(st, st.School().ID, a.Date))
				if n == 0 {
					first = pct
				}
				latest = pct
				n++
				points = append(points, gin.H{
					"assessmentId": a.ID, "title": a.Title, "date": a.Date,
					"percentage": round1(pct), "grade": scheme.BandFor(pct).Grade,
				})
			}
			if n == 0 {
				continue
			}
			delta := 0.0
			trend := "insufficient"
			if n >= 2 {
				delta = round1(latest - first)
				switch {
				case delta >= 2:
					trend = "improving"
				case delta <= -2:
					trend = "declining"
				default:
					trend = "steady"
				}
			}
			students = append(students, gin.H{
				"studentId": student.ID, "studentName": student.FullName(),
				"first": round1(first), "latest": round1(latest),
				"delta": delta, "trend": trend, "points": points,
			})
		}
		out = append(out, gin.H{
			"subjectId": subjectID, "subjectName": domain.SubjectName(subjectID),
			"assessments": classPoints, "students": students,
		})
	}
	sendJSON(c, gin.H{
		"classId": classID, "term": term.Name, "year": term.Year,
		"subjects": out,
	})
}

// --- One paper, across terms ---------------------------------------------

func (s *Server) assessmentTermAnalysis(c *gin.Context) {
	st := s.db(c)
	a, ok := st.AssessmentByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Assessment not found")
		return
	}
	if !s.teacherCoversClass(c, currentUser(c), a.ClassID) {
		fail(c, http.StatusForbidden, "You may only analyse your own class")
		return
	}
	stat := assessStat(st, a)
	type termRow struct {
		Term        string  `json:"term"`
		Year        string  `json:"year"`
		Average     float64 `json:"average"`
		Entries     int     `json:"entries"`
		Assessments int     `json:"assessments"`
	}
	var byTerm []termRow
	for _, term := range termsForTranscript(st) {
		sum, entries, papers := 0.0, 0, 0
		for _, other := range st.Assessments() {
			if other.SubjectID != a.SubjectID || other.Type != a.Type {
				continue
			}
			if other.Date != "" && !term.Contains(other.Date) {
				continue
			}
			s := assessStat(st, other)
			if s.Entries == 0 {
				continue
			}
			papers++
			sum += s.Average * float64(s.Entries)
			entries += s.Entries
		}
		if papers == 0 {
			continue
		}
		byTerm = append(byTerm, termRow{
			Term: term.Name, Year: term.Year,
			Average: round1(sum / float64(entries)), Entries: entries,
			Assessments: papers,
		})
	}
	sendJSON(c, gin.H{
		"assessment": gin.H{
			"id": a.ID, "title": a.Title, "type": a.Type,
			"classId": a.ClassID, "subjectId": a.SubjectID,
			"subjectName": domain.SubjectName(a.SubjectID), "date": a.Date,
			"total": round1(a.EffectiveTotal()),
		},
		"statistics": stat, "byTerm": byTerm,
	})
}

func (s *Server) assessmentStudentAnalysis(c *gin.Context) {
	st := s.db(c)
	a, ok := st.AssessmentByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Assessment not found")
		return
	}
	student, ok := st.StudentByID(c.Param("studentId"))
	if !ok {
		fail(c, http.StatusNotFound, "Student not found")
		return
	}
	if student.ClassID != a.ClassID || !s.teacherCoversClass(c, currentUser(c), a.ClassID) {
		fail(c, http.StatusForbidden, "That student did not sit this paper")
		return
	}
	sub, ok := st.SubmissionFor(a.ID, student.ID)
	if !ok {
		fail(c, http.StatusNotFound, "No submission for this student")
		return
	}
	total := a.EffectiveTotal()
	pct := 0.0
	if total > 0 && !sub.Absent {
		pct = 100 * sub.Earned / total
	}
	// Per-question comparison against the class, never a fabricated question.
	classStat := assessStat(st, a)
	questions := []gin.H{}
	for _, q := range a.Questions {
		classMarks, answered := 0.0, 0
		for _, peer := range st.Submissions() {
			if peer.AssessmentID != a.ID || peer.Absent {
				continue
			}
			if q.IsObjective() {
				if strings.EqualFold(strings.TrimSpace(peer.Answers[q.ID]),
					strings.TrimSpace(q.CorrectAnswer)) && q.CorrectAnswer != "" {
					classMarks++
				}
				answered++
			} else if m, ok := peer.TeacherMarks[q.ID]; ok {
				classMarks += m
				answered++
			}
		}
		mine := 0.0
		if q.IsObjective() {
			if strings.EqualFold(strings.TrimSpace(sub.Answers[q.ID]),
				strings.TrimSpace(q.CorrectAnswer)) && q.CorrectAnswer != "" {
				mine = q.Marks
			}
		} else {
			mine = sub.TeacherMarks[q.ID]
		}
		classAvg := 0.0
		if answered > 0 {
			classAvg = classMarks / float64(answered)
		}
		questions = append(questions, gin.H{
			"questionId": q.ID, "topic": q.Topic, "marks": q.Marks,
			"score": round1(mine), "classAverage": round1(classAvg),
		})
	}
	sendJSON(c, gin.H{
		"assessmentId": a.ID, "title": a.Title,
		"studentId": student.ID, "studentName": student.FullName(),
		"earned": sub.Earned, "total": round1(total), "percentage": round1(pct),
		"grade": gradingSchemeFor(st, student.ID, student.ClassID,
			termForDate(st, st.School().ID, a.Date)).BandFor(pct).Grade,
		"absent": sub.Absent,
		"remark": sub.Remark, "classAverage": classStat.Average,
		"classEntries": classStat.Entries, "distribution": classStat.Distribution,
		"questions": questions,
	})
}
