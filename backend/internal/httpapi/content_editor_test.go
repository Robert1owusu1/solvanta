package httpapi

import (
	"net/http"
	"testing"
)

// contentEditorToken creates a content-editor account through the school
// admin and returns a session token for it. Used by the RBAC matrix too.
func contentEditorToken(t *testing.T, r http.Handler, adminToken string) string {
	t.Helper()
	rec := do(r, "POST", "/api/users",
		`{"name":"Curriculum Editor","email":"editor@school.gh","password":"Editor123","role":"contentEditor"}`,
		bearer(adminToken))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create content editor: %d %s", rec.Code, rec.Body.String())
	}
	return login(t, r, "editor@school.gh", "Editor123")
}

func TestContentEditorIsCurriculumOnly(t *testing.T) {
	r := newTestServer(t, Config{})
	admin := login(t, r, demoAccounts["schoolAdmin"][0], demoAccounts["schoolAdmin"][1])
	editor := contentEditorToken(t, r, admin)

	// Curriculum content is allowed.
	rec := do(r, "GET", "/api/questions", "", bearer(editor))
	if rec.Code != http.StatusOK {
		t.Fatalf("question bank read: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(r, "POST", "/api/questions",
		`{"type":"mcq","subjectId":"MATH","classId":"JHS2A","stem":"2+2?","options":["4","5"],"correctAnswer":"4","marks":2,"difficulty":2}`,
		bearer(editor))
	if rec.Code != http.StatusCreated {
		t.Fatalf("question create: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(r, "PATCH", "/api/questions/Q-MATH-003", `{"stem":"Updated stem"}`, bearer(editor))
	if rec.Code != http.StatusOK {
		t.Fatalf("question update: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(r, "PUT", "/api/records/resources/RES-EDIT-1",
		`{"id":"RES-EDIT-1","classId":"JHS2A","title":"Fractions notes","url":"https://example.org/f"}`, bearer(editor))
	if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
		t.Fatalf("resource write: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(r, "GET", "/api/records/resources", "", bearer(editor))
	if rec.Code != http.StatusOK {
		t.Fatalf("resource read: %d %s", rec.Code, rec.Body.String())
	}
	// Structure is readable but not writable.
	rec = do(r, "GET", "/api/structure/classes-subjects", "", bearer(editor))
	if rec.Code != http.StatusOK {
		t.Fatalf("structure read: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(r, "PUT", "/api/structure/classes/JHS2A/subjects/MATH", `{"academicYearId":""}`, bearer(editor))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("structure write: got %d, want 403", rec.Code)
	}

	// Pupil, money, marking, audit and account surfaces are closed.
	for _, path := range []string{
		"/api/students", "/api/attendance", "/api/invoices", "/api/assessments",
		"/api/audit", "/api/users",
	} {
		rec := do(r, "GET", path, "", bearer(editor))
		if rec.Code != http.StatusForbidden {
			t.Errorf("content editor GET %s: got %d, want 403", path, rec.Code)
		}
	}
	// And every write on them.
	for _, tc := range []struct {
		method, path, body string
	}{
		{"POST", "/api/students", `{"firstName":"X","lastName":"Y","gender":"M","classId":"JHS2A"}`},
		{"PUT", "/api/attendance/class/JHS2A/date/2026-09-20", `{"records":[]}`},
		{"POST", "/api/assessments", `{"title":"T","type":"classTest","subjectId":"MATH","classId":"JHS2A"}`},
		{"POST", "/api/invoices", `{"studentId":"STU-001","amount":10,"dueDate":"2026-10-01"}`},
	} {
		rec := do(r, tc.method, tc.path, tc.body, bearer(editor))
		if rec.Code != http.StatusForbidden {
			t.Errorf("content editor %s %s: got %d, want 403", tc.method, tc.path, rec.Code)
		}
	}

	// The roster is not merely empty: the role never sees it.
	var users []struct {
		Email string `json:"email"`
	}
	rec = do(r, "GET", "/api/users", "", bearer(admin))
	decodeBody(t, rec.Body.Bytes(), &users)
	found := false
	for _, u := range users {
		if u.Email == "editor@school.gh" {
			found = true
		}
	}
	if !found {
		t.Fatal("content editor account missing from the school's account list")
	}
}
