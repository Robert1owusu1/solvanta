package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"solvanta/backend/internal/domain"
)

// Analytics parity (Phase 4) — behaviour behind the role matrix.

func decodeInto(t *testing.T, rec *httptest.ResponseRecorder, out any) {
	t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
}

// --- Scoring profiles -----------------------------------------------------

func TestScoringProfileCatalogueAndWeights(t *testing.T) {
	r := newTestServer(t, Config{})
	admin := login(t, r, "admin@solvanta.app", "admin123")
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")

	var profiles []domain.ScoringProfile
	if code := getJSON(t, r, teacher, "/api/scoring-profiles", &profiles); code != http.StatusOK {
		t.Fatalf("teacher reading profiles: %d", code)
	}
	if len(profiles) < 2 {
		t.Fatalf("seeded profiles: got %d, want at least 2", len(profiles))
	}

	// Weights must account for exactly 100.
	bad := `{"name":"Broken","components":[{"source":"classScore","weight":30},{"source":"exam","weight":60}]}`
	if rec := do(r, "POST", "/api/scoring-profiles", bad, bearer(admin)); rec.Code != http.StatusBadRequest {
		t.Errorf("weights summing to 90: got %d, want 400 (%s)", rec.Code, rec.Body.String())
	}
	// An unknown source is rejected, not silently scored as zero.
	unknown := `{"name":"Mystery","components":[{"source":"vibes","weight":100}]}`
	if rec := do(r, "POST", "/api/scoring-profiles", unknown, bearer(admin)); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown source: got %d, want 400", rec.Code)
	}

	good := `{"name":"Homework heavy","description":"Half homework, half exam.",` +
		`"classNames":["JHS 2"],"components":[{"source":"homework","weight":50},{"source":"exam","weight":50}]}`
	rec := do(r, "POST", "/api/scoring-profiles", good, bearer(admin))
	if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
		t.Fatalf("create profile: %d %s", rec.Code, rec.Body.String())
	}
	var created domain.ScoringProfile
	decodeInto(t, rec, &created)
	if created.ID == "" || len(created.Components) != 2 {
		t.Fatalf("created profile: %+v", created)
	}
	if created.ClassNames[0] != "JHS2" {
		t.Errorf("class names normalised to %v, want [JHS2]", created.ClassNames)
	}

	// Weights edit keeps identity and validates the whole composition.
	weights := `{"components":[{"source":"classScore","weight":40},{"source":"exam","weight":60}]}`
	if rec := do(r, "PUT", "/api/scoring-profiles/"+created.ID+"/weights", weights, bearer(admin)); rec.Code != http.StatusOK {
		t.Fatalf("update weights: %d %s", rec.Code, rec.Body.String())
	}
	var after domain.ScoringProfile
	var list []domain.ScoringProfile
	if code := getJSON(t, r, admin, "/api/scoring-profiles", &list); code != http.StatusOK {
		t.Fatalf("reading profiles: %d", code)
	}
	for _, p := range list {
		if p.ID == created.ID {
			after = p
		}
	}
	if after.Components[0].Weight != 40 {
		t.Errorf("weights after edit: %+v", after.Components)
	}

	// A profile someone made by mistake can be removed.
	if rec := do(r, "DELETE", "/api/scoring-profiles/"+created.ID, "", bearer(admin)); rec.Code != http.StatusNoContent {
		t.Errorf("delete profile: got %d, want 204", rec.Code)
	}
}

