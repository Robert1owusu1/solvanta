package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"solvanta/backend/internal/domain"
)

type regResp struct {
	Token    string      `json:"token"`
	User     domain.User `json:"user"`
	SchoolID string      `json:"schoolId"`
}

// registerIndependent self-registers an independent teacher and returns its
// bearer header, user id and workspace id.
func registerIndependent(t *testing.T, r http.Handler, email string) (map[string]string, regResp) {
	t.Helper()
	body := `{"name":"Indie Teacher","email":"` + email +
		`","password":"Teacher#12345","independent":true,"acceptDataProtection":true}`
	rec := do(r, "POST", "/auth/register", body, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register: %d %s", rec.Code, rec.Body.String())
	}
	var resp regResp
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	return bearer(resp.Token), resp
}

func TestIndependentRegistrationCreatesOwnWorkspace(t *testing.T) {
	r, _ := newTestServerWithStore(t, Config{})
	tok, resp := registerIndependent(t, r, "indie@teach.gh")

	if resp.SchoolID == "" || resp.SchoolID == domain.DefaultSchoolID() {
		t.Fatalf("workspace id = %q, want a fresh id (not the default school)", resp.SchoolID)
	}
	if resp.User.Role != domain.RoleSchoolAdmin || resp.User.SchoolID != resp.SchoolID {
		t.Errorf("owner = %+v, want schoolAdmin in their own workspace", resp.User)
	}

	// The workspace school is independent, owned, with the privacy notice stamped.
	rec := do(r, "GET", "/api/school", "", tok)
	var school domain.School
	_ = json.Unmarshal(rec.Body.Bytes(), &school)
	if school.Kind != domain.SchoolKindIndependent || school.OwnerUserID != resp.User.ID {
		t.Errorf("school = %+v, want independent owned by %s", school, resp.User.ID)
	}
	if school.DataProtectionAcceptedAt == "" {
		t.Error("data-protection acceptance was not stored")
	}

	// Isolation: the default school's pupils are not visible here.
	rec = do(r, "GET", "/api/students", "", tok)
	var students []domain.Student
	_ = json.Unmarshal(rec.Body.Bytes(), &students)
	for _, st := range students {
		if st.ID == "STU-001" {
			t.Fatal("default school's STU-001 leaked into the independent workspace")
		}
	}
}

func TestIndependentRegistrationValidation(t *testing.T) {
	r, _ := newTestServerWithStore(t, Config{})
	// Not accepting the data-protection notice is refused.
	noConsent := `{"name":"X","email":"x@teach.gh","password":"Teacher#12345","independent":true}`
	if rec := do(r, "POST", "/auth/register", noConsent, nil); rec.Code != http.StatusBadRequest {
		t.Errorf("no consent: got %d want 400 (%s)", rec.Code, rec.Body.String())
	}
	// A second registration with the same email is a conflict.
	registerIndependent(t, r, "dup@teach.gh")
	again := `{"name":"Y","email":"dup@teach.gh","password":"Teacher#12345","independent":true,"acceptDataProtection":true}`
	if rec := do(r, "POST", "/auth/register", again, nil); rec.Code != http.StatusConflict {
		t.Errorf("duplicate email: got %d want 409", rec.Code)
	}
}

func TestIndependentWorkspaceCapabilityMatrix(t *testing.T) {
	r, _ := newTestServerWithStore(t, Config{})
	tok, _ := registerIndependent(t, r, "caps@teach.gh")

	// School-only modules are closed on the API (403), matching the hidden grid.
	denied := []struct {
		method, path, body string
	}{
		{"GET", "/api/audit", ""},
		{"GET", "/api/gate/events", ""},
		{"POST", "/api/payments", `{"id":"P1","invoiceId":"INV","amount":1,"method":"cash","paidAt":"2026-10-01 10:00"}`},
		{"POST", "/api/users", `{"name":"N","email":"n@x.gh","password":"Teacher#12345","role":"teacher"}`},
		{"POST", "/api/announcements", `{"title":"t","body":"b","audience":"school"}`},
		{"PUT", "/api/sms/settings", `{}`},
		{"PUT", "/api/records/term_reports/TR-1", `{"id":"TR-1"}`},
		// Attendance is a school-only module: roll-taking, the roll view and
		// class attendance analysis are all refused in an independent workspace.
		{"GET", "/api/attendance", ""},
		{"PUT", "/api/attendance/class/JHS1A/date/2026-10-13", `[]`},
		{"GET", "/api/class-analysis/attendance-breakdown?classId=JHS1A", ""},
		{"GET", "/api/class-analysis/attendance-trends?classId=JHS1A", ""},
	}
	for _, d := range denied {
		if rec := do(r, d.method, d.path, d.body, tok); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s in independent workspace: got %d want 403", d.method, d.path, rec.Code)
		}
	}

	// Classroom actions are allowed, exam types included (the exam-type
	// restriction only applies inside schools).
	if rec := do(r, "PUT", "/api/school/classes/JHS1A", `{"name":"JHS 1","stream":"A"}`, tok); rec.Code != http.StatusOK {
		t.Fatalf("create class: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(r, "POST", "/api/students", `{"firstName":"Ama","lastName":"K","gender":"F","classId":"JHS1A"}`, tok); rec.Code != http.StatusCreated {
		t.Errorf("register student: %d %s", rec.Code, rec.Body.String())
	}
	exam := `{"title":"End of Term","type":"endTerm","subjectId":"MATH","classId":"JHS1A","maxScore":20}`
	if rec := do(r, "POST", "/api/assessments", exam, tok); rec.Code != http.StatusCreated {
		t.Errorf("create exam assessment: %d %s", rec.Code, rec.Body.String())
	}
}

