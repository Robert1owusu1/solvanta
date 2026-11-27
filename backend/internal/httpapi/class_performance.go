package httpapi

import (
	"fmt"
	"sort"

	"solvanta/backend/internal/domain"
	"solvanta/backend/internal/store"
)

// Class performance projections. Everything here is derived from the marks,
// attendance and homework records the school already has; nothing is stored
// twice and no average is invented when a pupil has no marked work.

// classStudents returns the active roll for a class. A pupil who has left is
// not counted in "out of N" figures or class averages.
func classStudents(st store.Store, classID string) []domain.Student {
	var out []domain.Student
	for _, s := range st.Students() {
		if s.ClassID == classID && (s.Status == "" || s.Status == "active") {
			out = append(out, s)
		}
	}
	return out
}

// subjectPerformanceRow is one subject across the class for a term.
type subjectPerformanceRow struct {
	SubjectID    string         `json:"subjectId"`
	SubjectName  string         `json:"subjectName"`
	Average      float64        `json:"average"`
	Grade        string         `json:"grade"`
	Pupils       int            `json:"pupils"`
	Assessments  int            `json:"assessments"`
	Highest      float64        `json:"highest"`
	Lowest       float64        `json:"lowest"`
	PassRate     float64        `json:"passRate"`
	OnTrackRate  float64        `json:"onTrackRate"`
	Distribution map[string]int `json:"distribution"`
	StatusCounts map[string]int `json:"statusCounts"`
}

// subjectPerformance aggregates each pupil's subject result. A subject with
// no marked work is omitted rather than reported as a zero.
func subjectPerformance(st store.Store, classID string, term domain.SchoolTerm) []subjectPerformanceRow {
	scheme := gradingSchemeFor(st, "", classID, term)
	thresholds := scheme.PerformanceThresholds()
	type acc struct {
		sum         float64
		pupils      int
		assessments int
		highest     float64
		lowest      float64
		passed      int
		onTrack     int
		dist        map[string]int
		status      map[string]int
	}
	byID := map[string]*acc{}
	order := []string{}
	for _, pupil := range classStudents(st, classID) {
		for _, sub := range subjectResults(st, pupil.ID, classID, term, true) {
			x := byID[sub.SubjectID]
			if x == nil {
				x = &acc{
					lowest: sub.Average,
					dist:   map[string]int{},
					status: map[string]int{},
				}
				byID[sub.SubjectID] = x
				order = append(order, sub.SubjectID)
			}
			x.sum += sub.Average
			x.pupils++
			x.assessments += sub.Assessments
			if sub.Average > x.highest {
				x.highest = sub.Average
			}
			if sub.Average < x.lowest {
				x.lowest = sub.Average
			}
			if sub.Average >= 50 {
				x.passed++
			}
			if sub.Average >= thresholds.OnTrackAt {
				x.onTrack++
			}
			x.dist[scheme.BandFor(sub.Average).Grade]++
			x.status[scheme.PerformanceLevel(sub.Average)]++
		}
	}
	out := make([]subjectPerformanceRow, 0, len(order))
	for _, id := range order {
		x := byID[id]
		if x.pupils == 0 {
			continue
		}
		avg := x.sum / float64(x.pupils)
		row := subjectPerformanceRow{
			SubjectID:    id,
			SubjectName:  domain.SubjectName(id),
			Average:      round1(avg),
			Grade:        scheme.BandFor(avg).Grade,
			Pupils:       x.pupils,
			Assessments:  x.assessments,
			Highest:      round1(x.highest),
			Lowest:       round1(x.lowest),
			PassRate:     round1(100 * float64(x.passed) / float64(x.pupils)),
			OnTrackRate:  round1(100 * float64(x.onTrack) / float64(x.pupils)),
			Distribution: x.dist,
			StatusCounts: x.status,
		}
		out = append(out, row)
	}
	// Curriculum order first, then any subject the school added.
	rank := map[string]int{}
	for i, s := range domain.Subjects {
		rank[s.ID] = i
	}
	sort.SliceStable(out, func(i, j int) bool {
		ri, ok1 := rank[out[i].SubjectID]
		rj, ok2 := rank[out[j].SubjectID]
		if ok1 != ok2 {
			return ok1
		}
		if ok1 && ri != rj {
			return ri < rj
		}
		return out[i].SubjectName < out[j].SubjectName
	})
	return out
}

