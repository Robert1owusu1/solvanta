package billing

import (
	"context"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"solvanta/backend/internal/domain"
	"solvanta/backend/internal/payments"
	"solvanta/backend/internal/store"
)

const testSecret = "sk_test_unit"

type fixture struct {
	svc      *Service
	store    *MemoryStore
	platform *store.MemoryPlatform
	paystack *httptest.Server
	// verify is what the fake Paystack returns from /transaction/verify.
	mu     sync.Mutex
	verify map[string]payments.Transaction
}

func newFixture(t *testing.T, enforced bool) *fixture {
	t.Helper()
	f := &fixture{verify: map[string]payments.Transaction{}}
	f.paystack = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testSecret {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var data any
		switch {
		case r.URL.Path == "/transaction/initialize":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			data = map[string]any{
				"authorization_url": "https://checkout.paystack.com/x",
				"access_code":       "ac", "reference": body["reference"],
			}
		case strings.HasPrefix(r.URL.Path, "/transaction/verify/"):
			ref := strings.TrimPrefix(r.URL.Path, "/transaction/verify/")
			f.mu.Lock()
			tx, ok := f.verify[ref]
			f.mu.Unlock()
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"status":false,"message":"not found"}`))
				return
			}
			data = tx
		case r.URL.Path == "/refund":
			data = map[string]any{"id": 77, "status": "pending"}
		default:
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"status": true, "message": "ok", "data": data})
	}))
	t.Cleanup(f.paystack.Close)

	f.platform = store.NewMemoryPlatform("2026-11-01 08:00")
	settings := domain.DefaultPlatformSettings()
	if enforced {
		settings.BillingMode = domain.BillingModeLive
		settings.EnforcementEnabled = true
	}
	_ = f.platform.SaveSettings(settings)
	f.store = NewMemoryStore()
	ps := payments.NewPaystack(payments.PaystackConfig{SecretKey: testSecret, BaseURL: f.paystack.URL})
	f.svc = NewService(f.store, f.platform, ps)
	f.svc.SetClock(func() time.Time { return time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC) })
	_ = f.store.SaveTopupPack(TopupPack{
		ID: "pack-ai-50", Name: "50 AI credits", CreditType: CreditAIMarking,
		Credits: 50, PricePesewas: 5000, Currency: "GHS", Audience: "both", Active: true,
	})
	return f
}

func sign(body []byte) string {
	mac := hmac.New(sha512.New, []byte(testSecret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func chargeSuccess(ref string, amount int, currency string) []byte {
	b, _ := json.Marshal(map[string]any{
		"event": "charge.success",
		"data": map[string]any{
			"id": 1, "reference": ref, "status": "success", "amount": amount,
			"currency": currency, "channel": "mobile_money",
			"customer":      map[string]any{"email": "t@x.gh", "customer_code": "CUS_1"},
			"authorization": map[string]any{"authorization_code": "AUTH_1", "last4": "4081", "brand": "visa"},
		},
	})
	return b
}

func (f *fixture) startTopup(t *testing.T) CheckoutResult {
	t.Helper()
	res, err := f.svc.StartCheckout(context.Background(), CheckoutRequest{
		TenantID: "SCH-1", UserID: "U1", UserEmail: "t@x.gh",
		Kind: domain.PlanKindSchool, TopupPackID: "pack-ai-50",
	})
	if err != nil {
		t.Fatalf("checkout: %v", err)
	}
	return res
}

func TestWebhookRejectsBadSignature(t *testing.T) {
	f := newFixture(t, true)
	res := f.startTopup(t)
	body := chargeSuccess(res.Reference, 5000, "GHS")
	err := f.svc.HandleWebhook(context.Background(), body, "deadbeef", "1.2.3.4")
	if !errors.Is(err, ErrBadSignature) {
		t.Fatalf("bad signature: got %v", err)
	}
	if got := f.svc.AvailableCredits("SCH-1", CreditAIMarking); got != 0 {
		t.Fatalf("credited %d on a bad signature", got)
	}
}

func TestTopupWebhookCreditsOnceDespiteRetriesAndVerify(t *testing.T) {
	f := newFixture(t, true)
	res := f.startTopup(t)
	if res.AuthorizationURL == "" || res.AmountPesewas != 5000 {
		t.Fatalf("checkout result %+v", res)
	}
	body := chargeSuccess(res.Reference, 5000, "GHS")
	for i := 0; i < 3; i++ {
		if err := f.svc.HandleWebhook(context.Background(), body, sign(body), "ip"); err != nil {
			t.Fatalf("webhook %d: %v", i, err)
		}
	}
	// A delayed client verify after the webhook is also a no-op.
	f.verify[res.Reference] = payments.Transaction{Reference: res.Reference, Status: "success", Amount: 5000, Currency: "GHS"}
	if _, err := f.svc.VerifyAndFulfill(context.Background(), res.Reference); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if got := f.svc.AvailableCredits("SCH-1", CreditAIMarking); got != 50 {
		t.Fatalf("credits = %d, want exactly 50", got)
	}
}

func TestVerifyFallbackCreditsWhenWebhookIsLate(t *testing.T) {
	f := newFixture(t, true)
	res := f.startTopup(t)
	f.verify[res.Reference] = payments.Transaction{Reference: res.Reference, Status: "success", Amount: 5000, Currency: "GHS"}
	intent, err := f.svc.VerifyAndFulfill(context.Background(), res.Reference)
	if err != nil || intent.Status != IntentSucceeded {
		t.Fatalf("verify: %v %+v", err, intent)
	}
	// The late webhook then arrives and must not double-credit.
	body := chargeSuccess(res.Reference, 5000, "GHS")
	_ = f.svc.HandleWebhook(context.Background(), body, sign(body), "ip")
	if got := f.svc.AvailableCredits("SCH-1", CreditAIMarking); got != 50 {
		t.Fatalf("credits = %d, want 50", got)
	}
}

func TestAmountAndCurrencyMismatchAreNeverCredited(t *testing.T) {
	f := newFixture(t, true)
	res := f.startTopup(t)
	under := chargeSuccess(res.Reference, 100, "GHS")
	if err := f.svc.HandleWebhook(context.Background(), under, sign(under), "ip"); !errors.Is(err, ErrAmountMismatch) {
		t.Fatalf("underpayment: got %v", err)
	}
	wrong := chargeSuccess(res.Reference, 5000, "NGN")
	if err := f.svc.HandleWebhook(context.Background(), wrong, sign(wrong), "ip"); !errors.Is(err, ErrCurrencyMismatch) {
		t.Fatalf("currency: got %v", err)
	}
	if got := f.svc.AvailableCredits("SCH-1", CreditAIMarking); got != 0 {
		t.Fatalf("credited %d on a mismatch", got)
	}
}

func TestUnknownReferenceIsIgnored(t *testing.T) {
	f := newFixture(t, true)
	body := chargeSuccess("NOT-OURS", 5000, "GHS")
	if err := f.svc.HandleWebhook(context.Background(), body, sign(body), "ip"); err != nil {
		t.Fatalf("unknown reference: %v", err)
	}
}

func TestReserveConsumeRelease(t *testing.T) {
	f := newFixture(t, true)
	if _, err := f.svc.GrantCredits("SCH-1", CreditAIMarking, 2, "test", "g1", "admin"); err != nil {
		t.Fatal(err)
	}
	r1, err := f.svc.ReserveCredits("SCH-1", CreditAIMarking, 1, "marking_draft", "D1", "U1")
	if err != nil {
		t.Fatal(err)
	}
	// Reserving the same resource twice is the same hold.
	again, _ := f.svc.ReserveCredits("SCH-1", CreditAIMarking, 1, "marking_draft", "D1", "U1")
	if again.ID != r1.ID {
		t.Fatalf("duplicate reservation %s != %s", again.ID, r1.ID)
	}
	if _, err := f.svc.ReserveCredits("SCH-1", CreditAIMarking, 1, "marking_draft", "D2", "U1"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ReserveCredits("SCH-1", CreditAIMarking, 1, "marking_draft", "D3", "U1"); !errors.Is(err, ErrInsufficientCredits) {
		t.Fatalf("third reservation: %v", err)
	}
	_ = f.svc.SettleResource("marking_draft", "D1", true, "done")
	_ = f.svc.SettleResource("marking_draft", "D1", true, "done again") // replay
	_ = f.svc.SettleResource("marking_draft", "D2", false, "failed")
	w := f.svc.walletOrZero("SCH-1", CreditAIMarking)
	if w.Available != 1 || w.Reserved != 0 {
		t.Fatalf("wallet after settle = %+v, want available 1 reserved 0", w)
	}
	// Expert credits are a separate wallet.
	if got := f.svc.AvailableCredits("SCH-1", CreditExpertReview); got != 0 {
		t.Fatalf("expert wallet touched: %d", got)
	}
}

func TestConcurrentReservationsNeverOverspend(t *testing.T) {
	f := newFixture(t, true)
	_, _ = f.svc.GrantCredits("SCH-1", CreditAIMarking, 5, "test", "g", "admin")
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if _, err := f.svc.ReserveCredits("SCH-1", CreditAIMarking, 1, "marking_draft",
				"C"+string(rune('a'+i)), "U"); err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if ok != 5 {
		t.Fatalf("%d reservations succeeded with 5 credits", ok)
	}
}

func TestEnforcementOffNeverDeducts(t *testing.T) {
	f := newFixture(t, false)
	r, err := f.svc.ReserveCredits("SCH-1", CreditAIMarking, 1, "marking_draft", "D1", "U1")
	if err != nil || r.Status != "exempt" {
		t.Fatalf("testing-mode reservation: %v %+v", err, r)
	}
	if err := f.svc.SettleResource("marking_draft", "D1", true, "done"); err != nil {
		t.Fatal(err)
	}
	if len(f.store.Ledger("SCH-1", 0)) != 0 {
		t.Fatal("testing mode wrote ledger rows")
	}
}

func TestExpertReviewAcceptConsumesRejectReleases(t *testing.T) {
	f := newFixture(t, true)
	_, _ = f.svc.GrantCredits("SCH-1", CreditExpertReview, 2, "test", "g", "admin")
	marks := []ReviewMark{{QuestionNumber: 1, Marks: 3, MaxMarks: 4}}

	a, err := f.svc.RequestExpertReview(ExpertReviewRequest{TenantID: "SCH-1", RequestedBy: "T1", StudentID: "S1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.AssignExpert(a.ID, "EXP1"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SubmitExpertReview(a.ID, "EXP2", marks, "", ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("unassigned expert submitted: %v", err)
	}
	if _, err := f.svc.SubmitExpertReview(a.ID, "EXP1", marks, "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.AcceptExpertReview(a.ID, "T1", ""); err != nil {
		t.Fatal(err)
	}

	b, _ := f.svc.RequestExpertReview(ExpertReviewRequest{TenantID: "SCH-1", RequestedBy: "T1", StudentID: "S2"})
	_, _ = f.svc.AssignExpert(b.ID, "EXP1")
	_, _ = f.svc.SubmitExpertReview(b.ID, "EXP1", marks, "", "")
	if _, err := f.svc.RejectExpertReview(b.ID, "T1", "wrong"); err != nil {
		t.Fatal(err)
	}
	w := f.svc.walletOrZero("SCH-1", CreditExpertReview)
	if w.Available != 1 || w.Reserved != 0 {
		t.Fatalf("expert wallet = %+v, want 1 available (one consumed, one returned)", w)
	}
}

func TestExpertReviewSLAExpiryReturnsCredit(t *testing.T) {
	f := newFixture(t, true)
	_, _ = f.svc.GrantCredits("SCH-1", CreditExpertReview, 1, "test", "g", "admin")
	r, _ := f.svc.RequestExpertReview(ExpertReviewRequest{TenantID: "SCH-1", RequestedBy: "T1", StudentID: "S1"})
	f.svc.SetClock(func() time.Time { return time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC) })
	if n := f.svc.ExpireOverdueReviews(); n != 1 {
		t.Fatalf("expired %d reviews", n)
	}
	got, _ := f.store.ExpertReviewByID(r.ID)
	if got.Status != ReviewExpired || f.svc.AvailableCredits("SCH-1", CreditExpertReview) != 1 {
		t.Fatalf("after SLA: %s, credits %d", got.Status, f.svc.AvailableCredits("SCH-1", CreditExpertReview))
	}
}

func TestRefundClawsBackPurchasedCreditsToZero(t *testing.T) {
	f := newFixture(t, true)
	res := f.startTopup(t)
	body := chargeSuccess(res.Reference, 5000, "GHS")
	_ = f.svc.HandleWebhook(context.Background(), body, sign(body), "ip")
	// Spend 45 of the 50 credits first.
	for i := 0; i < 45; i++ {
		id := "R" + string(rune('A'+i/26)) + string(rune('a'+i%26))
		_, _ = f.svc.ReserveCredits("SCH-1", CreditAIMarking, 1, "marking_draft", id, "U")
		_ = f.svc.SettleResource("marking_draft", id, true, "used")
	}
	refund, _ := json.Marshal(map[string]any{
		"event": "refund.processed",
		"data":  map[string]any{"id": 9, "reference": res.Reference, "amount": 5000, "currency": "GHS"},
	})
	if err := f.svc.HandleWebhook(context.Background(), refund, sign(refund), "ip"); err != nil {
		t.Fatal(err)
	}
	if got := f.svc.AvailableCredits("SCH-1", CreditAIMarking); got != 0 {
		t.Fatalf("after refund credits = %d, want 0 (never negative)", got)
	}
}

func TestSchoolCannotStartSubscriptionCheckout(t *testing.T) {
	f := newFixture(t, true)
	_, err := f.svc.StartCheckout(context.Background(), CheckoutRequest{
		TenantID: "SCH-1", UserID: "U1", UserEmail: "a@x.gh",
		Kind: domain.PlanKindSchool, PlanID: domain.PlanSchoolPro,
	})
	if err == nil {
		t.Fatal("a school plan was purchasable through checkout")
	}
}

func TestProration(t *testing.T) {
	if got := ProratedAmount(3000, 15, 30); got != 1500 {
		t.Fatalf("prorated = %d", got)
	}
	if got := ProratedAmount(3000, 40, 30); got != 3000 {
		t.Fatalf("capped prorated = %d", got)
	}
	if got := ProratedAmount(0, 10, 30); got != 0 {
		t.Fatalf("zero = %d", got)
	}
}
