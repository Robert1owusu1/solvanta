package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"solvanta/backend/internal/domain"
)

func TestStudentHealthRoundTrips(t *testing.T) {
	r, _ := newTestServerWithStore(t, Config{})
	admin := bearer(login(t, r, "admin@solvanta.app", "admin123"))

	body := `{"firstName":"Kofi","lastName":"Mensah","gender":"M","classId":"JHS2A",
		"health":{"bloodGroup":"O+","allergies":["peanuts","penicillin"],
		"conditions":["asthma"],"notes":"Carries an inhaler"}}`
	rec := do(r, "POST", "/api/students", body, admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	var created domain.Student
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	if created.Health == nil || created.Health.BloodGroup != "O+" ||
		len(created.Health.Allergies) != 2 || created.Health.Notes != "Carries an inhaler" {
		t.Fatalf("health not stored on create: %+v", created.Health)
	}

	// Read it back through the detail endpoint.
	rec = do(r, "GET", "/api/students/"+created.ID, "", admin)
	var detail struct {
		Student domain.Student `json:"student"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &detail)
	if detail.Student.Health == nil || detail.Student.Health.Conditions[0] != "asthma" {
		t.Errorf("health not returned on read: %+v", detail.Student.Health)
	}

	// A student (or parent) view must still carry their own health info.
	student := bearer(login(t, r, "kojo.owusu@school.gh", "student123"))
	// STU-001 (Kojo) has no health record; add one as admin then read as the pupil.
	do(r, "PATCH", "/api/students/STU-001",
		`{"health":{"bloodGroup":"A-","allergies":["shellfish"]}}`, admin)
	rec = do(r, "GET", "/api/students/STU-001", "", student)
	_ = json.Unmarshal(rec.Body.Bytes(), &detail)
	if detail.Student.Health == nil || detail.Student.Health.BloodGroup != "A-" {
		t.Errorf("pupil cannot see own health: %+v", detail.Student.Health)
	}
}

// TestStudentDetailIsScopedByClassAndRole pins the deny side, which
// TestStudentHealthRoundTrips above never covered: it only proved the reads
// that are meant to succeed. GET /api/students/:id is the endpoint that
// carries Health, so its rejections are asserted here with the same rigour
// TestStudentScoping applies to the attendance/gate/analytics endpoints —
// 403 for out-of-scope readers, and no medical detail in the body either,
// since a leaked payload behind a status code would be a leak all the same.
//
// Seeded classes: STU-001..006 are JHS2A (the teacher's), STU-007 is JHS1A.
func TestStudentDetailIsScopedByClassAndRole(t *testing.T) {
	r, _ := newTestServerWithStore(t, Config{})
	admin := bearer(login(t, r, "admin@solvanta.app", "admin123"))

	// Health on one pupil inside the teacher's class, one outside it, and one
	// belonging to a different family — so a denied read has something to leak.
	for _, id := range []string{"STU-001", "STU-002", "STU-007"} {
		do(r, "PATCH", "/api/students/"+id, `{"health":{"bloodGroup":"O+"}}`, admin)
	}

	read := func(email, pw, id string) (int, domain.Student) {
		rec := do(r, "GET", "/api/students/"+id, "", bearer(login(t, r, email, pw)))
		var d struct {
			Student domain.Student `json:"student"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &d)
		return rec.Code, d.Student
	}
	denied := func(label, email, pw, id string) {
		code, st := read(email, pw, id)
		if code != http.StatusForbidden {
			t.Errorf("%s reading %s: got %d, want 403", label, id, code)
		}
		if st.Health != nil {
			t.Errorf("%s reading %s: health disclosed on a denied read: %+v", label, id, st.Health)
		}
	}
	allowed := func(label, email, pw, id string) {
		code, st := read(email, pw, id)
		if code != http.StatusOK {
			t.Errorf("%s reading %s: got %d, want 200", label, id, code)
		}
		if st.Health == nil {
			t.Errorf("%s reading %s: health missing on an allowed read", label, id)
		}
	}

	// Teachers: their own class, never another class's pupil.
	allowed("teacher", "efua.mensah@school.gh", "teacher123", "STU-001")
	denied("teacher", "efua.mensah@school.gh", "teacher123", "STU-007")

	// Staff: no access to a pupil's record at all — not even a class they
	// might be standing in. Attendance/gate reads stay open via
	// canViewStudent; medical data is not implied by "is staff".
	denied("staff", "staff@school.gh", "staff123", "STU-001")
	denied("staff", "staff@school.gh", "staff123", "STU-007")

	// Leaders keep the full read, inside or outside any one class.
	allowed("headteacher", "head@school.gh", "head123", "STU-007")
	allowed("schoolAdmin", "admin@solvanta.app", "admin123", "STU-007")

	// Parent and pupil cross-access stays closed, as TestStudentScoping
	// already asserts for the other student-scoped endpoints.
	allowed("parent", "ama.owusu@school.gh", "parent123", "STU-001")
	denied("parent", "ama.owusu@school.gh", "parent123", "STU-002")
	allowed("student", "kojo.owusu@school.gh", "student123", "STU-001")
	denied("student", "kojo.owusu@school.gh", "student123", "STU-002")
}
