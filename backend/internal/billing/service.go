package billing

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"solvanta/backend/internal/domain"
	"solvanta/backend/internal/payments"
	"solvanta/backend/internal/store"
)

// Errors surfaced to the HTTP layer.
var (
	ErrNotConfigured    = errors.New("billing: Paystack is not configured")
	ErrBadSignature     = errors.New("billing: invalid webhook signature")
	ErrIntentNotFound   = errors.New("billing: payment reference not found")
	ErrAmountMismatch   = errors.New("billing: paid amount does not match the expected amount")
	ErrCurrencyMismatch = errors.New("billing: paid currency does not match the expected currency")
	ErrPaymentFailed    = errors.New("billing: payment was not successful")
	ErrNotPurchasable   = errors.New("billing: this pack is not available to this workspace")
	ErrForbidden        = errors.New("billing: not permitted")
)

// Notifier delivers an in-app notification. The HTTP server wires this to the
// tenant's notification store; tests may leave it nil.
type Notifier func(tenantID, userID, title, body string)

// BillableStudents returns the server-counted student count for a tenant. It is
// used by renewals; a missing tenant counts as zero.
type BillableStudents func(tenantID string) int

// Service is the billing use case layer. All amounts are computed here from the
// catalogue and server-counted numbers, never from a request body.
type Service struct {
	store    Store
	platform store.Platform
	paystack *payments.PaystackClient
	notify   Notifier
	students BillableStudents
	now      func() time.Time
}

// NewService builds the billing service. platform holds plans, subscriptions
// and settings; store holds the ledger, intents, invoices and reviews.
func NewService(st Store, platform store.Platform, ps *payments.PaystackClient) *Service {
	return &Service{store: st, platform: platform, paystack: ps, now: time.Now}
}

// SetNotifier installs the notification sink.
func (s *Service) SetNotifier(n Notifier) { s.notify = n }

// SetBillableStudents installs the per-tenant student counter used by renewals.
func (s *Service) SetBillableStudents(f BillableStudents) { s.students = f }

// SetClock overrides time in tests.
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// Store exposes the billing store for read-only admin handlers.
func (s *Service) Store() Store { return s.store }

// Paystack exposes the configured client (nil-safe methods).
func (s *Service) Paystack() *payments.PaystackClient { return s.paystack }

// Settings returns the current platform settings.
func (s *Service) Settings() domain.PlatformSettings { return s.platform.Settings() }

// Enforced reports whether limits, charges and credit deductions apply now.
func (s *Service) Enforced() bool {
	return s.platform.Settings().Enforced(s.today())
}

func (s *Service) today() string { return s.now().Format("2006-01-02") }
func (s *Service) stamp() string { return s.now().Format("2006-01-02 15:04") }

func (s *Service) ref(prefix string) string {
	return prefix + "-" + strings.ReplaceAll(NewID(""), "_", "-")
}

// WalletSummary returns both wallets, including zero balances, so the client
// can render the credit cards before the first purchase.
func (s *Service) WalletSummary(tenantID string) WalletSummary {
	byType := map[string]Wallet{}
	for _, w := range s.store.Wallets(tenantID) {
		byType[w.CreditType] = w
	}
	out := WalletSummary{TenantID: tenantID}
	threshold := s.platform.Settings().LowCreditThreshold
	if threshold <= 0 {
		threshold = 5
	}
	for _, t := range domain.CreditTypes {
		w, ok := byType[t]
		if !ok {
			w = Wallet{TenantID: tenantID, CreditType: t}
		}
		out.Wallets = append(out.Wallets, w)
		if w.Available <= threshold {
			out.Low = true
		}
	}
	return out
}

// Packs lists the top-up catalogue for a workspace kind.
func (s *Service) Packs(kind string) []TopupPack {
	var out []TopupPack
	for _, p := range s.store.TopupPacks() {
		if PackAppliesTo(p, kind) {
			out = append(out, p)
		}
	}
	return out
}

// Audit writes one append-only billing audit row.
func (s *Service) Audit(a BillingAudit) {
	if a.CreatedAt == "" {
		a.CreatedAt = s.stamp()
	}
	if a.Currency == "" {
		a.Currency = "GHS"
	}
	_ = s.store.SaveAudit(a)
}

func (s *Service) notifyUser(tenantID, userID, title, body string) {
	if s.notify != nil {
		s.notify(tenantID, userID, title, body)
	}
}

// --- Checkout ---------------------------------------------------------------

