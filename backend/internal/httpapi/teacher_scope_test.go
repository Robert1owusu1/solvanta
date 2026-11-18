package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"solvanta/backend/internal/domain"
)

// IT-3 — a teacher follows their main class plus every staff allocation, and
// nothing else. Leaders keep seeing every class.
func TestTeacherScopeMainClassPlusAllocations(t *testing.T) {
	r, _ := newTestServerWithStore(t, Config{})
	owner, _ := registerIndependent(t, r, "scope@teach.gh")

	for _, c := range []struct{ id, stream string }{
		{"JHS1A", "A"}, {"JHS2B", "B"}, {"JHS1C", "C"},
	} {
		if rec := do(r, "PUT", "/api/school/classes/"+c.id,
			`{"name":"JHS","stream":"`+c.stream+`"}`, owner); rec.Code != http.StatusOK {
			t.Fatalf("create class %s: %d %s", c.id, rec.Code, rec.Body.String())
		}
		if rec := do(r, "POST", "/api/students",
			`{"firstName":"Pupil","lastName":"`+c.id+`","gender":"F","classId":"`+c.id+`"}`,
			owner); rec.Code != http.StatusCreated {
			t.Fatalf("create student in %s: %d %s", c.id, rec.Code, rec.Body.String())
		}
	}

	teacher := createTeamTeacher(t, r, owner, "Scoped Teacher", "scoped@teach.gh", "JHS1A")
	teacherTok := bearer(login(t, r, "scoped@teach.gh", "Teacher#12345"))

	classIDs := func(tok map[string]string) map[string]bool {
		t.Helper()
		rec := do(r, "GET", "/api/students", "", tok)
		if rec.Code != http.StatusOK {
			t.Fatalf("list students: %d %s", rec.Code, rec.Body.String())
		}
		var students []domain.Student
		if err := json.Unmarshal(rec.Body.Bytes(), &students); err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, st := range students {
			out[st.ClassID] = true
		}
		return out
	}

	// Before an allocation only the main class is visible. This is the old
	// single-class behaviour, so no existing teacher changes.
	got := classIDs(teacherTok)
	if !got["JHS1A"] || got["JHS2B"] || got["JHS1C"] {
		t.Fatalf("teacher scope before allocation = %v, want only JHS1A", got)
	}

	// An allocation adds a second class; the third stays closed.
	rec := do(r, "POST", "/api/staff/assignments",
		`{"userId":"`+teacher.ID+`","classId":"JHS2B","subjectId":"MATH"}`, owner)
	if rec.Code != http.StatusCreated {
		t.Fatalf("allocate: %d %s", rec.Code, rec.Body.String())
	}
	got = classIDs(teacherTok)
	if !got["JHS1A"] || !got["JHS2B"] || got["JHS1C"] {
		t.Fatalf("teacher scope after allocation = %v, want JHS1A+JHS2B", got)
	}

	// Attendance follows the same rule: both allocated classes, not the third.
	for class, want := range map[string]int{
		"JHS1A": http.StatusOK, "JHS2B": http.StatusOK, "JHS1C": http.StatusForbidden,
	} {
		rec := do(r, "PUT", "/api/attendance/class/"+class+"/date/2026-11-10",
			`{"records":[]}`, teacherTok)
		if rec.Code != want {
			t.Errorf("teacher attendance %s: got %d want %d (%s)",
				class, rec.Code, want, rec.Body.String())
		}
	}

	// The owner is never narrowed by allocations.
	if got := classIDs(owner); !got["JHS1A"] || !got["JHS2B"] || !got["JHS1C"] {
		t.Errorf("owner scope = %v, want every class", got)
	}
	if rec := do(r, "PUT", "/api/attendance/class/JHS1C/date/2026-11-10",
		`{"records":[]}`, owner); rec.Code != http.StatusOK {
		t.Errorf("owner attendance JHS1C: %d %s", rec.Code, rec.Body.String())
	}

	// The structure gate is a separate feature an independent workspace may
	// use, and reads stay open to the teacher.
	if !domain.SchoolAllows(domain.SchoolKindIndependent, domain.FeatStructureManage) {
		t.Error("an independent workspace must be allowed structure.manage")
	}
	if rec := do(r, "GET", "/api/staff/assignments", "", teacherTok); rec.Code != http.StatusOK {
		t.Errorf("teacher reads allocations: %d %s", rec.Code, rec.Body.String())
	}
}

func TestTeacherScopeWithoutAllocationKeepsMainClass(t *testing.T) {
	r, _ := newTestServerWithStore(t, Config{})
	owner, _ := registerIndependent(t, r, "fallback@teach.gh")
	do(r, "PUT", "/api/school/classes/JHS1A", `{"name":"JHS1","stream":"A"}`, owner)
	do(r, "POST", "/api/students",
		`{"firstName":"Main","lastName":"Class","gender":"M","classId":"JHS1A"}`, owner)

	createTeamTeacher(t, r, owner, "Solo Teacher", "solo@teach.gh", "JHS1A")
	tok := bearer(login(t, r, "solo@teach.gh", "Teacher#12345"))

	rec := do(r, "GET", "/api/students", "", tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	var students []domain.Student
	_ = json.Unmarshal(rec.Body.Bytes(), &students)
	if len(students) != 1 || students[0].ClassID != "JHS1A" {
		t.Fatalf("students = %+v, want the main class only", students)
	}
}