// assessmentTypeRow is one assessment category (exercise, class test, exam…)
// across the class for a term.
type assessmentTypeRow struct {
	Type         string         `json:"type"`
	Label        string         `json:"label"`
	Papers       int            `json:"papers"`
	Entries      int            `json:"entries"`
	Average      float64        `json:"average"`
	Highest      float64        `json:"highest"`
	Lowest       float64        `json:"lowest"`
	PassRate     float64        `json:"passRate"`
	Distribution map[string]int `json:"distribution"`
}

var assessmentTypeOrder = []string{
	domain.TypeExercise, domain.TypeHomework, domain.TypeQuiz,
	domain.TypeClassTest, domain.TypeMidTerm, domain.TypeEndTerm,
	domain.TypeMock, domain.TypeDiagnostic, domain.TypeRemedial,
	domain.TypeVacation,
}

// assessmentTypePerformance groups the term's papers by their type. Averages
// are weighted by the number of scripts, never by the number of papers, so one
// small quiz cannot outweigh a full class test.
func assessmentTypePerformance(st store.Store, classID string, term domain.SchoolTerm) []assessmentTypeRow {
	type acc struct {
		papers  int
		entries int
		sum     float64
		highest float64
		lowest  float64
		passed  int
	}
	byType := map[string]*acc{}
	for _, a := range termAssessments(st, term, classID) {
		stat := assessStat(st, a)
		x := byType[a.Type]
		if x == nil {
			x = &acc{}
			byType[a.Type] = x
		}
		x.papers++
		if stat.Entries == 0 {
			continue
		}
		if x.entries == 0 || stat.Highest > x.highest {
			x.highest = stat.Highest
		}
		if x.entries == 0 || stat.Lowest < x.lowest {
			x.lowest = stat.Lowest
		}
		x.entries += stat.Entries
		x.sum += stat.Average * float64(stat.Entries)
		x.passed += int(stat.PassRate * float64(stat.Entries) / 100)
	}
	out := []assessmentTypeRow{}
	for _, typ := range assessmentTypeOrder {
		x, ok := byType[typ]
		if !ok {
			continue
		}
		out = append(out, typeRow(typ, x.papers, x.entries, x.sum, x.highest, x.lowest, x.passed))
		delete(byType, typ)
	}
	// Any type a future release adds still appears, sorted by key.
	extra := make([]string, 0, len(byType))
	for typ := range byType {
		extra = append(extra, typ)
	}
	sort.Strings(extra)
	for _, typ := range extra {
		x := byType[typ]
		out = append(out, typeRow(typ, x.papers, x.entries, x.sum, x.highest, x.lowest, x.passed))
	}
	return out
}

func typeRow(typ string, papers, entries int, sum, highest, lowest float64, passed int) assessmentTypeRow {
	row := assessmentTypeRow{
		Type: typ, Label: domain.AssessmentTypeLabel(typ), Papers: papers,
		Entries: entries, Distribution: map[string]int{},
	}
	if entries > 0 {
		row.Average = round1(sum / float64(entries))
		row.Highest = round1(highest)
		row.Lowest = round1(lowest)
		row.PassRate = round1(100 * float64(passed) / float64(entries))
	}
	return row
}

// studentTypePerformance is the same category view for one pupil, so a pupil
// page and the class page use one definition of "class test average".
func studentTypePerformance(st store.Store, pupilID, classID string, term domain.SchoolTerm) []assessmentTypeRow {
	scheme := gradingSchemeFor(st, pupilID, classID, term)
	type acc struct {
		papers  int
		entries int
		sum     float64
		highest float64
		lowest  float64
		passed  int
	}
	byType := map[string]*acc{}
	for _, a := range termAssessments(st, term, classID) {
		x := byType[a.Type]
		if x == nil {
			x = &acc{}
			byType[a.Type] = x
		}
		x.papers++
		sub, ok := st.SubmissionFor(a.ID, pupilID)
		if !ok || sub.Absent || a.EffectiveTotal() <= 0 {
			continue
		}
		pct := 100 * sub.Earned / a.EffectiveTotal()
		if x.entries == 0 || pct > x.highest {
			x.highest = pct
		}
		if x.entries == 0 || pct < x.lowest {
			x.lowest = pct
		}
		x.entries++
		x.sum += pct
		if pct >= 50 {
			x.passed++
		}
	}
	out := []assessmentTypeRow{}
	for _, typ := range assessmentTypeOrder {
		x, ok := byType[typ]
		if !ok {
			continue
		}
		out = append(out, typeRow(typ, x.papers, x.entries, x.sum, x.highest, x.lowest, x.passed))
		delete(byType, typ)
	}
	extra := make([]string, 0, len(byType))
	for typ := range byType {
		extra = append(extra, typ)
	}
	sort.Strings(extra)
	for _, typ := range extra {
		x := byType[typ]
		out = append(out, typeRow(typ, x.papers, x.entries, x.sum, x.highest, x.lowest, x.passed))
	}
	// The distribution is filled here so the row carries the school's bands.
	for i := range out {
		for _, a := range termAssessments(st, term, classID) {
			if a.Type != out[i].Type {
				continue
			}
			sub, ok := st.SubmissionFor(a.ID, pupilID)
			if !ok || sub.Absent || a.EffectiveTotal() <= 0 {
				continue
			}
			pct := 100 * sub.Earned / a.EffectiveTotal()
			out[i].Distribution[scheme.BandFor(pct).Grade]++
		}
	}
	return out
}