func TestScoringProfileComputeShowsItsWorking(t *testing.T) {
	r := newTestServer(t, Config{})
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")

	body := `{"profileId":"SP-GES-3070","studentId":"STU-001"}`
	rec := do(r, "POST", "/api/scoring-profiles/compute", body, bearer(teacher))
	if rec.Code != http.StatusOK {
		t.Fatalf("compute: %d %s", rec.Code, rec.Body.String())
	}
	var res domain.ScoringResult
	decodeInto(t, rec, &res)
	if len(res.Components) != 2 {
		t.Fatalf("components: %+v", res.Components)
	}
	if !res.Complete || res.Coverage != 100 {
		t.Errorf("pupil with both parts marked: coverage %v complete %v", res.Coverage, res.Complete)
	}
	if res.FinalScore <= 0 || res.FinalScore > 100 {
		t.Errorf("final score %v outside 0-100", res.FinalScore)
	}
	if res.Grade == "" {
		t.Error("graded pupil has no grade letter")
	}
	for _, c := range res.Components {
		if c.Available && c.Contribution < 0 {
			t.Errorf("component %s has negative contribution", c.Key)
		}
	}

	// A pupil with no marks in the term is not scored as a zero.
	rec = do(r, "POST", "/api/scoring-profiles/compute",
		`{"profileId":"SP-GES-3070","studentId":"STU-006"}`, bearer(teacher))
	if rec.Code != http.StatusOK {
		t.Fatalf("compute unmarked pupil: %d %s", rec.Code, rec.Body.String())
	}
	var empty domain.ScoringResult
	decodeInto(t, rec, &empty)
	if empty.Complete || empty.Coverage != 0 || empty.Grade != "" {
		t.Errorf("unmarked pupil: coverage %v complete %v grade %q", empty.Coverage, empty.Complete, empty.Grade)
	}

	// The mock-weighted profile is for JHS3, not this JHS2 pupil.
	if rec := do(r, "POST", "/api/scoring-profiles/compute",
		`{"profileId":"SP-MOCK-206020","studentId":"STU-001"}`, bearer(teacher)); rec.Code != http.StatusBadRequest {
		t.Errorf("profile for another class: got %d, want 400", rec.Code)
	}
	// A teacher cannot compute a pupil outside their class.
	if rec := do(r, "POST", "/api/scoring-profiles/compute",
		`{"profileId":"SP-GES-3070","studentId":"STU-007"}`, bearer(teacher)); rec.Code != http.StatusForbidden {
		t.Errorf("other class pupil: got %d, want 403", rec.Code)
	}
}

func TestScoringDepartmentLinks(t *testing.T) {
	r := newTestServer(t, Config{})
	admin := login(t, r, "admin@solvanta.app", "admin123")

	rec := do(r, "POST", "/api/structure/departments",
		`{"name":"Science","headUserId":"USR-TCH-001"}`, bearer(admin))
	if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
		t.Fatalf("create department: %d %s", rec.Code, rec.Body.String())
	}
	var dep domain.Department
	decodeInto(t, rec, &dep)

	link := `{"profileId":"SP-GES-3070","departmentId":"` + dep.ID + `"}`
	rec = do(r, "POST", "/api/scoring-profiles/department-links", link, bearer(admin))
	if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
		t.Fatalf("link profile: %d %s", rec.Code, rec.Body.String())
	}
	var made domain.ScoringProfileLink
	decodeInto(t, rec, &made)
	if made.ID == "" || made.DepartmentID != dep.ID {
		t.Fatalf("link: %+v", made)
	}
	// The same pair twice is a mistake, not a second link.
	if rec := do(r, "POST", "/api/scoring-profiles/department-links", link, bearer(admin)); rec.Code != http.StatusBadRequest {
		t.Errorf("duplicate link: got %d, want 400", rec.Code)
	}
	// An unknown department is rejected.
	if rec := do(r, "POST", "/api/scoring-profiles/department-links",
		`{"profileId":"SP-GES-3070","departmentId":"DEP-NOWHERE"}`, bearer(admin)); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown department: got %d, want 400", rec.Code)
	}

	var links []domain.ScoringProfileLink
	if code := getJSON(t, r, admin, "/api/scoring-profiles/department-links", &links); code != http.StatusOK || len(links) != 1 {
		t.Fatalf("links: code %d, %+v", code, links)
	}
	if rec := do(r, "DELETE", "/api/scoring-profiles/department-links/"+made.ID, "", bearer(admin)); rec.Code != http.StatusNoContent {
		t.Errorf("delete link: got %d, want 204", rec.Code)
	}
}

// --- Class analysis suite -------------------------------------------------

