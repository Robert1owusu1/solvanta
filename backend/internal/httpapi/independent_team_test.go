package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"solvanta/backend/internal/domain"
)

// createTeamTeacher creates a teacher in the workspace and returns the decoded
// account. Fails the test when the API refuses the write.
func createTeamTeacher(t *testing.T, r http.Handler, tok map[string]string, name, email, classID string) domain.User {
	t.Helper()
	body := `{"name":"` + name + `","email":"` + email +
		`","phone":"0200000000","password":"Teacher#12345","classId":"` + classID + `"}`
	rec := do(r, "POST", "/api/team", body, tok)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create teacher %s: %d %s", email, rec.Code, rec.Body.String())
	}
	var u domain.User
	if err := json.Unmarshal(rec.Body.Bytes(), &u); err != nil {
		t.Fatal(err)
	}
	return u
}

func TestTeamOwnerCreatesTeacherAndTeacherSignsIn(t *testing.T) {
	r, _ := newTestServerWithStore(t, Config{})
	owner, reg := registerIndependent(t, r, "owner@teach.gh")
	do(r, "PUT", "/api/school/classes/JHS1A", `{"name":"JHS1","stream":"A"}`, owner)

	teacher := createTeamTeacher(t, r, owner, "Efua Teacher", "efua@teach.gh", "JHS1A")
	if teacher.Role != domain.RoleTeacher {
		t.Errorf("role = %q, want teacher", teacher.Role)
	}
	if teacher.SchoolID != reg.SchoolID {
		t.Errorf("schoolId = %q, want the owner's workspace %q", teacher.SchoolID, reg.SchoolID)
	}
	if teacher.ClassID != "JHS1A" {
		t.Errorf("classId = %q, want JHS1A", teacher.ClassID)
	}

	// The teacher signs in with the credentials the owner set.
	teacherTok := bearer(login(t, r, "efua@teach.gh", "Teacher#12345"))
	rec := do(r, "GET", "/api/team", "", teacherTok)
	if rec.Code != http.StatusForbidden {
		t.Errorf("teacher list team: got %d want 403", rec.Code)
	}
	rec = do(r, "POST", "/api/team",
		`{"name":"X","email":"x@teach.gh","password":"Teacher#12345"}`, teacherTok)
	if rec.Code != http.StatusForbidden {
		t.Errorf("teacher create teacher: got %d want 403", rec.Code)
	}

	// The owner sees the owner and the teacher, and no password hash.
	rec = do(r, "GET", "/api/team", "", owner)
	if rec.Code != http.StatusOK {
		t.Fatalf("owner list team: %d %s", rec.Code, rec.Body.String())
	}
	var team []domain.User
	if err := json.Unmarshal(rec.Body.Bytes(), &team); err != nil {
		t.Fatal(err)
	}
	if len(team) != 2 {
		t.Fatalf("team size = %d, want 2", len(team))
	}
	if team[0].ID != reg.User.ID {
		t.Errorf("owner is not first: %+v", team[0])
	}
	for _, u := range team {
		if u.Password != "" {
			t.Errorf("password leaked for %s", u.Email)
		}
	}

	// A second account with the same email is refused.
	rec = do(r, "POST", "/api/team",
		`{"name":"Copy","email":"efua@teach.gh","password":"Teacher#12345"}`, owner)
	if rec.Code != http.StatusConflict {
		t.Errorf("duplicate email: got %d want 409 (%s)", rec.Code, rec.Body.String())
	}

	// A class from another workspace is refused.
	other, _ := registerIndependent(t, r, "other@teach.gh")
	rec = do(r, "POST", "/api/team",
		`{"name":"Y","email":"y@teach.gh","password":"Teacher#12345","classId":"JHS1A"}`, other)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("class outside the workspace: got %d want 400 (%s)", rec.Code, rec.Body.String())
	}

	// Workspace B cannot touch workspace A's teacher with a guessed id.
	rec = do(r, "PATCH", "/api/team/"+teacher.ID, `{"name":"Hijacked"}`, other)
	if rec.Code != http.StatusNotFound {
		t.Errorf("cross-workspace edit: got %d want 404 (%s)", rec.Code, rec.Body.String())
	}
}

