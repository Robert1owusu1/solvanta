package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"solvanta/backend/internal/domain"
)

func floatPtr(v float64) *float64 { return &v }

func TestClassPerformanceStatusAndSubjectAndHomeworkProjections(t *testing.T) {
	r, st := newTestServerWithStore(t, Config{})
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")

	var overview struct {
		Students          int                          `json:"students"`
		Scored            int                          `json:"scoredStudents"`
		StatusCounts      map[string]int               `json:"statusCounts"`
		GradeDistribution []gradeBandCount             `json:"gradeDistribution"`
		Thresholds        domain.PerformanceThresholds `json:"thresholds"`
	}
	if code := getJSON(t, r, teacher, "/api/class-analysis/overview", &overview); code != http.StatusOK {
		t.Fatalf("overview: %d", code)
	}
	countSum := 0
	for _, n := range overview.StatusCounts {
		countSum += n
	}
	if countSum != overview.Students {
		t.Errorf("status counts %v do not add to %d pupils", overview.StatusCounts, overview.Students)
	}
	gradeSum := 0
	for _, g := range overview.GradeDistribution {
		gradeSum += g.Count
		if g.Grade == "A" || g.Grade == "F" {
			t.Errorf("grade distribution used a hard-coded letter: %+v", g)
		}
	}
	if gradeSum != overview.Scored {
		t.Errorf("grade distribution has %d pupils, want %d", gradeSum, overview.Scored)
	}
	if overview.Thresholds.OnTrackAt != 50 || overview.Thresholds.CriticalBelow != 40 {
		t.Errorf("overview thresholds = %+v", overview.Thresholds)
	}

	var subjects struct {
		Thresholds domain.PerformanceThresholds `json:"thresholds"`
		Subjects   []subjectPerformanceRow      `json:"subjects"`
	}
	if code := getJSON(t, r, teacher, "/api/class-analysis/subjects", &subjects); code != http.StatusOK {
		t.Fatalf("subjects: %d", code)
	}
	if subjects.Thresholds.OnTrackAt != 50 || subjects.Thresholds.CriticalBelow != 40 {
		t.Errorf("default thresholds = %+v, want 50/40", subjects.Thresholds)
	}
	if len(subjects.Subjects) < 2 {
		t.Fatalf("subjects: %+v", subjects.Subjects)
	}
	for _, s := range subjects.Subjects {
		if s.Pupils == 0 || s.Average <= 0 {
			t.Errorf("subject %+v has no real data", s)
		}
		sum := 0
		for _, n := range s.StatusCounts {
			sum += n
		}
		if sum != s.Pupils {
			t.Errorf("%s status counts %v do not add to %d pupils", s.SubjectName, s.StatusCounts, s.Pupils)
		}
	}

	var rankings struct {
		Rows []pupilPerformanceRow `json:"rows"`
	}
	if code := getJSON(t, r, teacher, "/api/class-analysis/student-rankings", &rankings); code != http.StatusOK {
		t.Fatalf("rankings: %d", code)
	}
	byID := map[string]pupilPerformanceRow{}
	for _, row := range rankings.Rows {
		byID[row.StudentID] = row
	}
	if got := byID["STU-001"].Status; got != domain.PerformanceOnTrack {
		t.Errorf("STU-001 status = %q, want onTrack (row %+v)", got, byID["STU-001"])
	}
	if got := byID["STU-002"].Status; got != domain.PerformanceCritical {
		t.Errorf("STU-002 status = %q, want critical", got)
	}
	if got := byID["STU-006"].Status; got != domain.PerformanceNoData {
		t.Errorf("unmarked STU-006 status = %q, want noData", got)
	}
	if len(byID["STU-002"].Reasons) == 0 {
		t.Error("a critical pupil has no explanation")
	}
	if byID["STU-002"].Average >= byID["STU-001"].Average {
		t.Errorf("ranked averages are wrong: %+v", byID)
	}

	// Homework is the assignment module. A completion recorded for one pupil
	// is visible, and a class with no completions is not reported as 0% fact.
	var types struct {
		Types    []assessmentTypeRow `json:"types"`
		Homework homeworkSummary     `json:"homework"`
	}
	if code := getJSON(t, r, teacher, "/api/class-analysis/assessment-types", &types); code != http.StatusOK {
		t.Fatalf("assessment types: %d", code)
	}
	if len(types.Types) == 0 {
		t.Error("no assessment types")
	}
	if types.Homework.Assignments != 2 {
		t.Errorf("homework assignments = %d, want 2", types.Homework.Assignments)
	}
	if types.Homework.CompletionRecorded {
		t.Error("no assignment has been completed, but completion is reported as recorded")
	}

	a, ok := st.AssignmentByID("ASG-001")
	if !ok {
		t.Fatal("seed assignment missing")
	}
	a.CompletedBy = append(a.CompletedBy, "STU-001")
	if err := st.SaveAssignment(a); err != nil {
		t.Fatalf("complete assignment: %v", err)
	}
	if code := getJSON(t, r, teacher, "/api/class-analysis/assessment-types", &types); code != http.StatusOK {
		t.Fatalf("assessment types after completion: %d", code)
	}
	if !types.Homework.CompletionRecorded || types.Homework.Completed != 1 {
		t.Errorf("homework after completion = %+v", types.Homework)
	}
	found := false
	for _, h := range types.Homework.ByStudent {
		if h.StudentID == "STU-001" && h.Completed == 1 && h.CompletionRate > 0 {
			found = true
		}
	}
	if !found {
		t.Errorf("pupil homework row missing: %+v", types.Homework.ByStudent)
	}
}

