package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/billing"
	"solvanta/backend/internal/domain"
)

// Billing, plans and subscriptions (Phase 4). Shipped switched off: the
// platform defaults to testing mode, where nothing is blocked but usage is
// still counted. All the pricing/enforcement decisions are in domain/billing.go
// (pure, unit-tested); this file is the API and the store wiring.

func billingMonth() string { return time.Now().Format("2006-01") }

// addBillingPeriod returns the end date for a cycle starting on start
// (yyyy-MM-dd): one month for monthly, one school term (three months) for
// termly. Terms are not calendar-aligned here; the subscription screen shows
// the exact period so the super admin can adjust it later.
func addBillingPeriod(start, cycle string) string {
	d, err := time.Parse("2006-01-02", start)
	if err != nil {
		return start
	}
	if cycle == domain.CycleTerm {
		return d.AddDate(0, 3, 0).Format("2006-01-02")
	}
	return d.AddDate(0, 1, 0).Format("2006-01-02")
}

// plansForKind lists the active plans a workspace of this kind may choose.
func (s *Server) plansForKind(kind string) []domain.Plan {
	out := []domain.Plan{}
	for _, p := range s.platform.Plans() {
		if p.Active && p.Kind == kind {
			out = append(out, p)
		}
	}
	return out
}

// canManagePlan reports whether the signed-in user may change this workspace's
// plan. Only the owner of an independent workspace (the self-registered
// teacher) may do so; school plans are arranged with sales, and a teacher who
// merely works in a school cannot change that school's plan.
func (s *Server) canManagePlan(c *gin.Context) bool {
	u := currentUser(c)
	if u.Role == domain.RoleSuperAdmin {
		return true
	}
	sc := s.db(c).School()
	return sc.IsIndependent() && sc.OwnerUserID != "" && sc.OwnerUserID == u.ID
}

// subFor resolves a tenant's subscription and plan, defaulting an un-assigned
// tenant to the seeded free testing plan.
func (s *Server) subFor(tenantID string) (domain.Subscription, domain.Plan) {
	sub, ok := s.platform.Subscription(tenantID)
	if !ok {
		sub = domain.Subscription{
			TenantID: tenantID, PlanID: domain.SeedTestingPlanID,
			BillingCycle: domain.CycleMonth, Status: domain.SubTesting,
		}
	}
	plan, ok := s.platform.PlanByID(sub.PlanID)
	if !ok {
		plan, _ = s.platform.PlanByID(domain.SeedTestingPlanID)
	}
	return sub, plan
}

// requirePlanFeature blocks an action whose feature the tenant's plan does not
// include — but only once the platform is live (testing mode passes). The
// response carries upgrade: true so the client can show the upgrade sheet.
func (s *Server) requirePlanFeature(feature string) gin.HandlerFunc {
	return func(c *gin.Context) {
		// The platform operator is never blocked by a tenant's plan; they are
		// administering the platform, not using a school's subscription.
		if currentUser(c).Role == domain.RoleSuperAdmin {
			c.Next()
			return
		}
		id := s.db(c).School().ID
		sub, plan := s.subFor(id)
		if !domain.FeatureAllowed(s.platform.Settings(), plan, sub, feature, today()) {
			c.JSON(http.StatusForbidden, gin.H{
				"error": "Your plan does not include this feature.", "upgrade": true, "feature": feature})
			c.Abort()
			return
		}
		c.Next()
	}
}

// planAllowsMore reports whether the tenant may add one more item under a
// plan limit. Unlike [requirePlanLimit], the caller passes the current usage it
// has already counted, so a write that updates an existing row is not blocked
// just because the workspace is at its limit.
func (s *Server) planAllowsMore(c *gin.Context, limitKey string, currentUsage int) bool {
	if currentUser(c).Role == domain.RoleSuperAdmin {
		return true
	}
	_, plan := s.subFor(s.db(c).School().ID)
	return domain.LimitAllowed(s.platform.Settings(), plan, limitKey, currentUsage, today())
}

// refusePlanLimit writes the shared "upgrade" response a blocked write gets.
func refusePlanLimit(c *gin.Context, limitKey string) {
	c.JSON(http.StatusForbidden, gin.H{
		"error": "You have reached your plan's limit.", "upgrade": true, "limit": limitKey})
}

// requirePlanLimit blocks a new action that would exceed a plan limit (live
// mode only; NULL limits and testing mode always pass). count returns the
// current usage before this action.
func (s *Server) requirePlanLimit(limitKey string, count func(c *gin.Context) int) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !s.planAllowsMore(c, limitKey, count(c)) {
			refusePlanLimit(c, limitKey)
			c.Abort()
			return
		}
		c.Next()
	}
}