// CheckoutRequest starts a plan purchase or a credit top-up.
type CheckoutRequest struct {
	TenantID         string
	UserID           string
	UserEmail        string
	Kind             string // independent | school
	PlanID           string
	BillingCycle     string
	TopupPackID      string
	BillableStudents int
	// Upgrade marks an immediate plan upgrade, which is prorated.
	Upgrade bool
}

// CheckoutResult is either a redirect to Paystack or an immediately activated
// purchase (free plan, or a dev server with no Paystack key).
type CheckoutResult struct {
	Reference        string               `json:"reference"`
	AuthorizationURL string               `json:"authorizationUrl,omitempty"`
	AccessCode       string               `json:"accessCode,omitempty"`
	AmountPesewas    int                  `json:"amountPesewas"`
	Currency         string               `json:"currency"`
	Activated        bool                 `json:"activated"`
	Purpose          string               `json:"purpose"`
	Subscription     *domain.Subscription `json:"subscription,omitempty"`
	Wallet           *WalletSummary       `json:"wallet,omitempty"`
	Credits          int                  `json:"credits,omitempty"`
}

// StartCheckout creates the server-side intent and, when money is due,
// initializes Paystack. The amount is always computed here.
func (s *Service) StartCheckout(ctx context.Context, req CheckoutRequest) (CheckoutResult, error) {
	settings := s.platform.Settings()
	if req.BillingCycle != domain.CycleTerm {
		req.BillingCycle = domain.CycleMonth
	}
	if req.TopupPackID != "" {
		return s.startTopup(ctx, req, settings)
	}
	return s.startSubscription(ctx, req, settings)
}

func (s *Service) startSubscription(ctx context.Context, req CheckoutRequest, settings domain.PlatformSettings) (CheckoutResult, error) {
	plan, ok := s.platform.PlanByID(req.PlanID)
	if !ok || !plan.Active || plan.Kind != domain.PlanKindIndependent {
		return CheckoutResult{}, fmt.Errorf("billing: choose an active independent plan")
	}
	students := req.BillableStudents
	if students < 0 {
		students = 0
	}
	amount := SubscriptionAmount(plan, req.BillingCycle, students)

	// An immediate upgrade charges only the unused-value difference. A
	// downgrade is scheduled for the period end by the handler.
	if req.Upgrade {
		if current, ok := s.platform.Subscription(req.TenantID); ok {
			if currentPlan, ok := s.platform.PlanByID(current.PlanID); ok && current.PeriodEnd != "" {
				remaining := DaysBetween(s.today(), current.PeriodEnd)
				currentValue := ProratedAmount(
					SubscriptionAmount(currentPlan, current.BillingCycle, students),
					remaining, CycleDays(current.BillingCycle))
				amount -= currentValue
				if amount < 0 {
					amount = 0
				}
			}
		}
	}

	// Testing mode, a free plan, or a zero bill activates without a charge.
	if !settings.Enforced(s.today()) || plan.IsFreeTier || amount <= 0 {
		sub, err := s.activateSubscription(req.TenantID, req.UserID, plan, req.BillingCycle, students, "", nil)
		if err != nil {
			return CheckoutResult{}, err
		}
		// In testing mode a paid plan is a preview, not a paid subscription:
		// keep the status honest so the UI shows "testing" and no renewal is
		// attempted if enforcement is later switched on for this tenant.
		if !settings.Enforced(s.today()) && !plan.IsFreeTier {
			sub.Status = domain.SubTesting
			sub.NextPaymentDate = ""
			sub.Source = "testing"
			sub.UpdatedAt = s.stamp()
			_ = s.platform.SaveSubscription(sub)
		}
		return CheckoutResult{
			Reference: s.ref("SUB"), AmountPesewas: 0, Currency: plan.Currency,
			Activated: true, Purpose: PurposeSubscription, Subscription: &sub,
		}, nil
	}

	intent := PaymentIntent{
		Reference: s.ref("SUB"), TenantID: req.TenantID, UserID: req.UserID,
		Purpose: PurposeSubscription, ExpectedAmountPesewas: amount,
		Currency: firstNonEmpty(plan.Currency, "GHS"), Status: IntentPending,
		PlanID: plan.ID, BillingCycle: req.BillingCycle,
		Metadata: map[string]string{
			"planName": plan.Name, "students": fmt.Sprint(students),
			"cycle": req.BillingCycle, "kind": req.Kind,
		},
		ExpiresAt: s.now().Add(2 * time.Hour).Format("2006-01-02 15:04"),
	}
	if err := s.store.SaveIntent(intent); err != nil {
		return CheckoutResult{}, err
	}
	if !s.paystack.Configured() {
		_ = s.store.SaveIntent(markIntent(intent, IntentFailed))
		return CheckoutResult{}, ErrNotConfigured
	}
	init, err := s.paystack.Initialize(ctx, payments.InitializeRequest{
		Email: req.UserEmail, Amount: amount, Currency: intent.Currency,
		Reference: intent.Reference, Metadata: map[string]string{
			"tenantId": req.TenantID, "purpose": PurposeSubscription,
			"planId": plan.ID, "cycle": req.BillingCycle,
		},
	})
	if err != nil {
		_ = s.store.SaveIntent(markIntent(intent, IntentFailed))
		return CheckoutResult{}, err
	}
	intent.PaystackAccessCode = init.AccessCode
	intent.PaystackAuthorizationURL = init.AuthorizationURL
	intent.Status = IntentProcessing
	_ = s.store.SaveIntent(intent)
	s.Audit(BillingAudit{
		ActorUserID: req.UserID, Action: "checkout.subscription",
		TargetType: "plan", TargetID: plan.ID, TenantID: req.TenantID,
		Detail:        fmt.Sprintf("Started %s checkout for %s (%d pesewas)", plan.Name, req.BillingCycle, amount),
		AmountPesewas: amount, Currency: intent.Currency,
	})
	return CheckoutResult{
		Reference: intent.Reference, AuthorizationURL: init.AuthorizationURL,
		AccessCode: init.AccessCode, AmountPesewas: amount, Currency: intent.Currency,
		Purpose: PurposeSubscription,
	}, nil
}

