package httpapi

import (
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/billing"
	"solvanta/backend/internal/domain"
)

// Paystack-backed billing: self-service checkouts, credit wallets, expert
// reviews and the super-admin console. The pure pricing and ledger rules live
// in internal/billing; this file is authentication, tenancy and JSON.

func (s *Server) billingTenant(c *gin.Context) string { return s.db(c).School().ID }

// canBuyCredits reports whether this seat may start a credit top-up. A school
// admin and its accountant may buy for the school; the headteacher and
// teachers only see the balance. An independent workspace is bought by its
// owner. The platform operator may buy or grant for any tenant.
func (s *Server) canBuyCredits(c *gin.Context) bool {
	u := currentUser(c)
	if u.Role == domain.RoleSuperAdmin {
		return true
	}
	sc := s.db(c).School()
	if sc.IsIndependent() {
		return sc.OwnerUserID != "" && sc.OwnerUserID == u.ID
	}
	switch u.Role {
	case domain.RoleSchoolAdmin, domain.RoleAccountant:
		return true
	}
	return false
}

// canReviewExpertWork reports whether this seat may accept or reject an expert
// review for the tenant.
func (s *Server) canManageExpertReview(c *gin.Context) bool {
	u := currentUser(c)
	switch u.Role {
	case domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher:
		return true
	}
	return s.canBuyCredits(c)
}

func (s *Server) billableStudents(c *gin.Context) int {
	sc := s.db(c).School()
	u, _ := s.platform.Usage(sc.ID, billingMonth())
	if n := len(s.db(c).Students()); n > u.PeakStudents {
		u.PeakStudents = n
	}
	if u.PeakStudents < 0 {
		return 0
	}
	return u.PeakStudents
}

// billingConfig is the small, non-secret document every client reads to decide
// whether to show prices, credit balances or "contact sales".
func (s *Server) billingConfig(c *gin.Context) {
	settings := s.platform.Settings()
	sc := s.db(c).School()
	sendJSON(c, gin.H{
		"billingMode":                    settings.BillingMode,
		"enforcementEnabled":             settings.EnforcementEnabled,
		"liveOn":                         settings.LiveOn(today()),
		"enforced":                       settings.Enforced(today()),
		"currency":                       settings.Currency,
		"defaultCycle":                   settings.DefaultBillingCycle,
		"graceDays":                      settings.GraceDays,
		"aiCreditPricePesewas":           settings.AICreditPricePesewas,
		"expertReviewCreditPricePesewas": settings.ExpertReviewCreditPricePesewas,
		"lowCreditThreshold":             settings.LowCreditThreshold,
		"schoolTopupEnabled":             settings.SchoolTopupEnabled,
		"salesPhone":                     settings.SalesPhone,
		"salesWhatsapp":                  settings.SalesWhatsApp,
		"salesEmail":                     firstNonEmpty(settings.SalesEmail, salesContactEmail()),
		"schoolKind":                     sc.EffectiveKind(),
		"canBuyCredits":                  s.canBuyCredits(c),
		"canManagePlan":                  s.canManagePlan(c),
		"paystackPublicKey":              s.billing.Paystack().PublicKey(),
		"paystackConfigured":             s.billing.Paystack().Configured(),
	})
}

// billingPacks lists the top-up catalogue applicable to this workspace.
func (s *Server) billingPacks(c *gin.Context) {
	sc := s.db(c).School()
	sendJSON(c, s.billing.Packs(sc.EffectiveKind()))
}

// billingWallet returns both credit balances, including zero balances.
func (s *Server) billingWallet(c *gin.Context) {
	sendJSON(c, s.billing.WalletSummary(s.billingTenant(c)))
}

// billingLedger returns the append-only credit movements for the tenant.
func (s *Server) billingLedger(c *gin.Context) {
	limit := queryLimit(c, 100)
	sendJSON(c, s.billing.Store().Ledger(s.billingTenant(c), limit))
}

// billingTransactions returns collected money for the tenant. A super admin
// may ask for another tenant with ?tenantId=.
func (s *Server) billingTransactions(c *gin.Context) {
	tenant := s.billingTenant(c)
	if currentUser(c).Role == domain.RoleSuperAdmin {
		tenant = firstNonEmpty(c.Query("tenantId"), tenant)
	}
	sendJSON(c, s.billing.Store().Transactions(tenant, queryLimit(c, 100)))
}