func TestAssignmentMarksAreAHomeworkResult(t *testing.T) {
	r, st := newTestServerWithStore(t, Config{})
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")

	if err := st.SaveMarkingScheme(domain.MarkingScheme{
		ID: "MS-ASG-001", AssignmentID: "ASG-001", Version: 1,
		CreatedBy: "USR-TCH-001", CreatedAt: "2026-09-19",
	}); err != nil {
		t.Fatalf("save scheme: %v", err)
	}
	marks := 6.0
	if err := st.SaveMarkingDraft(domain.MarkingDraft{
		ID: "MD-ASG-001", SchemeID: "MS-ASG-001", SchemeVersion: 1,
		TargetKind: domain.DraftTargetAssignment, StudentID: "STU-001",
		ClassID: "JHS2A", Status: domain.DraftStatusFinalized,
		MaxTotal: 10, FinalizedAt: "2026-09-20 10:00",
		Answers: []domain.MarkingDraftAnswer{{
			QuestionNumber: 1, SchemeQuestionID: "SQ-1", TotalMarks: 10,
			DraftMarks: 4, FinalMarks: &marks,
		}},
	}); err != nil {
		t.Fatalf("save draft: %v", err)
	}

	var types struct {
		Homework homeworkSummary `json:"homework"`
	}
	if code := getJSON(t, r, teacher, "/api/class-analysis/assessment-types", &types); code != http.StatusOK {
		t.Fatalf("assessment types: %d", code)
	}
	if !types.Homework.HasAverage || types.Homework.Marked != 1 {
		t.Fatalf("marked homework = %+v", types.Homework)
	}
	if types.Homework.Average != 60 {
		t.Errorf("homework average = %v, want 60", types.Homework.Average)
	}
	found := false
	for _, h := range types.Homework.ByStudent {
		if h.StudentID == "STU-001" {
			found = true
			if !h.HasAverage || h.Average != 60 || h.Marked != 1 {
				t.Errorf("pupil homework = %+v", h)
			}
		}
	}
	if !found {
		t.Error("pupil homework row missing")
	}

	var page struct {
		Terms []struct {
			Homework homeworkSummary `json:"homework"`
		} `json:"terms"`
	}
	if code := getJSON(t, r, teacher, "/api/student-analysis?studentId=STU-001", &page); code != http.StatusOK {
		t.Fatalf("student analysis: %d", code)
	}
	for _, term := range page.Terms {
		if term.Homework.Assignments == 0 {
			continue
		}
		if len(term.Homework.ByStudent) > 1 {
			t.Errorf("pupil page carries other pupils' homework: %+v", term.Homework.ByStudent)
		}
		for _, h := range term.Homework.ByStudent {
			if h.StudentID != "STU-001" {
				t.Errorf("pupil page carries %s", h.StudentID)
			}
		}
	}
}