func (s *Service) startTopup(ctx context.Context, req CheckoutRequest, settings domain.PlatformSettings) (CheckoutResult, error) {
	pack, ok := s.store.TopupPackByID(req.TopupPackID)
	if !ok || !PackAppliesTo(pack, req.Kind) {
		return CheckoutResult{}, ErrNotPurchasable
	}
	if req.Kind == domain.PlanKindSchool && !settings.SchoolTopupEnabled {
		return CheckoutResult{}, fmt.Errorf("billing: school top-ups are currently disabled")
	}
	amount := pack.PricePesewas
	if amount <= 0 {
		return CheckoutResult{}, fmt.Errorf("billing: this pack has no price")
	}

	// A dev server with no Paystack key grants the pack for free so the
	// credit flow can be exercised. Production must have a key.
	if !s.paystack.Configured() {
		if settings.Enforced(s.today()) {
			return CheckoutResult{}, ErrNotConfigured
		}
		ref := s.ref("TOP")
		if _, err := s.GrantCredits(req.TenantID, pack.CreditType, pack.Credits,
			"dev_topup", ref, req.UserID); err != nil {
			return CheckoutResult{}, err
		}
		summary := s.WalletSummary(req.TenantID)
		return CheckoutResult{
			Reference: ref, AmountPesewas: 0, Currency: pack.Currency,
			Activated: true, Purpose: PurposeTopup, Wallet: &summary, Credits: pack.Credits,
		}, nil
	}

	intent := PaymentIntent{
		Reference: s.ref("TOP"), TenantID: req.TenantID, UserID: req.UserID,
		Purpose: PurposeTopup, ExpectedAmountPesewas: amount,
		Currency: firstNonEmpty(pack.Currency, "GHS"), Status: IntentPending,
		TopupPackID: pack.ID, CreditType: pack.CreditType, Credits: pack.Credits,
		Metadata:  map[string]string{"packName": pack.Name, "kind": req.Kind},
		ExpiresAt: s.now().Add(2 * time.Hour).Format("2006-01-02 15:04"),
	}
	if err := s.store.SaveIntent(intent); err != nil {
		return CheckoutResult{}, err
	}
	init, err := s.paystack.Initialize(ctx, payments.InitializeRequest{
		Email: req.UserEmail, Amount: amount, Currency: intent.Currency,
		Reference: intent.Reference, Metadata: map[string]string{
			"tenantId": req.TenantID, "purpose": PurposeTopup, "packId": pack.ID,
		},
	})
	if err != nil {
		_ = s.store.SaveIntent(markIntent(intent, IntentFailed))
		return CheckoutResult{}, err
	}
	intent.PaystackAccessCode = init.AccessCode
	intent.PaystackAuthorizationURL = init.AuthorizationURL
	intent.Status = IntentProcessing
	_ = s.store.SaveIntent(intent)
	s.Audit(BillingAudit{
		ActorUserID: req.UserID, Action: "checkout.topup",
		TargetType: "topup_pack", TargetID: pack.ID, TenantID: req.TenantID,
		Detail: fmt.Sprintf("Started %s top-up (%d %s credits, %d pesewas)",
			pack.Name, pack.Credits, pack.CreditType, amount),
		AmountPesewas: amount, Currency: intent.Currency,
	})
	return CheckoutResult{
		Reference: intent.Reference, AuthorizationURL: init.AuthorizationURL,
		AccessCode: init.AccessCode, AmountPesewas: amount, Currency: intent.Currency,
		Purpose: PurposeTopup, Credits: pack.Credits,
	}, nil
}