// billingInvoices returns the tenant's invoices.
func (s *Server) billingInvoices(c *gin.Context) {
	tenant := s.billingTenant(c)
	if currentUser(c).Role == domain.RoleSuperAdmin {
		tenant = firstNonEmpty(c.Query("tenantId"), tenant)
	}
	sendJSON(c, s.billing.Store().Invoices(tenant))
}

// billingCheckout starts a plan purchase or a credit top-up. The amount is
// always computed on the server; the body only chooses an item from the
// catalogue.
func (s *Server) billingCheckout(c *gin.Context) {
	var body struct {
		PlanID       string `json:"planId"`
		BillingCycle string `json:"billingCycle"`
		TopupPackID  string `json:"topupPackId"`
	}
	if !bind(c, &body) {
		return
	}
	if (body.PlanID == "") == (body.TopupPackID == "") {
		fail(c, http.StatusBadRequest, "Choose exactly one of planId or topupPackId")
		return
	}
	u := currentUser(c)
	sc := s.db(c).School()
	kind := sc.EffectiveKind()

	if body.TopupPackID != "" {
		if !s.canBuyCredits(c) {
			fail(c, http.StatusForbidden, "Only a school administrator or accountant can buy credit top-ups")
			return
		}
		if kind == domain.PlanKindSchool && !s.platform.Settings().SchoolTopupEnabled {
			fail(c, http.StatusForbidden, "School credit top-ups are currently disabled")
			return
		}
	} else {
		if !s.canManagePlan(c) {
			fail(c, http.StatusForbidden, "School plans are arranged with our sales team; contact sales to change your plan")
			return
		}
		plan, ok := s.platform.PlanByID(body.PlanID)
		if !ok || !plan.Active || plan.Kind != domain.PlanKindIndependent {
			fail(c, http.StatusBadRequest, "Choose an active independent plan")
			return
		}
	}

	cycle := body.BillingCycle
	if cycle != domain.CycleTerm {
		cycle = domain.CycleMonth
	}
	res, err := s.billing.StartCheckout(c.Request.Context(), billing.CheckoutRequest{
		TenantID: sc.ID, UserID: u.ID, UserEmail: u.Email, Kind: kind,
		PlanID: body.PlanID, BillingCycle: cycle, TopupPackID: body.TopupPackID,
		BillableStudents: s.billableStudents(c),
	})
	if err != nil {
		s.billingError(c, err)
		return
	}
	action := "billing.checkout.topup"
	target := body.TopupPackID
	if body.PlanID != "" {
		action, target = "billing.checkout.subscription", body.PlanID
	}
	s.audit(c, action, target,
		"Started billing checkout "+res.Reference+" ("+itoa(res.AmountPesewas)+" pesewas)", "")
	if res.Activated {
		s.notify(c, u.ID, domain.NotifSystem, "Purchase complete",
			"Your purchase is active. Reference "+res.Reference+".", "")
	}
	sendCreated(c, res)
}

// billingVerify is the client's fallback when the Paystack webhook is delayed.
// It verifies server-side and fulfils idempotently.
func (s *Server) billingVerify(c *gin.Context) {
	reference := strings.TrimSpace(c.Param("reference"))
	if reference == "" {
		fail(c, http.StatusBadRequest, "reference is required")
		return
	}
	intent, err := s.billing.VerifyAndFulfill(c.Request.Context(), reference)
	if err != nil {
		s.billingError(c, err)
		return
	}
	if intent.TenantID != s.billingTenant(c) && currentUser(c).Role != domain.RoleSuperAdmin {
		fail(c, http.StatusNotFound, "Payment reference not found")
		return
	}
	sub, _ := s.platform.Subscription(intent.TenantID)
	sendJSON(c, gin.H{
		"intent":       intent,
		"subscription": sub,
		"wallet":       s.billing.WalletSummary(intent.TenantID),
	})
}

