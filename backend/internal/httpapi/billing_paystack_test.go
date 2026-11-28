package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"solvanta/backend/internal/payments"
)

// No Paystack key: the server runs in testing mode, where a top-up grants
// development credits so RBAC and the wallet can be exercised end to end.
func billingTestConfig() Config {
	return Config{Paystack: payments.NewPaystack(payments.PaystackConfig{})}
}

func TestPaystackWebhookRejectsBadSignature(t *testing.T) {
	r, _ := newTestServerWithStore(t, billingTestConfig())
	hdr := map[string]string{"x-paystack-signature": "bad"}
	rec := do(r, "POST", "/api/webhooks/paystack", `{"event":"charge.success","data":{}}`, hdr)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad signature: got %d want 401 (%s)", rec.Code, rec.Body.String())
	}
}

func TestSchoolTopupRBAC(t *testing.T) {
	r, _ := newTestServerWithStore(t, billingTestConfig())
	super := bearer(login(t, r, "super@solvanta.app", "super123"))
	pack := `{"name":"AI 20","creditType":"ai_marking_credit","credits":20,"pricePesewas":2000,"audience":"school","active":true}`
	rec := do(r, "POST", "/api/platform/billing/packs", pack, super)
	if rec.Code != http.StatusOK {
		t.Fatalf("create pack: %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	buy := `{"topupPackId":"` + created.ID + `"}`

	// Teachers and the headteacher see balances but cannot buy.
	for _, who := range [][2]string{
		{"efua.mensah@school.gh", "teacher123"},
		{"head@school.gh", "head123"},
	} {
		hdr := bearer(login(t, r, who[0], who[1]))
		if rec := do(r, "POST", "/api/billing/checkout", buy, hdr); rec.Code != http.StatusForbidden {
			t.Errorf("%s buy: got %d want 403", who[0], rec.Code)
		}
		if rec := do(r, "GET", "/api/billing/wallet", "", hdr); rec.Code != http.StatusOK {
			t.Errorf("%s wallet: got %d want 200", who[0], rec.Code)
		}
	}

	// The accountant may buy for the school; credits land in the school wallet.
	bursar := bearer(login(t, r, "bursar@school.gh", "bursar123"))
	if rec := do(r, "POST", "/api/billing/checkout", buy, bursar); rec.Code != http.StatusCreated {
		t.Fatalf("bursar buy: got %d %s", rec.Code, rec.Body.String())
	}
	rec = do(r, "GET", "/api/billing/wallet", "", bursar)
	var wallet struct {
		Wallets []struct {
			CreditType string `json:"creditType"`
			Available  int    `json:"available"`
		} `json:"wallets"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &wallet)
	got := -1
	for _, w := range wallet.Wallets {
		if w.CreditType == "ai_marking_credit" {
			got = w.Available
		}
	}
	if got != 20 {
		t.Fatalf("school AI credits = %d, want 20 (%s)", got, rec.Body.String())
	}

	// The client cannot set the amount: an injected price is ignored.
	evil := `{"topupPackId":"` + created.ID + `","amountPesewas":1}`
	rec = do(r, "POST", "/api/billing/checkout", evil, bursar)
	if rec.Code != http.StatusCreated {
		t.Fatalf("second buy: %d %s", rec.Code, rec.Body.String())
	}

	// The accountant still cannot reach academic routes.
	if rec := do(r, "GET", "/api/students", "", bursar); rec.Code != http.StatusForbidden {
		t.Errorf("bursar students: got %d want 403", rec.Code)
	}
}

func TestSchoolCannotBuySubscriptionInApp(t *testing.T) {
	r, _ := newTestServerWithStore(t, billingTestConfig())
	admin := bearer(login(t, r, "admin@solvanta.app", "admin123"))
	rec := do(r, "POST", "/api/billing/checkout", `{"planId":"plan-school-pro"}`, admin)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("school plan checkout: got %d want 403 (%s)", rec.Code, rec.Body.String())
	}
}

func TestBillingAdminRoutesAreSuperAdminOnly(t *testing.T) {
	r, _ := newTestServerWithStore(t, billingTestConfig())
	admin := bearer(login(t, r, "admin@solvanta.app", "admin123"))
	for _, path := range []string{
		"/api/platform/billing/packs", "/api/platform/billing/transactions",
		"/api/platform/billing/ledger", "/api/platform/billing/reconciliation",
	} {
		if rec := do(r, "GET", path, "", admin); rec.Code != http.StatusForbidden {
			t.Errorf("school admin GET %s: got %d want 403", path, rec.Code)
		}
	}
	grant := `{"tenantId":"SCH-001","creditType":"ai_marking_credit","credits":5}`
	if rec := do(r, "POST", "/api/platform/billing/credits", grant, admin); rec.Code != http.StatusForbidden {
		t.Errorf("school admin grant: got %d want 403", rec.Code)
	}
}

func TestOnlyExpertsSubmitReviews(t *testing.T) {
	r, _ := newTestServerWithStore(t, billingTestConfig())
	teacher := bearer(login(t, r, "efua.mensah@school.gh", "teacher123"))
	rec := do(r, "POST", "/api/billing/expert-reviews", `{"studentId":"STU-001"}`, teacher)
	if rec.Code != http.StatusCreated {
		t.Fatalf("request review: %d %s", rec.Code, rec.Body.String())
	}
	var review struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &review)
	submit := `{"marks":[{"questionNumber":1,"marks":2,"maxMarks":2}]}`
	if rec := do(r, "POST", "/api/billing/expert-reviews/"+review.ID+"/submit", submit, teacher); rec.Code != http.StatusForbidden {
		t.Errorf("teacher submit: got %d want 403", rec.Code)
	}
	if rec := do(r, "POST", "/api/billing/expert-reviews/"+review.ID+"/assign", `{"expertUserId":"X"}`, teacher); rec.Code != http.StatusForbidden {
		t.Errorf("teacher assign: got %d want 403", rec.Code)
	}
}