// --- Fulfilment -------------------------------------------------------------

// VerifyAndFulfill checks a reference with Paystack and fulfils it. It is the
// client's fallback when the webhook is delayed: calling it twice is safe.
func (s *Service) VerifyAndFulfill(ctx context.Context, reference string) (PaymentIntent, error) {
	intent, ok := s.store.IntentByReference(reference)
	if !ok {
		return PaymentIntent{}, ErrIntentNotFound
	}
	if intent.Status == IntentSucceeded {
		return intent, nil
	}
	if !s.paystack.Configured() {
		return PaymentIntent{}, ErrNotConfigured
	}
	tx, err := s.paystack.Verify(ctx, reference)
	if err != nil {
		return PaymentIntent{}, err
	}
	if err := s.fulfil(intent, tx, "", ""); err != nil {
		return PaymentIntent{}, err
	}
	updated, _ := s.store.IntentByReference(reference)
	return updated, nil
}

// HandleWebhook verifies the signature, deduplicates the event and fulfils a
// successful charge. The raw body is signed by Paystack; it is never trusted
// before this check.
func (s *Service) HandleWebhook(ctx context.Context, raw []byte, signature, ip string) error {
	if !s.paystack.VerifyWebhook(raw, signature) {
		return ErrBadSignature
	}
	var payload struct {
		Event string          `json:"event"`
		Data  json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return fmt.Errorf("billing: invalid webhook body")
	}
	sum := sha256.Sum256(raw)
	eventID := "paystack-" + hex.EncodeToString(sum[:])
	// Paystack does not send an id, so the body hash is the idempotency key:
	// an identical retry is ignored, while a genuinely new event hashes
	// differently.
	if existing, ok := s.store.WebhookEventByEventID("paystack", eventID); ok {
		if existing.Status == WebhookProcessed || existing.Status == WebhookIgnored {
			return nil
		}
	}
	ev := WebhookEvent{
		ID: NewID("WHE"), Provider: "paystack", EventID: eventID,
		EventType: payload.Event, PayloadHash: hex.EncodeToString(sum[:]),
		Status: WebhookReceived, IP: ip, ReceivedAt: s.stamp(),
	}
	_ = s.store.SaveWebhookEvent(ev)

	var tx payments.Transaction
	if len(payload.Data) > 0 {
		_ = json.Unmarshal(payload.Data, &tx)
	}
	ev.Reference = tx.Reference

	var err error
	switch payload.Event {
	case "charge.success":
		var intent PaymentIntent
		var ok bool
		if intent, ok = s.store.IntentByReference(tx.Reference); !ok {
			// A charge we did not start (manual dashboard charge or another
			// product) is recorded and ignored, never credited.
			ev.Status = WebhookIgnored
			ev.Error = "no matching payment intent"
			_ = s.store.SaveWebhookEvent(ev)
			return nil
		}
		err = s.fulfil(intent, tx, eventID, ip)
	case "charge.failed":
		if intent, ok := s.store.IntentByReference(tx.Reference); ok {
			_ = s.store.SaveIntent(markIntent(intent, IntentFailed))
			s.Audit(BillingAudit{
				Action: "payment.failed", TargetType: "payment_intent",
				TargetID: intent.Reference, TenantID: intent.TenantID,
				Detail:        "Paystack reported a failed charge: " + tx.GatewayResponse,
				AmountPesewas: intent.ExpectedAmountPesewas, Currency: intent.Currency,
			})
		}
	case "refund.processed", "refund.pending", "charge.dispute.create":
		err = s.handleRefundEvent(payload.Event, tx)
	default:
		ev.Status = WebhookIgnored
	}
	if err != nil {
		ev.Status = WebhookFailed
		ev.Error = err.Error()
		_ = s.store.SaveWebhookEvent(ev)
		return err
	}
	if ev.Status == WebhookReceived {
		ev.Status = WebhookProcessed
	}
	ev.ProcessedAt = s.stamp()
	_ = s.store.SaveWebhookEvent(ev)
	return nil
}