// billingError maps billing errors onto HTTP status codes without leaking
// provider internals to the client.
func (s *Server) billingError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, billing.ErrBadSignature):
		fail(c, http.StatusUnauthorized, "Invalid Paystack signature")
	case errors.Is(err, billing.ErrNotConfigured):
		fail(c, http.StatusServiceUnavailable, "Payments are not configured. Contact support.")
	case errors.Is(err, billing.ErrIntentNotFound), errors.Is(err, billing.ErrNotFound):
		fail(c, http.StatusNotFound, "Payment reference not found")
	case errors.Is(err, billing.ErrInsufficientCredits):
		fail(c, http.StatusPaymentRequired, "You do not have enough credits. Buy a top-up to continue.")
	case errors.Is(err, billing.ErrAmountMismatch):
		fail(c, http.StatusConflict, "The amount paid does not match the expected amount. Contact support with your reference.")
	case errors.Is(err, billing.ErrCurrencyMismatch):
		fail(c, http.StatusConflict, "The payment currency does not match. Contact support with your reference.")
	case errors.Is(err, billing.ErrForbidden):
		fail(c, http.StatusForbidden, "You do not have permission for this action")
	case errors.Is(err, billing.ErrNotPurchasable):
		fail(c, http.StatusBadRequest, "This pack is not available to this workspace")
	case errors.Is(err, billing.ErrPaymentFailed):
		fail(c, http.StatusPaymentRequired, "The payment was not successful")
	default:
		fail(c, http.StatusBadRequest, err.Error())
	}
}

func queryLimit(c *gin.Context, fallback int) int {
	n, err := strconv.Atoi(c.Query("limit"))
	if err != nil || n <= 0 || n > 500 {
		return fallback
	}
	return n
}

// --- Expert reviews ---------------------------------------------------------

func (s *Server) requestExpertReview(c *gin.Context) {
	var body struct {
		StudentID    string `json:"studentId"`
		AssessmentID string `json:"assessmentId"`
		SubmissionID string `json:"submissionId"`
		DraftID      string `json:"draftId"`
		Notes        string `json:"notes"`
	}
	if !bind(c, &body) {
		return
	}
	if body.StudentID == "" && body.AssessmentID == "" && body.SubmissionID == "" && body.DraftID == "" {
		fail(c, http.StatusBadRequest, "A student, assessment, submission or draft is required")
		return
	}
	u := currentUser(c)
	review, err := s.billing.RequestExpertReview(billing.ExpertReviewRequest{
		TenantID: s.billingTenant(c), RequestedBy: u.ID,
		StudentID: body.StudentID, AssessmentID: body.AssessmentID,
		SubmissionID: body.SubmissionID, DraftID: body.DraftID, Notes: body.Notes,
	})
	if err != nil {
		s.billingError(c, err)
		return
	}
	sendCreated(c, review)
}

func (s *Server) listExpertReviews(c *gin.Context) {
	u := currentUser(c)
	store := s.billing.Store()
	var reviews []billing.ExpertReview
	switch {
	case u.Role == domain.RoleExpert:
		reviews = store.ExpertReviewsForExpert(u.ID)
	case u.Role == domain.RoleSuperAdmin:
		reviews = store.ExpertReviews(c.Query("tenantId"))
	default:
		reviews = store.ExpertReviews(s.billingTenant(c))
	}
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		filtered := reviews[:0]
		for _, r := range reviews {
			if r.Status == status {
				filtered = append(filtered, r)
			}
		}
		reviews = filtered
	}
	sendJSON(c, reviews)
}

func (s *Server) getExpertReview(c *gin.Context) {
	review, ok := s.billing.Store().ExpertReviewByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Review not found")
		return
	}
	u := currentUser(c)
	allowed := u.Role == domain.RoleSuperAdmin ||
		(u.Role == domain.RoleExpert && review.ExpertUserID == u.ID) ||
		review.TenantID == s.billingTenant(c)
	if !allowed {
		fail(c, http.StatusNotFound, "Review not found")
		return
	}
	sendJSON(c, review)
}

func (s *Server) assignExpertReview(c *gin.Context) {
	var body struct {
		ExpertUserID string `json:"expertUserId"`
	}
	if !bind(c, &body) {
		return
	}
	if body.ExpertUserID == "" {
		fail(c, http.StatusBadRequest, "expertUserId is required")
		return
	}
	// Experts live in the default school as platform-level reviewers.
	expertStore, err := s.tenants.For(domain.DefaultSchoolID())
	if err == nil {
		user, ok := expertStore.UserByID(body.ExpertUserID)
		if !ok || user.Role != domain.RoleExpert {
			fail(c, http.StatusBadRequest, "Choose an account with the expert role")
			return
		}
	}
	review, err := s.billing.AssignExpert(c.Param("id"), body.ExpertUserID)
	if err != nil {
		s.billingError(c, err)
		return
	}
	s.audit(c, "expert_review.assign", review.ID, "Assigned review to "+body.ExpertUserID, "")
	sendJSON(c, review)
}