// recordTenantUsage refreshes the peak-student and class counters for the
// request's tenant this month. Called after a student or class write, so the
// billable peak reflects the highest count the tenant ever reached — removing
// pupils before billing cannot lower it.
func (s *Server) recordTenantUsage(c *gin.Context) {
	id := s.db(c).School().ID
	if id == "" {
		return
	}
	month := billingMonth()
	u, _ := s.platform.Usage(id, month)
	u.TenantID, u.Month = id, month
	if n := len(s.db(c).Students()); n > u.PeakStudents {
		u.PeakStudents = n
	}
	if n := len(s.db(c).Classes()); n > u.Classes {
		u.Classes = n
	}
	_ = s.platform.SaveUsage(u)
}

// recordAIUsage counts one AI-marked page (and its OCR cost) for the tenant.
func (s *Server) recordAIUsage(c *gin.Context, pages, costPesewas int) {
	id := s.db(c).School().ID
	if id == "" {
		return
	}
	month := billingMonth()
	u, _ := s.platform.Usage(id, month)
	u.TenantID, u.Month = id, month
	u.AIPages += pages
	u.OCRCostPesewas += costPesewas
	_ = s.platform.SaveUsage(u)
}

// --- Super-admin: platform billing switch ---

func (s *Server) getBilling(c *gin.Context) { sendJSON(c, s.platform.Settings()) }

func (s *Server) putBilling(c *gin.Context) {
	var body domain.PlatformSettings
	if !bind(c, &body) {
		return
	}
	switch body.BillingMode {
	case domain.BillingModeTesting, domain.BillingModeLive:
	default:
		fail(c, http.StatusBadRequest, "billingMode must be testing or live")
		return
	}
	if body.LiveStartDate != "" && !isISODate(body.LiveStartDate) {
		fail(c, http.StatusBadRequest, "liveStartDate must be yyyy-MM-dd")
		return
	}
	if body.GraceDays < 0 {
		body.GraceDays = 0
	}
	if body.Currency == "" {
		body.Currency = "GHS"
	}
	if body.DefaultBillingCycle != domain.CycleTerm {
		body.DefaultBillingCycle = domain.CycleMonth
	}
	if body.AICreditPricePesewas < 0 || body.ExpertReviewCreditPricePesewas < 0 {
		fail(c, http.StatusBadRequest, "Credit prices cannot be negative")
		return
	}
	if body.ExpertReviewSLAHours <= 0 {
		body.ExpertReviewSLAHours = 72
	}
	if body.LowCreditThreshold < 0 {
		body.LowCreditThreshold = 0
	}
	if body.RenewalReminderDays < 0 {
		body.RenewalReminderDays = 0
	}
	if strings.TrimSpace(body.DunningDays) == "" {
		body.DunningDays = "1,3,5"
	}
	if body.ProrationMode != "immediate" {
		body.ProrationMode = "next_cycle"
	}
	body.UpdatedBy = currentUser(c).ID
	if err := s.platform.SaveSettings(body); err != nil {
		fail(c, http.StatusInternalServerError, "Could not save the billing settings")
		return
	}
	s.audit(c, "platform.billing", "platform",
		"Billing mode set to "+body.BillingMode+" (start "+firstNonEmpty(body.LiveStartDate, "now")+")", "")
	sendJSON(c, body)
}

// --- Super-admin: plans ---

func (s *Server) listPlans(c *gin.Context) { sendJSON(c, s.platform.Plans()) }

func (s *Server) createPlan(c *gin.Context) {
	var p domain.Plan
	if !bind(c, &p) {
		return
	}
	if p.Name == "" {
		fail(c, http.StatusBadRequest, "name is required")
		return
	}
	if p.Kind != domain.PlanKindIndependent && p.Kind != domain.PlanKindSchool {
		fail(c, http.StatusBadRequest, "kind must be independent or school")
		return
	}
	p.ID = firstNonEmpty(p.ID, newID("plan"))
	if _, exists := s.platform.PlanByID(p.ID); exists {
		fail(c, http.StatusConflict, "A plan with this id already exists")
		return
	}
	p.Currency = firstNonEmpty(p.Currency, "GHS")
	p.Active = true
	p.CreatedAt, p.UpdatedAt = now(), now()
	if err := s.platform.SavePlan(p); err != nil {
		fail(c, http.StatusInternalServerError, "Could not save the plan")
		return
	}
	s.audit(c, "plan.create", p.ID, "Created plan "+p.Name, "")
	sendCreated(c, p)
}