func (s *Service) fulfil(intent PaymentIntent, tx payments.Transaction, eventID, ip string) error {
	if strings.ToLower(tx.Status) != "success" {
		return fmt.Errorf("%w: status %s", ErrPaymentFailed, tx.Status)
	}
	if tx.Amount != intent.ExpectedAmountPesewas {
		// Never credit an underpayment. An overpayment is also refused for
		// manual review; the reconciliation flag records it.
		_ = s.store.SaveReconciliationFlag(ReconciliationFlag{
			ID: NewID("RCF"), Kind: "amount_mismatch", Reference: intent.Reference,
			ProviderReference: tx.Reference, ExpectedAmount: intent.ExpectedAmountPesewas,
			ActualAmount: tx.Amount,
			Detail:       fmt.Sprintf("Paystack collected %d, intent expected %d", tx.Amount, intent.ExpectedAmountPesewas),
		})
		return fmt.Errorf("%w: paid %d, expected %d", ErrAmountMismatch, tx.Amount, intent.ExpectedAmountPesewas)
	}
	if !strings.EqualFold(tx.Currency, intent.Currency) {
		return fmt.Errorf("%w: paid %s, expected %s", ErrCurrencyMismatch, tx.Currency, intent.Currency)
	}

	paidAt := tx.PaidAt
	if paidAt == "" {
		paidAt = s.stamp()
	} else if t, err := time.Parse(time.RFC3339, paidAt); err == nil {
		paidAt = t.Format("2006-01-02 15:04")
	}
	record := PaymentTransaction{
		ID: NewID("PAY"), Reference: intent.Reference, Provider: "paystack",
		ProviderReference: tx.Reference, EventID: eventID, TenantID: intent.TenantID,
		UserID: intent.UserID, Purpose: intent.Purpose, AmountPesewas: tx.Amount,
		FeesPesewas: tx.Fees, Currency: tx.Currency, Status: TxSuccess,
		Channel: tx.Channel, GatewayResponse: tx.GatewayResponse, PaidAt: paidAt,
		AuthorizationCode: tx.Authorization.AuthorizationCode, Last4: tx.Authorization.Last4,
		CardBrand: tx.Authorization.Brand, Bank: tx.Authorization.Bank,
		CustomerCode: tx.Customer.CustomerCode, Raw: map[string]any{"id": tx.ID},
		CreatedAt: s.stamp(),
	}
	created, err := s.store.SaveTransaction(record)
	if err != nil {
		return err
	}

	intent.Status = IntentSucceeded
	intent.PaystackAccessCode = ""
	intent.PaystackAuthorizationURL = ""
	_ = s.store.SaveIntent(intent)

	// The transaction is immutable; a duplicate delivery still re-runs the
	// idempotent fulfilment (grants use deterministic keys) so a crash between
	// the insert and the grant cannot lose credits.
	_ = created
	switch intent.Purpose {
	case PurposeSubscription:
		plan, ok := s.platform.PlanByID(intent.PlanID)
		if !ok {
			return fmt.Errorf("billing: paid plan %s no longer exists", intent.PlanID)
		}
		students := 0
		if intent.Metadata != nil {
			fmt.Sscanf(intent.Metadata["students"], "%d", &students)
		}
		if _, err := s.activateSubscription(intent.TenantID, intent.UserID, plan,
			intent.BillingCycle, students, intent.Reference, &record); err != nil {
			return err
		}
	case PurposeTopup, PurposeExpertReview:
		if intent.Credits > 0 && intent.CreditType != "" {
			if _, err := s.GrantCredits(intent.TenantID, intent.CreditType, intent.Credits,
				"purchase", intent.Reference, intent.UserID); err != nil {
				return err
			}
		}
	}
	s.Audit(BillingAudit{
		ActorUserID: intent.UserID, Action: "payment.succeeded",
		TargetType: "payment_intent", TargetID: intent.Reference,
		TenantID: intent.TenantID, IP: ip,
		Detail:        fmt.Sprintf("%s payment of %d %s", intent.Purpose, tx.Amount, tx.Currency),
		AmountPesewas: tx.Amount, Currency: tx.Currency,
		Metadata: map[string]string{"providerReference": tx.Reference},
	})
	s.notifyUser(intent.TenantID, intent.UserID, "Payment received",
		fmt.Sprintf("We received your %s payment of %s. Your account has been updated.",
			intent.Purpose, formatMoney(tx.Amount, tx.Currency)))
	return nil
}

