package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestBillingDefaultsToTestingAndSeedsPlan(t *testing.T) {
	r, _ := newTestServerWithStore(t, Config{})
	super := bearer(login(t, r, "super@solvanta.app", "super123"))

	rec := do(r, "GET", "/api/platform/billing", "", super)
	if rec.Code != http.StatusOK {
		t.Fatalf("billing: %d %s", rec.Code, rec.Body.String())
	}
	var settings struct {
		BillingMode string `json:"billingMode"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &settings)
	if settings.BillingMode != "testing" {
		t.Errorf("default billing mode = %q, want testing", settings.BillingMode)
	}

	rec = do(r, "GET", "/api/plans", "", super)
	if !jsonContainsPlan(rec.Body.Bytes(), "plan-independent-testing") {
		t.Errorf("seed plan missing from %s", rec.Body.String())
	}
}

func jsonContainsPlan(body []byte, id string) bool {
	var plans []map[string]any
	_ = json.Unmarshal(body, &plans)
	for _, p := range plans {
		if p["id"] == id {
			return true
		}
	}
	return false
}

func TestBillingRBACSuperAdminOnly(t *testing.T) {
	r, _ := newTestServerWithStore(t, Config{})
	teacher := bearer(login(t, r, "efua.mensah@school.gh", "teacher123"))
	for _, path := range []string{"/api/platform/billing", "/api/plans", "/api/platform/usage"} {
		if rec := do(r, "GET", path, "", teacher); rec.Code != http.StatusForbidden {
			t.Errorf("teacher GET %s: got %d want 403", path, rec.Code)
		}
	}
	if rec := do(r, "PUT", "/api/platform/billing", `{"billingMode":"live","enforcementEnabled":true}`, teacher); rec.Code != http.StatusForbidden {
		t.Errorf("teacher PUT billing: got %d want 403", rec.Code)
	}
}

func TestTestingModeAllowsAndCountsUsage(t *testing.T) {
	r, _ := newTestServerWithStore(t, Config{})
	super := bearer(login(t, r, "super@solvanta.app", "super123"))
	tok, reg := registerIndependent(t, r, "usage@teach.gh")

	// Assign a plan that forbids everything and allows no students — in testing
	// mode it must NOT block.
	plan := `{"id":"plan-strict","name":"Strict","kind":"independent","features":{},"limits":{"max_students":0}}`
	if rec := do(r, "POST", "/api/plans", plan, super); rec.Code != http.StatusCreated {
		t.Fatalf("create plan: %d %s", rec.Code, rec.Body.String())
	}
	assign := `{"tenantId":"` + reg.SchoolID + `","planId":"plan-strict","status":"active"}`
	if rec := do(r, "POST", "/api/subscriptions", assign, super); rec.Code != http.StatusOK {
		t.Fatalf("assign: %d %s", rec.Code, rec.Body.String())
	}

	// Still testing mode → student creation passes despite max_students 0.
	do(r, "PUT", "/api/school/classes/JHS1A", `{"name":"JHS 1","stream":"A"}`, tok)
	if rec := do(r, "POST", "/api/students", `{"firstName":"A","lastName":"B","gender":"M","classId":"JHS1A"}`, tok); rec.Code != http.StatusCreated {
		t.Fatalf("student in testing mode: %d %s", rec.Code, rec.Body.String())
	}

	// Usage was counted even though nothing was blocked.
	rec := do(r, "GET", "/api/platform/usage", "", super)
	var rows []map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &rows)
	var peak float64 = -1
	for _, row := range rows {
		if row["tenantId"] == reg.SchoolID {
			peak = row["peakStudents"].(float64)
		}
	}
	if peak < 1 {
		t.Errorf("peak students for %s = %v, want >=1 (usage counted in testing)", reg.SchoolID, peak)
	}
}

func TestLiveModeEnforcesFeatureAndLimit(t *testing.T) {
	r, _ := newTestServerWithStore(t, Config{})
	super := bearer(login(t, r, "super@solvanta.app", "super123"))
	tok, reg := registerIndependent(t, r, "live@teach.gh")

	// Strict plan: no features, no student headroom.
	do(r, "POST", "/api/plans",
		`{"id":"plan-strict2","name":"Strict","kind":"independent","features":{},"limits":{"max_students":0}}`, super)
	do(r, "POST", "/api/subscriptions",
		`{"tenantId":"`+reg.SchoolID+`","planId":"plan-strict2","status":"active"}`, super)
	do(r, "PUT", "/api/school/classes/JHS1A", `{"name":"JHS 1","stream":"A"}`, tok)

	// Go live immediately.
	if rec := do(r, "PUT", "/api/platform/billing", `{"billingMode":"live","enforcementEnabled":true,"graceDays":7}`, super); rec.Code != http.StatusOK {
		t.Fatalf("go live: %d %s", rec.Code, rec.Body.String())
	}

	// A disabled feature (AI marking) is now blocked with an upgrade hint.
	rec := do(r, "POST", "/api/questions/ai/requests/REQ-X/generate", `{}`, tok)
	if rec.Code != http.StatusForbidden {
		t.Errorf("AI generate under a plan without it: got %d want 403", rec.Code)
	}
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body["upgrade"] != true {
		t.Errorf("expected upgrade:true in %s", rec.Body.String())
	}

	// The student limit (0) now blocks a new registration.
	if rec := do(r, "POST", "/api/students", `{"firstName":"A","lastName":"B","gender":"M","classId":"JHS1A"}`, tok); rec.Code != http.StatusForbidden {
		t.Errorf("student over limit in live mode: got %d want 403", rec.Code)
	}

	// Reading billing status still works (never blocked).
	if rec := do(r, "GET", "/api/billing/me", "", tok); rec.Code != http.StatusOK {
		t.Errorf("billing/me: got %d want 200", rec.Code)
	}
}

func TestLiveStartDateDefersEnforcement(t *testing.T) {
	r, _ := newTestServerWithStore(t, Config{})
	super := bearer(login(t, r, "super@solvanta.app", "super123"))
	tok, reg := registerIndependent(t, r, "future@teach.gh")
	do(r, "POST", "/api/plans",
		`{"id":"plan-strict3","name":"Strict","kind":"independent","features":{},"limits":{"max_students":0}}`, super)
	do(r, "POST", "/api/subscriptions",
		`{"tenantId":"`+reg.SchoolID+`","planId":"plan-strict3","status":"active"}`, super)
	do(r, "PUT", "/api/school/classes/JHS1A", `{"name":"JHS 1","stream":"A"}`, tok)

	// Live, but not until the far future — enforcement stays off for now.
	do(r, "PUT", "/api/platform/billing", `{"billingMode":"live","enforcementEnabled":true,"liveStartDate":"2099-01-01","graceDays":7}`, super)
	if rec := do(r, "POST", "/api/students", `{"firstName":"A","lastName":"B","gender":"M","classId":"JHS1A"}`, tok); rec.Code != http.StatusCreated {
		t.Errorf("before the live start date student creation should pass: got %d %s", rec.Code, rec.Body.String())
	}
}

// TestLivePlanGatesEveryCatalogueFeature is the regression test for the bug
// where only AI marking honoured the plan: a workspace on a plan with no
// features could still create classes, students, assessments and questions,
// record scores, open the score sheet and read analytics.
func TestLivePlanGatesEveryCatalogueFeature(t *testing.T) {
	r, _ := newTestServerWithStore(t, Config{})
	super := bearer(login(t, r, "super@solvanta.app", "super123"))
	tok, reg := registerIndependent(t, r, "gated@teach.gh")

	do(r, "POST", "/api/plans",
		`{"id":"plan-locked","name":"Locked","kind":"independent","features":{},"limits":{}}`, super)
	do(r, "POST", "/api/subscriptions",
		`{"tenantId":"`+reg.SchoolID+`","planId":"plan-locked","status":"active"}`, super)
	if rec := do(r, "PUT", "/api/platform/billing", `{"billingMode":"live","enforcementEnabled":true,"graceDays":7}`, super); rec.Code != http.StatusOK {
		t.Fatalf("go live: %d %s", rec.Code, rec.Body.String())
	}

	cases := []struct{ method, path string }{
		{"PUT", "/api/school/classes/JHS1A"},
		{"DELETE", "/api/school/classes/JHS1A"},
		{"POST", "/api/students"},
		{"POST", "/api/assessments"},
		{"POST", "/api/questions"},
		{"POST", "/api/questions/ai/requests"},
		{"POST", "/api/questions/ai/requests/REQ-X/generate"},
		{"POST", "/api/questions/ai/requests/REQ-X/publish"},
		{"PUT", "/api/assessments/ASM-X/scores/STU-X"},
		{"POST", "/api/assessments/ASM-X/scores/bulk"},
		{"GET", "/api/reports/score-sheet?classId=C1&subjectId=MATH&term=Term%201"},
		{"GET", "/api/analytics/classes/C1/gaps"},
		{"GET", "/api/analytics/at-risk"},
		{"POST", "/api/marking-drafts"},
	}
	for _, tc := range cases {
		rec := do(r, tc.method, tc.path, `{}`, tok)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s %s: got %d want 403 (%s)", tc.method, tc.path, rec.Code, rec.Body.String())
			continue
		}
		var body map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if body["upgrade"] != true {
			t.Errorf("%s %s: expected upgrade:true, got %s", tc.method, tc.path, rec.Body.String())
		}
	}

	// Reads are never blocked by a plan (the data the teacher already has
	// stays readable), and the billing screen still works. Existing marking
	// drafts are data too, so a downgrade must not hide them.
	for _, path := range []string{
		"/api/students", "/api/assessments", "/api/questions",
		"/api/marking-drafts?status=draft", "/api/billing/me",
	} {
		if rec := do(r, "GET", path, "", tok); rec.Code != http.StatusOK {
			t.Errorf("GET %s: got %d want 200 (%s)", path, rec.Code, rec.Body.String())
		}
	}
}

func TestIndependentOwnerCanSeeAndChangeTheirPlan(t *testing.T) {
	r, _ := newTestServerWithStore(t, Config{})
	tok, _ := registerIndependent(t, r, "upgrade@teach.gh")

	rec := do(r, "GET", "/api/billing/me", "", tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("billing/me: %d %s", rec.Code, rec.Body.String())
	}
	var before struct {
		CanManagePlan bool `json:"canManagePlan"`
		Plan          struct {
			ID string `json:"id"`
		} `json:"plan"`
		AvailablePlans []map[string]any `json:"availablePlans"`
		Subscription   struct {
			PlanID string `json:"planId"`
		} `json:"subscription"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &before)
	if !before.CanManagePlan {
		t.Error("the owner of an independent workspace must be able to manage their plan")
	}
	if before.Plan.ID != "plan-independent-testing" {
		t.Errorf("new workspace plan = %q, want the free independent plan", before.Plan.ID)
	}
	if len(before.AvailablePlans) < 2 {
		t.Errorf("available plans = %d, want the free and paid independent plans", len(before.AvailablePlans))
	}
	if before.Subscription.PlanID != "plan-independent-testing" {
		t.Errorf("registration did not record the free subscription: %+v", before.Subscription)
	}

	// In testing mode the owner may switch to the paid plan for free; the
	// change is recorded and visible immediately.
	rec = do(r, "POST", "/api/billing/subscribe",
		`{"planId":"plan-independent-pro","billingCycle":"term"}`, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("subscribe: %d %s", rec.Code, rec.Body.String())
	}
	var after struct {
		Plan struct {
			ID string `json:"id"`
		} `json:"plan"`
		Subscription struct {
			PlanID       string `json:"planId"`
			BillingCycle string `json:"billingCycle"`
			Status       string `json:"status"`
		} `json:"subscription"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &after)
	if after.Plan.ID != "plan-independent-pro" || after.Subscription.PlanID != "plan-independent-pro" {
		t.Errorf("after upgrade: plan=%q sub=%q, want the pro plan", after.Plan.ID, after.Subscription.PlanID)
	}
	if after.Subscription.BillingCycle != "term" || after.Subscription.Status != "testing" {
		t.Errorf("subscription = %+v, want term/testing", after.Subscription)
	}

	// A normal school's admin (and a teacher) cannot change the school's plan
	// from inside the app — that stays a sales arrangement.
	for _, email := range []string{"admin@solvanta.app", "efua.mensah@school.gh"} {
		password := "admin123"
		if email == "efua.mensah@school.gh" {
			password = "teacher123"
		}
		hdr := bearer(login(t, r, email, password))
		rec := do(r, "POST", "/api/billing/subscribe",
			`{"planId":"plan-independent-pro"}`, hdr)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s subscribe: got %d want 403", email, rec.Code)
		}
	}
}

func TestSchoolPlanCannotBeSelfSelected(t *testing.T) {
	r, _ := newTestServerWithStore(t, Config{})
	tok, _ := registerIndependent(t, r, "wrongkind@teach.gh")
	rec := do(r, "POST", "/api/billing/subscribe", `{"planId":"plan-school-pro"}`, tok)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("independent workspace choosing a school plan: got %d want 400", rec.Code)
	}
}