func (s *Server) updatePlan(c *gin.Context) {
	existing, ok := s.platform.PlanByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Plan not found")
		return
	}
	var p domain.Plan
	if !bind(c, &p) {
		return
	}
	p.ID = existing.ID
	p.CreatedAt = existing.CreatedAt
	p.Currency = firstNonEmpty(p.Currency, existing.Currency)
	p.UpdatedAt = now()
	// A price change is recorded in history and takes effect from the next
	// month — never retroactively.
	nextMonth := time.Now().AddDate(0, 1, 0).Format("2006-01-02")[:8] + "01"
	u := currentUser(c)
	if p.PricePerStudentMonth != existing.PricePerStudentMonth {
		_ = s.platform.AddPriceHistory(domain.PlanPriceHistory{PlanID: p.ID, Cycle: domain.CycleMonth,
			PricePerStudent: p.PricePerStudentMonth, EffectiveFrom: nextMonth, ChangedAt: now(), ChangedBy: u.Name})
	}
	if p.PricePerStudentTerm != existing.PricePerStudentTerm {
		_ = s.platform.AddPriceHistory(domain.PlanPriceHistory{PlanID: p.ID, Cycle: domain.CycleTerm,
			PricePerStudent: p.PricePerStudentTerm, EffectiveFrom: nextMonth, ChangedAt: now(), ChangedBy: u.Name})
	}
	if err := s.platform.SavePlan(p); err != nil {
		fail(c, http.StatusInternalServerError, "Could not save the plan")
		return
	}
	s.audit(c, "plan.update", p.ID, "Updated plan "+p.Name, "")
	sendJSON(c, p)
}

// --- Super-admin: subscriptions (assign a plan to a tenant) ---

func (s *Server) assignPlan(c *gin.Context) {
	var body domain.Subscription
	if !bind(c, &body) {
		return
	}
	if body.TenantID == "" {
		fail(c, http.StatusBadRequest, "tenantId is required")
		return
	}
	if _, ok := s.platform.PlanByID(body.PlanID); !ok {
		fail(c, http.StatusBadRequest, "unknown planId")
		return
	}
	if body.BillingCycle != domain.CycleMonth && body.BillingCycle != domain.CycleTerm {
		body.BillingCycle = domain.CycleMonth
	}
	if body.Status == "" {
		body.Status = domain.SubActive
	}
	sub, err := s.billing.ActivateManualSubscription(body.TenantID, body.PlanID,
		body.BillingCycle, body.Status, body.UserID, currentUser(c).ID)
	if err != nil {
		s.billingError(c, err)
		return
	}
	s.audit(c, "subscription.assign", body.TenantID,
		"Assigned plan "+body.PlanID+" to "+body.TenantID+" ("+body.Status+")", "")
	sendJSON(c, sub)
}

// movePlanPreview counts how many tenants would move from one plan to another.
// GET /api/plans/:id/move?fromPlanId=X
func (s *Server) movePlanPreview(c *gin.Context) {
	to := c.Param("id")
	from := c.Query("fromPlanId")
	if _, ok := s.platform.PlanByID(to); !ok {
		fail(c, http.StatusNotFound, "Destination plan not found")
		return
	}
	affected := 0
	for _, sub := range s.platform.Subscriptions() {
		if sub.PlanID == from {
			affected++
		}
	}
	sendJSON(c, gin.H{"fromPlanId": from, "toPlanId": to, "affected": affected})
}

// movePlan reassigns every tenant on one plan to another in one go.
// POST /api/plans/:id/move  { "fromPlanId": "..." }
func (s *Server) movePlan(c *gin.Context) {
	to := c.Param("id")
	var body struct {
		FromPlanID string `json:"fromPlanId"`
	}
	if !bind(c, &body) {
		return
	}
	if body.FromPlanID == "" || body.FromPlanID == to {
		fail(c, http.StatusBadRequest, "a different source plan is required")
		return
	}
	if _, ok := s.platform.PlanByID(to); !ok {
		fail(c, http.StatusNotFound, "Destination plan not found")
		return
	}
	moved := 0
	for _, sub := range s.platform.Subscriptions() {
		if sub.PlanID == body.FromPlanID {
			sub.PlanID = to
			if err := s.platform.SaveSubscription(sub); err != nil {
				fail(c, http.StatusInternalServerError, "Could not move all tenants; some may have moved")
				return
			}
			moved++
		}
	}
	s.audit(c, "plan.move", to,
		"Moved "+itoa(moved)+" tenant(s) from plan "+body.FromPlanID+" to "+to, "")
	sendJSON(c, gin.H{"moved": moved, "fromPlanId": body.FromPlanID, "toPlanId": to})
}

// --- Super-admin: usage ---

func (s *Server) platformUsage(c *gin.Context) {
	type row struct {
		domain.Usage
		School string `json:"school"`
		Kind   string `json:"kind"`
	}
	var out []row
	for _, id := range s.tenants.Schools() {
		st, err := s.tenants.For(id)
		if err != nil {
			continue
		}
		sc := st.School()
		month := billingMonth()
		u, _ := s.platform.Usage(id, month)
		u.TenantID, u.Month = id, month
		// Reflect the live counts so the screen is accurate even before any
		// write this month bumped the stored peak.
		if n := len(st.Students()); n > u.PeakStudents {
			u.PeakStudents = n
		}
		if n := len(st.Classes()); n > u.Classes {
			u.Classes = n
		}
		out = append(out, row{Usage: u, School: sc.Name, Kind: sc.EffectiveKind()})
	}
	sendJSON(c, out)
}

