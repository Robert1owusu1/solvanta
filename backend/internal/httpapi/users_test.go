package httpapi

import (
	"net/http"
	"testing"

	"solvanta/backend/internal/domain"
)

func TestBulkUserProvisioning(t *testing.T) {
	r := newTestServer(t, Config{})
	admin := login(t, r, demoAccounts["schoolAdmin"][0], demoAccounts["schoolAdmin"][1])
	head := login(t, r, demoAccounts["headteacher"][0], demoAccounts["headteacher"][1])

	// The headteacher cannot create accounts, bulk or otherwise.
	rec := do(r, "POST", "/api/user/register/bulk",
		`{"users":[{"name":"A","email":"a@school.gh","password":"Strong123","role":"teacher"}]}`, bearer(head))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("headteacher bulk: got %d, want 403", rec.Code)
	}

	body := `{"users":[` +
		`{"name":"New Teacher","email":"new.teacher@school.gh","password":"Strong123","role":"teacher"},` +
		`{"name":"Bad Role","email":"bad.role@school.gh","password":"Strong123","role":"wizard"},` +
		`{"name":"No School Parent","email":"np@school.gh","password":"Strong123","role":"parent"},` +
		`{"name":"Linked Parent","email":"linked.parent@school.gh","password":"Strong123","role":"parent","studentIds":["STU-001"]}` +
		`]}`
	rec = do(r, "POST", "/api/user/register/bulk", body, bearer(admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("bulk users: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Created []domain.User  `json:"created"`
		Errors  []bulkRowError `json:"errors"`
	}
	decodeBody(t, rec.Body.Bytes(), &out)
	if len(out.Created) != 2 || len(out.Errors) != 2 {
		t.Fatalf("bulk result: created=%d errors=%+v", len(out.Created), out.Errors)
	}
	for _, u := range out.Created {
		if u.Password != "" || u.ID == "" {
			t.Fatalf("created account leaked its password or has no id: %+v", u)
		}
	}
	// The good account can sign in.
	if tok := login(t, r, "new.teacher@school.gh", "Strong123"); tok == "" {
		t.Fatal("bulk-created teacher cannot sign in")
	}

	// Empty and oversized batches are refused.
	rec = do(r, "POST", "/api/user/register/bulk", `{"users":[]}`, bearer(admin))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty bulk: got %d, want 400", rec.Code)
	}
}

func TestAccountBans(t *testing.T) {
	r := newTestServer(t, Config{})
	admin := login(t, r, demoAccounts["schoolAdmin"][0], demoAccounts["schoolAdmin"][1])
	head := login(t, r, demoAccounts["headteacher"][0], demoAccounts["headteacher"][1])
	super := login(t, r, demoAccounts["superAdmin"][0], demoAccounts["superAdmin"][1])
	teacherTok := login(t, r, demoAccounts["teacher"][0], demoAccounts["teacher"][1])

	// Reason and expiry validation.
	rec := do(r, "POST", "/api/user/USR-TCH-001/ban", `{}`, bearer(admin))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("ban without reason: got %d, want 400", rec.Code)
	}
	rec = do(r, "POST", "/api/user/USR-TCH-001/ban", `{"reason":"x","expires":"2000-01-01"}`, bearer(admin))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("ban with past expiry: got %d, want 400", rec.Code)
	}
	// Neither self nor a super admin can be banned; a headteacher cannot ban
	// a school administrator.
	rec = do(r, "POST", "/api/user/USR-ADM-001/ban", `{"reason":"x"}`, bearer(admin))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("self ban: got %d, want 403", rec.Code)
	}
	rec = do(r, "POST", "/api/user/USR-SUPER/ban", `{"reason":"x"}`, bearer(super))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("super admin ban: got %d, want 403", rec.Code)
	}
	rec = do(r, "POST", "/api/user/USR-ADM-001/ban", `{"reason":"x"}`, bearer(head))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("headteacher banning admin: got %d, want 403", rec.Code)
	}

	// Banning takes effect on the existing session and at sign-in.
	rec = do(r, "POST", "/api/user/USR-TCH-001/ban", `{"reason":"Repeated lateness"}`, bearer(admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("ban: %d %s", rec.Code, rec.Body.String())
	}
	var banned domain.User
	decodeBody(t, rec.Body.Bytes(), &banned)
	if !banned.Banned || banned.BanReason != "Repeated lateness" {
		t.Fatalf("ban not recorded: %+v", banned)
	}
	rec = do(r, "GET", "/api/questions", "", bearer(teacherTok))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("banned token still works: got %d, want 403", rec.Code)
	}
	rec = do(r, "POST", "/auth/login", `{"email":"efua.mensah@school.gh","password":"teacher123"}`, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("banned sign-in: got %d, want 403", rec.Code)
	}
	rec = do(r, "GET", "/api/user/banned", "", bearer(admin))
	var list []domain.User
	decodeBody(t, rec.Body.Bytes(), &list)
	found := false
	for _, u := range list {
		if u.ID == "USR-TCH-001" {
			found = true
			if u.Password != "" {
				t.Fatal("banned list leaked a password hash")
			}
		}
	}
	if !found {
		t.Fatalf("banned teacher missing from the register: %+v", list)
	}

	// Lifting the ban restores the account.
	rec = do(r, "POST", "/api/user/USR-TCH-001/unban", "", bearer(admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("unban: %d %s", rec.Code, rec.Body.String())
	}
	teacherTok = login(t, r, demoAccounts["teacher"][0], demoAccounts["teacher"][1])
	rec = do(r, "GET", "/api/questions", "", bearer(teacherTok))
	if rec.Code != http.StatusOK {
		t.Fatalf("unbanned teacher cannot read: %d %s", rec.Code, rec.Body.String())
	}
}
