package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/ai"
	"solvanta/backend/internal/domain"
	"solvanta/backend/internal/store"
)

func TestAIPageLimitBlocksASecondPaper(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st := store.New()
	srv, err := NewServer(st, Config{
		AI:       ai.NewWithProvider(aiTestConfig(), fakeAIProvider{}),
		AIInline: true,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	if err := srv.platform.SaveSettings(domain.PlatformSettings{
		BillingMode: domain.BillingModeLive, EnforcementEnabled: true, GraceDays: 0,
	}); err != nil {
		t.Fatalf("settings: %v", err)
	}
	one := 1
	if err := srv.platform.SavePlan(domain.Plan{
		ID: "p-ai1", Name: "AI one page", Active: true,
		Features: map[string]bool{domain.FeatMarkingAI: true},
		Limits:   map[string]*int{domain.LimitAIPagesPerMonth: &one},
	}); err != nil {
		t.Fatalf("plan: %v", err)
	}
	if err := srv.platform.SaveSubscription(domain.Subscription{
		TenantID: "SCH-001", PlanID: "p-ai1", BillingCycle: domain.CycleMonth,
		PeriodStart: "2026-01-01", PeriodEnd: "2027-01-01", Status: domain.SubActive,
	}); err != nil {
		t.Fatalf("subscription: %v", err)
	}
	// Live enforcement also requires AI-marking credits. Grant a small
	// allowance so this test exercises the plan's page limit, not the wallet.
	if _, err := srv.Billing().GrantCredits("SCH-001", "ai_marking_credit", 5,
		"test", "test-grant", "USR-SUPER"); err != nil {
		t.Fatalf("grant credits: %v", err)
	}
	r := srv.Router()
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")
	head := login(t, r, "head@school.gh", "head123")
	if rec := do(r, "POST", "/api/assessments/ASSMT-MAT-HALF/marking-scheme",
		`{"assessmentId":"ASSMT-MAT-HALF","questions":`+matchingSchemeFixture+`}`, bearer(head)); rec.Code != http.StatusCreated {
		t.Fatalf("scheme: %d %s", rec.Code, rec.Body.String())
	}
	rec := do(r, "GET", "/api/marking-schemes", "", bearer(teacher))
	if rec.Code != http.StatusOK {
		t.Fatalf("schemes: %d %s", rec.Code, rec.Body.String())
	}
	var schemes []domain.MarkingScheme
	if err := json.Unmarshal(rec.Body.Bytes(), &schemes); err != nil || len(schemes) == 0 {
		t.Fatalf("schemes: %v %s", err, rec.Body.String())
	}
	scheme := schemes[0]
	body := func(student string) string {
		return fmt.Sprintf(`{"schemeId":%q,"studentId":%q,"useAi":true,"answers":[
			{"questionNumber":1,"text":"2/4"},{"questionNumber":2,"text":"3/8 m"},{"questionNumber":3,"text":"11/12"}]}`,
			scheme.ID, student)
	}

	// The first AI paper is allowed.
	if rec := do(r, "POST", "/api/marking-drafts", body("STU-002"), bearer(teacher)); rec.Code != http.StatusOK {
		t.Fatalf("first AI paper: %d %s", rec.Code, rec.Body.String())
	}

	// The second distinct paper is over the one-page allowance.
	rec = do(r, "POST", "/api/marking-drafts", body("STU-001"), bearer(teacher))
	if rec.Code != http.StatusForbidden ||
		!strings.Contains(rec.Body.String(), domain.LimitAIPagesPerMonth) {
		t.Fatalf("second AI paper: %d %s", rec.Code, rec.Body.String())
	}
}