func TestTeamSeatsCountTheOwner(t *testing.T) {
	r, _ := newTestServerWithStore(t, Config{})
	super := bearer(login(t, r, "super@solvanta.app", "super123"))
	owner, reg := registerIndependent(t, r, "seats@teach.gh")
	do(r, "PUT", "/api/school/classes/JHS1A", `{"name":"JHS1","stream":"A"}`, owner)

	do(r, "POST", "/api/plans",
		`{"id":"plan-twoseats","name":"Two seats","kind":"independent",`+
			`"features":{"team.manage":true,"classes.manage":true},`+
			`"limits":{"max_teachers":2}}`, super)
	do(r, "POST", "/api/subscriptions",
		`{"tenantId":"`+reg.SchoolID+`","planId":"plan-twoseats","status":"active"}`, super)
	if rec := do(r, "PUT", "/api/platform/billing", `{"billingMode":"live","enforcementEnabled":true,"graceDays":7}`, super); rec.Code != http.StatusOK {
		t.Fatalf("go live: %d %s", rec.Code, rec.Body.String())
	}

	// Seat 1 is the owner. One teacher fits; a second would be seat 3.
	createTeamTeacher(t, r, owner, "First Teacher", "first@teach.gh", "JHS1A")
	rec := do(r, "POST", "/api/team",
		`{"name":"Second","email":"second@teach.gh","password":"Teacher#12345"}`, owner)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("third seat: got %d want 403 (%s)", rec.Code, rec.Body.String())
	}
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body["upgrade"] != true || body["limit"] != domain.LimitMaxTeachers {
		t.Errorf("seat limit response = %s", rec.Body.String())
	}

	// Reads stay open at the limit.
	if rec := do(r, "GET", "/api/team", "", owner); rec.Code != http.StatusOK {
		t.Errorf("list at the limit: %d %s", rec.Code, rec.Body.String())
	}
}

func TestCoAdminIsSingleAndCanRunTheTeam(t *testing.T) {
	r, _ := newTestServerWithStore(t, Config{})
	owner, _ := registerIndependent(t, r, "boss@teach.gh")
	do(r, "PUT", "/api/school/classes/JHS1A", `{"name":"JHS1","stream":"A"}`, owner)
	first := createTeamTeacher(t, r, owner, "First Teacher", "first@teach.gh", "JHS1A")
	second := createTeamTeacher(t, r, owner, "Second Teacher", "second@teach.gh", "JHS1A")

	rec := do(r, "POST", "/api/team/"+first.ID+"/co-admin", `{}`, owner)
	if rec.Code != http.StatusOK {
		t.Fatalf("appoint co-admin: %d %s", rec.Code, rec.Body.String())
	}
	var promoted domain.User
	_ = json.Unmarshal(rec.Body.Bytes(), &promoted)
	if promoted.Role != domain.RoleSchoolAdmin {
		t.Errorf("co-admin role = %q", promoted.Role)
	}

	// Only one co-admin.
	rec = do(r, "POST", "/api/team/"+second.ID+"/co-admin", `{}`, owner)
	if rec.Code != http.StatusConflict {
		t.Errorf("second co-admin: got %d want 409 (%s)", rec.Code, rec.Body.String())
	}

	// The co-admin can create a teacher but cannot appoint another co-admin.
	coTok := bearer(login(t, r, "first@teach.gh", "Teacher#12345"))
	createTeamTeacher(t, r, coTok, "Third Teacher", "third@teach.gh", "")
	rec = do(r, "POST", "/api/team/"+second.ID+"/co-admin", `{}`, coTok)
	if rec.Code != http.StatusForbidden {
		t.Errorf("co-admin appointing: got %d want 403 (%s)", rec.Code, rec.Body.String())
	}

	// The owner is not a team target, so the co-admin cannot suspend them.
	rec = do(r, "POST", "/api/team/"+regOwnerID(t, r, owner)+"/ban",
		`{"reason":"coup"}`, coTok)
	if rec.Code != http.StatusNotFound && rec.Code != http.StatusForbidden {
		t.Errorf("co-admin banning owner: got %d want 404/403 (%s)", rec.Code, rec.Body.String())
	}

	// The owner can remove the co-admin; the account becomes a teacher again.
	rec = do(r, "DELETE", "/api/team/"+first.ID+"/co-admin", "", owner)
	if rec.Code != http.StatusOK {
		t.Fatalf("remove co-admin: %d %s", rec.Code, rec.Body.String())
	}
	var demoted domain.User
	_ = json.Unmarshal(rec.Body.Bytes(), &demoted)
	if demoted.Role != domain.RoleTeacher {
		t.Errorf("demoted role = %q", demoted.Role)
	}
}

