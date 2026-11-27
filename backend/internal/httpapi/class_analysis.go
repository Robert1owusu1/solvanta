package httpapi

import (
	"net/http"
	"sort"
	"strconv"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
	"solvanta/backend/internal/store"
)

// Class analysis suite (parity Phase 4). One screen, six projections over the
// same gradebook and attendance ledger:
//
//	overview              roll, average, attendance, at-risk count
//	assessment-statistics every paper's spread and grade distribution
//	attendance-breakdown  counts and rates per pupil
//	attendance-trends     the term day by day
//	performance-trends    paper-by-paper and term-by-term averages
//	student-rankings      the class ordered by term average
//
// A teacher is always scoped to their own class; leaders and support staff
// may name any class.

// classScopeOrFail resolves ?classId= (or the teacher's own class).
func (s *Server) classScopeOrFail(c *gin.Context) (domain.ClassRoom, domain.SchoolTerm, bool) {
	cl, ok := s.analyticsClass(c)
	if !ok {
		return domain.ClassRoom{}, domain.SchoolTerm{}, false
	}
	term, ok := s.resolveTerm(c, c.Query("term"), c.Query("year"))
	if !ok {
		return domain.ClassRoom{}, domain.SchoolTerm{}, false
	}
	return cl, term, true
}

func (s *Server) classAnalysisOverview(c *gin.Context) {
	cl, term, ok := s.classScopeOrFail(c)
	if !ok {
		return
	}
	threshold := 50.0
	if v := c.Query("threshold"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			threshold = f
		}
	}
	st := s.db(c)
	rows := termRows(st, cl.ID, term)
	avg, scored := classAverageOf(rows)
	scheme := gradingSchemeFor(st, "", cl.ID, term)
	if c.Query("threshold") == "" {
		threshold = scheme.PerformanceThresholds().OnTrackAt
	}
	atRisk := 0
	for _, r := range rows {
		if r.Assessments > 0 && r.Average < threshold {
			atRisk++
		}
	}
	perf := pupilPerformanceRows(st, cl.ID, term)
	counts := statusCounts(perf)
	best, weakest, bestAvg, weakestAvg := lessonFrom(rows, st, cl.ID, term)
	previousTerm, previousAvg := previousAverage(st, cl.ID, term)
	subject := func(id string, avg float64) gin.H {
		if id == "" {
			return nil
		}
		return gin.H{"subjectId": id, "subjectName": domain.SubjectName(id), "average": avg}
	}
	grade := ""
	if scored > 0 {
		grade = scheme.BandFor(avg).Grade
	}
	sendJSON(c, gin.H{
		"classId": cl.ID, "className": cl.Name + cl.Stream,
		"term": term.Name, "year": term.Year,
		"students": classStudentCount(st, cl.ID), "scoredStudents": scored,
		"assessments": len(termAssessments(st, term, cl.ID)),
		"average":     avg, "grade": grade,
		"previousAverage": previousAvg, "previousTerm": previousTerm,
		"statusCounts":      counts,
		"gradeDistribution": gradeDistribution(perf, scheme),
		"thresholds":        scheme.PerformanceThresholds(),
		"attendance":        classAttendance(st, cl.ID, term),
		"atRisk":            atRisk, "atRiskThreshold": threshold,
		"topSubject": subject(best, bestAvg), "weakestSubject": subject(weakest, weakestAvg),
	})
}

func (s *Server) classAssessmentStatistics(c *gin.Context) {
	cl, term, ok := s.classScopeOrFail(c)
	if !ok {
		return
	}
	st := s.db(c)
	items := []assessmentStat{}
	entries, sum, passed := 0, 0.0, 0
	for _, a := range termAssessments(st, term, cl.ID) {
		stat := assessStat(st, a)
		items = append(items, stat)
		entries += stat.Entries
		sum += stat.Average * float64(stat.Entries)
		if stat.Entries > 0 {
			passed += int(stat.PassRate * float64(stat.Entries) / 100)
		}
	}
	summary := gin.H{"assessments": len(items), "entries": entries}
	if entries > 0 {
		summary["average"] = round1(sum / float64(entries))
		summary["passRate"] = round1(100 * float64(passed) / float64(entries))
	}
	sendJSON(c, gin.H{
		"classId": cl.ID, "term": term.Name, "year": term.Year,
		"summary": summary, "items": items,
	})
}