// activateSubscription writes the subscription, grants the plan's included
// credits and records the invoice. It is idempotent: the grant key and invoice
// number are deterministic.
func (s *Service) activateSubscription(tenantID, userID string, plan domain.Plan,
	cycle string, students int, paymentReference string, tx *PaymentTransaction) (domain.Subscription, error) {

	if cycle != domain.CycleTerm {
		cycle = domain.CycleMonth
	}
	start := s.today()
	sub := domain.Subscription{
		TenantID: tenantID, PlanID: plan.ID, BillingCycle: cycle,
		PeriodStart: start, PeriodEnd: AddCycle(start, cycle),
		Status: domain.SubActive, UserID: userID,
		Source: "paystack", NextPaymentDate: AddCycle(start, cycle),
		CreatedAt: s.stamp(), UpdatedAt: s.stamp(),
	}
	if plan.IsFreeTier {
		sub.Status = domain.SubFree
		sub.Source = "seed"
		sub.NextPaymentDate = ""
	}
	if paymentReference != "" {
		sub.LastPaymentAt = s.stamp()
		sub.LastPaymentReference = paymentReference
	}
	if tx != nil {
		sub.PaystackCustomerCode = tx.CustomerCode
		sub.PaystackAuthorizationCode = tx.AuthorizationCode
	}
	// Preserve a scheduled downgrade: it applies at the next renewal, so the
	// current period keeps the plan the school paid for.
	if existing, ok := s.platform.Subscription(tenantID); ok {
		if pending := pendingPlan(existing.Notes); pending != "" && pending != plan.ID {
			sub.Notes = existing.Notes
		}
		if existing.CancelAtPeriodEnd {
			sub.CancelAtPeriodEnd = true
		}
	}
	if err := s.platform.SaveSubscription(sub); err != nil {
		return domain.Subscription{}, err
	}

	// Included credits are a grant, not a reset: unused credits carry forward.
	ref := firstNonEmpty(paymentReference, "activation-"+tenantID+"-"+start)
	if plan.AICreditsIncluded > 0 {
		if _, err := s.GrantCredits(tenantID, CreditAIMarking, plan.AICreditsIncluded,
			"plan_included", ref, userID); err != nil {
			return domain.Subscription{}, err
		}
	}
	if plan.ExpertReviewCreditsIncluded > 0 {
		if _, err := s.GrantCredits(tenantID, CreditExpertReview, plan.ExpertReviewCreditsIncluded,
			"plan_included", ref, userID); err != nil {
			return domain.Subscription{}, err
		}
	}

	amount := SubscriptionAmount(plan, cycle, students)
	status := InvoiceOpen
	paid := 0
	paidAt := ""
	if tx != nil {
		status = InvoicePaid
		paid = amount
		paidAt = s.stamp()
	}
	inv := Invoice{
		ID: NewID("INV"), Number: InvoiceNumber(tenantID, start),
		TenantID: tenantID, UserID: userID, SubscriptionID: tenantID,
		Purpose: PurposeSubscription, Status: status,
		AmountDuePesewas: amount, AmountPaidPesewas: paid, Currency: plan.Currency,
		PeriodStart: start, PeriodEnd: sub.PeriodEnd, DueDate: start,
		PaymentReference: paymentReference, PaidAt: paidAt,
		CreatedAt: s.stamp(), UpdatedAt: s.stamp(),
		Lines: []InvoiceLine{{
			ID: NewID("INL"), Description: plan.Name + " (" + cycle + ")",
			Quantity: students, UnitAmountPesewas: plan.PricePerStudent(cycle),
			AmountPesewas: amount,
		}},
	}
	_ = s.store.SaveInvoice(inv)
	return sub, nil
}