// regOwnerID looks up the workspace owner's user id from the team list, so the
// test does not depend on registration response plumbing.
func regOwnerID(t *testing.T, r http.Handler, tok map[string]string) string {
	t.Helper()
	rec := do(r, "GET", "/api/team", "", tok)
	var team []domain.User
	if err := json.Unmarshal(rec.Body.Bytes(), &team); err != nil {
		t.Fatal(err)
	}
	for _, u := range team {
		if u.Role == domain.RoleSchoolAdmin {
			return u.ID
		}
	}
	t.Fatal("no owner in team list")
	return ""
}

func TestTeamBanUnbanAndPasswordReset(t *testing.T) {
	r, _ := newTestServerWithStore(t, Config{})
	owner, _ := registerIndependent(t, r, "ban@teach.gh")
	teacher := createTeamTeacher(t, r, owner, "Ban Me", "banme@teach.gh", "")

	// Ban: sign-in is refused.
	rec := do(r, "POST", "/api/team/"+teacher.ID+"/ban", `{"reason":"testing"}`, owner)
	if rec.Code != http.StatusOK {
		t.Fatalf("ban: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(r, "POST", "/auth/login", `{"email":"banme@teach.gh","password":"Teacher#12345"}`, nil)
	if rec.Code != http.StatusForbidden {
		t.Errorf("banned sign-in: got %d want 403 (%s)", rec.Code, rec.Body.String())
	}

	// Unban restores sign-in.
	rec = do(r, "POST", "/api/team/"+teacher.ID+"/unban", `{}`, owner)
	if rec.Code != http.StatusOK {
		t.Fatalf("unban: %d %s", rec.Code, rec.Body.String())
	}
	login(t, r, "banme@teach.gh", "Teacher#12345")

	// Reset password: the old one stops working, the new one signs in.
	rec = do(r, "POST", "/api/team/"+teacher.ID+"/reset-password",
		`{"new":"Fresh#12345"}`, owner)
	if rec.Code != http.StatusOK {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(r, "POST", "/auth/login", `{"email":"banme@teach.gh","password":"Teacher#12345"}`, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("old password: got %d want 401", rec.Code)
	}
	login(t, r, "banme@teach.gh", "Fresh#12345")

	// The owner is never a team target.
	rec = do(r, "POST", "/api/team/"+regOwnerID(t, r, owner)+"/ban", `{"reason":"x"}`, owner)
	if rec.Code != http.StatusNotFound {
		t.Errorf("ban owner: got %d want 404 (%s)", rec.Code, rec.Body.String())
	}
}

func TestOwnerHandsWorkspaceToATeacher(t *testing.T) {
	r, _ := newTestServerWithStore(t, Config{})
	owner, reg := registerIndependent(t, r, "handover@teach.gh")
	do(r, "PUT", "/api/school/classes/JHS1A", `{"name":"JHS1","stream":"A"}`, owner)
	first := createTeamTeacher(t, r, owner, "First Teacher", "first@teach.gh", "JHS1A")
	second := createTeamTeacher(t, r, owner, "Second Teacher", "second@teach.gh", "JHS1A")

	firstTok := bearer(login(t, r, "first@teach.gh", "Teacher#12345"))

	// A teacher cannot hand anything over; the owner cannot hand it to himself.
	if rec := do(r, "POST", "/api/team/"+second.ID+"/owner", `{}`, firstTok); rec.Code != http.StatusForbidden {
		t.Errorf("teacher hands over: got %d want 403", rec.Code)
	}
	if rec := do(r, "POST", "/api/team/"+reg.User.ID+"/owner", `{}`, owner); rec.Code != http.StatusNotFound {
		t.Errorf("owner hands to self: got %d want 404 (%s)", rec.Code, rec.Body.String())
	}

	rec := do(r, "POST", "/api/team/"+first.ID+"/owner", `{}`, owner)
	if rec.Code != http.StatusOK {
		t.Fatalf("hand over: %d %s", rec.Code, rec.Body.String())
	}
	var promoted domain.User
	_ = json.Unmarshal(rec.Body.Bytes(), &promoted)
	if promoted.Role != domain.RoleSchoolAdmin || promoted.Password != "" {
		t.Errorf("new owner = role %q password %q", promoted.Role, promoted.Password)
	}

	rec = do(r, "GET", "/api/school", "", firstTok)
	var school domain.School
	_ = json.Unmarshal(rec.Body.Bytes(), &school)
	if school.OwnerUserID != first.ID {
		t.Errorf("school ownerUserId = %q, want %q", school.OwnerUserID, first.ID)
	}

	// The old owner is a normal teacher now and cannot manage the team.
	if rec := do(r, "GET", "/api/team", "", owner); rec.Code != http.StatusForbidden {
		t.Errorf("former owner lists team: got %d want 403", rec.Code)
	}
	// The new owner can, and can appoint a fresh co-admin.
	if rec := do(r, "GET", "/api/team", "", firstTok); rec.Code != http.StatusOK {
		t.Errorf("new owner lists team: got %d (%s)", rec.Code, rec.Body.String())
	}
	if rec := do(r, "POST", "/api/team/"+second.ID+"/co-admin", `{}`, firstTok); rec.Code != http.StatusOK {
		t.Errorf("new owner appoints co-admin: got %d (%s)", rec.Code, rec.Body.String())
	}
}

func TestIndependentOwnerDeletionWaitsForTheTeam(t *testing.T) {
	r, _ := newTestServerWithStore(t, Config{})
	owner, _ := registerIndependent(t, r, "erase@teach.gh")
	do(r, "PUT", "/api/school/classes/JHS1A", `{"name":"JHS1","stream":"A"}`, owner)
	createTeamTeacher(t, r, owner, "Kept Teacher", "kept@teach.gh", "JHS1A")

	rec := do(r, "DELETE", "/api/me", `{"password":"Teacher#12345"}`, owner)
	if rec.Code != http.StatusConflict {
		t.Fatalf("owner deletes with a team: got %d want 409 (%s)", rec.Code, rec.Body.String())
	}
}

func TestSoloIndependentOwnerCanCloseWorkspace(t *testing.T) {
	r, _ := newTestServerWithStore(t, Config{})
	owner, _ := registerIndependent(t, r, "solo@teach.gh")

	rec := do(r, "DELETE", "/api/me", `{"password":"Teacher#12345"}`, owner)
	if rec.Code != http.StatusOK {
		t.Fatalf("solo owner deletes: got %d want 200 (%s)", rec.Code, rec.Body.String())
	}
	if rec := do(r, "POST", "/auth/login",
		`{"email":"solo@teach.gh","password":"Teacher#12345"}`, nil); rec.Code == http.StatusOK {
		t.Error("deleted owner can still sign in")
	}
	if rec := do(r, "GET", "/auth/me", "", owner); rec.Code != http.StatusUnauthorized {
		t.Errorf("session survived owner deletion: got %d want 401", rec.Code)
	}
}

func TestTeamRoutesAreIndependentOnly(t *testing.T) {
	r, _ := newTestServerWithStore(t, Config{})
	admin := bearer(login(t, r, "admin@solvanta.app", "admin123"))
	rec := do(r, "GET", "/api/team", "", admin)
	if rec.Code != http.StatusForbidden {
		t.Errorf("school team list: got %d want 403 (%s)", rec.Code, rec.Body.String())
	}
	rec = do(r, "POST", "/api/team",
		`{"name":"X","email":"x@school.gh","password":"Teacher#12345"}`, admin)
	if rec.Code != http.StatusForbidden {
		t.Errorf("school team create: got %d want 403 (%s)", rec.Code, rec.Body.String())
	}
}
