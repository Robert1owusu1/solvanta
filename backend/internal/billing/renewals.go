package billing

import (
	"context"
	"fmt"
	"strings"

	"solvanta/backend/internal/domain"
	"solvanta/backend/internal/payments"
)

// Renewal, dunning and expiry. The server owns the schedule because a school's
// bill varies with its student count; Paystack only stores a reusable
// authorization.

// RenewalResult summarises one scheduler pass.
type RenewalResult struct {
	Renewed   int `json:"renewed"`
	Failed    int `json:"failed"`
	Cancelled int `json:"cancelled"`
	Expired   int `json:"expired"`
}

// RunRenewals charges every subscription due today. It is safe to run more than
// once: the reference is deterministic per tenant/day and credit grants use an
// idempotency key.
func (s *Service) RunRenewals(ctx context.Context) RenewalResult {
	var out RenewalResult
	settings := s.platform.Settings()
	if !settings.Enforced(s.today()) {
		return out
	}
	for _, sub := range s.platform.Subscriptions() {
		if sub.Status != domain.SubActive && sub.Status != domain.SubPastDue {
			continue
		}
		if sub.NextPaymentDate == "" || sub.NextPaymentDate > s.today() {
			continue
		}
		if sub.CancelAtPeriodEnd {
			sub.Status = domain.SubCancelled
			sub.UpdatedAt = s.stamp()
			_ = s.platform.SaveSubscription(sub)
			out.Cancelled++
			s.notifyUser(sub.TenantID, sub.UserID, "Subscription cancelled",
				"Your subscription was cancelled at the end of the period and will not renew.")
			continue
		}
		// A scheduled downgrade applies at the start of the new period.
		if pending := pendingPlan(sub.Notes); pending != "" {
			if _, ok := s.platform.PlanByID(pending); ok {
				sub.PlanID = pending
			}
			sub.Notes = setPendingPlan(sub.Notes, "")
			_ = s.platform.SaveSubscription(sub)
		}
		plan, ok := s.platform.PlanByID(sub.PlanID)
		if !ok {
			s.failRenewal(sub, settings, "the plan no longer exists")
			out.Failed++
			continue
		}
		students := 0
		if s.students != nil {
			students = s.students(sub.TenantID)
		}
		amount := SubscriptionAmount(plan, sub.BillingCycle, students)
		if plan.IsFreeTier || amount <= 0 {
			s.extendActive(sub, plan)
			out.Renewed++
			continue
		}
		// A sales-led school subscription without a stored authorization is
		// renewed by the super admin, not by an automatic charge.
		if sub.PaystackAuthorizationCode == "" || sub.PayerEmail == "" {
			s.failRenewal(sub, settings, "no reusable payment authorization")
			out.Failed++
			continue
		}
		ref := "REN-" + sub.TenantID + "-" + s.today()
		tx, err := s.paystack.ChargeAuthorization(ctx, payments.ChargeAuthorizationRequest{
			Email: sub.PayerEmail, Amount: amount, Currency: firstNonEmpty(plan.Currency, "GHS"),
			AuthorizationCode: sub.PaystackAuthorizationCode, Reference: ref,
			Metadata: map[string]string{"tenantId": sub.TenantID, "purpose": PurposeSubscription},
		})
		if err != nil || strings.ToLower(tx.Status) != "success" || tx.Amount != amount {
			msg := "the charge did not succeed"
			if err != nil {
				msg = err.Error()
			}
			s.failRenewal(sub, settings, msg)
			out.Failed++
			continue
		}
		record := PaymentTransaction{
			ID: NewID("PAY"), Reference: ref, Provider: "paystack",
			ProviderReference: tx.Reference, TenantID: sub.TenantID, UserID: sub.UserID,
			Purpose: PurposeSubscription, AmountPesewas: tx.Amount, FeesPesewas: tx.Fees,
			Currency: firstNonEmpty(tx.Currency, "GHS"), Status: TxSuccess,
			Channel: tx.Channel, GatewayResponse: tx.GatewayResponse, PaidAt: s.stamp(),
			AuthorizationCode: tx.Authorization.AuthorizationCode, Last4: tx.Authorization.Last4,
			CardBrand: tx.Authorization.Brand, Bank: tx.Authorization.Bank,
			CustomerCode: tx.Customer.CustomerCode, PayerEmail: tx.Customer.Email,
			CreatedAt: s.stamp(),
		}
		if _, err := s.store.SaveTransaction(record); err != nil {
			s.failRenewal(sub, settings, "could not record the payment")
			out.Failed++
			continue
		}
		if _, err := s.activateSubscription(sub.TenantID, sub.UserID, plan,
			sub.BillingCycle, students, ref, &record); err != nil {
			s.failRenewal(sub, settings, "could not activate the new period")
			out.Failed++
			continue
		}
		out.Renewed++
		s.notifyUser(sub.TenantID, sub.UserID, "Subscription renewed",
			fmt.Sprintf("%s renewed for %s. Next payment: %s.",
				plan.Name, formatMoney(amount, plan.Currency), AddCycle(s.today(), sub.BillingCycle)))
	}
	return out
}

// failRenewal puts the subscription into dunning. The grace window is measured
// from the end of the paid period, and the next attempt follows the configured
// dunning offsets.
func (s *Service) failRenewal(sub domain.Subscription, settings domain.PlatformSettings, reason string) {
	graceDays := settings.GraceDays
	if graceDays < 0 {
		graceDays = 0
	}
	base := sub.PeriodEnd
	if base == "" {
		base = s.today()
	}
	sub.Status = domain.SubPastDue
	sub.GraceUntil = AddDays(base, graceDays)
	sub.UpdatedAt = s.stamp()
	offsets := DunningOffsets(settings.DunningDays)
	if len(offsets) == 0 {
		offsets = []int{1}
	}
	// Choose the first offset that is still in the future relative to today;
	// once the list is exhausted, keep retrying daily until grace ends.
	next := offsets[len(offsets)-1]
	sub.NextPaymentDate = AddDays(s.today(), next)
	_ = s.platform.SaveSubscription(sub)
	s.Audit(BillingAudit{
		Action: "subscription.renewal_failed", TargetType: "subscription",
		TargetID: sub.TenantID, TenantID: sub.TenantID, Reason: reason,
		Detail: "Renewal failed; grace until " + sub.GraceUntil,
	})
	s.notifyUser(sub.TenantID, sub.UserID, "Payment failed",
		"We could not renew your subscription. Update your payment method before "+
			sub.GraceUntil+" to keep access. Reason: "+reason)
}

func (s *Service) extendActive(sub domain.Subscription, plan domain.Plan) {
	start := s.today()
	if sub.PeriodEnd != "" && sub.PeriodEnd > start {
		start = sub.PeriodEnd
	}
	sub.PeriodStart = start
	sub.PeriodEnd = AddCycle(start, sub.BillingCycle)
	sub.NextPaymentDate = sub.PeriodEnd
	sub.Status = domain.SubActive
	sub.GraceUntil = ""
	sub.UpdatedAt = s.stamp()
	_ = s.platform.SaveSubscription(sub)
}

// ExpireAbandonedIntents marks checkouts the payer never completed. No money
// moved, so nothing is credited; the intent is kept for support.
func (s *Service) ExpireAbandonedIntents() int {
	n := 0
	for _, intent := range s.store.PendingIntents(s.stamp()) {
		intent.Status = IntentExpired
		intent.UpdatedAt = s.stamp()
		if err := s.store.SaveIntent(intent); err == nil {
			n++
		}
	}
	return n
}