func (s *Server) submitExpertReview(c *gin.Context) {
	var body struct {
		Marks    []billing.ReviewMark `json:"marks"`
		Decision string               `json:"decision"`
		Notes    string               `json:"notes"`
	}
	if !bind(c, &body) {
		return
	}
	review, err := s.billing.SubmitExpertReview(c.Param("id"), currentUser(c).ID,
		body.Marks, body.Decision, body.Notes)
	if err != nil {
		s.billingError(c, err)
		return
	}
	s.audit(c, "expert_review.submit", review.ID, "Submitted expert marks", "")
	sendJSON(c, review)
}

func (s *Server) acceptExpertReview(c *gin.Context) {
	review, ok := s.billing.Store().ExpertReviewByID(c.Param("id"))
	if !ok || review.TenantID != s.billingTenant(c) {
		fail(c, http.StatusNotFound, "Review not found")
		return
	}
	if !s.canManageExpertReview(c) {
		fail(c, http.StatusForbidden, "Only the requesting teacher or a school administrator can accept a review")
		return
	}
	var body struct {
		Note string `json:"note"`
	}
	_ = c.ShouldBindJSON(&body)
	updated, err := s.billing.AcceptExpertReview(review.ID, currentUser(c).ID, body.Note)
	if err != nil {
		s.billingError(c, err)
		return
	}
	s.audit(c, "expert_review.accept", updated.ID, "Accepted expert review; credit consumed", "")
	sendJSON(c, updated)
}

