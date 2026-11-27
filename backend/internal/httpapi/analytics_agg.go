package httpapi

import (
	"sort"
	"strings"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
	"solvanta/backend/internal/store"
)

// Analytics parity (Phase 4) — shared projections.
//
// Every number here is computed from marks, attendance, staffing and the
// audit chain the school already has. Nothing in this file writes a score:
// an unmarked paper is absent, never a zero.

// analyticsReaders may read the school's analytic projections. The finance
// seat and the curriculum editor are deliberately outside: they see no marks.
var analyticsReaders = []string{
	domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher,
	domain.RoleTeacher, domain.RoleStaff,
}

// analyticsManagers own the scoring-profile catalogue (shared configuration).
// Reading and computing a profile follows the ordinary analytics read scope.
var analyticsManagers = []string{
	domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher,
}

// activityReaders see the school activity feed: leaders and support staff.
// Teachers are deliberately excluded (EduMetrics denies them too); the feed
// names every actor and action across the school, not just their class.
var activityReaders = []string{
	domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher,
	domain.RoleStaff,
}

// analyticsClass resolves the class being analysed and enforces the teacher's
// own-class scope. An empty classId uses the teacher's class; everyone else
// must name one.
func (s *Server) analyticsClass(c *gin.Context) (domain.ClassRoom, bool) {
	u := currentUser(c)
	classID := strings.TrimSpace(c.Query("classId"))
	if classID == "" && u.Role == domain.RoleTeacher {
		classID = u.ClassID
	}
	if classID == "" {
		fail(c, 400, "classId query required")
		return domain.ClassRoom{}, false
	}
	cl, ok := s.db(c).ClassByID(classID)
	if !ok {
		fail(c, 404, "Class not found")
		return domain.ClassRoom{}, false
	}
	if !s.teacherCoversClass(c, u, cl.ID) {
		fail(c, 403, "You may only analyse your own class")
		return domain.ClassRoom{}, false
	}
	return cl, true
}

// classLevel turns a class into the level profile targeting uses: "JHS 2" +
// stream "A" answers "JHS2". Profile class names are stored without spaces.
func classLevel(cl domain.ClassRoom) string {
	name := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(cl.Name), " ", ""))
	return name
}

// classStudentCount is the class roll used by every "out of N" figure.
func classStudentCount(st store.Store, classID string) int {
	n := 0
	for _, s := range st.Students() {
		if s.ClassID == classID && (s.Status == "" || s.Status == "active") {
			n++
		}
	}
	return n
}

// gradedSubmissionsFor counts a student's marked, non-absent submissions for
// the given assessments. It is the "assessments" column on every ranking.
func gradedSubmissionsFor(st store.Store, studentID string, assessments []domain.Assessment) int {
	n := 0
	for _, a := range assessments {
		if sub, ok := st.SubmissionFor(a.ID, studentID); ok && !sub.Absent {
			n++
		}
	}
	return n
}