func TestClassAnalysisSuiteForTheOwningTeacher(t *testing.T) {
	r := newTestServer(t, Config{})
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")
	head := login(t, r, "head@school.gh", "head123")

	var overview struct {
		Students    int     `json:"students"`
		Scored      int     `json:"scoredStudents"`
		Assessments int     `json:"assessments"`
		Average     float64 `json:"average"`
		Attendance  struct {
			Total      int     `json:"total"`
			Percentage float64 `json:"percentage"`
		} `json:"attendance"`
		AtRisk float64 `json:"atRisk"`
	}
	if code := getJSON(t, r, teacher, "/api/class-analysis/overview", &overview); code != http.StatusOK {
		t.Fatalf("overview: %d", code)
	}
	if overview.Students != 6 || overview.Assessments != 4 || overview.Scored != 2 {
		t.Errorf("overview counts: %+v", overview)
	}
	if overview.Average <= 0 {
		t.Errorf("overview average: %v", overview.Average)
	}
	if overview.Attendance.Total == 0 {
		t.Error("attendance total is zero for a class with a marked roll")
	}

	var stats struct {
		Summary struct {
			Assessments int `json:"assessments"`
			Entries     int `json:"entries"`
		} `json:"summary"`
		Items []assessmentStat `json:"items"`
	}
	if code := getJSON(t, r, teacher, "/api/class-analysis/assessment-statistics", &stats); code != http.StatusOK {
		t.Fatalf("assessment statistics: %d", code)
	}
	if stats.Summary.Assessments != 4 || len(stats.Items) != 4 || stats.Summary.Entries != 3 {
		t.Errorf("assessment statistics: %+v", stats.Summary)
	}

	var breakdown struct {
		Students []map[string]any `json:"students"`
	}
	if code := getJSON(t, r, teacher, "/api/class-analysis/attendance-breakdown", &breakdown); code != http.StatusOK {
		t.Fatalf("attendance breakdown: %d", code)
	}
	if len(breakdown.Students) != 6 {
		t.Errorf("attendance breakdown pupils: %d, want 6", len(breakdown.Students))
	}

	var trends struct {
		Points []map[string]any `json:"points"`
	}
	if code := getJSON(t, r, teacher, "/api/class-analysis/attendance-trends", &trends); code != http.StatusOK {
		t.Fatalf("attendance trends: %d", code)
	}
	if len(trends.Points) == 0 {
		t.Error("attendance trends: no days")
	}

	var performance struct {
		Assessments []map[string]any `json:"assessments"`
		Terms       []map[string]any `json:"terms"`
	}
	if code := getJSON(t, r, teacher, "/api/class-analysis/performance-trends", &performance); code != http.StatusOK {
		t.Fatalf("performance trends: %d", code)
	}
	if len(performance.Assessments) != 4 || len(performance.Terms) == 0 {
		t.Errorf("performance trends: %d papers, %d terms",
			len(performance.Assessments), len(performance.Terms))
	}

	var rankings struct {
		Rows []analyticsStudentRow `json:"rows"`
	}
	if code := getJSON(t, r, teacher, "/api/class-analysis/student-rankings", &rankings); code != http.StatusOK {
		t.Fatalf("rankings: %d", code)
	}
	if len(rankings.Rows) != 6 {
		t.Fatalf("ranking rows: %d, want 6", len(rankings.Rows))
	}
	for _, row := range rankings.Rows {
		if row.Assessments == 0 && row.Rank != 0 {
			t.Errorf("unmarked pupil %s ranked %d", row.StudentName, row.Rank)
		}
	}
	if rankings.Rows[0].Assessments == 0 || rankings.Rows[0].Rank != 1 {
		t.Errorf("first ranked row: %+v", rankings.Rows[0])
	}

	// Another teacher's class is closed even to a leader's query from a teacher.
	if code := getJSON(t, r, teacher, "/api/class-analysis/overview?classId=JHS1A", nil); code != http.StatusForbidden {
		t.Errorf("teacher analysing JHS1A: got %d, want 403", code)
	}
	// A leader must name a class.
	if code := getJSON(t, r, head, "/api/class-analysis/overview", nil); code != http.StatusBadRequest {
		t.Errorf("leader with no classId: got %d, want 400", code)
	}
	if code := getJSON(t, r, head, "/api/class-analysis/overview?classId=JHS1A", nil); code != http.StatusOK {
		t.Errorf("leader analysing JHS1A: got %d, want 200", code)
	}
}