// homeworkSummary is the assignment ("homework") picture for a class. An
// assignment carries completion, and a finalized marking draft is its only
// mark store; a pupil with neither is not counted as a zero.
type homeworkStudent struct {
	StudentID      string  `json:"studentId"`
	StudentName    string  `json:"studentName"`
	Assigned       int     `json:"assigned"`
	Completed      int     `json:"completed"`
	CompletionRate float64 `json:"completionRate"`
	Marked         int     `json:"marked"`
	Average        float64 `json:"average"`
	HasAverage     bool    `json:"hasAverage"`
}

type homeworkAssignment struct {
	AssignmentID   string  `json:"assignmentId"`
	Title          string  `json:"title"`
	SubjectID      string  `json:"subjectId"`
	SubjectName    string  `json:"subjectName"`
	Deadline       string  `json:"deadline"`
	Pupils         int     `json:"pupils"`
	Completed      int     `json:"completed"`
	CompletionRate float64 `json:"completionRate"`
	Marked         int     `json:"marked"`
	Average        float64 `json:"average"`
	HasAverage     bool    `json:"hasAverage"`
}

type homeworkSummary struct {
	Assignments        int                  `json:"assignments"`
	Pupils             int                  `json:"pupils"`
	Completed          int                  `json:"completed"`
	Possible           int                  `json:"possible"`
	CompletionRate     float64              `json:"completionRate"`
	CompletionRecorded bool                 `json:"completionRecorded"`
	Marked             int                  `json:"marked"`
	Average            float64              `json:"average"`
	HasAverage         bool                 `json:"hasAverage"`
	ByStudent          []homeworkStudent    `json:"byStudent"`
	Items              []homeworkAssignment `json:"items"`
}

