package billing

import (
	"context"
	"fmt"
	"strings"
	"time"

	"solvanta/backend/internal/payments"
)

// Reconciliation compares the local immutable ledger with Paystack. It never
// changes a balance; a mismatch is a flag for a human to resolve.

// Reconcile checks every local transaction in the date range and reports
// mismatches. from and to are yyyy-MM-dd.
func (s *Service) Reconcile(ctx context.Context, from, to string) (ReconciliationRun, error) {
	if _, err := time.Parse("2006-01-02", from); err != nil {
		return ReconciliationRun{}, fmt.Errorf("billing: from must be yyyy-MM-dd")
	}
	if _, err := time.Parse("2006-01-02", to); err != nil {
		return ReconciliationRun{}, fmt.Errorf("billing: to must be yyyy-MM-dd")
	}
	if from > to {
		return ReconciliationRun{}, fmt.Errorf("billing: from must be before to")
	}
	run := ReconciliationRun{
		ID: NewID("REC"), FromDate: from, ToDate: to, Status: "running",
		StartedAt: s.stamp(),
	}
	_ = s.store.SaveReconciliationRun(run)
	if !s.paystack.Configured() {
		run.Status = "failed"
		run.Error = "Paystack is not configured"
		run.FinishedAt = s.stamp()
		_ = s.store.SaveReconciliationRun(run)
		return run, ErrNotConfigured
	}

	local := s.store.TransactionsBetween(from, to)
	seen := map[string]bool{}
	for _, t := range local {
		run.Checked++
		if t.Status != TxSuccess {
			continue
		}
		seen[t.ProviderReference] = true
		remote, err := s.paystack.Verify(ctx, t.ProviderReference)
		if err != nil {
			run.Mismatched++
			s.flag(run.ID, "provider_lookup_failed", t.Reference, t.ProviderReference,
				t.AmountPesewas, 0, err.Error())
			continue
		}
		if strings.ToLower(remote.Status) != "success" || remote.Amount != t.AmountPesewas ||
			!strings.EqualFold(remote.Currency, t.Currency) {
			run.Mismatched++
			s.flag(run.ID, "transaction_mismatch", t.Reference, t.ProviderReference,
				t.AmountPesewas, remote.Amount,
				fmt.Sprintf("local status=%s amount=%d %s; provider status=%s amount=%d %s",
					t.Status, t.AmountPesewas, t.Currency, remote.Status, remote.Amount, remote.Currency))
			continue
		}
		run.Matched++
	}

	// Provider-side transactions that belong to this platform but are absent
	// locally. A manual dashboard charge has no tenant metadata and is ignored.
	if err := s.flagMissingRemote(ctx, run.ID, from, to, seen); err != nil {
		run.Error = err.Error()
	}

	if run.Mismatched > 0 {
		run.Status = "mismatches"
	} else if run.Error != "" {
		run.Status = "failed"
	} else {
		run.Status = "ok"
	}
	run.FinishedAt = s.stamp()
	_ = s.store.SaveReconciliationRun(run)
	s.Audit(BillingAudit{
		Action: "billing.reconciliation", TargetType: "reconciliation_run", TargetID: run.ID,
		Detail: fmt.Sprintf("Checked %d, matched %d, mismatched %d (%s..%s)",
			run.Checked, run.Matched, run.Mismatched, from, to),
	})
	return run, nil
}

func (s *Service) flagMissingRemote(ctx context.Context, runID, from, to string, seen map[string]bool) error {
	for page := 1; page <= 10; page++ {
		txs, err := s.paystack.ListTransactions(ctx, from, to, page)
		if err != nil {
			return err
		}
		for _, t := range txs {
			if seen[t.Reference] {
				continue
			}
			tenant, _ := t.Metadata["tenantId"].(string)
			if tenant == "" {
				continue // not a platform charge
			}
			seen[t.Reference] = true
			s.flag(runID, "missing_local_transaction", t.Reference, t.Reference,
				0, t.Amount, "Paystack has a successful platform charge with no local record")
		}
		if len(txs) < 100 {
			break
		}
	}
	return nil
}

func (s *Service) flag(runID, kind, reference, providerRef string, expected, actual int, detail string) {
	_ = s.store.SaveReconciliationFlag(ReconciliationFlag{
		ID: NewID("RCF"), RunID: runID, Kind: kind, Reference: reference,
		ProviderReference: providerRef, ExpectedAmount: expected,
		ActualAmount: actual, Detail: detail, CreatedAt: s.stamp(),
	})
}

// ReconcileYesterday is the scheduler's daily entry point.
func (s *Service) ReconcileYesterday(ctx context.Context) (ReconciliationRun, error) {
	day := s.now().AddDate(0, 0, -1).Format("2006-01-02")
	return s.Reconcile(ctx, day, day)
}

// PaystackRefund refunds a transaction and records the local refund row.
func (s *Service) PaystackRefund(ctx context.Context, reference, actor, reason string, amount int) (Refund, error) {
	payment, ok := s.store.TransactionByReference(reference)
	if !ok {
		return Refund{}, ErrNotFound
	}
	if amount <= 0 || amount > payment.AmountPesewas {
		amount = payment.AmountPesewas
	}
	res, err := s.paystack.Refund(ctx, payments.RefundRequest{
		Reference: payment.ProviderReference, Amount: amount, Reason: reason,
	})
	if err != nil {
		return Refund{}, err
	}
	refund := Refund{
		ID: NewID("REF"), PaymentID: payment.ID, TenantID: payment.TenantID,
		ProviderRefundID: fmt.Sprint(res.ID), AmountPesewas: amount,
		Currency: payment.Currency, Status: "pending", Reason: reason,
		RequestedBy: actor, PaystackStatus: res.Status, CreatedAt: s.stamp(),
	}
	if err := s.store.SaveRefund(refund); err != nil {
		return Refund{}, err
	}
	s.Audit(BillingAudit{
		ActorUserID: actor, Action: "payment.refund_requested",
		TargetType: "payment", TargetID: payment.ID, TenantID: payment.TenantID,
		Reason: reason, AmountPesewas: amount, Currency: payment.Currency,
		Detail: "Refund requested through Paystack",
	})
	return refund, nil
}