func TestMockAnalysisReadsRecordedMocksOnly(t *testing.T) {
	r, st := newTestServerWithStore(t, Config{})
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")

	var school struct {
		Mocks   []map[string]any `json:"mocks"`
		Entries int              `json:"entries"`
		Average float64          `json:"average"`
	}
	if code := getJSON(t, r, teacher, "/api/mock-analysis/school", &school); code != http.StatusOK {
		t.Fatalf("mock school: %d", code)
	}
	if len(school.Mocks) != 2 {
		t.Errorf("seeded mocks: %d, want 2", len(school.Mocks))
	}
	if school.Entries != 0 || school.Average != 0 {
		t.Errorf("mocks with no scripts must show no average: %+v", school)
	}

	// Record one mock script and the analysis reports it, honestly.
	st.SaveSubmission(domain.Submission{
		ID: "SUB-MOCK-001", AssessmentID: "ASSMT-MOCK-BECE-MATH",
		StudentID: "STU-001", ClassID: "JHS2A", Date: "2026-09-14",
		Earned: 6,
	})
	var student struct {
		Results []map[string]any `json:"results"`
		Mocks   int              `json:"mocks"`
		Average float64          `json:"average"`
	}
	if code := getJSON(t, r, teacher, "/api/mock-analysis/students/STU-001", &student); code != http.StatusOK {
		t.Fatalf("mock student: %d", code)
	}
	if student.Mocks != 1 || len(student.Results) != 1 {
		t.Fatalf("student mocks: %+v", student)
	}
	if student.Average <= 0 {
		t.Errorf("recorded mock average: %v", student.Average)
	}
	if code := getJSON(t, r, teacher, "/api/mock-analysis/classes/JHS1A", nil); code != http.StatusForbidden {
		t.Errorf("another class's mocks: got %d, want 403", code)
	}
}

// --- Student analysis -----------------------------------------------------

func TestStudentAnalysisAcrossTerms(t *testing.T) {
	r := newTestServer(t, Config{})
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")

	var page struct {
		StudentName string `json:"studentName"`
		Terms       []struct {
			Term       string                      `json:"term"`
			Average    float64                     `json:"average"`
			Position   int                         `json:"position"`
			Subjects   []domain.ReportCardSubject  `json:"subjects"`
			Attendance domain.ReportCardAttendance `json:"attendance"`
		} `json:"terms"`
		Overall struct {
			Average float64 `json:"average"`
			Terms   int     `json:"terms"`
		} `json:"overall"`
	}
	if code := getJSON(t, r, teacher, "/api/student-analysis?studentId=STU-001", &page); code != http.StatusOK {
		t.Fatalf("student analysis: %d", code)
	}
	if page.StudentName == "" || len(page.Terms) == 0 {
		t.Fatalf("student page: %+v", page)
	}
	first := page.Terms[0]
	if first.Average <= 0 || first.Position == 0 || len(first.Subjects) == 0 {
		t.Errorf("first term: %+v", first)
	}
	if page.Overall.Average <= 0 || page.Overall.Terms != len(page.Terms) {
		t.Errorf("overall: %+v", page.Overall)
	}

	if code := getJSON(t, r, teacher, "/api/student-analysis?studentId=STU-007", nil); code != http.StatusForbidden {
		t.Errorf("pupil outside the teacher's class: got %d, want 403", code)
	}
	if code := getJSON(t, r, teacher, "/api/student-analysis?studentId=STU-404", nil); code != http.StatusNotFound {
		t.Errorf("unknown pupil: got %d, want 404", code)
	}
}

// --- Teacher reports ------------------------------------------------------

