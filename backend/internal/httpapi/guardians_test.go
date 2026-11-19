package httpapi

import (
	"net/http"
	"testing"

	"solvanta/backend/internal/domain"
)

func TestGuardianLinkRequests(t *testing.T) {
	r := newTestServer(t, Config{})
	admin := login(t, r, demoAccounts["schoolAdmin"][0], demoAccounts["schoolAdmin"][1])
	head := login(t, r, demoAccounts["headteacher"][0], demoAccounts["headteacher"][1])
	teacher := login(t, r, demoAccounts["teacher"][0], demoAccounts["teacher"][1])
	parent := login(t, r, demoAccounts["parent"][0], demoAccounts["parent"][1])

	// Only a parent may ask, and only leaders may read the queue.
	rec := do(r, "POST", "/api/guardian-link-requests", `{"studentId":"STU-002"}`, bearer(teacher))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("teacher request: got %d, want 403", rec.Code)
	}
	rec = do(r, "GET", "/api/guardian-link-requests", "", bearer(teacher))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("teacher queue: got %d, want 403", rec.Code)
	}

	// An unknown student id is accepted but flagged, and the parent's view
	// never says whether it exists.
	rec = do(r, "POST", "/api/guardian-link-requests",
		`{"studentId":"STU-999","relation":"uncle","note":"please"}`, bearer(parent))
	if rec.Code != http.StatusCreated {
		t.Fatalf("unknown student request: %d %s", rec.Code, rec.Body.String())
	}
	var unknown domain.GuardianLinkRequest
	decodeBody(t, rec.Body.Bytes(), &unknown)
	if unknown.StudentFound {
		t.Fatalf("parent response leaked studentFound: %+v", unknown)
	}
	if unknown.Status != domain.GuardianRequestPending {
		t.Fatalf("request status = %q", unknown.Status)
	}

	rec = do(r, "GET", "/api/guardian-link-requests?status=pending", "", bearer(admin))
	var queue []domain.GuardianLinkRequest
	decodeBody(t, rec.Body.Bytes(), &queue)
	found := false
	for _, q := range queue {
		if q.ID == unknown.ID {
			found = true
			if q.StudentFound {
				t.Fatalf("leader view should flag the unknown student as not found: %+v", q)
			}
		}
	}
	if !found {
		t.Fatalf("request missing from the leader queue: %+v", queue)
	}

	rec = do(r, "POST", "/api/guardian-link-requests/"+unknown.ID+"/approve", "", bearer(admin))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("approve unknown student: got %d, want 400", rec.Code)
	}

	// A real student can be approved; the parent then sees the child.
	rec = do(r, "POST", "/api/guardian-link-requests", `{"studentId":"STU-002"}`, bearer(parent))
	if rec.Code != http.StatusCreated {
		t.Fatalf("known student request: %d %s", rec.Code, rec.Body.String())
	}
	var known domain.GuardianLinkRequest
	decodeBody(t, rec.Body.Bytes(), &known)

	// A second pending request for the same child is refused.
	rec = do(r, "POST", "/api/guardian-link-requests", `{"studentId":"STU-002"}`, bearer(parent))
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate pending request: got %d, want 409", rec.Code)
	}

	rec = do(r, "POST", "/api/guardian-link-requests/"+known.ID+"/approve", "", bearer(head))
	if rec.Code != http.StatusOK {
		t.Fatalf("approve: %d %s", rec.Code, rec.Body.String())
	}
	var decided domain.GuardianLinkRequest
	decodeBody(t, rec.Body.Bytes(), &decided)
	if decided.Status != domain.GuardianRequestApproved || decided.DecidedBy == "" {
		t.Fatalf("approval not stamped: %+v", decided)
	}
	// Deciding twice is refused.
	rec = do(r, "POST", "/api/guardian-link-requests/"+known.ID+"/reject", "", bearer(admin))
	if rec.Code != http.StatusConflict {
		t.Fatalf("decide twice: got %d, want 409", rec.Code)
	}

	rec = do(r, "GET", "/api/guardians/me", "", bearer(parent))
	var mine domain.Guardian
	decodeBody(t, rec.Body.Bytes(), &mine)
	linked := map[string]bool{}
	for _, id := range mine.StudentIDs {
		linked[id] = true
	}
	if !linked["STU-001"] || !linked["STU-002"] {
		t.Fatalf("parent links after approval: %+v", mine.StudentIDs)
	}

	// The parent now sees both children in the roster.
	rec = do(r, "GET", "/api/students", "", bearer(parent))
	ids := listIDs(t, rec.Body.Bytes())
	if len(ids) != 2 {
		t.Fatalf("parent sees %v, want two children", ids)
	}

	// Rejection is recorded and does not link.
	rec = do(r, "POST", "/api/guardian-link-requests", `{"studentId":"STU-003"}`, bearer(parent))
	if rec.Code != http.StatusCreated {
		t.Fatalf("third request: %d %s", rec.Code, rec.Body.String())
	}
	var rejected domain.GuardianLinkRequest
	decodeBody(t, rec.Body.Bytes(), &rejected)
	rec = do(r, "POST", "/api/guardian-link-requests/"+rejected.ID+"/reject", "", bearer(admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("reject: %d %s", rec.Code, rec.Body.String())
	}
	decodeBody(t, rec.Body.Bytes(), &rejected)
	if rejected.Status != domain.GuardianRequestRejected {
		t.Fatalf("rejected status = %q", rejected.Status)
	}
	rec = do(r, "GET", "/api/students", "", bearer(parent))
	if ids := listIDs(t, rec.Body.Bytes()); len(ids) != 2 {
		t.Fatalf("rejected request changed the roster: %v", ids)
	}
}