// TestIndependentTeacherCreatesClassStreams covers IT-1: one save per class
// row, the same name+stream refused under a different id, and an update to an
// existing class id still allowed.
func TestIndependentTeacherCreatesClassStreams(t *testing.T) {
	r, _ := newTestServerWithStore(t, Config{})
	tok, _ := registerIndependent(t, r, "streams@teach.gh")

	for _, c := range []struct{ id, stream string }{
		{"JHS1A", "A"}, {"JHS1B", "B"}, {"JHS1C", "C"},
	} {
		body := `{"name":"JHS1","stream":"` + c.stream + `"}`
		if rec := do(r, "PUT", "/api/school/classes/"+c.id, body, tok); rec.Code != http.StatusOK {
			t.Fatalf("create %s: %d %s", c.id, rec.Code, rec.Body.String())
		}
	}
	rec := do(r, "GET", "/api/school/classes", "", tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("list classes: %d %s", rec.Code, rec.Body.String())
	}
	var classes []domain.ClassRoom
	if err := json.Unmarshal(rec.Body.Bytes(), &classes); err != nil {
		t.Fatal(err)
	}
	if len(classes) != 3 {
		t.Errorf("classes = %d, want 3", len(classes))
	}

	// Same name+stream under a different id is a duplicate, not a new class.
	rec = do(r, "PUT", "/api/school/classes/JHS1AA", `{"name":"JHS1","stream":"A"}`, tok)
	if rec.Code != http.StatusConflict {
		t.Errorf("duplicate stream: got %d want 409 (%s)", rec.Code, rec.Body.String())
	}

	// Re-saving an existing id is an update and must stay allowed.
	rec = do(r, "PUT", "/api/school/classes/JHS1A", `{"name":"JHS1","stream":"A"}`, tok)
	if rec.Code != http.StatusOK {
		t.Errorf("update existing class: got %d want 200 (%s)", rec.Code, rec.Body.String())
	}
}

// TestClassLimitCountsOnlyNewClasses covers the IT-1 limit rule: the plan's
// max_classes blocks a new class, but editing a class at the limit still works.
func TestClassLimitCountsOnlyNewClasses(t *testing.T) {
	r, _ := newTestServerWithStore(t, Config{})
	super := bearer(login(t, r, "super@solvanta.app", "super123"))
	tok, reg := registerIndependent(t, r, "classlimit@teach.gh")

	do(r, "POST", "/api/plans",
		`{"id":"plan-twoclasses","name":"Two classes","kind":"independent",`+
			`"features":{"classes.manage":true},"limits":{"max_classes":2}}`, super)
	do(r, "POST", "/api/subscriptions",
		`{"tenantId":"`+reg.SchoolID+`","planId":"plan-twoclasses","status":"active"}`, super)
	if rec := do(r, "PUT", "/api/platform/billing", `{"billingMode":"live","enforcementEnabled":true,"graceDays":7}`, super); rec.Code != http.StatusOK {
		t.Fatalf("go live: %d %s", rec.Code, rec.Body.String())
	}

	for _, c := range []struct{ id, stream string }{{"JHS1A", "A"}, {"JHS1B", "B"}} {
		body := `{"name":"JHS1","stream":"` + c.stream + `"}`
		if rec := do(r, "PUT", "/api/school/classes/"+c.id, body, tok); rec.Code != http.StatusOK {
			t.Fatalf("create %s at the limit: %d %s", c.id, rec.Code, rec.Body.String())
		}
	}

	rec := do(r, "PUT", "/api/school/classes/JHS1C", `{"name":"JHS1","stream":"C"}`, tok)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("over the class limit: got %d want 403 (%s)", rec.Code, rec.Body.String())
	}
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body["upgrade"] != true || body["limit"] != domain.LimitMaxClasses {
		t.Errorf("limit response = %s", rec.Body.String())
	}

	// Editing an existing class is not a new seat and must pass at the limit.
	rec = do(r, "PUT", "/api/school/classes/JHS1A", `{"name":"JHS1","stream":"A"}`, tok)
	if rec.Code != http.StatusOK {
		t.Errorf("edit at the limit: got %d want 200 (%s)", rec.Code, rec.Body.String())
	}
}
