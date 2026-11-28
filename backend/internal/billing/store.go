package billing

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// Store persists the platform billing tables. The PostgreSQL implementation is
// used in production; MemoryStore keeps tests and the in-memory development
// server working without a database.
type Store interface {
	// Catalogue.
	TopupPacks() []TopupPack
	TopupPackByID(id string) (TopupPack, bool)
	SaveTopupPack(p TopupPack) error
	DeleteTopupPack(id string) error

	FeaturePrices() []FeaturePrice
	SaveFeaturePrice(f FeaturePrice) error

	// Payment intents.
	SaveIntent(i PaymentIntent) error
	IntentByReference(reference string) (PaymentIntent, bool)
	PendingIntents(before string) []PaymentIntent

	// Transactions (immutable).
	SaveTransaction(t PaymentTransaction) (created bool, err error)
	TransactionByReference(reference string) (PaymentTransaction, bool)
	Transactions(tenantID string, limit int) []PaymentTransaction
	TransactionsBetween(from, to string) []PaymentTransaction

	// Invoices.
	SaveInvoice(i Invoice) error
	InvoiceByID(id string) (Invoice, bool)
	InvoiceByNumber(number string) (Invoice, bool)
	Invoices(tenantID string) []Invoice

	// Wallets and the credit ledger.
	Wallet(tenantID, creditType string) (Wallet, bool)
	Wallets(tenantID string) []Wallet
	ApplyEntry(tenantID, creditType string, e LedgerEntry) (Wallet, error)
	Reserve(r Reservation, e LedgerEntry) error
	Settle(reservationID, status string, e LedgerEntry) error
	ReservationByID(id string) (Reservation, bool)
	ReservationByResource(resourceType, resourceID string) (Reservation, bool)
	Reservations(tenantID string) []Reservation
	Ledger(tenantID string, limit int) []LedgerEntry

	// Webhook deduplication.
	SaveWebhookEvent(e WebhookEvent) error
	WebhookEventByEventID(provider, eventID string) (WebhookEvent, bool)

	// Append-only billing audit.
	SaveAudit(a BillingAudit) error
	Audits(tenantID string, limit int) []BillingAudit

	// Refunds / chargebacks.
	SaveRefund(r Refund) error
	Refunds(tenantID string) []Refund

	// Expert reviews.
	SaveExpertReview(r ExpertReview) error
	ExpertReviewByID(id string) (ExpertReview, bool)
	ExpertReviews(tenantID string) []ExpertReview
	ExpertReviewsForExpert(expertUserID string) []ExpertReview
	OverdueExpertReviews(now string) []ExpertReview

	// Reconciliation.
	SaveReconciliationRun(r ReconciliationRun) error
	ReconciliationRuns(limit int) []ReconciliationRun
	SaveReconciliationFlag(f ReconciliationFlag) error
	ReconciliationFlags(runID string) []ReconciliationFlag
}

// Errors returned by a Store.
var (
	ErrInsufficientCredits = errors.New("billing: not enough credits")
	ErrDuplicate           = errors.New("billing: duplicate")
	ErrNotFound            = errors.New("billing: not found")
)

// NewID returns a random, prefixed identifier.
func NewID(prefix string) string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		panic("billing: random: " + err.Error())
	}
	return prefix + "_" + hex.EncodeToString(b)
}

// MemoryStore is an in-memory Store for tests and the no-database dev server.
type MemoryStore struct {
	mu sync.Mutex

	packs        map[string]TopupPack
	prices       map[string]FeaturePrice
	intents      map[string]PaymentIntent
	txs          map[string]PaymentTransaction
	invoices     map[string]Invoice
	wallets      map[string]Wallet
	ledger       []LedgerEntry
	ledgerKeys   map[string]bool
	reservations map[string]Reservation
	webhooks     map[string]WebhookEvent
	audits       []BillingAudit
	refunds      map[string]Refund
	reviews      map[string]ExpertReview
	runs         map[string]ReconciliationRun
	flags        []ReconciliationFlag
}