func termAssignments(st store.Store, classID string, term domain.SchoolTerm) []domain.Assignment {
	var out []domain.Assignment
	for _, a := range st.Assignments() {
		if a.ClassID != classID {
			continue
		}
		inTerm := (a.CreatedAt != "" && term.Contains(a.CreatedAt)) ||
			(a.Deadline != "" && term.Contains(a.Deadline))
		if a.CreatedAt == "" && a.Deadline == "" {
			inTerm = true // a legacy row with no date cannot be placed; keep it
		}
		if !inTerm {
			continue
		}
		out = append(out, a)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Deadline != out[j].Deadline {
			return out[i].Deadline < out[j].Deadline
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// assignmentMarks returns the finalized marking drafts for assignment work,
// keyed assignmentID|studentID. A reopened draft that is finalized again
// keeps its latest result.
func assignmentMarks(st store.Store, classID string, assignmentIDs map[string]bool, pupils map[string]bool) map[string]float64 {
	out := map[string]float64{}
	seenAt := map[string]string{}
	schemes := map[string]domain.MarkingScheme{}
	for _, s := range st.MarkingSchemes() {
		if s.AssignmentID != "" && assignmentIDs[s.AssignmentID] {
			schemes[s.ID] = s
		}
	}
	for _, header := range st.MarkingDraftsWithStatus(domain.DraftStatusFinalized) {
		if header.ClassID != classID || !pupils[header.StudentID] ||
			header.TargetKind != domain.DraftTargetAssignment {
			continue
		}
		scheme, ok := schemes[header.SchemeID]
		if !ok {
			continue
		}
		d, ok := st.MarkingDraftByID(header.ID)
		if !ok || d.MaxTotal <= 0 {
			continue
		}
		earned := 0.0
		final := true
		for _, a := range d.Answers {
			if a.FinalMarks == nil {
				final = false
				break
			}
			earned += *a.FinalMarks
		}
		if !final {
			continue
		}
		key := scheme.AssignmentID + "|" + d.StudentID
		if seenAt[key] != "" && seenAt[key] > d.FinalizedAt {
			continue
		}
		out[key] = round1(100 * earned / d.MaxTotal)
		seenAt[key] = d.FinalizedAt
	}
	return out
}

func homeworkFor(st store.Store, classID string, term domain.SchoolTerm) homeworkSummary {
	pupils := classStudents(st, classID)
	assignments := termAssignments(st, classID, term)
	ids := map[string]bool{}
	for _, a := range assignments {
		ids[a.ID] = true
	}
	pupilIDs := map[string]bool{}
	for _, p := range pupils {
		pupilIDs[p.ID] = true
	}
	marks := assignmentMarks(st, classID, ids, pupilIDs)

	byStudent := make([]homeworkStudent, 0, len(pupils))
	markSum := map[string]float64{}
	markCount := map[string]int{}
	completedByStudent := map[string]int{}
	for _, a := range assignments {
		for _, id := range a.CompletedBy {
			if pupilIDs[id] {
				completedByStudent[id]++
			}
		}
	}
	for key, pct := range marks {
		id := key
		if i := indexByte(key, '|'); i >= 0 {
			id = key[i+1:]
		}
		markSum[id] += pct
		markCount[id]++
	}
	for _, p := range pupils {
		row := homeworkStudent{
			StudentID: p.ID, StudentName: p.FullName(),
			Assigned: len(assignments), Completed: completedByStudent[p.ID],
			Marked: markCount[p.ID],
		}
		if row.Assigned > 0 {
			row.CompletionRate = round1(100 * float64(row.Completed) / float64(row.Assigned))
		}
		if row.Marked > 0 {
			row.Average = round1(markSum[p.ID] / float64(row.Marked))
			row.HasAverage = true
		}
		byStudent = append(byStudent, row)
	}

	items := make([]homeworkAssignment, 0, len(assignments))
	totalCompleted := 0
	allMarkSum := 0.0
	allMarkCount := 0
	for _, a := range assignments {
		item := homeworkAssignment{
			AssignmentID: a.ID, Title: a.Title, SubjectID: a.SubjectID,
			SubjectName: domain.SubjectName(a.SubjectID), Deadline: a.Deadline,
			Pupils: len(pupils),
		}
		for _, id := range a.CompletedBy {
			if pupilIDs[id] {
				item.Completed++
			}
		}
		totalCompleted += item.Completed
		if item.Pupils > 0 {
			item.CompletionRate = round1(100 * float64(item.Completed) / float64(item.Pupils))
		}
		itemSum := 0.0
		for _, p := range pupils {
			if pct, ok := marks[a.ID+"|"+p.ID]; ok {
				item.Marked++
				itemSum += pct
				allMarkSum += pct
				allMarkCount++
			}
		}
		if item.Marked > 0 {
			item.Average = round1(itemSum / float64(item.Marked))
			item.HasAverage = true
		}
		items = append(items, item)
	}
	possible := len(assignments) * len(pupils)
	out := homeworkSummary{
		Assignments: len(assignments), Pupils: len(pupils),
		Completed: totalCompleted, Possible: possible,
		CompletionRecorded: totalCompleted > 0,
		Marked:             allMarkCount, ByStudent: byStudent, Items: items,
	}
	if possible > 0 {
		out.CompletionRate = round1(100 * float64(totalCompleted) / float64(possible))
	}
	if allMarkCount > 0 {
		out.Average = round1(allMarkSum / float64(allMarkCount))
		out.HasAverage = true
	}
	return out
}

// pupilHomework narrows a class homework summary to one pupil. A pupil page
// (or a parent reading their child) must not carry the rest of the class's
// completion rows.
func pupilHomework(h homeworkSummary, studentID string) (homeworkSummary, homeworkStudent) {
	out := homeworkSummary{
		Assignments: h.Assignments, Pupils: h.Pupils,
		CompletionRecorded: h.CompletionRecorded,
	}
	var mine homeworkStudent
	for _, s := range h.ByStudent {
		if s.StudentID == studentID {
			mine = s
			break
		}
	}
	out.Assignments = mine.Assigned
	out.Possible = mine.Assigned
	out.Completed = mine.Completed
	out.CompletionRate = mine.CompletionRate
	out.Marked = mine.Marked
	out.Average = mine.Average
	out.HasAverage = mine.HasAverage
	if mine.StudentID != "" {
		out.ByStudent = []homeworkStudent{mine}
	}
	return out, mine
}

func indexByte(s string, b byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == b {
			return i
		}
	}
	return -1
}

// trendPoint is one graded paper in a pupil's term.
type trendPoint struct {
	AssessmentID string  `json:"assessmentId"`
	Title        string  `json:"title"`
	Type         string  `json:"type"`
	SubjectName  string  `json:"subjectName"`
	Date         string  `json:"date"`
	Percentage   float64 `json:"percentage"`
	Grade        string  `json:"grade"`
}

// pupilTrend returns a pupil's papers in date order and a simple direction
// (improving / steady / declining). The comparison is the latest three papers
// against the three before them; fewer than two papers is "steady", never a
// judgement.
func pupilTrend(st store.Store, pupil domain.Student, classID string, term domain.SchoolTerm) ([]trendPoint, string, float64) {
	scheme := gradingSchemeFor(st, pupil.ID, classID, term)
	papers := termAssessments(st, term, classID)
	sort.SliceStable(papers, func(i, j int) bool {
		if papers[i].Date != papers[j].Date {
			return papers[i].Date < papers[j].Date
		}
		return papers[i].ID < papers[j].ID
	})
	points := []trendPoint{}
	for _, a := range papers {
		sub, ok := st.SubmissionFor(a.ID, pupil.ID)
		if !ok || sub.Absent || a.EffectiveTotal() <= 0 {
			continue
		}
		pct := 100 * sub.Earned / a.EffectiveTotal()
		points = append(points, trendPoint{
			AssessmentID: a.ID, Title: a.Title, Type: a.Type,
			SubjectName: domain.SubjectName(a.SubjectID), Date: a.Date,
			Percentage: round1(pct), Grade: scheme.BandFor(pct).Grade,
		})
	}
	if len(points) < 2 {
		return points, "steady", 0
	}
	last := lastN(points, 3)
	prevEnd := len(points) - len(last)
	prev := lastN(points[:prevEnd], 3)
	if len(prev) == 0 {
		return points, "steady", 0
	}
	lastAvg := meanTrend(last)
	prevAvg := meanTrend(prev)
	delta := round1(lastAvg - prevAvg)
	switch {
	case delta >= 5:
		return points, "improving", delta
	case delta <= -5:
		return points, "declining", delta
	default:
		return points, "steady", delta
	}
}

func lastN(points []trendPoint, n int) []trendPoint {
	if len(points) <= n {
		return points
	}
	return points[len(points)-n:]
}

func meanTrend(points []trendPoint) float64 {
	if len(points) == 0 {
		return 0
	}
	sum := 0.0
	for _, p := range points {
		sum += p.Percentage
	}
	return sum / float64(len(points))
}

// pupilPerformanceRow is a ranked pupil with the plain-language status and
// the evidence behind it.
type pupilPerformanceRow struct {
	analyticsStudentRow
	Status             string                       `json:"status"`
	StatusLabel        string                       `json:"statusLabel"`
	Reasons            []string                     `json:"reasons"`
	WeakSubjects       []string                     `json:"weakSubjects"`
	SubjectStatuses    []domain.PerformanceSubject  `json:"subjectStatuses"`
	Thresholds         domain.PerformanceThresholds `json:"thresholds"`
	Trend              string                       `json:"trend"`
	TrendDelta         float64                      `json:"trendDelta"`
	HomeworkCompleted  int                          `json:"homeworkCompleted"`
	HomeworkAssigned   int                          `json:"homeworkAssigned"`
	HomeworkRecorded   bool                         `json:"homeworkRecorded"`
	HomeworkPercent    float64                      `json:"homeworkPercent"`
	HomeworkMarked     int                          `json:"homeworkMarked"`
	HomeworkAverage    float64                      `json:"homeworkAverage"`
	HomeworkHasAverage bool                         `json:"homeworkHasAverage"`
}

// pupilPerformanceRows enriches the ranked rows with status, subject detail,
// trend and homework. It is the one place class analytics builds a pupil's
// judgement, so the class list, pupil page and status counts agree.
func pupilPerformanceRows(st store.Store, classID string, term domain.SchoolTerm) []pupilPerformanceRow {
	rows := termRows(st, classID, term)
	home := homeworkFor(st, classID, term)
	homeByID := map[string]homeworkStudent{}
	for _, h := range home.ByStudent {
		homeByID[h.StudentID] = h
	}
	out := make([]pupilPerformanceRow, 0, len(rows))
	for _, row := range rows {
		pupil, ok := st.StudentByID(row.StudentID)
		if !ok {
			continue
		}
		scheme := gradingSchemeFor(st, pupil.ID, classID, term)
		subs := subjectResults(st, pupil.ID, classID, term, true)
		subjects := make([]domain.PerformanceSubject, 0, len(subs))
		for _, sub := range subs {
			status := scheme.PerformanceLevel(sub.Average)
			subjects = append(subjects, domain.PerformanceSubject{
				SubjectID: sub.SubjectID, SubjectName: sub.SubjectName,
				Average: sub.Average, Grade: sub.Grade, Assessments: sub.Assessments,
				HasData: true, Status: status,
			})
		}
		extra := []string{}
		if row.Attendance.TotalDays > 0 && row.Attendance.Percentage < 80 {
			extra = append(extra, fmt.Sprintf("Attendance is %.0f%% this term.", row.Attendance.Percentage))
		}
		if h, ok := homeByID[pupil.ID]; ok && home.Completed > 0 &&
			h.Assigned > 0 && h.CompletionRate < 80 {
			extra = append(extra, fmt.Sprintf(
				"Completed %d of %d homework assignments.", h.Completed, h.Assigned))
		}
		status := scheme.EvaluatePerformance(row.Average, row.Assessments > 0, subjects, extra...)
		_, trend, delta := pupilTrend(st, pupil, classID, term)
		pr := pupilPerformanceRow{
			analyticsStudentRow: row,
			Status:              status.Status,
			StatusLabel:         status.Label,
			Reasons:             status.Reasons,
			WeakSubjects:        status.WeakSubjects,
			SubjectStatuses:     subjects,
			Thresholds:          status.Thresholds,
			Trend:               trend,
			TrendDelta:          delta,
		}
		if h, ok := homeByID[pupil.ID]; ok {
			pr.HomeworkCompleted = h.Completed
			pr.HomeworkAssigned = h.Assigned
			pr.HomeworkRecorded = home.CompletionRecorded
			pr.HomeworkPercent = h.CompletionRate
			pr.HomeworkMarked = h.Marked
			pr.HomeworkAverage = h.Average
			pr.HomeworkHasAverage = h.HasAverage
		}
		out = append(out, pr)
	}
	return out
}

// statusCounts counts the three academic bands plus pupils with no marks.
func statusCounts(rows []pupilPerformanceRow) map[string]int {
	out := map[string]int{
		domain.PerformanceOnTrack:      0,
		domain.PerformanceNeedsSupport: 0,
		domain.PerformanceCritical:     0,
		domain.PerformanceNoData:       0,
	}
	for _, r := range rows {
		out[r.Status]++
	}
	return out
}

// gradeBandCount is one row of the class grade distribution. The order comes
// from the school's scheme, highest band first.
type gradeBandCount struct {
	Min    float64 `json:"min"`
	Grade  string  `json:"grade"`
	Remark string  `json:"remark"`
	Count  int     `json:"count"`
}

func gradeDistribution(rows []pupilPerformanceRow, scheme domain.GradingScheme) []gradeBandCount {
	counts := map[string]int{}
	for _, r := range rows {
		if r.Assessments == 0 {
			continue
		}
		counts[scheme.BandFor(r.Average).Grade]++
	}
	out := make([]gradeBandCount, 0, len(scheme.Bands))
	for _, b := range scheme.Bands {
		out = append(out, gradeBandCount{
			Min: b.Min, Grade: b.Grade, Remark: b.Remark, Count: counts[b.Grade],
		})
	}
	return out
}

// previousAverage returns the immediately preceding taught term and its class
// average, so an overview can show a change instead of a bare number.
func previousAverage(st store.Store, classID string, term domain.SchoolTerm) (string, float64) {
	terms := termsForTranscript(st)
	idx := -1
	for i, t := range terms {
		if t.Name == term.Name && t.Year == term.Year {
			idx = i
			break
		}
	}
	if idx <= 0 {
		return "", 0
	}
	prev := terms[idx-1]
	avg, scored := classAverageOf(termRows(st, classID, prev))
	if scored == 0 {
		return "", 0
	}
	return prev.Label(), avg
}
