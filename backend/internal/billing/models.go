// Package billing implements the platform's Paystack-backed billing system:
// plan checkouts, self-service credit top-ups, the credit ledger and wallets,
// human expert reviews, renewal/dunning and reconciliation.
//
// Money is always an integer number of pesewas (100 pesewas = GHS 1). Amounts
// are computed on the server from the plan/pack catalogue and stored on the
// payment intent before the payer is redirected; a webhook or verify call must
// prove that what Paystack collected equals that expectation.
package billing

import "time"

// Credit types are shared with domain so the HTTP layer, the wallet and the
// AI marking integration agree on the exact strings.
const (
	CreditAIMarking    = "ai_marking_credit"
	CreditExpertReview = "expert_review_credit"
)

// Payment purposes.
const (
	PurposeSubscription = "subscription"
	PurposeTopup        = "topup"
	PurposeExpertReview = "expert_review"
)

// Intent statuses.
const (
	IntentPending    = "pending"
	IntentProcessing = "processing"
	IntentSucceeded  = "succeeded"
	IntentFailed     = "failed"
	IntentExpired    = "expired"
	IntentAbandoned  = "abandoned"
)

// Transaction statuses.
const (
	TxSuccess  = "success"
	TxFailed   = "failed"
	TxReversed = "reversed"
	TxPending  = "pending"
)

// Ledger entry types.
const (
	EntryGrant      = "grant"
	EntryPurchase   = "purchase"
	EntryReserve    = "reserve"
	EntryConsume    = "consume"
	EntryRelease    = "release"
	EntryRefund     = "refund"
	EntryExpire     = "expire"
	EntryAdjustment = "adjustment"
)

// Reservation statuses.
const (
	Reserved = "reserved"
	Consumed = "consumed"
	Released = "released"
	Expired  = "expired"
)

// Invoice statuses.
const (
	InvoiceDraft         = "draft"
	InvoiceOpen          = "open"
	InvoicePaid          = "paid"
	InvoiceVoid          = "void"
	InvoiceUncollectible = "uncollectible"
)

// Expert review statuses.
const (
	ReviewRequested = "requested"
	ReviewAssigned  = "assigned"
	ReviewInReview  = "in_review"
	ReviewSubmitted = "submitted"
	ReviewAccepted  = "accepted"
	ReviewRejected  = "rejected"
	ReviewCancelled = "cancelled"
	ReviewExpired   = "expired"
)

// Webhook event statuses.
const (
	WebhookReceived  = "received"
	WebhookProcessed = "processed"
	WebhookIgnored   = "ignored"
	WebhookFailed    = "failed"
)