// NewMemoryStore returns an empty catalogue and ledger.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		packs: map[string]TopupPack{}, prices: map[string]FeaturePrice{},
		intents: map[string]PaymentIntent{}, txs: map[string]PaymentTransaction{},
		invoices: map[string]Invoice{}, wallets: map[string]Wallet{},
		ledgerKeys: map[string]bool{}, reservations: map[string]Reservation{},
		webhooks: map[string]WebhookEvent{}, refunds: map[string]Refund{},
		reviews: map[string]ExpertReview{}, runs: map[string]ReconciliationRun{},
	}
}

func walletKey(tenantID, creditType string) string { return tenantID + "\x00" + creditType }

func (m *MemoryStore) TopupPacks() []TopupPack {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]TopupPack, 0, len(m.packs))
	for _, p := range m.packs {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].SortOrder != out[j].SortOrder {
			return out[i].SortOrder < out[j].SortOrder
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (m *MemoryStore) TopupPackByID(id string) (TopupPack, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.packs[id]
	return p, ok
}

func (m *MemoryStore) SaveTopupPack(p TopupPack) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.packs[p.ID] = p
	return nil
}

func (m *MemoryStore) DeleteTopupPack(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.packs, id)
	return nil
}

func (m *MemoryStore) FeaturePrices() []FeaturePrice {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]FeaturePrice, 0, len(m.prices))
	for _, p := range m.prices {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].FeatureKey < out[j].FeatureKey })
	return out
}

func (m *MemoryStore) SaveFeaturePrice(f FeaturePrice) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prices[f.FeatureKey] = f
	return nil
}

func (m *MemoryStore) SaveIntent(i PaymentIntent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.intents[i.Reference] = i
	return nil
}

func (m *MemoryStore) IntentByReference(reference string) (PaymentIntent, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, ok := m.intents[reference]
	return i, ok
}

func (m *MemoryStore) PendingIntents(before string) []PaymentIntent {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []PaymentIntent
	for _, i := range m.intents {
		if (i.Status == IntentPending || i.Status == IntentProcessing) && i.ExpiresAt != "" && i.ExpiresAt < before {
			out = append(out, i)
		}
	}
	return out
}

func (m *MemoryStore) SaveTransaction(t PaymentTransaction) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.txs {
		if existing.Provider == t.Provider && existing.ProviderReference == t.ProviderReference {
			return false, nil
		}
	}
	if _, ok := m.txs[t.Reference]; ok {
		return false, nil
	}
	m.txs[t.Reference] = t
	return true, nil
}

func (m *MemoryStore) TransactionByReference(reference string) (PaymentTransaction, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.txs[reference]
	return t, ok
}