func TestSchoolSetsItsOwnPerformanceThresholds(t *testing.T) {
	r, st := newTestServerWithStore(t, Config{})
	admin := login(t, r, "admin@solvanta.app", "admin123")
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")

	// Give a third pupil a 60% paper so the two policies produce different
	// answers for the same mark.
	if err := st.SaveSubmission(domain.Submission{
		ID: "SUB-M1-STU003", AssessmentID: "ASSMT-MAT-HALF",
		StudentID: "STU-003", ClassID: "JHS2A", Date: "2026-09-10",
		Earned: 5.4,
	}); err != nil {
		t.Fatalf("seed submission: %v", err)
	}

	var before struct {
		Rows []pupilPerformanceRow `json:"rows"`
	}
	if code := getJSON(t, r, teacher, "/api/class-analysis/student-rankings", &before); code != http.StatusOK {
		t.Fatalf("rankings before: %d", code)
	}
	statusBefore := ""
	for _, row := range before.Rows {
		if row.StudentID == "STU-003" {
			statusBefore = row.Status
		}
	}
	if statusBefore != domain.PerformanceOnTrack {
		t.Fatalf("60%% under the 50/40 default = %q, want onTrack", statusBefore)
	}

	var cfg domain.GradingConfig
	if code := getJSON(t, r, admin, "/api/school/grading", &cfg); code != http.StatusOK {
		t.Fatalf("read grading: %d", code)
	}
	cfg.Schemes[0].PerformanceOnTrackAt = floatPtr(70)
	cfg.Schemes[0].PerformanceCriticalBelow = floatPtr(60)
	payload, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal grading: %v", err)
	}
	rec := do(r, "PUT", "/api/school/grading", string(payload), bearer(admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("save grading: %d %s", rec.Code, rec.Body.String())
	}

	var after struct {
		Rows []pupilPerformanceRow `json:"rows"`
	}
	if code := getJSON(t, r, teacher, "/api/class-analysis/student-rankings", &after); code != http.StatusOK {
		t.Fatalf("rankings after: %d", code)
	}
	statusAfter := ""
	for _, row := range after.Rows {
		if row.StudentID == "STU-003" {
			statusAfter = row.Status
			if row.Thresholds.OnTrackAt != 70 || row.Thresholds.CriticalBelow != 60 {
				t.Errorf("row thresholds = %+v", row.Thresholds)
			}
		}
	}
	if statusAfter != domain.PerformanceNeedsSupport {
		t.Fatalf("60%% under the school's 70/60 policy = %q, want needsSupport", statusAfter)
	}
}

func TestAnalyticsRespectsTeacherClassAndParentChildScope(t *testing.T) {
	r := newTestServer(t, Config{})
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")
	parent := login(t, r, "ama.owusu@school.gh", "parent123")

	if code := getJSON(t, r, teacher, "/api/analytics/at-risk?classId=JHS1A", nil); code != http.StatusForbidden {
		t.Errorf("teacher at-risk for JHS1A: got %d, want 403", code)
	}
	var alerts []struct {
		Student struct {
			ID      string `json:"id"`
			ClassID string `json:"classId"`
		} `json:"student"`
	}
	if code := getJSON(t, r, teacher, "/api/analytics/at-risk", &alerts); code != http.StatusOK {
		t.Fatalf("teacher at-risk: %d", code)
	}
	for _, a := range alerts {
		if a.Student.ClassID != "JHS2A" {
			t.Errorf("teacher at-risk includes %s from %s", a.Student.ID, a.Student.ClassID)
		}
	}
	if code := getJSON(t, r, teacher, "/api/analytics/students/STU-007/results", nil); code != http.StatusForbidden {
		t.Errorf("teacher reading another class pupil: got %d, want 403", code)
	}
	if code := getJSON(t, r, teacher, "/api/analytics/students/STU-007/weak-topics", nil); code != http.StatusForbidden {
		t.Errorf("teacher weak topics for another class: got %d, want 403", code)
	}
	if code := getJSON(t, r, teacher, "/api/reports/students/STU-007/report-card", nil); code != http.StatusForbidden {
		t.Errorf("teacher report card for another class: got %d, want 403", code)
	}

	if code := getJSON(t, r, parent, "/api/analytics/students/STU-001/results", nil); code != http.StatusOK {
		t.Errorf("parent reading own child: got %d, want 200", code)
	}
	if code := getJSON(t, r, parent, "/api/analytics/students/STU-002/results", nil); code != http.StatusForbidden {
		t.Errorf("parent reading another family's child: got %d, want 403", code)
	}
	if code := getJSON(t, r, parent, "/api/analytics/students/STU-001/weak-topics", nil); code != http.StatusOK {
		t.Errorf("parent reading own child's weak topics: got %d, want 200", code)
	}
	if code := getJSON(t, r, parent, "/api/analytics/students/STU-002/weak-topics", nil); code != http.StatusForbidden {
		t.Errorf("parent reading another family's weak topics: got %d, want 403", code)
	}
	if code := getJSON(t, r, parent, "/api/class-analysis/overview?classId=JHS2A", nil); code != http.StatusForbidden {
		t.Errorf("parent reading class analytics: got %d, want 403", code)
	}
}