func (s *Server) classAttendanceBreakdown(c *gin.Context) {
	cl, term, ok := s.classScopeOrFail(c)
	if !ok {
		return
	}
	st := s.db(c)
	var students []gin.H
	for _, srow := range st.Students() {
		if srow.ClassID != cl.ID || (srow.Status != "" && srow.Status != "active") {
			continue
		}
		att := attendanceSummary(st, srow.ID, term)
		students = append(students, gin.H{
			"studentId": srow.ID, "studentName": srow.FullName(),
			"present": att.Present, "late": att.Late, "absent": att.Absent,
			"excused": att.Excused, "totalDays": att.TotalDays,
			"percentage": att.Percentage,
		})
	}
	sort.SliceStable(students, func(i, j int) bool {
		return students[i]["percentage"].(float64) < students[j]["percentage"].(float64)
	})
	sendJSON(c, gin.H{
		"classId": cl.ID, "term": term.Name, "year": term.Year,
		"overall": classAttendance(st, cl.ID, term), "students": students,
	})
}

func (s *Server) classAttendanceTrends(c *gin.Context) {
	cl, term, ok := s.classScopeOrFail(c)
	if !ok {
		return
	}
	st := s.db(c)
	type day struct {
		total, present, late, absent, excused int
	}
	days := map[string]*day{}
	for _, r := range st.Attendance() {
		if r.ClassID != cl.ID || !term.Contains(r.Date) {
			continue
		}
		d := days[r.Date]
		if d == nil {
			d = &day{}
			days[r.Date] = d
		}
		d.total++
		switch r.Status {
		case domain.AttPresent:
			d.present++
		case domain.AttLate:
			d.late++
		case domain.AttAbsent:
			d.absent++
		case domain.AttExcused:
			d.excused++
		}
	}
	dates := make([]string, 0, len(days))
	for date := range days {
		dates = append(dates, date)
	}
	sort.Strings(dates)
	points := make([]gin.H, 0, len(dates))
	for _, date := range dates {
		d := days[date]
		pct := 0.0
		if d.total > 0 {
			pct = round1(100 * float64(d.present+d.late) / float64(d.total))
		}
		points = append(points, gin.H{
			"date": date, "present": d.present, "late": d.late,
			"absent": d.absent, "excused": d.excused,
			"total": d.total, "percentage": pct,
		})
	}
	sendJSON(c, gin.H{
		"classId": cl.ID, "term": term.Name, "year": term.Year,
		"points": points,
	})
}

func (s *Server) classPerformanceTrends(c *gin.Context) {
	cl, term, ok := s.classScopeOrFail(c)
	if !ok {
		return
	}
	st := s.db(c)
	papers := []gin.H{}
	for _, a := range termAssessments(st, term, cl.ID) {
		stat := assessStat(st, a)
		papers = append(papers, gin.H{
			"assessmentId": a.ID, "title": a.Title, "type": a.Type,
			"date": a.Date, "subjectId": a.SubjectID,
			"average": stat.Average, "entries": stat.Entries,
		})
	}
	terms := []gin.H{}
	for _, t := range termsForTranscript(st) {
		rows := termRows(st, cl.ID, t)
		avg, scored := classAverageOf(rows)
		terms = append(terms, gin.H{
			"term": t.Name, "year": t.Year, "average": avg,
			"scoredStudents": scored, "assessments": len(termAssessments(st, t, cl.ID)),
		})
	}
	sendJSON(c, gin.H{
		"classId": cl.ID, "term": term.Name, "year": term.Year,
		"assessments": papers, "terms": terms,
	})
}