func (m *MemoryStore) Transactions(tenantID string, limit int) []PaymentTransaction {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []PaymentTransaction
	for _, t := range m.txs {
		if tenantID == "" || t.TenantID == tenantID {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (m *MemoryStore) TransactionsBetween(from, to string) []PaymentTransaction {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []PaymentTransaction
	for _, t := range m.txs {
		day := strings.SplitN(t.PaidAt, " ", 2)[0]
		if day == "" {
			day = strings.SplitN(t.CreatedAt, " ", 2)[0]
		}
		if day >= from && day <= to {
			out = append(out, t)
		}
	}
	return out
}

func (m *MemoryStore) SaveInvoice(i Invoice) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.invoices[i.ID] = i
	return nil
}

func (m *MemoryStore) InvoiceByID(id string) (Invoice, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, ok := m.invoices[id]
	return i, ok
}

func (m *MemoryStore) InvoiceByNumber(number string) (Invoice, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, i := range m.invoices {
		if i.Number == number {
			return i, true
		}
	}
	return Invoice{}, false
}

func (m *MemoryStore) Invoices(tenantID string) []Invoice {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Invoice
	for _, i := range m.invoices {
		if tenantID == "" || i.TenantID == tenantID {
			out = append(out, i)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return out
}

func (m *MemoryStore) Wallet(tenantID, creditType string) (Wallet, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	w, ok := m.wallets[walletKey(tenantID, creditType)]
	return w, ok
}

func (m *MemoryStore) Wallets(tenantID string) []Wallet {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Wallet
	for _, w := range m.wallets {
		if w.TenantID == tenantID {
			out = append(out, w)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreditType < out[j].CreditType })
	return out
}

func (m *MemoryStore) ApplyEntry(tenantID, creditType string, e LedgerEntry) (Wallet, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e.IdempotencyKey != "" && m.ledgerKeys[e.IdempotencyKey] {
		w, ok := m.wallets[walletKey(tenantID, creditType)]
		if !ok {
			return Wallet{}, ErrNotFound
		}
		return w, nil
	}
	key := walletKey(tenantID, creditType)
	w, ok := m.wallets[key]
	if !ok {
		w = Wallet{ID: NewID("WAL"), TenantID: tenantID, CreditType: creditType}
	}
	w.Available += e.DeltaAvailable
	w.Reserved += e.DeltaReserved
	if w.Available < 0 || w.Reserved < 0 {
		return Wallet{}, ErrInsufficientCredits
	}
	w.UpdatedAt = nowString()
	e.WalletID = w.ID
	e.TenantID = tenantID
	e.CreditType = creditType
	e.BalanceAvailableAfter = w.Available
	e.BalanceReservedAfter = w.Reserved
	if e.ID == "" {
		e.ID = NewID("LED")
	}
	if e.CreatedAt == "" {
		e.CreatedAt = nowString()
	}
	m.wallets[key] = w
	m.ledger = append(m.ledger, e)
	if e.IdempotencyKey != "" {
		m.ledgerKeys[e.IdempotencyKey] = true
	}
	return w, nil
}

func (m *MemoryStore) Reserve(r Reservation, e LedgerEntry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if existing, ok := m.reservations[r.ID]; ok {
		_ = existing
		return nil
	}
	if e.IdempotencyKey != "" && m.ledgerKeys[e.IdempotencyKey] {
		return nil
	}
	key := walletKey(r.TenantID, r.CreditType)
	w, ok := m.wallets[key]
	if !ok || w.Available < r.Quantity {
		return ErrInsufficientCredits
	}
	w.Available -= r.Quantity
	w.Reserved += r.Quantity
	w.UpdatedAt = nowString()
	e.WalletID = w.ID
	e.TenantID = r.TenantID
	e.CreditType = r.CreditType
	e.DeltaAvailable = -r.Quantity
	e.DeltaReserved = r.Quantity
	e.BalanceAvailableAfter = w.Available
	e.BalanceReservedAfter = w.Reserved
	if e.ID == "" {
		e.ID = NewID("LED")
	}
	if e.CreatedAt == "" {
		e.CreatedAt = nowString()
	}
	m.wallets[key] = w
	m.ledger = append(m.ledger, e)
	if e.IdempotencyKey != "" {
		m.ledgerKeys[e.IdempotencyKey] = true
	}
	m.reservations[r.ID] = r
	return nil
}

func (m *MemoryStore) Settle(reservationID, status string, e LedgerEntry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.reservations[reservationID]
	if !ok {
		return ErrNotFound
	}
	if r.Status != Reserved {
		return nil // idempotent replay
	}
	key := walletKey(r.TenantID, r.CreditType)
	w := m.wallets[key]
	w.Reserved -= r.Quantity
	if status == Consumed {
		// Consumed: the reserved credit leaves the wallet for good.
	} else {
		w.Available += r.Quantity
	}
	if w.Reserved < 0 || w.Available < 0 {
		return ErrInsufficientCredits
	}
	w.UpdatedAt = nowString()
	e.WalletID = w.ID
	e.TenantID = r.TenantID
	e.CreditType = r.CreditType
	e.DeltaReserved = -r.Quantity
	if status != Consumed {
		e.DeltaAvailable = r.Quantity
	}
	e.BalanceAvailableAfter = w.Available
	e.BalanceReservedAfter = w.Reserved
	if e.ID == "" {
		e.ID = NewID("LED")
	}
	if e.CreatedAt == "" {
		e.CreatedAt = nowString()
	}
	r.Status = status
	r.SettledAt = nowString()
	m.wallets[key] = w
	m.ledger = append(m.ledger, e)
	if e.IdempotencyKey != "" {
		m.ledgerKeys[e.IdempotencyKey] = true
	}
	m.reservations[reservationID] = r
	return nil
}

func (m *MemoryStore) ReservationByID(id string) (Reservation, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.reservations[id]
	return r, ok
}

func (m *MemoryStore) ReservationByResource(resourceType, resourceID string) (Reservation, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.reservations {
		if r.ResourceType == resourceType && r.ResourceID == resourceID {
			return r, true
		}
	}
	return Reservation{}, false
}

func (m *MemoryStore) Reservations(tenantID string) []Reservation {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Reservation
	for _, r := range m.reservations {
		if tenantID == "" || r.TenantID == tenantID {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return out
}

func (m *MemoryStore) Ledger(tenantID string, limit int) []LedgerEntry {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []LedgerEntry
	for _, e := range m.ledger {
		if tenantID == "" || e.TenantID == tenantID {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (m *MemoryStore) SaveWebhookEvent(e WebhookEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.webhooks[e.Provider+"\x00"+e.EventID] = e
	return nil
}

func (m *MemoryStore) WebhookEventByEventID(provider, eventID string) (WebhookEvent, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.webhooks[provider+"\x00"+eventID]
	return e, ok
}

func (m *MemoryStore) SaveAudit(a BillingAudit) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if a.ID == "" {
		a.ID = NewID("BAL")
	}
	if a.CreatedAt == "" {
		a.CreatedAt = nowString()
	}
	m.audits = append(m.audits, a)
	return nil
}

func (m *MemoryStore) Audits(tenantID string, limit int) []BillingAudit {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []BillingAudit
	for _, a := range m.audits {
		if tenantID == "" || a.TenantID == tenantID {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (m *MemoryStore) SaveRefund(r Refund) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.refunds[r.ID] = r
	return nil
}

func (m *MemoryStore) Refunds(tenantID string) []Refund {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Refund
	for _, r := range m.refunds {
		if tenantID == "" || r.TenantID == tenantID {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return out
}

func (m *MemoryStore) SaveExpertReview(r ExpertReview) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reviews[r.ID] = r
	return nil
}

func (m *MemoryStore) ExpertReviewByID(id string) (ExpertReview, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.reviews[id]
	return r, ok
}

func (m *MemoryStore) ExpertReviews(tenantID string) []ExpertReview {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []ExpertReview
	for _, r := range m.reviews {
		if tenantID == "" || r.TenantID == tenantID {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return out
}

func (m *MemoryStore) ExpertReviewsForExpert(expertUserID string) []ExpertReview {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []ExpertReview
	for _, r := range m.reviews {
		if r.ExpertUserID == expertUserID {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return out
}

func (m *MemoryStore) OverdueExpertReviews(now string) []ExpertReview {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []ExpertReview
	for _, r := range m.reviews {
		if (r.Status == ReviewAssigned || r.Status == ReviewInReview || r.Status == ReviewRequested) &&
			r.DueAt != "" && r.DueAt < now {
			out = append(out, r)
		}
	}
	return out
}

func (m *MemoryStore) SaveReconciliationRun(r ReconciliationRun) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.runs[r.ID] = r
	return nil
}

func (m *MemoryStore) ReconciliationRuns(limit int) []ReconciliationRun {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []ReconciliationRun
	for _, r := range m.runs {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StartedAt > out[j].StartedAt })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (m *MemoryStore) SaveReconciliationFlag(f ReconciliationFlag) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.flags = append(m.flags, f)
	return nil
}

func (m *MemoryStore) ReconciliationFlags(runID string) []ReconciliationFlag {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []ReconciliationFlag
	for _, f := range m.flags {
		if f.RunID == runID {
			out = append(out, f)
		}
	}
	return out
}

// String makes a wallet readable in logs without exposing anything sensitive.
func (w Wallet) String() string {
	return fmt.Sprintf("%s/%s available=%d reserved=%d", w.TenantID, w.CreditType, w.Available, w.Reserved)
}