// termAssessments returns the assessments dated inside one term. A paper with
// no date is included: it belongs to no term, but excluding it would silently
// drop work a teacher has recorded.
func termAssessments(st store.Store, term domain.SchoolTerm, classID string) []domain.Assessment {
	var out []domain.Assessment
	for _, a := range st.Assessments() {
		if classID != "" && a.ClassID != classID {
			continue
		}
		if a.Date != "" && !term.Contains(a.Date) {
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

// analyticsStudentRow is one pupil's standing in a term.
type analyticsStudentRow struct {
	StudentID   string                      `json:"studentId"`
	StudentName string                      `json:"studentName"`
	Average     float64                     `json:"average"`
	Grade       string                      `json:"grade"`
	Assessments int                         `json:"assessments"`
	Attendance  domain.ReportCardAttendance `json:"attendance"`
	Rank        int                         `json:"rank"`
}

// termRows builds every pupil's term standing, best average first. Pupils
// with no graded work are listed last with rank 0 — an empty record is never
// ranked as a fail.
func termRows(st store.Store, classID string, term domain.SchoolTerm) []analyticsStudentRow {
	assessments := termAssessments(st, term, classID)
	var rows []analyticsStudentRow
	for _, s := range st.Students() {
		if s.ClassID != classID || (s.Status != "" && s.Status != "active") {
			continue
		}
		subjects := subjectResults(st, s.ID, classID, term, true)
		scheme := gradingSchemeFor(st, s.ID, classID, term)
		avg, grade := overallOf(subjects, scheme)
		count := gradedSubmissionsFor(st, s.ID, assessments)
		rows = append(rows, analyticsStudentRow{
			StudentID: s.ID, StudentName: s.FullName(),
			Average: avg, Grade: grade, Assessments: count,
			Attendance: attendanceSummary(st, s.ID, term),
		})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if (rows[i].Assessments > 0) != (rows[j].Assessments > 0) {
			return rows[i].Assessments > 0
		}
		if rows[i].Average != rows[j].Average {
			return rows[i].Average > rows[j].Average
		}
		return rows[i].StudentName < rows[j].StudentName
	})
	rank := 0
	for i := range rows {
		if rows[i].Assessments == 0 {
			continue
		}
		// Competition ranking: equal averages share a position.
		if i == 0 || rows[i].Average != rows[i-1].Average {
			rank = i + 1
		}
		rows[i].Rank = rank
	}
	return rows
}

// classAverageOf averages the pupils' term averages (not raw marks), so it
// answers the same question the report card answers for one pupil.
func classAverageOf(rows []analyticsStudentRow) (avg float64, scored int) {
	for _, r := range rows {
		if r.Assessments == 0 {
			continue
		}
		avg += r.Average
		scored++
	}
	if scored == 0 {
		return 0, 0
	}
	return round1(avg / float64(scored)), scored
}

// attendanceBucket is the class attendance breakdown for a term.
type attendanceBucket struct {
	Present    int     `json:"present"`
	Late       int     `json:"late"`
	Absent     int     `json:"absent"`
	Excused    int     `json:"excused"`
	Total      int     `json:"total"`
	Percentage float64 `json:"percentage"`
}

func classAttendance(st store.Store, classID string, term domain.SchoolTerm) attendanceBucket {
	var b attendanceBucket
	for _, r := range st.Attendance() {
		if r.ClassID != classID || !term.Contains(r.Date) {
			continue
		}
		b.Total++
		switch r.Status {
		case domain.AttPresent:
			b.Present++
		case domain.AttLate:
			b.Late++
		case domain.AttAbsent:
			b.Absent++
		case domain.AttExcused:
			b.Excused++
		}
	}
	if b.Total > 0 {
		b.Percentage = round1(100 * float64(b.Present+b.Late) / float64(b.Total))
	}
	return b
}

// assessmentStat is one paper's result across a class.
type assessmentStat struct {
	AssessmentID string         `json:"assessmentId"`
	Title        string         `json:"title"`
	Type         string         `json:"type"`
	SubjectID    string         `json:"subjectId"`
	SubjectName  string         `json:"subjectName"`
	ClassID      string         `json:"classId"`
	Date         string         `json:"date"`
	Total        float64        `json:"total"`
	Entries      int            `json:"entries"`
	Absent       int            `json:"absent"`
	Average      float64        `json:"average"`
	Highest      float64        `json:"highest"`
	Lowest       float64        `json:"lowest"`
	PassRate     float64        `json:"passRate"`
	Distribution map[string]int `json:"distribution"`
}

// assessStat computes a paper's statistics from its recorded submissions.
// Absences are counted but never averaged. Pass mark is 50%.
func assessStat(st store.Store, a domain.Assessment) assessmentStat {
	out := assessmentStat{
		AssessmentID: a.ID, Title: a.Title, Type: a.Type,
		SubjectID: a.SubjectID, SubjectName: domain.SubjectName(a.SubjectID),
		ClassID: a.ClassID, Date: a.Date, Total: round1(a.EffectiveTotal()),
		Distribution: map[string]int{},
	}
	total := a.EffectiveTotal()
	if total <= 0 {
		return out
	}
	scheme := gradingSchemeFor(st, "", a.ClassID, termForDate(st, st.School().ID, a.Date))
	sum, passed := 0.0, 0
	for _, sub := range st.Submissions() {
		if sub.AssessmentID != a.ID {
			continue
		}
		if sub.Absent {
			out.Absent++
			continue
		}
		pct := 100 * sub.Earned / total
		out.Entries++
		sum += pct
		if out.Entries == 1 || pct > out.Highest {
			out.Highest = round1(pct)
		}
		if out.Entries == 1 || pct < out.Lowest {
			out.Lowest = round1(pct)
		}
		if pct >= 50 {
			passed++
		}
		out.Distribution[scheme.BandFor(pct).Grade]++
	}
	if out.Entries > 0 {
		out.Average = round1(sum / float64(out.Entries))
		out.PassRate = round1(100 * float64(passed) / float64(out.Entries))
	}
	return out
}

// lessonFrom names the strongest and weakest subject in a set of rows.
func lessonFrom(rows []analyticsStudentRow, st store.Store, classID string, term domain.SchoolTerm) (best, weakest string, bestAvg, weakestAvg float64) {
	sums := map[string]float64{}
	counts := map[string]int{}
	for _, r := range rows {
		for _, subject := range subjectResults(st, r.StudentID, classID, term, true) {
			sums[subject.SubjectID] += subject.Average
			counts[subject.SubjectID]++
		}
	}
	first := true
	for id, sum := range sums {
		if counts[id] == 0 {
			continue
		}
		avg := sum / float64(counts[id])
		if first || avg > bestAvg {
			bestAvg = avg
			best = id
		}
		if first || avg < weakestAvg {
			weakestAvg = avg
			weakest = id
		}
		first = false
	}
	return best, weakest, round1(bestAvg), round1(weakestAvg)
}
