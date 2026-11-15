package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"solvanta/backend/internal/domain"
)

func TestStaffAssignments(t *testing.T) {
	r := newTestServer(t, Config{})
	admin := login(t, r, demoAccounts["schoolAdmin"][0], demoAccounts["schoolAdmin"][1])
	teacher := login(t, r, demoAccounts["teacher"][0], demoAccounts["teacher"][1])

	// Teachers may read the register but not write it.
	rec := do(r, "GET", "/api/staff/assignments", "", bearer(teacher))
	if rec.Code != http.StatusOK {
		t.Fatalf("teacher read: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(r, "POST", "/api/staff/assignments",
		`{"userId":"USR-TCH-001","classId":"JHS2A","subjectId":"MATH"}`, bearer(teacher))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("teacher write: got %d, want 403", rec.Code)
	}

	// Validation.
	for _, body := range []string{
		`{"userId":"USR-NOPE","classId":"JHS2A","subjectId":"MATH"}`,
		`{"userId":"USR-PRN-001","classId":"JHS2A","subjectId":"MATH"}`,
		`{"userId":"USR-TCH-001","classId":"NOPE","subjectId":"MATH"}`,
		`{"userId":"USR-TCH-001","classId":"JHS2A","subjectId":"NOPE"}`,
		`{"userId":"USR-TCH-001","classId":"JHS2A","subjectId":"MATH","academicYearId":"NOPE"}`,
	} {
		rec := do(r, "POST", "/api/staff/assignments", body, bearer(admin))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("assignment %s: got %d, want 400", body, rec.Code)
		}
	}

	rec = do(r, "POST", "/api/staff/assignments",
		`{"userId":"USR-TCH-001","classId":"JHS2A","subjectId":"MATH","term":"Term 1","isMainTeacher":true}`,
		bearer(admin))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create assignment: %d %s", rec.Code, rec.Body.String())
	}
	var first domain.StaffAssignment
	decodeBody(t, rec.Body.Bytes(), &first)

	// The same teacher/class/subject/year/term is a duplicate.
	rec = do(r, "POST", "/api/staff/assignments",
		`{"userId":"USR-TCH-001","classId":"JHS2A","subjectId":"MATH","term":"Term 1","isMainTeacher":true}`,
		bearer(admin))
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate assignment: got %d, want 409", rec.Code)
	}

	// Only one class teacher for a class/year/term.
	rec = do(r, "POST", "/api/staff/assignments",
		`{"userId":"USR-TCH-001","classId":"JHS2A","subjectId":"ENG","term":"Term 1","isMainTeacher":true}`,
		bearer(admin))
	if rec.Code != http.StatusConflict {
		t.Fatalf("second class teacher: got %d, want 409", rec.Code)
	}

	// Update it, then delete it.
	rec = do(r, "PUT", "/api/staff/assignments/"+first.ID,
		`{"userId":"USR-TCH-001","classId":"JHS2A","subjectId":"MATH","term":"Term 2","isMainTeacher":false}`,
		bearer(admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("update assignment: %d %s", rec.Code, rec.Body.String())
	}
	var updated domain.StaffAssignment
	decodeBody(t, rec.Body.Bytes(), &updated)
	if updated.Term != "Term 2" || updated.IsMainTeacher {
		t.Fatalf("assignment not updated: %+v", updated)
	}
	rec = do(r, "DELETE", "/api/staff/assignments/"+first.ID, "", bearer(admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("delete assignment: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(r, "GET", "/api/staff/assignments", "", bearer(admin))
	var rows []domain.StaffAssignment
	decodeBody(t, rec.Body.Bytes(), &rows)
	for _, a := range rows {
		if a.ID == first.ID {
			t.Fatalf("assignment survived deletion: %+v", a)
		}
	}
}

// Bulk allocation works row by row: a bad row is reported, not fatal.
func TestBulkStaffAssignments(t *testing.T) {
	r := newTestServer(t, Config{})
	admin := login(t, r, demoAccounts["schoolAdmin"][0], demoAccounts["schoolAdmin"][1])

	rec := do(r, "POST", "/api/staff/assignments/bulk",
		`{"assignments":[`+
			`{"userId":"USR-TCH-001","classId":"JHS2A","subjectId":"MATH","term":"Term 1"},`+
			`{"userId":"USR-STF-001","classId":"JHS1A","subjectId":"ENG","term":"Term 1"},`+
			`{"userId":"USR-NOPE","classId":"JHS2A","subjectId":"SCI"}]}`, bearer(admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("bulk create: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Created []domain.StaffAssignment `json:"created"`
		Errors  []bulkRowError           `json:"errors"`
	}
	decodeBody(t, rec.Body.Bytes(), &out)
	if len(out.Created) != 2 || len(out.Errors) != 1 || out.Errors[0].Index != 2 {
		t.Fatalf("bulk create result: %+v", out)
	}
	for _, a := range out.Created {
		if a.ID == "" {
			t.Fatalf("created allocation has no id: %+v", a)
		}
	}

	ids, _ := json.Marshal(map[string][]string{
		"ids": {out.Created[0].ID, out.Created[1].ID, "SAS-MISSING"},
	})
	rec = do(r, "POST", "/api/staff/assignments/bulk-delete", string(ids), bearer(admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("bulk delete: %d %s", rec.Code, rec.Body.String())
	}
	var del struct {
		Deleted []string       `json:"deleted"`
		Errors  []bulkRowError `json:"errors"`
	}
	decodeBody(t, rec.Body.Bytes(), &del)
	if len(del.Deleted) != 2 || len(del.Errors) != 1 {
		t.Fatalf("bulk delete result: %+v", del)
	}

	rec = do(r, "GET", "/api/staff/assignments", "", bearer(admin))
	var remaining []domain.StaffAssignment
	decodeBody(t, rec.Body.Bytes(), &remaining)
	for _, a := range remaining {
		if a.ID == out.Created[0].ID || a.ID == out.Created[1].ID {
			t.Fatalf("bulk delete left an allocation behind: %+v", a)
		}
	}
}