func TestBulkGuardians(t *testing.T) {
	r := newTestServer(t, Config{})
	admin := login(t, r, demoAccounts["schoolAdmin"][0], demoAccounts["schoolAdmin"][1])
	head := login(t, r, demoAccounts["headteacher"][0], demoAccounts["headteacher"][1])

	// Bulk account creation is gated like single-account creation: not the
	// headteacher.
	rec := do(r, "POST", "/api/guardians/bulk",
		`{"guardians":[{"name":"N","email":"n@school.gh","password":"Parent123","studentIds":["STU-004"]}]}`,
		bearer(head))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("headteacher bulk: got %d, want 403", rec.Code)
	}

	// One bad row must not discard a good one.
	body := `{"guardians":[` +
		`{"name":"New Parent","email":"new.parent@school.gh","phone":"0240000000","password":"Parent123","studentIds":["STU-004"]},` +
		`{"name":"Bad Parent","email":"bad@school.gh","password":"Parent123","studentIds":["STU-999"]}` +
		`]}`
	rec = do(r, "POST", "/api/guardians/bulk", body, bearer(admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("bulk guardians: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Created []domain.Guardian `json:"created"`
		Linked  []domain.Guardian `json:"linked"`
		Errors  []bulkRowError    `json:"errors"`
	}
	decodeBody(t, rec.Body.Bytes(), &out)
	if len(out.Created) != 1 || len(out.Errors) != 1 {
		t.Fatalf("bulk result: %+v", out)
	}
	if len(out.Created[0].StudentIDs) != 1 || out.Created[0].StudentIDs[0] != "STU-004" {
		t.Fatalf("created guardian links: %+v", out.Created[0])
	}

	// Re-running the import links another child to the existing account.
	rec = do(r, "POST", "/api/guardians/bulk",
		`{"guardians":[{"name":"New Parent","email":"new.parent@school.gh","studentIds":["STU-005"]}]}`,
		bearer(admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("bulk relink: %d %s", rec.Code, rec.Body.String())
	}
	out = struct {
		Created []domain.Guardian `json:"created"`
		Linked  []domain.Guardian `json:"linked"`
		Errors  []bulkRowError    `json:"errors"`
	}{}
	decodeBody(t, rec.Body.Bytes(), &out)
	if len(out.Created) != 0 || len(out.Linked) != 1 {
		t.Fatalf("relink result: %+v", out)
	}
	if len(out.Linked[0].StudentIDs) != 2 {
		t.Fatalf("relink did not keep both children: %+v", out.Linked[0].StudentIDs)
	}

	// The registry shows the family.
	rec = do(r, "GET", "/api/students/guardians", "", bearer(admin))
	var registry []domain.Guardian
	decodeBody(t, rec.Body.Bytes(), &registry)
	found := false
	for _, g := range registry {
		if g.Email == "new.parent@school.gh" && len(g.StudentIDs) == 2 {
			found = true
		}
	}
	if !found {
		t.Fatalf("guardian registry missing the new family: %+v", registry)
	}
}