// TopupPack is a catalogue entry a school or independent teacher may buy. The
// price and credit count are set by the super admin; nothing is hardcoded.
type TopupPack struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Description  string `json:"description,omitempty"`
	CreditType   string `json:"creditType"`
	Credits      int    `json:"credits"`
	PricePesewas int    `json:"pricePesewas"`
	Currency     string `json:"currency"`
	// Audience is "independent", "school" or "both".
	Audience  string `json:"audience"`
	Active    bool   `json:"active"`
	SortOrder int    `json:"sortOrder"`
	CreatedAt string `json:"createdAt,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

// FeaturePrice is the price of one unit of a metered feature when it is not
// covered by a plan. Zero and Free mean no charge.
type FeaturePrice struct {
	FeatureKey   string `json:"featureKey"`
	Free         bool   `json:"free"`
	PricePesewas int    `json:"pricePesewas"`
	BillingUnit  string `json:"billingUnit"`
	Active       bool   `json:"active"`
	UpdatedAt    string `json:"updatedAt,omitempty"`
}

// PaymentIntent is written before the payer is redirected. It records the
// server-computed expectation so fulfilment can reject an underpayment.
type PaymentIntent struct {
	Reference                string            `json:"reference"`
	TenantID                 string            `json:"tenantId"`
	UserID                   string            `json:"userId,omitempty"`
	Purpose                  string            `json:"purpose"`
	ExpectedAmountPesewas    int               `json:"expectedAmountPesewas"`
	Currency                 string            `json:"currency"`
	Status                   string            `json:"status"`
	PlanID                   string            `json:"planId,omitempty"`
	BillingCycle             string            `json:"billingCycle,omitempty"`
	TopupPackID              string            `json:"topupPackId,omitempty"`
	CreditType               string            `json:"creditType,omitempty"`
	Credits                  int               `json:"credits,omitempty"`
	PaystackAccessCode       string            `json:"-"`
	PaystackAuthorizationURL string            `json:"authorizationUrl,omitempty"`
	Metadata                 map[string]string `json:"metadata,omitempty"`
	ExpiresAt                string            `json:"expiresAt"`
	CreatedAt                string            `json:"createdAt,omitempty"`
	UpdatedAt                string            `json:"updatedAt,omitempty"`
}

// PaymentTransaction is an immutable record of money actually collected. Card
// numbers, expiry dates and CVVs are never stored; only Paystack's reusable
// authorization code and display metadata.
type PaymentTransaction struct {
	ID                string         `json:"id"`
	Reference         string         `json:"reference"`
	Provider          string         `json:"provider"`
	ProviderReference string         `json:"providerReference"`
	EventID           string         `json:"eventId,omitempty"`
	TenantID          string         `json:"tenantId"`
	UserID            string         `json:"userId,omitempty"`
	Purpose           string         `json:"purpose"`
	AmountPesewas     int            `json:"amountPesewas"`
	FeesPesewas       int            `json:"feesPesewas"`
	Currency          string         `json:"currency"`
	Status            string         `json:"status"`
	Channel           string         `json:"channel,omitempty"`
	GatewayResponse   string         `json:"gatewayResponse,omitempty"`
	PaidAt            string         `json:"paidAt,omitempty"`
	AuthorizationCode string         `json:"-"`
	Last4             string         `json:"last4,omitempty"`
	CardBrand         string         `json:"cardBrand,omitempty"`
	Bank              string         `json:"bank,omitempty"`
	CustomerCode      string         `json:"customerCode,omitempty"`
	PayerEmail        string         `json:"-"`
	Raw               map[string]any `json:"-"`
	CreatedAt         string         `json:"createdAt,omitempty"`
}

// Invoice is the server's record of what a tenant owes for a period. A paid
// invoice points at the transaction that settled it.
type Invoice struct {
	ID                  string        `json:"id"`
	Number              string        `json:"number"`
	TenantID            string        `json:"tenantId"`
	UserID              string        `json:"userId,omitempty"`
	SubscriptionID      string        `json:"subscriptionId,omitempty"`
	Purpose             string        `json:"purpose,omitempty"`
	Status              string        `json:"status"`
	AmountDuePesewas    int           `json:"amountDuePesewas"`
	AmountPaidPesewas   int           `json:"amountPaidPesewas"`
	Currency            string        `json:"currency"`
	PeriodStart         string        `json:"periodStart,omitempty"`
	PeriodEnd           string        `json:"periodEnd,omitempty"`
	DueDate             string        `json:"dueDate,omitempty"`
	PaystackInvoiceCode string        `json:"paystackInvoiceCode,omitempty"`
	PaymentReference    string        `json:"paymentReference,omitempty"`
	PaidAt              string        `json:"paidAt,omitempty"`
	Lines               []InvoiceLine `json:"lines,omitempty"`
	CreatedAt           string        `json:"createdAt,omitempty"`
	UpdatedAt           string        `json:"updatedAt,omitempty"`
}

// InvoiceLine is one priced row of an invoice.
type InvoiceLine struct {
	ID                string `json:"id"`
	InvoiceID         string `json:"invoiceId"`
	Description       string `json:"description"`
	Quantity          int    `json:"quantity"`
	UnitAmountPesewas int    `json:"unitAmountPesewas"`
	AmountPesewas     int    `json:"amountPesewas"`
}

// Wallet is one tenant's balance of one credit type. Available is spendable;
// Reserved is held by an in-flight AI marking or expert review.
type Wallet struct {
	ID         string `json:"id"`
	TenantID   string `json:"tenantId"`
	CreditType string `json:"creditType"`
	Available  int    `json:"available"`
	Reserved   int    `json:"reserved"`
	UpdatedAt  string `json:"updatedAt,omitempty"`
}

// LedgerEntry is one append-only movement. IdempotencyKey makes a replay a
// no-op; BalanceAfter values make the ledger auditable without recomputation.
type LedgerEntry struct {
	ID                    string            `json:"id"`
	WalletID              string            `json:"walletId"`
	TenantID              string            `json:"tenantId"`
	CreditType            string            `json:"creditType"`
	EntryType             string            `json:"entryType"`
	DeltaAvailable        int               `json:"deltaAvailable"`
	DeltaReserved         int               `json:"deltaReserved"`
	BalanceAvailableAfter int               `json:"balanceAvailableAfter"`
	BalanceReservedAfter  int               `json:"balanceReservedAfter"`
	Reason                string            `json:"reason,omitempty"`
	Reference             string            `json:"reference,omitempty"`
	IdempotencyKey        string            `json:"-"`
	ActorUserID           string            `json:"actorUserId,omitempty"`
	ResourceType          string            `json:"resourceType,omitempty"`
	ResourceID            string            `json:"resourceId,omitempty"`
	Metadata              map[string]string `json:"metadata,omitempty"`
	CreatedAt             string            `json:"createdAt,omitempty"`
}

// Reservation holds credits for one operation until it succeeds or is released.
type Reservation struct {
	ID           string `json:"id"`
	Reference    string `json:"reference"`
	TenantID     string `json:"tenantId"`
	CreditType   string `json:"creditType"`
	Quantity     int    `json:"quantity"`
	Status       string `json:"status"`
	ResourceType string `json:"resourceType,omitempty"`
	ResourceID   string `json:"resourceId,omitempty"`
	Reason       string `json:"reason,omitempty"`
	ExpiresAt    string `json:"expiresAt,omitempty"`
	CreatedAt    string `json:"createdAt,omitempty"`
	SettledAt    string `json:"settledAt,omitempty"`
}

// WebhookEvent is the deduplication gate. A processed event is answered 200
// without touching the ledger again; a failed one may be retried.
type WebhookEvent struct {
	ID          string `json:"id"`
	Provider    string `json:"provider"`
	EventID     string `json:"eventId"`
	EventType   string `json:"eventType,omitempty"`
	Reference   string `json:"reference,omitempty"`
	PayloadHash string `json:"payloadHash,omitempty"`
	Status      string `json:"status"`
	Error       string `json:"error,omitempty"`
	IP          string `json:"ip,omitempty"`
	ReceivedAt  string `json:"receivedAt,omitempty"`
	ProcessedAt string `json:"processedAt,omitempty"`
}

// BillingAudit is the billing-specific append-only audit trail. The school
// audit chain remains for school actions; this one records money and credits
// across tenants.
type BillingAudit struct {
	ID            string            `json:"id"`
	ActorUserID   string            `json:"actorUserId,omitempty"`
	ActorRole     string            `json:"actorRole,omitempty"`
	Action        string            `json:"action"`
	TargetType    string            `json:"targetType,omitempty"`
	TargetID      string            `json:"targetId,omitempty"`
	TenantID      string            `json:"tenantId,omitempty"`
	Detail        string            `json:"detail,omitempty"`
	Reason        string            `json:"reason,omitempty"`
	IP            string            `json:"ip,omitempty"`
	UserAgent     string            `json:"userAgent,omitempty"`
	AmountPesewas int               `json:"amountPesewas,omitempty"`
	Currency      string            `json:"currency,omitempty"`
	Metadata      map[string]string `json:"metadata,omitempty"`
	CreatedAt     string            `json:"createdAt,omitempty"`
}

// Refund records a refund or chargeback. Payouts to experts are deliberately
// out of scope; a completed review is only counted.
type Refund struct {
	ID               string `json:"id"`
	PaymentID        string `json:"paymentId"`
	TenantID         string `json:"tenantId"`
	ProviderRefundID string `json:"providerRefundId,omitempty"`
	AmountPesewas    int    `json:"amountPesewas"`
	Currency         string `json:"currency"`
	Status           string `json:"status"`
	Reason           string `json:"reason,omitempty"`
	RequestedBy      string `json:"requestedBy,omitempty"`
	ApprovedBy       string `json:"approvedBy,omitempty"`
	PaystackStatus   string `json:"paystackStatus,omitempty"`
	CreatedAt        string `json:"createdAt,omitempty"`
	ProcessedAt      string `json:"processedAt,omitempty"`
}

// ReviewMark is one question's proposed mark from an expert.
type ReviewMark struct {
	QuestionNumber int     `json:"questionNumber"`
	Marks          float64 `json:"marks"`
	MaxMarks       float64 `json:"maxMarks"`
	Comment        string  `json:"comment,omitempty"`
}

// ExpertReview is a human review request. The credit is reserved when the
// request is made and consumed only when the requesting teacher accepts.
type ExpertReview struct {
	ID             string       `json:"id"`
	TenantID       string       `json:"tenantId"`
	RequestedBy    string       `json:"requestedBy"`
	StudentID      string       `json:"studentId,omitempty"`
	AssessmentID   string       `json:"assessmentId,omitempty"`
	SubmissionID   string       `json:"submissionId,omitempty"`
	DraftID        string       `json:"draftId,omitempty"`
	CreditType     string       `json:"creditType"`
	Status         string       `json:"status"`
	ReservationID  string       `json:"reservationId,omitempty"`
	ExpertUserID   string       `json:"expertUserId,omitempty"`
	RequestedAt    string       `json:"requestedAt,omitempty"`
	AssignedAt     string       `json:"assignedAt,omitempty"`
	DueAt          string       `json:"dueAt,omitempty"`
	SubmittedAt    string       `json:"submittedAt,omitempty"`
	CompletedAt    string       `json:"completedAt,omitempty"`
	Decision       string       `json:"decision,omitempty"`
	Notes          string       `json:"notes,omitempty"`
	TeacherNote    string       `json:"teacherNote,omitempty"`
	Marks          []ReviewMark `json:"marks,omitempty"`
	ProposedTotal  float64      `json:"proposedTotal"`
	MaxTotal       float64      `json:"maxTotal"`
	CreditsCharged int          `json:"creditsCharged"`
	CreatedAt      string       `json:"createdAt,omitempty"`
	UpdatedAt      string       `json:"updatedAt,omitempty"`
}

// ReconciliationRun is one daily comparison against Paystack.
type ReconciliationRun struct {
	ID         string `json:"id"`
	FromDate   string `json:"fromDate"`
	ToDate     string `json:"toDate"`
	Status     string `json:"status"`
	Checked    int    `json:"checked"`
	Matched    int    `json:"matched"`
	Mismatched int    `json:"mismatched"`
	Error      string `json:"error,omitempty"`
	StartedAt  string `json:"startedAt,omitempty"`
	FinishedAt string `json:"finishedAt,omitempty"`
}

// ReconciliationFlag is one mismatch found by a run.
type ReconciliationFlag struct {
	ID                string `json:"id"`
	RunID             string `json:"runId"`
	Kind              string `json:"kind"`
	Reference         string `json:"reference,omitempty"`
	ProviderReference string `json:"providerReference,omitempty"`
	ExpectedAmount    int    `json:"expectedAmount"`
	ActualAmount      int    `json:"actualAmount"`
	Detail            string `json:"detail,omitempty"`
	Resolved          bool   `json:"resolved"`
	CreatedAt         string `json:"createdAt,omitempty"`
}

// WalletSummary is the API shape for a tenant's two wallets plus a low-credit
// warning.
type WalletSummary struct {
	TenantID string   `json:"tenantId"`
	Wallets  []Wallet `json:"wallets"`
	Low      bool     `json:"low"`
}

// Now is overridable in tests.
var Now = time.Now

func nowString() string   { return Now().Format("2006-01-02 15:04") }
func todayString() string { return Now().Format("2006-01-02") }
