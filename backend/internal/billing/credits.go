package billing

import (
	"fmt"
	"time"
)

// Credit wallets are per tenant and per credit type. Every movement is an
// append-only ledger row; the wallet balances are updated in the same
// transaction. Reserving is two-sided (available → reserved) so a concurrent
// request cannot spend the same credit twice.

// AvailableCredits is the spendable balance for one credit type.
func (s *Service) AvailableCredits(tenantID, creditType string) int {
	w, ok := s.store.Wallet(tenantID, creditType)
	if !ok {
		return 0
	}
	return w.Available
}

// GrantCredits adds credits (a plan allowance, a purchase or an operator
// adjustment). The idempotency key makes a retried webhook a no-op.
func (s *Service) GrantCredits(tenantID, creditType string, credits int,
	reason, reference, actorUserID string) (Wallet, error) {

	if credits <= 0 {
		return s.walletOrZero(tenantID, creditType), nil
	}
	if creditType != CreditAIMarking && creditType != CreditExpertReview {
		return Wallet{}, fmt.Errorf("billing: unknown credit type %q", creditType)
	}
	entryType := EntryGrant
	if reason == "purchase" {
		entryType = EntryPurchase
	}
	return s.store.ApplyEntry(tenantID, creditType, LedgerEntry{
		EntryType: entryType, DeltaAvailable: credits, Reason: reason,
		Reference: reference, ActorUserID: actorUserID,
		IdempotencyKey: "grant:" + creditType + ":" + reference,
		ResourceType:   "payment", ResourceID: reference,
	})
}

// ReserveCredits holds one or more credits for an operation. When enforcement
// is off it returns an "exempt" reservation without touching the wallet, so
// testing mode never blocks a teacher.
func (s *Service) ReserveCredits(tenantID, creditType string, quantity int,
	resourceType, resourceID, actorUserID string) (Reservation, error) {

	if quantity <= 0 {
		quantity = 1
	}
	if !s.Enforced() {
		return Reservation{
			ID: "exempt", TenantID: tenantID, CreditType: creditType,
			Quantity: quantity, Status: "exempt", ResourceType: resourceType,
			ResourceID: resourceID, CreatedAt: s.stamp(),
		}, nil
	}
	if creditType != CreditAIMarking && creditType != CreditExpertReview {
		return Reservation{}, fmt.Errorf("billing: unknown credit type %q", creditType)
	}
	if existing, ok := s.store.ReservationByResource(resourceType, resourceID); ok {
		if existing.Status == Reserved || existing.Status == Consumed {
			return existing, nil
		}
	}
	wallet, ok := s.store.Wallet(tenantID, creditType)
	if !ok || wallet.Available < quantity {
		return Reservation{}, ErrInsufficientCredits
	}
	ref := "res:" + resourceType + ":" + resourceID
	r := Reservation{
		ID: NewID("RES"), Reference: ref, TenantID: tenantID, CreditType: creditType,
		Quantity: quantity, Status: Reserved, ResourceType: resourceType,
		ResourceID: resourceID, CreatedAt: s.stamp(),
		ExpiresAt: s.now().Add(reserveExpiry).Format("2006-01-02 15:04"),
	}
	if err := s.store.Reserve(r, LedgerEntry{
		EntryType: EntryReserve, Reason: "reserve " + resourceType,
		Reference: ref, ActorUserID: actorUserID,
		IdempotencyKey: "reserve:" + ref,
		ResourceType:   resourceType, ResourceID: resourceID,
	}); err != nil {
		return Reservation{}, err
	}
	if saved, ok := s.store.ReservationByID(r.ID); ok {
		return saved, nil
	}
	return r, nil
}

// ConsumeReservation turns a hold into a permanent spend. It is called only
// after the work it paid for succeeded. Replaying is harmless.
func (s *Service) ConsumeReservation(reservationID, reason string) error {
	if reservationID == "" || reservationID == "exempt" {
		return nil
	}
	r, ok := s.store.ReservationByID(reservationID)
	if !ok || r.Status != Reserved {
		return nil
	}
	return s.store.Settle(reservationID, Consumed, LedgerEntry{
		EntryType: EntryConsume, Reason: reason, Reference: r.Reference,
		IdempotencyKey: "consume:" + reservationID,
		ResourceType:   r.ResourceType, ResourceID: r.ResourceID,
	})
}

// ReleaseReservation returns held credits to the wallet — a failed AI run, a
// rejected expert review, an SLA breach, or a cancellation.
func (s *Service) ReleaseReservation(reservationID, reason string) error {
	if reservationID == "" || reservationID == "exempt" {
		return nil
	}
	r, ok := s.store.ReservationByID(reservationID)
	if !ok || r.Status != Reserved {
		return nil
	}
	return s.store.Settle(reservationID, Released, LedgerEntry{
		EntryType: EntryRelease, Reason: reason, Reference: r.Reference,
		IdempotencyKey: "release:" + reservationID,
		ResourceType:   r.ResourceType, ResourceID: r.ResourceID,
	})
}

// SettleResource consumes or releases the reservation attached to a resource
// (for example a marking draft). A missing reservation means enforcement was
// off when the work started, so there is nothing to settle.
func (s *Service) SettleResource(resourceType, resourceID string, consume bool, reason string) error {
	r, ok := s.store.ReservationByResource(resourceType, resourceID)
	if !ok {
		return nil
	}
	if consume {
		return s.ConsumeReservation(r.ID, reason)
	}
	return s.ReleaseReservation(r.ID, reason)
}

// ExpireReservations releases holds whose operation never finished. It is run
// by the scheduler alongside renewals.
func (s *Service) ExpireReservations() int {
	now := s.stamp()
	n := 0
	for _, r := range s.store.Reservations("") {
		if r.Status != Reserved || r.ExpiresAt == "" || r.ExpiresAt > now {
			continue
		}
		if s.ReleaseReservation(r.ID, "reservation expired") == nil {
			n++
		}
	}
	return n
}

func (s *Service) walletOrZero(tenantID, creditType string) Wallet {
	if w, ok := s.store.Wallet(tenantID, creditType); ok {
		return w
	}
	return Wallet{TenantID: tenantID, CreditType: creditType}
}

// reserveExpiry is how long an operation may hold credits before the scheduler
// releases them.
const reserveExpiry = 24 * time.Hour