// ActivateManualSubscription is the sales-led path: the super admin assigns a
// school plan after the contract is signed. No money moves through Paystack
// here; the invoice is left open for the operator to settle offline. Included
// credits are granted immediately, exactly as a paid activation would.
func (s *Service) ActivateManualSubscription(tenantID, planID, cycle, status, userID, actor string) (domain.Subscription, error) {
	plan, ok := s.platform.PlanByID(planID)
	if !ok || !plan.Active {
		return domain.Subscription{}, fmt.Errorf("billing: choose an active plan")
	}
	if cycle != domain.CycleTerm {
		cycle = domain.CycleMonth
	}
	switch status {
	case "", domain.SubActive, domain.SubPastDue, domain.SubTesting, domain.SubFree, domain.SubCancelled:
	default:
		return domain.Subscription{}, fmt.Errorf("billing: unknown subscription status %q", status)
	}
	if status == "" {
		status = domain.SubActive
	}
	start := s.today()
	sub := domain.Subscription{
		TenantID: tenantID, PlanID: plan.ID, BillingCycle: cycle,
		PeriodStart: start, PeriodEnd: AddCycle(start, cycle),
		Status: status, UserID: userID, Source: "manual",
		NextPaymentDate: AddCycle(start, cycle),
		CreatedAt:       s.stamp(), UpdatedAt: s.stamp(),
	}
	if plan.IsFreeTier || status == domain.SubFree {
		sub.Status = domain.SubFree
		sub.NextPaymentDate = ""
	}
	// Keep the existing payment authorization so a school that has paid by
	// card before can be renewed, and preserve a scheduled downgrade.
	if existing, ok := s.platform.Subscription(tenantID); ok {
		sub.PaystackCustomerCode = existing.PaystackCustomerCode
		sub.PaystackAuthorizationCode = existing.PaystackAuthorizationCode
		sub.PaystackEmailToken = existing.PaystackEmailToken
		sub.PayerEmail = existing.PayerEmail
		sub.PaystackPlanCode = existing.PaystackPlanCode
		sub.CancelAtPeriodEnd = existing.CancelAtPeriodEnd
	}
	if err := s.platform.SaveSubscription(sub); err != nil {
		return domain.Subscription{}, err
	}
	ref := "manual-" + tenantID + "-" + start + "-" + plan.ID
	if plan.AICreditsIncluded > 0 {
		if _, err := s.GrantCredits(tenantID, CreditAIMarking, plan.AICreditsIncluded,
			"plan_included", ref, actor); err != nil {
			return domain.Subscription{}, err
		}
	}
	if plan.ExpertReviewCreditsIncluded > 0 {
		if _, err := s.GrantCredits(tenantID, CreditExpertReview, plan.ExpertReviewCreditsIncluded,
			"plan_included", ref, actor); err != nil {
			return domain.Subscription{}, err
		}
	}
	amount := SubscriptionAmount(plan, cycle, s.studentCount(tenantID))
	_ = s.store.SaveInvoice(Invoice{
		ID: NewID("INV"), Number: InvoiceNumber(tenantID, start),
		TenantID: tenantID, UserID: userID, SubscriptionID: tenantID,
		Purpose: PurposeSubscription, Status: InvoiceOpen,
		AmountDuePesewas: amount, Currency: plan.Currency,
		PeriodStart: start, PeriodEnd: sub.PeriodEnd, DueDate: start,
		CreatedAt: s.stamp(), UpdatedAt: s.stamp(),
		Lines: []InvoiceLine{{
			ID: NewID("INL"), Description: plan.Name + " (" + cycle + ")",
			Quantity: s.studentCount(tenantID), UnitAmountPesewas: plan.PricePerStudent(cycle),
			AmountPesewas: amount,
		}},
	})
	s.Audit(BillingAudit{
		ActorUserID: actor, Action: "subscription.manual_activation",
		TargetType: "subscription", TargetID: tenantID, TenantID: tenantID,
		Detail: "Activated " + plan.Name + " (" + cycle + ") manually",
	})
	s.notifyUser(tenantID, userID, "Subscription activated",
		"Your school is now on "+plan.Name+" ("+cycle+").")
	return sub, nil
}

// CancelSubscription stops a subscription immediately. Used when an
// independent teacher joins a school: the school's plan replaces the personal
// one, so the teacher must not keep being charged.
func (s *Service) CancelSubscription(tenantID, actor, reason string) error {
	sub, ok := s.platform.Subscription(tenantID)
	if !ok {
		return nil
	}
	switch sub.Status {
	case domain.SubCancelled:
		return nil
	}
	sub.Status = domain.SubCancelled
	sub.CancelAtPeriodEnd = false
	sub.NextPaymentDate = ""
	sub.UpdatedAt = s.stamp()
	if err := s.platform.SaveSubscription(sub); err != nil {
		return err
	}
	s.Audit(BillingAudit{
		ActorUserID: actor, Action: "subscription.cancelled",
		TargetType: "subscription", TargetID: tenantID, TenantID: tenantID,
		Reason: reason, Detail: "Subscription cancelled",
	})
	s.notifyUser(tenantID, sub.UserID, "Subscription cancelled", reason)
	return nil
}

func (s *Service) studentCount(tenantID string) int {
	if s.students == nil {
		return 0
	}
	return s.students(tenantID)
}

