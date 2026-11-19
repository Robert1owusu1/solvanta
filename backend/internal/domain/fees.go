package domain

// Finance configuration & reporting (parity Phase 2).
//
// Fee types are the reusable charge catalogue; fee structures publish a charge
// to a class (or the whole school) for a term. Both are school configuration
// and therefore server-side rows — never domain.Record kinds. Invoices and
// payments remain the money ledger: amounts are derived from the payments
// table, and a void is a recorded decision (with a reason) rather than a
// deletion, so the audit chain still explains what happened.

// Fee type "applies to" keys. The catalogue is what an invoice may charge;
// AppliesTo narrows which students a bulk run should offer it for.
const (
	FeeAppliesAll     = "all"
	FeeAppliesClass   = "class"
	FeeAppliesStudent = "student"
)

// AllClasses is the class id a fee structure uses for "every class".
const AllClasses = "*"

// FeeType is one reusable charge definition: tuition, feeding, PTA levy, exam
// fee. DefaultAmount is a starting point for bulk invoice generation and does
// not constrain an existing invoice's line amount.
type FeeType struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	DefaultAmount int    `json:"defaultAmount"` // GHS
	AppliesTo     string `json:"appliesTo"`     // all | class | student
	ClassID       string `json:"classId,omitempty"`
	Description   string `json:"description,omitempty"`
	Active        bool   `json:"active"`
	CreatedAt     string `json:"createdAt,omitempty"`
	UpdatedAt     string `json:"updatedAt,omitempty"`
}

func (f FeeType) Key() string { return f.ID }

// FeeStructure publishes a charge for a class (or every class) in a term. It is
// the template a bursar publishes before bulk-generating invoices; it is not
// the invoice itself.
type FeeStructure struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	ClassID        string `json:"classId"` // AllClasses for every class
	Amount         int    `json:"amount"`  // GHS
	Term           string `json:"term"`
	DueDate        string `json:"dueDate"` // yyyy-mm-dd
	FeeTypeID      string `json:"feeTypeId,omitempty"`
	AcademicYearID string `json:"academicYearId,omitempty"`
	Active         bool   `json:"active"`
	CreatedAt      string `json:"createdAt,omitempty"`
	UpdatedAt      string `json:"updatedAt,omitempty"`
}

func (f FeeStructure) Key() string { return f.ID }

// Applies reports whether the structure charges a student in classID.
func (f FeeStructure) Applies(classID string) bool {
	return f.ClassID == AllClasses || f.ClassID == classID
}

// --- Analytics -------------------------------------------------------------

// FeesOverview is the school's position for one term (or every term when the
// filter is empty). All amounts are whole GHS; voided invoices are excluded.
type FeesOverview struct {
	Billed        int `json:"billed"`
	Collected     int `json:"collected"`
	Outstanding   int `json:"outstanding"`
	OverdueCount  int `json:"overdueCount"`
	OverdueAmount int `json:"overdueAmount"`
	InvoiceCount  int `json:"invoiceCount"`
	StudentCount  int `json:"studentCount"`
	PaidCount     int `json:"paidCount"`
	PartialCount  int `json:"partialCount"`
	DueCount      int `json:"dueCount"`
	// CollectionRate is collected/billed as a whole percentage (0–100). It is
	// derived, never stored.
	CollectionRate int    `json:"collectionRate"`
	Term           string `json:"term,omitempty"`
	GeneratedAt    string `json:"generatedAt,omitempty"`
}

// FeeClassRow is collected vs outstanding for one class.
type FeeClassRow struct {
	ClassID      string `json:"classId"`
	ClassName    string `json:"className"`
	Stream       string `json:"stream,omitempty"`
	Students     int    `json:"students"`
	Invoices     int    `json:"invoices"`
	Billed       int    `json:"billed"`
	Collected    int    `json:"collected"`
	Outstanding  int    `json:"outstanding"`
	OverdueCount int    `json:"overdueCount"`
}

// FeeTypeRow is collected vs outstanding for one fee type. Because a payment
// settles an invoice, not a line item, Collected is allocated across the
// invoice's line items in proportion to their billed share (the last line takes
// the rounding remainder) — the same derivation on every read.
type FeeTypeRow struct {
	FeeTypeID   string `json:"feeTypeId"`
	Name        string `json:"name"`
	LineCount   int    `json:"lineCount"`
	Billed      int    `json:"billed"`
	Collected   int    `json:"collected"`
	Outstanding int    `json:"outstanding"`
}

// OutstandingBalance is one debtor row with its ageing bucket. DaysOverdue is
// measured from the oldest unpaid due date (0 when nothing is past due).
type OutstandingBalance struct {
	StudentID     string `json:"studentId"`
	StudentName   string `json:"studentName"`
	ClassID       string `json:"classId"`
	ClassName     string `json:"className"`
	Invoices      int    `json:"invoices"`
	Billed        int    `json:"billed"`
	Collected     int    `json:"collected"`
	Outstanding   int    `json:"outstanding"`
	OldestDueDate string `json:"oldestDueDate,omitempty"`
	DaysOverdue   int    `json:"daysOverdue"`
	Ageing        string `json:"ageing"` // current | 1-30 | 31-60 | 61-90 | 90+
}

// PaymentTrendPoint is collections in one calendar month. Month is yyyy-mm.
type PaymentTrendPoint struct {
	Month     string `json:"month"`
	Collected int    `json:"collected"`
	Payments  int    `json:"payments"`
}

// PaymentMethodTotal is one payment channel's share of collections.
type PaymentMethodTotal struct {
	Method    string `json:"method"`
	Collected int    `json:"collected"`
	Payments  int    `json:"payments"`
}

// FeePaymentTrends is the payment-trends endpoint's payload: one point per
// month with money, plus the per-method breakdown over the same window.
type FeePaymentTrends struct {
	Months  []PaymentTrendPoint  `json:"months"`
	Methods []PaymentMethodTotal `json:"methods"`
	Total   int                  `json:"total"`
	Term    string               `json:"term,omitempty"`
}

// AgeingBucket maps days past due to the ageing label used on the debtors
// report. A bill not yet due is "current"; the buckets are deliberately
// inclusive at the top so 30 lands in 1-30 and 31 in 31-60.
func AgeingBucket(days int) string {
	switch {
	case days <= 0:
		return "current"
	case days <= 30:
		return "1-30"
	case days <= 60:
		return "31-60"
	case days <= 90:
		return "61-90"
	default:
		return "90+"
	}
}