func (s *Server) classStudentRankings(c *gin.Context) {
	cl, term, ok := s.classScopeOrFail(c)
	if !ok {
		return
	}
	sendJSON(c, gin.H{
		"classId": cl.ID, "term": term.Name, "year": term.Year,
		"rows": pupilPerformanceRows(s.db(c), cl.ID, term),
	})
}

// classSubjectPerformance is the per-subject view: subject averages, pass and
// on-track rates, grade spread and the three status counts. Every figure is
// built from the same term rows as the class overview and report cards.
func (s *Server) classSubjectPerformance(c *gin.Context) {
	cl, term, ok := s.classScopeOrFail(c)
	if !ok {
		return
	}
	scheme := gradingSchemeFor(s.db(c), "", cl.ID, term)
	sendJSON(c, gin.H{
		"classId": cl.ID, "term": term.Name, "year": term.Year,
		"thresholds": scheme.PerformanceThresholds(),
		"subjects":   subjectPerformance(s.db(c), cl.ID, term),
	})
}

// classAssessmentTypes groups the term's work by category (exercise, class
// test, exam…) and carries the assignment ("homework") summary alongside it.
func (s *Server) classAssessmentTypes(c *gin.Context) {
	cl, term, ok := s.classScopeOrFail(c)
	if !ok {
		return
	}
	st := s.db(c)
	scheme := gradingSchemeFor(st, "", cl.ID, term)
	sendJSON(c, gin.H{
		"classId": cl.ID, "term": term.Name, "year": term.Year,
		"thresholds": scheme.PerformanceThresholds(),
		"types":      assessmentTypePerformance(st, cl.ID, term),
		"homework":   homeworkFor(st, cl.ID, term),
	})
}

// --- Mock examination analysis -------------------------------------------