// ScheduleDowngrade records a plan change for the end of the paid period.
func (s *Service) ScheduleDowngrade(tenantID, planID string) (domain.Subscription, error) {
	sub, ok := s.platform.Subscription(tenantID)
	if !ok {
		return domain.Subscription{}, fmt.Errorf("billing: no subscription to change")
	}
	sub.Notes = setPendingPlan(sub.Notes, planID)
	sub.UpdatedAt = s.stamp()
	if err := s.platform.SaveSubscription(sub); err != nil {
		return domain.Subscription{}, err
	}
	s.Audit(BillingAudit{
		Action: "subscription.downgrade_scheduled", TargetType: "subscription",
		TargetID: tenantID, TenantID: tenantID,
		Detail: "Plan " + planID + " will apply at the end of the current period",
	})
	return sub, nil
}

func pendingPlan(notes string) string {
	for _, part := range strings.Fields(notes) {
		if strings.HasPrefix(part, "pending_plan=") {
			return strings.TrimPrefix(part, "pending_plan=")
		}
	}
	return ""
}

func setPendingPlan(notes, planID string) string {
	var kept []string
	for _, part := range strings.Fields(notes) {
		if !strings.HasPrefix(part, "pending_plan=") {
			kept = append(kept, part)
		}
	}
	if planID != "" {
		kept = append(kept, "pending_plan="+planID)
	}
	return strings.Join(kept, " ")
}

// --- Refunds and chargebacks ------------------------------------------------

func (s *Service) handleRefundEvent(event string, tx payments.Transaction) error {
	payment, ok := s.store.TransactionByReference(tx.Reference)
	if !ok {
		// A refund for a charge we never fulfilled is flagged, not credited.
		_ = s.store.SaveReconciliationFlag(ReconciliationFlag{
			ID: NewID("RCF"), Kind: "refund_unknown_payment", Reference: tx.Reference,
			ProviderReference: tx.Reference, ActualAmount: tx.Amount,
			Detail: "Paystack refund/dispute for a transaction not in the local ledger",
		})
		return nil
	}
	status := "processed"
	if event == "charge.dispute.create" {
		status = "pending"
	}
	refund := Refund{
		ID: NewID("REF"), PaymentID: payment.ID, TenantID: payment.TenantID,
		ProviderRefundID: fmt.Sprintf("%s-%d", event, tx.ID),
		AmountPesewas:    tx.Amount, Currency: tx.Currency, Status: status,
		Reason: event, CreatedAt: s.stamp(),
	}
	if status == "processed" {
		refund.ProcessedAt = s.stamp()
	}
	_ = s.store.SaveRefund(refund)
	// Claw back purchased credits only for a completed refund. A dispute is
	// flagged for the operator first; credits are not silently removed while
	// the bank is still investigating.
	if status == "processed" {
		_ = s.reversePurchase(payment)
	}
	s.Audit(BillingAudit{
		Action: "payment." + event, TargetType: "payment", TargetID: payment.ID,
		TenantID: payment.TenantID, Detail: "Refund of " + formatMoney(tx.Amount, tx.Currency),
		AmountPesewas: tx.Amount, Currency: tx.Currency,
	})
	return nil
}

func (s *Service) reversePurchase(payment PaymentTransaction) error {
	// A refunded top-up removes the credits it bought, down to zero. If they
	// were already spent the wallet is left at zero and the shortfall is
	// flagged for the operator rather than driving a negative balance.
	intent, ok := s.store.IntentByReference(payment.Reference)
	if !ok || intent.Purpose != PurposeTopup || intent.Credits <= 0 {
		return nil
	}
	wallet, ok := s.store.Wallet(payment.TenantID, intent.CreditType)
	if !ok {
		return nil
	}
	deduct := intent.Credits
	if wallet.Available < deduct {
		deduct = wallet.Available
	}
	if deduct <= 0 {
		return nil
	}
	_, err := s.store.ApplyEntry(payment.TenantID, intent.CreditType, LedgerEntry{
		EntryType: EntryAdjustment, DeltaAvailable: -deduct,
		Reason: "refund", Reference: payment.Reference,
		IdempotencyKey: "refund:" + payment.Reference,
		ResourceType:   "payment", ResourceID: payment.ID,
	})
	return err
}

// --- helpers ---------------------------------------------------------------

func markIntent(i PaymentIntent, status string) PaymentIntent {
	i.Status = status
	i.UpdatedAt = nowString()
	return i
}

func formatMoney(pesewas int, currency string) string {
	if currency == "" {
		currency = "GHS"
	}
	return fmt.Sprintf("%s %.2f", currency, float64(pesewas)/100)
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