func (s *Server) rejectExpertReview(c *gin.Context) {
	review, ok := s.billing.Store().ExpertReviewByID(c.Param("id"))
	if !ok || review.TenantID != s.billingTenant(c) {
		fail(c, http.StatusNotFound, "Review not found")
		return
	}
	if !s.canManageExpertReview(c) {
		fail(c, http.StatusForbidden, "Only the requesting teacher or a school administrator can reject a review")
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	_ = c.ShouldBindJSON(&body)
	updated, err := s.billing.RejectExpertReview(review.ID, currentUser(c).ID, body.Reason)
	if err != nil {
		s.billingError(c, err)
		return
	}
	s.audit(c, "expert_review.reject", updated.ID, "Rejected expert review; credit released", body.Reason)
	sendJSON(c, updated)
}

func (s *Server) cancelExpertReview(c *gin.Context) {
	review, ok := s.billing.Store().ExpertReviewByID(c.Param("id"))
	if !ok || review.TenantID != s.billingTenant(c) {
		fail(c, http.StatusNotFound, "Review not found")
		return
	}
	if !s.canManageExpertReview(c) {
		fail(c, http.StatusForbidden, "Only the requesting teacher or a school administrator can cancel a review")
		return
	}
	updated, err := s.billing.CancelExpertReview(review.ID, currentUser(c).ID)
	if err != nil {
		s.billingError(c, err)
		return
	}
	s.audit(c, "expert_review.cancel", updated.ID, "Cancelled expert review; credit released", "")
	sendJSON(c, updated)
}

// --- Super-admin catalogue and ledger --------------------------------------

func (s *Server) listTopupPacks(c *gin.Context) { sendJSON(c, s.billing.Store().TopupPacks()) }

func (s *Server) saveTopupPack(c *gin.Context) {
	var pack billing.TopupPack
	if !bind(c, &pack) {
		return
	}
	if id := c.Param("id"); id != "" {
		existing, ok := s.billing.Store().TopupPackByID(id)
		if !ok {
			fail(c, http.StatusNotFound, "Top-up pack not found")
			return
		}
		pack.ID = existing.ID
		pack.CreatedAt = existing.CreatedAt
	}
	if pack.ID == "" {
		pack.ID = newID("pack")
	}
	pack.Currency = firstNonEmpty(pack.Currency, "GHS")
	pack.CreatedAt = firstNonEmpty(pack.CreatedAt, now())
	pack.UpdatedAt = now()
	if err := billing.ValidatePack(pack); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.billing.Store().SaveTopupPack(pack); err != nil {
		fail(c, http.StatusInternalServerError, "Could not save the top-up pack")
		return
	}
	s.audit(c, "billing.topup_pack.save", pack.ID, "Saved top-up pack "+pack.Name, "")
	sendJSON(c, pack)
}

func (s *Server) deleteTopupPack(c *gin.Context) {
	id := c.Param("id")
	if _, ok := s.billing.Store().TopupPackByID(id); !ok {
		fail(c, http.StatusNotFound, "Top-up pack not found")
		return
	}
	if err := s.billing.Store().DeleteTopupPack(id); err != nil {
		fail(c, http.StatusInternalServerError, "Could not delete the top-up pack")
		return
	}
	s.audit(c, "billing.topup_pack.delete", id, "Deleted top-up pack", "")
	c.Status(http.StatusNoContent)
}

func (s *Server) listFeaturePrices(c *gin.Context) { sendJSON(c, s.billing.Store().FeaturePrices()) }

func (s *Server) saveFeaturePrice(c *gin.Context) {
	var price billing.FeaturePrice
	if !bind(c, &price) {
		return
	}
	price.FeatureKey = strings.TrimSpace(price.FeatureKey)
	if price.FeatureKey == "" {
		fail(c, http.StatusBadRequest, "featureKey is required")
		return
	}
	if price.PricePesewas < 0 {
		fail(c, http.StatusBadRequest, "pricePesewas cannot be negative")
		return
	}
	price.BillingUnit = firstNonEmpty(price.BillingUnit, "month")
	price.UpdatedAt = now()
	if err := s.billing.Store().SaveFeaturePrice(price); err != nil {
		fail(c, http.StatusInternalServerError, "Could not save the feature price")
		return
	}
	s.audit(c, "billing.feature_price.save", price.FeatureKey, "Saved feature price", "")
	sendJSON(c, price)
}

func (s *Server) platformBillingTransactions(c *gin.Context) {
	sendJSON(c, s.billing.Store().Transactions(c.Query("tenantId"), queryLimit(c, 200)))
}

func (s *Server) platformBillingInvoices(c *gin.Context) {
	sendJSON(c, s.billing.Store().Invoices(c.Query("tenantId")))
}

func (s *Server) platformBillingWallets(c *gin.Context) {
	tenant := c.Query("tenantId")
	if tenant != "" {
		sendJSON(c, s.billing.WalletSummary(tenant))
		return
	}
	// Every wallet in the platform. A school can be added at any time, so this
	// is a direct read of the wallet table rather than a tenant loop.
	sendJSON(c, s.billing.Store().Wallets(""))
}

func (s *Server) platformBillingLedger(c *gin.Context) {
	sendJSON(c, s.billing.Store().Ledger(c.Query("tenantId"), queryLimit(c, 200)))
}

func (s *Server) platformBillingAudit(c *gin.Context) {
	sendJSON(c, s.billing.Store().Audits(c.Query("tenantId"), queryLimit(c, 200)))
}

func (s *Server) platformGrantCredits(c *gin.Context) {
	var body struct {
		TenantID   string `json:"tenantId"`
		CreditType string `json:"creditType"`
		Credits    int    `json:"credits"`
		Reason     string `json:"reason"`
	}
	if !bind(c, &body) {
		return
	}
	if body.TenantID == "" || body.Credits <= 0 {
		fail(c, http.StatusBadRequest, "tenantId and a positive credits value are required")
		return
	}
	if body.CreditType != billing.CreditAIMarking && body.CreditType != billing.CreditExpertReview {
		fail(c, http.StatusBadRequest, "creditType must be ai_marking_credit or expert_review_credit")
		return
	}
	reason := firstNonEmpty(body.Reason, "admin grant")
	ref := newID("grant")
	wallet, err := s.billing.GrantCredits(body.TenantID, body.CreditType, body.Credits,
		reason, ref, currentUser(c).ID)
	if err != nil {
		s.billingError(c, err)
		return
	}
	s.audit(c, "billing.credits.grant", body.TenantID,
		"Granted "+itoa(body.Credits)+" "+body.CreditType+" ("+reason+")", "")
	sendJSON(c, gin.H{"wallet": wallet, "reference": ref})
}

func (s *Server) platformReconciliation(c *gin.Context) {
	sendJSON(c, s.billing.Store().ReconciliationRuns(queryLimit(c, 50)))
}

func (s *Server) platformReconcile(c *gin.Context) {
	var body struct {
		FromDate string `json:"fromDate"`
		ToDate   string `json:"toDate"`
	}
	if !bind(c, &body) {
		return
	}
	var run billing.ReconciliationRun
	var err error
	if body.FromDate == "" && body.ToDate == "" {
		run, err = s.billing.ReconcileYesterday(c.Request.Context())
	} else {
		if body.FromDate == "" || body.ToDate == "" {
			fail(c, http.StatusBadRequest, "Provide both fromDate and toDate, or neither for yesterday")
			return
		}
		run, err = s.billing.Reconcile(c.Request.Context(), body.FromDate, body.ToDate)
	}
	if err != nil {
		s.billingError(c, err)
		return
	}
	sendCreated(c, run)
}

func (s *Server) platformReconciliationFlags(c *gin.Context) {
	sendJSON(c, s.billing.Store().ReconciliationFlags(c.Param("id")))
}

func (s *Server) platformRefund(c *gin.Context) {
	var body struct {
		Reference string `json:"reference"`
		Amount    int    `json:"amountPesewas"`
		Reason    string `json:"reason"`
	}
	if !bind(c, &body) {
		return
	}
	if body.Reference == "" {
		fail(c, http.StatusBadRequest, "reference is required")
		return
	}
	refund, err := s.billing.PaystackRefund(c.Request.Context(), body.Reference,
		currentUser(c).ID, body.Reason, body.Amount)
	if err != nil {
		s.billingError(c, err)
		return
	}
	s.audit(c, "billing.refund", body.Reference, "Requested refund of "+itoa(refund.AmountPesewas)+" pesewas", body.Reason)
	sendCreated(c, refund)
}

func (s *Server) platformSubscriptions(c *gin.Context) {
	sendJSON(c, s.platform.Subscriptions())
}

// --- AI credit integration --------------------------------------------------

// reserveAICredit holds one AI-marking credit for a draft. In testing mode
// (enforcement off) the reservation is exempt and never blocks. A tenant with
// no credits gets a 402 with upgrade:true so the client can open the top-up
// sheet.
func (s *Server) reserveAICredit(c *gin.Context, draftID string) bool {
	u := currentUser(c)
	_, err := s.billing.ReserveCredits(s.billingTenant(c), billing.CreditAIMarking, 1,
		"marking_draft", draftID, u.ID)
	if err == nil {
		return true
	}
	if errors.Is(err, billing.ErrInsufficientCredits) {
		c.JSON(http.StatusPaymentRequired, gin.H{
			"error":      "You have no AI marking credits left. Buy a top-up to keep marking with AI.",
			"upgrade":    true,
			"credits":    true,
			"creditType": billing.CreditAIMarking,
		})
		return false
	}
	fail(c, http.StatusInternalServerError, "Could not reserve an AI marking credit")
	return false
}

// settleAICredit consumes or releases the hold attached to a draft. It is
// idempotent: a webhook, a retry or a recovery pass cannot charge twice.
func (s *Server) settleAICredit(draftID string, consume bool, reason string) {
	if s.billing == nil || draftID == "" {
		return
	}
	_ = s.billing.SettleResource("marking_draft", draftID, consume, reason)
}

// --- Paystack webhook -------------------------------------------------------

// paystackWebhook is public (Paystack cannot authenticate as a user) and is
// protected by the HMAC-SHA512 signature over the exact raw body. An invalid
// signature is a 401 and is logged; nothing is credited.
func (s *Server) paystackWebhook(c *gin.Context) {
	raw, err := c.GetRawData()
	if err != nil {
		fail(c, http.StatusBadRequest, "Could not read the webhook body")
		return
	}
	signature := c.GetHeader("x-paystack-signature")
	if err := s.billing.HandleWebhook(c.Request.Context(), raw, signature, c.ClientIP()); err != nil {
		if errors.Is(err, billing.ErrBadSignature) {
			// Logged without the body or header value: only enough to spot
			// probing or a misconfigured secret.
			log.Printf("billing: rejected Paystack webhook with invalid signature from %s (%d bytes)",
				c.ClientIP(), len(raw))
			s.billing.Audit(billing.BillingAudit{
				Action: "webhook.bad_signature", TargetType: "webhook",
				IP: c.ClientIP(), Detail: "Rejected Paystack webhook: invalid signature",
			})
			fail(c, http.StatusUnauthorized, "Invalid signature")
			return
		}
		// Paystack retries a non-2xx; the event is stored as failed so the
		// retry can process it again.
		fail(c, http.StatusInternalServerError, "Webhook could not be processed")
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}
