package billing

import (
	"context"
	"log"
	"time"
)

// MaintenanceResult summarises one scheduler tick.
type MaintenanceResult struct {
	Renewed             int `json:"renewed"`
	RenewalFailures     int `json:"renewalFailures"`
	Cancelled           int `json:"cancelled"`
	Expired             int `json:"expired"`
	ReservationsExpired int `json:"reservationsExpired"`
	IntentsExpired      int `json:"intentsExpired"`
	ReviewsExpired      int `json:"reviewsExpired"`
}

// RunMaintenance performs one safe pass: renewals, dunning, abandoned
// checkout expiry, stale reservations and overdue expert reviews. Every action
// is idempotent, so a second process or a retried tick cannot double-charge.
func (s *Service) RunMaintenance(ctx context.Context) MaintenanceResult {
	out := MaintenanceResult{}
	if s.Enforced() {
		renewals := s.RunRenewals(ctx)
		out.Renewed = renewals.Renewed
		out.RenewalFailures = renewals.Failed
		out.Cancelled = renewals.Cancelled
		out.Expired = renewals.Expired
	}
	out.ReservationsExpired = s.ExpireReservations()
	out.IntentsExpired = s.ExpireAbandonedIntents()
	out.ReviewsExpired = s.ExpireOverdueReviews()
	return out
}

// StartScheduler runs maintenance every interval and reconciliation once per
// calendar day. It returns immediately; cancel ctx to stop it. The scheduler
// is optional: a single-process deployment may run it in the API server, while
// a multi-instance deployment should run it in exactly one worker (or accept
// the idempotent overlap).
func (s *Service) StartScheduler(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = time.Hour
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		lastReconcile := ""
		run := func() {
			res := s.RunMaintenance(ctx)
			if res.Renewed+res.RenewalFailures+res.Cancelled+res.Expired+
				res.ReservationsExpired+res.IntentsExpired+res.ReviewsExpired > 0 {
				log.Printf("billing: maintenance renew=%d failed=%d cancelled=%d reservations=%d intents=%d reviews=%d",
					res.Renewed, res.RenewalFailures, res.Cancelled,
					res.ReservationsExpired, res.IntentsExpired, res.ReviewsExpired)
			}
			day := s.today()
			if lastReconcile == day || !s.paystack.Configured() {
				return
			}
			lastReconcile = day
			if run, err := s.ReconcileYesterday(ctx); err != nil {
				log.Printf("billing: reconciliation failed: %v", err)
			} else {
				log.Printf("billing: reconciled %s..%s status=%s checked=%d mismatched=%d",
					run.FromDate, run.ToDate, run.Status, run.Checked, run.Mismatched)
			}
		}
		// Run once at startup so a restarted worker catches up immediately.
		run()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				run()
			}
		}
	}()
}