// --- Any signed-in user: my billing (Account tab badge + banner) ---

// billingPayload is the single shape used by GET /api/billing/me and the
// self-service upgrade response, so the client never has to reconcile two
// slightly different billing documents.
func (s *Server) billingPayload(c *gin.Context) gin.H {
	sc := s.db(c).School()
	id := sc.ID
	settings := s.platform.Settings()
	sub, plan := s.subFor(id)
	u, _ := s.platform.Usage(id, billingMonth())
	// Reflect the live student count so a teacher sees the real billable
	// figure even before this month's write counter has caught up.
	if n := len(s.db(c).Students()); n > u.PeakStudents {
		u.PeakStudents = n
	}
	if n := len(s.db(c).Classes()); n > u.Classes {
		u.Classes = n
	}
	billable := u.PeakStudents
	return gin.H{
		"billingMode":        settings.BillingMode,
		"enforcementEnabled": settings.EnforcementEnabled,
		"liveOn":             settings.LiveOn(today()),
		"liveStartDate":      settings.LiveStartDate,
		"graceDays":          settings.GraceDays,
		"schoolKind":         sc.EffectiveKind(),
		"canManagePlan":      s.canManagePlan(c),
		"canBuyCredits":      s.canBuyCredits(c),
		"teachers":           s.seatCount(c),
		"paymentProvider":    "paystack",
		"paystackConfigured": s.billing.Paystack().Configured(),
		"plan":               plan,
		"subscription":       sub,
		"usage":              u,
		"availablePlans":     s.plansForKind(sc.EffectiveKind()),
		"wallet":             s.billing.WalletSummary(id),
		"topupPacks":         s.billing.Packs(sc.EffectiveKind()),
		"creditPrices": gin.H{
			"aiMarking":    settings.AICreditPricePesewas,
			"expertReview": settings.ExpertReviewCreditPricePesewas,
		},
		"sales": gin.H{
			"phone": settings.SalesPhone, "whatsapp": settings.SalesWhatsApp,
			"email": firstNonEmpty(settings.SalesEmail, salesContactEmail()),
		},
		"preview": gin.H{
			"month": domain.InvoiceAmount(plan, domain.CycleMonth, billable),
			"term":  domain.InvoiceAmount(plan, domain.CycleTerm, billable),
		},
	}
}

func (s *Server) myBilling(c *gin.Context) { sendJSON(c, s.billingPayload(c)) }

// subscribePlan lets the owner of an independent workspace choose their own
// plan — the "upgrade myself" path. School plans stay a sales arrangement, so
// only an independent workspace owner (or the platform operator) may call it.
//
// A free plan, or a platform that is not enforcing yet, activates immediately.
// A paid live plan returns a Paystack authorization URL; the client opens it
// and then calls GET /api/billing/verify/:reference (the webhook does the same
// work server-side, whichever arrives first).
func (s *Server) subscribePlan(c *gin.Context) {
	if !s.canManagePlan(c) {
		fail(c, http.StatusForbidden, "Only the owner of an independent workspace can change its plan")
		return
	}
	var body struct {
		PlanID       string `json:"planId"`
		BillingCycle string `json:"billingCycle"`
	}
	if !bind(c, &body) {
		return
	}
	plan, ok := s.platform.PlanByID(body.PlanID)
	if !ok || !plan.Active || plan.Kind != domain.PlanKindIndependent {
		fail(c, http.StatusBadRequest, "Choose an active independent plan")
		return
	}
	cycle := body.BillingCycle
	if cycle != domain.CycleMonth && cycle != domain.CycleTerm {
		cycle = domain.CycleMonth
	}
	sc := s.db(c).School()
	u := currentUser(c)
	res, err := s.billing.StartCheckout(c.Request.Context(), billing.CheckoutRequest{
		TenantID: sc.ID, UserID: u.ID, UserEmail: u.Email,
		Kind: sc.EffectiveKind(), PlanID: plan.ID, BillingCycle: cycle,
		BillableStudents: s.billableStudents(c),
	})
	if err != nil {
		s.billingError(c, err)
		return
	}
	s.audit(c, "subscription.self", sc.ID,
		"Workspace owner chose plan "+plan.ID+" ("+cycle+", reference "+res.Reference+")", "")
	if res.Activated {
		sendJSON(c, s.billingPayload(c))
		return
	}
	sendCreated(c, res)
}

func salesContactEmail() string { return "sales@solvanta.app" }