// mockPapers returns the mock assessments, optionally inside one term. Mock
// exams are ordinary assessments of type "mock"; no second store.
func mockPapers(st interface {
	Assessments() []domain.Assessment
}, term *domain.SchoolTerm) []domain.Assessment {
	var out []domain.Assessment
	for _, a := range st.Assessments() {
		if a.Type != domain.TypeMock {
			continue
		}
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

func mockSummary(st store.Store, papers []domain.Assessment) []gin.H {
	out := make([]gin.H, 0, len(papers))
	for _, a := range papers {
		stat := assessStat(st, a)
		out = append(out, gin.H{
			"assessmentId": a.ID, "title": a.Title, "classId": a.ClassID,
			"subjectId": a.SubjectID, "subjectName": domain.SubjectName(a.SubjectID),
			"date": a.Date, "entries": stat.Entries, "absent": stat.Absent,
			"average": stat.Average, "highest": stat.Highest,
			"lowest": stat.Lowest, "passRate": stat.PassRate,
			"distribution": stat.Distribution,
		})
	}
	return out
}

func (s *Server) mockAnalysisSchool(c *gin.Context) {
	st := s.db(c)
	term, hasTerm := s.optionalTerm(c)
	if !hasTerm && (c.Query("term") != "" || c.Query("year") != "") {
		return
	}
	papers := mockPapers(st, term)
	rows := mockSummary(st, papers)
	avg, count := 0.0, 0
	for _, a := range papers {
		stat := assessStat(st, a)
		if stat.Entries == 0 {
			continue
		}
		avg += stat.Average * float64(stat.Entries)
		count += stat.Entries
	}
	overall := 0.0
	if count > 0 {
		overall = round1(avg / float64(count))
	}
	out := gin.H{"mocks": rows, "entries": count, "average": overall}
	if hasTerm {
		out["term"] = term.Name
		out["year"] = term.Year
	}
	sendJSON(c, out)
}

func (s *Server) mockAnalysisClass(c *gin.Context) {
	cl := domain.ClassRoom{ID: c.Param("id")}
	found, ok := s.db(c).ClassByID(cl.ID)
	if !ok {
		fail(c, http.StatusNotFound, "Class not found")
		return
	}
	if !s.teacherCoversClass(c, currentUser(c), cl.ID) {
		fail(c, http.StatusForbidden, "You may only analyse your own class")
		return
	}
	cl = found
	var papers []domain.Assessment
	term, hasTerm := s.optionalTerm(c)
	if !hasTerm && (c.Query("term") != "" || c.Query("year") != "") {
		return
	}
	for _, a := range mockPapers(s.db(c), term) {
		if a.ClassID == cl.ID {
			papers = append(papers, a)
		}
	}
	out := gin.H{"classId": cl.ID, "mocks": mockSummary(s.db(c), papers)}
	if hasTerm {
		out["term"] = term.Name
		out["year"] = term.Year
	}
	sendJSON(c, out)
}

func (s *Server) mockAnalysisStudent(c *gin.Context) {
	st := s.db(c)
	student, ok := st.StudentByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Student not found")
		return
	}
	if !s.canViewStudent(currentUser(c), student) || !s.teacherCoversClass(c, currentUser(c), student.ClassID) {
		fail(c, http.StatusForbidden, "You may only analyse your own class")
		return
	}
	term, hasTerm := s.optionalTerm(c)
	if !hasTerm && (c.Query("term") != "" || c.Query("year") != "") {
		return
	}
	var results []gin.H
	total, count := 0.0, 0
	for _, a := range mockPapers(st, term) {
		if a.ClassID != student.ClassID {
			continue
		}
		sub, ok := st.SubmissionFor(a.ID, student.ID)
		if !ok {
			continue
		}
		totalMarks := a.EffectiveTotal()
		pct := 0.0
		if totalMarks > 0 && !sub.Absent {
			pct = 100 * sub.Earned / totalMarks
			total += pct
			count++
		}
		classStat := assessStat(st, a)
		scheme := gradingSchemeFor(st, student.ID, student.ClassID, termForDate(st, st.School().ID, a.Date))
		position := 0
		if !sub.Absent {
			better := 0
			for _, peer := range st.Submissions() {
				if peer.AssessmentID != a.ID || peer.Absent {
					continue
				}
				peerPct := 0.0
				if totalMarks > 0 {
					peerPct = 100 * peer.Earned / totalMarks
				}
				if peerPct > pct {
					better++
				}
			}
			position = better + 1
		}
		results = append(results, gin.H{
			"assessmentId": a.ID, "title": a.Title, "subjectId": a.SubjectID,
			"subjectName": domain.SubjectName(a.SubjectID), "date": a.Date,
			"earned": sub.Earned, "total": round1(totalMarks),
			"percentage": round1(pct), "grade": scheme.BandFor(pct).Grade,
			"absent": sub.Absent, "position": position,
			"classAverage": classStat.Average, "entries": classStat.Entries,
		})
	}
	overall := 0.0
	if count > 0 {
		overall = round1(total / float64(count))
	}
	overallScheme := gradingSchemeFor(st, student.ID, student.ClassID, termForDate(st, st.School().ID, ""))
	grade := ""
	if count > 0 {
		grade = overallScheme.BandFor(overall).Grade
	}
	sendJSON(c, gin.H{
		"studentId": student.ID, "studentName": student.FullName(),
		"classId": student.ClassID, "results": results,
		"average": overall, "grade": grade, "mocks": count,
	})
}

// optionalTerm resolves ?term=&year= but treats "no term named" as "every
// term", which is what mock analysis wants: mocks may sit in a finished term.
func (s *Server) optionalTerm(c *gin.Context) (*domain.SchoolTerm, bool) {
	name := c.Query("term")
	year := c.Query("year")
	if name == "" && year == "" {
		return nil, false
	}
	term, ok := s.resolveTerm(c, name, year)
	if !ok {
		return nil, false
	}
	return &term, true
}
