package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"solvanta/backend/internal/domain"
)

// decodeBody decodes a Phase 1 test response.
func decodeBody[T any](t *testing.T, body []byte, out *T) {
	t.Helper()
	if err := json.Unmarshal(body, out); err != nil {
		t.Fatalf("decode response: %v\nbody: %s", err, body)
	}
}

func TestAcademicYearLifecycle(t *testing.T) {
	r := newTestServer(t, Config{})
	admin := login(t, r, demoAccounts["schoolAdmin"][0], demoAccounts["schoolAdmin"][1])
	teacher := login(t, r, demoAccounts["teacher"][0], demoAccounts["teacher"][1])

	// A teacher may read configuration but not create it.
	rec := do(r, "GET", "/api/academic/years", "", bearer(teacher))
	if rec.Code != http.StatusOK {
		t.Fatalf("teacher read: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(r, "POST", "/api/academic/years", `{"name":"2027/2028"}`, bearer(teacher))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("teacher create: got %d, want 403", rec.Code)
	}

	bad := []string{
		`{"name":""}`,
		`{"name":"2027/2028","startDate":"2028-01-01","endDate":"2027-01-01"}`,
		`{"name":"2027/2028","startDate":"2027-09-01","endDate":"2028-07-31","terms":[{"name":"Term 1","start":"2027-08-01","end":"2027-12-01"}]}`,
		`{"name":"2027/2028","startDate":"2027-09-01","endDate":"2028-07-31","terms":[{"name":"Term 1","start":"2027-09-01","end":"2027-12-01"},{"name":"Term 1","start":"2028-01-01","end":"2028-04-01"}]}`,
	}
	for _, body := range bad {
		rec := do(r, "POST", "/api/academic/years", body, bearer(admin))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("invalid year %s: got %d, want 400", body, rec.Code)
		}
	}

	body := `{"name":"2027/2028","startDate":"2027-09-01","endDate":"2028-07-31","terms":[` +
		`{"name":"Term 1","start":"2027-09-01","end":"2027-12-15"},` +
		`{"name":"Term 2","start":"2028-01-10","end":"2028-04-05"},` +
		`{"name":"Term 3","start":"2028-04-20","end":"2028-07-31"}]}`
	rec = do(r, "POST", "/api/academic/years", body, bearer(admin))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create year: %d %s", rec.Code, rec.Body.String())
	}
	var year domain.AcademicYear
	decodeBody(t, rec.Body.Bytes(), &year)
	if year.ID == "" || len(year.Terms) != 3 || year.Terms[0].Year != "2027/2028" {
		t.Fatalf("created year not normalised: %+v", year)
	}

	// A duplicate name is rejected.
	rec = do(r, "POST", "/api/academic/years", body, bearer(admin))
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate year: got %d, want 409", rec.Code)
	}

	// Activate it, then check exactly one year is current.
	rec = do(r, "POST", "/api/academic/years/"+year.ID+"/activate", "", bearer(admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("activate: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(r, "GET", "/api/academic/years/"+year.ID+"/current", "", bearer(admin))
	var currentYear struct {
		ID      string `json:"id"`
		Current bool   `json:"current"`
	}
	decodeBody(t, rec.Body.Bytes(), &currentYear)
	if currentYear.ID != year.ID || !currentYear.Current {
		t.Fatalf("current endpoint: %+v", currentYear)
	}
	rec = do(r, "GET", "/api/academic/years/"+year.ID+"/terms", "", bearer(admin))
	var terms []domain.SchoolTerm
	decodeBody(t, rec.Body.Bytes(), &terms)
	if len(terms) != 3 {
		t.Fatalf("terms endpoint: %+v", terms)
	}
	rec = do(r, "PUT", "/api/academic/years/"+year.ID, `{"name":"2027/2028"}`, bearer(admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("update year: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(r, "GET", "/api/academic/years", "", bearer(admin))
	var years []domain.AcademicYear
	decodeBody(t, rec.Body.Bytes(), &years)
	current := 0
	for _, y := range years {
		if y.Current {
			current++
			if y.ID != year.ID {
				t.Fatalf("wrong current year: %+v", y)
			}
		}
	}
	if current != 1 {
		t.Fatalf("current years = %d, want 1", current)
	}

	// The current year cannot be deleted.
	rec = do(r, "DELETE", "/api/academic/years/"+year.ID, "", bearer(admin))
	if rec.Code != http.StatusConflict {
		t.Fatalf("delete current year: got %d, want 409", rec.Code)
	}
}

func TestRolloverCopiesConfigurationOnly(t *testing.T) {
	r := newTestServer(t, Config{})
	admin := login(t, r, demoAccounts["schoolAdmin"][0], demoAccounts["schoolAdmin"][1])

	rec := do(r, "POST", "/api/academic/years", `{"name":"2027/2028","startDate":"2027-09-01","endDate":"2028-07-31",`+
		`"terms":[{"name":"Term 1","start":"2027-09-01","end":"2027-12-15"}]}`, bearer(admin))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create year: %d %s", rec.Code, rec.Body.String())
	}
	var year domain.AcademicYear
	decodeBody(t, rec.Body.Bytes(), &year)

	// Configure one class-subject and one allocation in that year.
	rec = do(r, "PUT", "/api/structure/classes/JHS2A/subjects/MATH",
		`{"academicYearId":"`+year.ID+`"}`, bearer(admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("class subject: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(r, "POST", "/api/staff/assignments",
		`{"userId":"USR-TCH-001","classId":"JHS2A","subjectId":"MATH","academicYearId":"`+year.ID+`","term":"Term 1"}`, bearer(admin))
	if rec.Code != http.StatusCreated {
		t.Fatalf("staff assignment: %d %s", rec.Code, rec.Body.String())
	}

	// Terms are required for the new year rather than silently reused.
	rec = do(r, "POST", "/api/academic/years/"+year.ID+"/rollover", `{"name":"2028/2029"}`, bearer(admin))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("rollover without terms: got %d, want 400", rec.Code)
	}

	rec = do(r, "POST", "/api/academic/years/"+year.ID+"/rollover",
		`{"name":"2028/2029","startDate":"2028-09-01","endDate":"2029-07-31",`+
			`"terms":[{"name":"Term 1","start":"2028-09-01","end":"2028-12-15"}]}`, bearer(admin))
	if rec.Code != http.StatusCreated {
		t.Fatalf("rollover: %d %s", rec.Code, rec.Body.String())
	}
	var next domain.AcademicYear
	decodeBody(t, rec.Body.Bytes(), &next)
	if next.ID == year.ID || next.Current {
		t.Fatalf("rollover result: %+v", next)
	}

	rec = do(r, "GET", "/api/structure/classes-subjects?classId=JHS2A", "", bearer(admin))
	var subjects []domain.ClassSubject
	decodeBody(t, rec.Body.Bytes(), &subjects)
	foundSubject := false
	for _, cs := range subjects {
		if cs.AcademicYearID == next.ID && cs.SubjectID == "MATH" {
			foundSubject = true
		}
	}
	if !foundSubject {
		t.Fatalf("rollover did not copy the class-subject row: %+v", subjects)
	}

	rec = do(r, "GET", "/api/staff/assignments", "", bearer(admin))
	var allocations []domain.StaffAssignment
	decodeBody(t, rec.Body.Bytes(), &allocations)
	foundAllocation := false
	for _, a := range allocations {
		if a.AcademicYearID == next.ID {
			foundAllocation = true
			if a.ID == "" || a.UserID != "USR-TCH-001" || a.Term != "Term 1" {
				t.Fatalf("rolled allocation malformed: %+v", a)
			}
		}
	}
	if !foundAllocation {
		t.Fatalf("rollover did not copy the allocation: %+v", allocations)
	}

	// No pupil moved: the roster is exactly as before.
	rec = do(r, "GET", "/api/students", "", bearer(admin))
	if got := len(listIDs(t, rec.Body.Bytes())); got != 8 {
		t.Fatalf("rollover changed the roster: %d students", got)
	}
}

func TestClassSubjectAndDepartmentValidation(t *testing.T) {
	r := newTestServer(t, Config{})
	admin := login(t, r, demoAccounts["schoolAdmin"][0], demoAccounts["schoolAdmin"][1])

	cases := []struct {
		method, path, body string
		want               int
	}{
		{"PUT", "/api/structure/classes/NOPE/subjects/MATH", ``, http.StatusNotFound},
		{"PUT", "/api/structure/classes/JHS2A/subjects/NOPE", ``, http.StatusBadRequest},
		{"PUT", "/api/structure/classes/JHS2A/subjects/MATH", `{"academicYearId":"NOPE"}`, http.StatusBadRequest},
	}
	for _, tc := range cases {
		rec := do(r, tc.method, tc.path, tc.body, bearer(admin))
		if rec.Code != tc.want {
			t.Errorf("class subject %s %s: got %d, want %d", tc.method, tc.path, rec.Code, tc.want)
		}
	}
	rec := do(r, "PUT", "/api/structure/classes/JHS2A/subjects/MATH", ``, bearer(admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("valid class subject: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(r, "GET", "/api/structure/classes/JHS2A/subjects/MATH", "", bearer(admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("read class subject: %d %s", rec.Code, rec.Body.String())
	}
	var allocated struct {
		Allocated bool `json:"allocated"`
	}
	decodeBody(t, rec.Body.Bytes(), &allocated)
	if !allocated.Allocated {
		t.Fatal("class subject was saved but reads as unallocated")
	}
	rec = do(r, "DELETE", "/api/structure/classes/JHS2A/subjects/MATH", "", bearer(admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("delete class subject: %d %s", rec.Code, rec.Body.String())
	}

	rec = do(r, "POST", "/api/structure/departments", `{"name":"Sciences","subjectIds":["SCI","SCI","NOPE"]}`, bearer(admin))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown department subject: got %d, want 400", rec.Code)
	}
	rec = do(r, "POST", "/api/structure/departments",
		`{"name":"Sciences","subjectIds":["SCI","SCI"],"headUserId":"USR-TCH-001"}`, bearer(admin))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create department: %d %s", rec.Code, rec.Body.String())
	}
	var dep domain.Department
	decodeBody(t, rec.Body.Bytes(), &dep)
	if len(dep.SubjectIDs) != 1 || dep.SubjectIDs[0] != "SCI" {
		t.Fatalf("department subjects not deduped: %+v", dep)
	}
	rec = do(r, "PUT", "/api/structure/departments/"+dep.ID, `{"name":"Science","subjectIds":["SCI","MATH"]}`, bearer(admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("update department: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(r, "DELETE", "/api/structure/departments/"+dep.ID, "", bearer(admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("delete department: %d %s", rec.Code, rec.Body.String())
	}
}