func TestTeacherReportsAndCSVExport(t *testing.T) {
	r := newTestServer(t, Config{})
	head := login(t, r, "head@school.gh", "head123")
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")

	var overview struct {
		Teachers    int `json:"teachers"`
		Assessments int `json:"assessments"`
		Attributed  int `json:"attributed"`
		Marked      int `json:"marked"`
	}
	if code := getJSON(t, r, head, "/api/teacher-report/overview", &overview); code != http.StatusOK {
		t.Fatalf("teacher overview: %d", code)
	}
	if overview.Teachers != 1 || overview.Assessments != 4 || overview.Attributed != 4 {
		t.Errorf("teacher overview: %+v", overview)
	}

	var list struct {
		Teachers []teacherReportRow `json:"teachers"`
	}
	if code := getJSON(t, r, head, "/api/teacher-report/teachers", &list); code != http.StatusOK {
		t.Fatalf("teacher list: %d", code)
	}
	if len(list.Teachers) != 1 || list.Teachers[0].Assessments != 4 {
		t.Fatalf("teacher rows: %+v", list.Teachers)
	}
	if len(list.Teachers[0].ClassNames) == 0 {
		t.Error("teacher row has no class")
	}

	var one struct {
		Name   string           `json:"name"`
		Papers []map[string]any `json:"papers"`
		Totals struct {
			Assessments int `json:"assessments"`
		} `json:"totals"`
	}
	if code := getJSON(t, r, head, "/api/teacher-report/by-teacher?teacherId=USR-TCH-001", &one); code != http.StatusOK {
		t.Fatalf("by teacher: %d", code)
	}
	if one.Name == "" || len(one.Papers) != 4 || one.Totals.Assessments != 4 {
		t.Errorf("by-teacher page: %+v", one)
	}

	rec := do(r, "GET", "/api/teacher-report/by-teacher/export?teacherId=USR-TCH-001", "", bearer(head))
	if rec.Code != http.StatusOK {
		t.Fatalf("csv export: %d %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/csv") {
		t.Errorf("csv content type: %q", ct)
	}
	lines := strings.Split(strings.TrimSpace(rec.Body.String()), "\n")
	if len(lines) != 5 {
		t.Errorf("csv lines: %d, want header + 4 papers:\n%s", len(lines), rec.Body.String())
	}
	if !strings.Contains(lines[0], "teacher,class,subject") {
		t.Errorf("csv header: %q", lines[0])
	}

	// Teachers cannot audit their colleagues' workload.
	for _, path := range []string{
		"/api/teacher-report/overview",
		"/api/teacher-report/teachers",
		"/api/teacher-report/by-teacher?teacherId=USR-TCH-001",
	} {
		if code := getJSON(t, r, teacher, path, nil); code != http.StatusForbidden {
			t.Errorf("teacher %s: got %d, want 403", path, code)
		}
	}
}

// --- Activity feed --------------------------------------------------------

func TestActivityFeedIsTheAuditChain(t *testing.T) {
	r := newTestServer(t, Config{})
	admin := login(t, r, "admin@solvanta.app", "admin123")
	staff := login(t, r, "staff@school.gh", "staff123")
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")

	// Make a known entry.
	do(r, "PUT", "/api/attendance/class/JHS2A/date/2026-10-13",
		`[{"id":"A1","studentId":"STU-001","classId":"JHS2A","date":"2026-10-13","status":"present"}]`,
		bearer(teacher))

	var feed struct {
		Entries []activityEntry `json:"entries"`
		Total   int             `json:"total"`
		HasMore bool            `json:"hasMore"`
	}
	if code := getJSON(t, r, staff, "/api/activity?limit=2", &feed); code != http.StatusOK {
		t.Fatalf("activity feed: %d", code)
	}
	if len(feed.Entries) != 2 || feed.Total < 2 || !feed.HasMore {
		t.Errorf("feed page: %d entries, total %d, hasMore %v",
			len(feed.Entries), feed.Total, feed.HasMore)
	}
	if feed.Entries[0].Category == "" {
		t.Error("feed entry has no category")
	}

	var attendanceOnly struct {
		Entries []activityEntry `json:"entries"`
	}
	if code := getJSON(t, r, admin, "/api/activity?category=attendance&limit=50", &attendanceOnly); code != http.StatusOK {
		t.Fatalf("filtered feed: %d", code)
	}
	found := false
	for _, e := range attendanceOnly.Entries {
		if e.Category != "attendance" {
			t.Errorf("filter leaked category %q", e.Category)
		}
		if strings.HasPrefix(e.Action, "attendance.") {
			found = true
		}
	}
	if !found {
		t.Error("filtered feed has no attendance entry")
	}

	var analytics struct {
		Total      int `json:"total"`
		Categories []struct {
			Key   string `json:"key"`
			Count int    `json:"count"`
		} `json:"categories"`
	}
	if code := getJSON(t, r, admin, "/api/activity/analytics", &analytics); code != http.StatusOK {
		t.Fatalf("activity analytics: %d", code)
	}
	if analytics.Total == 0 || len(analytics.Categories) == 0 {
		t.Errorf("activity analytics: %+v", analytics)
	}

	// The feed names every actor school-wide; teachers are deliberately out.
	if code := getJSON(t, r, teacher, "/api/activity", nil); code != http.StatusForbidden {
		t.Errorf("teacher reading activity: got %d, want 403", code)
	}
	if code := getJSON(t, r, teacher, "/api/activity/analytics", nil); code != http.StatusForbidden {
		t.Errorf("teacher reading activity analytics: got %d, want 403", code)
	}
}

// --- Assessment analytics -------------------------------------------------

func TestAssessmentFrequencyAndProgress(t *testing.T) {
	r := newTestServer(t, Config{})
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")

	var freq struct {
		Total  int `json:"total"`
		ByType []struct {
			Key   string `json:"key"`
			Count int    `json:"count"`
		} `json:"byType"`
		ByMonth []struct {
			Month string `json:"month"`
			Count int    `json:"count"`
		} `json:"byMonth"`
		BySubject []struct {
			SubjectID string `json:"subjectId"`
			Count     int    `json:"count"`
		} `json:"bySubject"`
	}
	if code := getJSON(t, r, teacher, "/api/assessments/analytics/frequency", &freq); code != http.StatusOK {
		t.Fatalf("frequency: %d", code)
	}
	if freq.Total != 4 || len(freq.ByMonth) != 1 || len(freq.BySubject) != 2 {
		t.Errorf("frequency: %+v", freq)
	}
	mocks := 0
	for _, row := range freq.ByType {
		if row.Key == domain.TypeMock {
			mocks = row.Count
		}
	}
	if mocks != 2 {
		t.Errorf("mock frequency: %d, want 2", mocks)
	}

	var progress struct {
		Subjects []struct {
			SubjectID string `json:"subjectId"`
			Students  []struct {
				StudentID string `json:"studentId"`
				Trend     string `json:"trend"`
				Points    []any  `json:"points"`
			} `json:"students"`
		} `json:"subjects"`
	}
	if code := getJSON(t, r, teacher, "/api/assessments/score-progress/grouped", &progress); code != http.StatusOK {
		t.Fatalf("score progress: %d", code)
	}
	if len(progress.Subjects) != 2 {
		t.Fatalf("progress subjects: %d, want 2", len(progress.Subjects))
	}
	for _, sub := range progress.Subjects {
		for _, s := range sub.Students {
			if len(s.Points) < 2 && s.Trend != "insufficient" {
				t.Errorf("pupil %s with %d points has trend %q",
					s.StudentID, len(s.Points), s.Trend)
			}
		}
	}

	if code := getJSON(t, r, teacher, "/api/assessments/analytics/frequency?classId=JHS1A", nil); code != http.StatusForbidden {
		t.Errorf("other class frequency: got %d, want 403", code)
	}
}

func TestAssessmentTermAndStudentDrillDown(t *testing.T) {
	r := newTestServer(t, Config{})
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")

	var termView struct {
		Statistics struct {
			Entries int `json:"entries"`
		} `json:"statistics"`
		ByTerm []struct {
			Term        string `json:"term"`
			Entries     int    `json:"entries"`
			Assessments int    `json:"assessments"`
		} `json:"byTerm"`
	}
	if code := getJSON(t, r, teacher, "/api/assessments/ASSMT-ENG-T1/term-analysis", &termView); code != http.StatusOK {
		t.Fatalf("term analysis: %d", code)
	}
	if termView.Statistics.Entries != 1 || len(termView.ByTerm) != 1 {
		t.Errorf("term analysis: %+v", termView)
	}

	var one struct {
		Percentage   float64 `json:"percentage"`
		Grade        string  `json:"grade"`
		ClassAverage float64 `json:"classAverage"`
		ClassEntries int     `json:"classEntries"`
		Questions    []struct {
			QuestionID   string  `json:"questionId"`
			Score        float64 `json:"score"`
			ClassAverage float64 `json:"classAverage"`
		} `json:"questions"`
	}
	if code := getJSON(t, r, teacher, "/api/assessments/ASSMT-ENG-T1/student/STU-001", &one); code != http.StatusOK {
		t.Fatalf("student drill-down: %d", code)
	}
	if one.Percentage <= 0 || one.Grade == "" || one.ClassEntries != 1 {
		t.Errorf("student drill-down: %+v", one)
	}
	if len(one.Questions) != 3 {
		t.Errorf("question breakdown: %d questions, want 3", len(one.Questions))
	}

	if code := getJSON(t, r, teacher, "/api/assessments/ASSMT-ENG-T1/student/STU-002", nil); code != http.StatusNotFound {
		t.Errorf("pupil with no script: got %d, want 404", code)
	}
	if code := getJSON(t, r, teacher, "/api/assessments/ASSMT-NOWHERE/term-analysis", nil); code != http.StatusNotFound {
		t.Errorf("unknown paper: got %d, want 404", code)
	}
}

// --- Notify guardians -----------------------------------------------------

func TestNotifyGuardiansRequiresConfirmationAndQuotesRealMarks(t *testing.T) {
	r, st := newTestServerWithStore(t, Config{})
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")

	before := map[string]bool{}
	for _, n := range st.Notifications() {
		before[n.ID] = true
	}

	if rec := do(r, "POST", "/api/assessments/notify",
		`{"assessmentId":"ASSMT-ENG-T1"}`, bearer(teacher)); rec.Code != http.StatusBadRequest {
		t.Errorf("missing confirm: got %d, want 400", rec.Code)
	}
	if len(st.Notifications()) != len(before) {
		t.Error("a notification was sent without confirmation")
	}

	rec := do(r, "POST", "/api/assessments/notify",
		`{"assessmentId":"ASSMT-ENG-T1","confirm":true,"note":"Please sign and return."}`,
		bearer(teacher))
	if rec.Code != http.StatusOK {
		t.Fatalf("notify: %d %s", rec.Code, rec.Body.String())
	}
	var sent struct {
		Students int `json:"students"`
		Skipped  int `json:"skipped"`
		SMS      int `json:"sms"`
	}
	decodeInto(t, rec, &sent)
	if sent.Students != 1 || sent.Skipped != 5 {
		t.Errorf("notify counts: %+v", sent)
	}
	if sent.SMS != 0 {
		t.Errorf("sms sent while the school has it off: %d", sent.SMS)
	}
	added := []domain.Notification{}
	for _, n := range st.Notifications() {
		if !before[n.ID] {
			added = append(added, n)
		}
	}
	if len(added) != 1 {
		t.Fatalf("notifications added: %d, want 1", len(added))
	}
	n := added[0]
	if n.StudentID != "STU-001" || n.UserID != "USR-PRN-001" {
		t.Errorf("notification addressed to %s/%s", n.UserID, n.StudentID)
	}
	if !strings.Contains(n.Body, "Kojo Owusu scored") || !strings.Contains(n.Body, "Please sign") {
		t.Errorf("notification body: %q", n.Body)
	}

	// No script recorded means nothing to announce.
	if rec := do(r, "POST", "/api/assessments/notify",
		`{"assessmentId":"ASSMT-MOCK-BECE-ENG","confirm":true}`, bearer(teacher)); rec.Code != http.StatusBadRequest {
		t.Errorf("notify with no scripts: got %d, want 400", rec.Code)
	}

	// With the assessment texts switched on, the family numbers are queued.
	gw := &fakeGateway{}
	r2 := newTestServer(t, Config{SMS: gw, SMSInline: true})
	admin2 := login(t, r2, "admin@solvanta.app", "admin123")
	teacher2 := login(t, r2, "efua.mensah@school.gh", "teacher123")
	do(r2, "PUT", "/api/sms/settings", allOn, bearer(admin2))
	rec = do(r2, "POST", "/api/assessments/notify",
		`{"assessmentId":"ASSMT-ENG-T1","confirm":true}`, bearer(teacher2))
	if rec.Code != http.StatusOK {
		t.Fatalf("notify with sms: %d %s", rec.Code, rec.Body.String())
	}
	var withSMS struct {
		SMS int `json:"sms"`
	}
	decodeInto(t, rec, &withSMS)
	if withSMS.SMS != 2 {
		t.Errorf("queued texts: %d, want 2 guardian numbers", withSMS.SMS)
	}
	texts := strings.Join(gw.texts(), "\n")
	if !strings.Contains(texts, "Kojo Owusu scored") {
		t.Errorf("texts do not quote the recorded mark:\n%s", texts)
	}
	if !strings.Contains(texts, "English Language") {
		t.Errorf("texts do not name the subject:\n%s", texts)
	}
}
