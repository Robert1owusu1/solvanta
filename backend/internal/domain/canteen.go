package domain

import "sort"

// Canteen (parity Phase 6a).
//
// A pupil's canteen account is a prepaid purse, not a bill. Every movement is
// an append-only ledger entry with a direction: a credit adds to the balance
// (a top-up or a refund), a debit takes from it (a purchase or the term fee).
// The balance is always derived by summing the ledger — it is never stored as
// the source of truth, so a lost or replayed write can only ever be one row,
// and two readers can never disagree about the money.
//
// Money is whole GHS integers, matching the fees/payments ledger.

const (
	CanteenStatusActive = "active"
	CanteenStatusClosed = "closed"

	CanteenKindCharge     = "charge"     // term fee posted when an account opens
	CanteenKindTopUp      = "topup"      // family pays money in
	CanteenKindPurchase   = "purchase"   // pupil buys food
	CanteenKindRefund     = "refund"     // money handed back
	CanteenKindAdjustment = "adjustment" // manual correction, direction required

	CanteenCredit = "credit"
	CanteenDebit  = "debit"

	CanteenMethodCash  = "cash"
	CanteenMethodMoMo  = "momo"
	CanteenMethodBank  = "bank"
	CanteenMethodOther = "other"
)

// CanteenKindDirection is the direction a kind implies. Adjustment has no
// implied direction because a correction can go either way; the caller must
// send one.
func CanteenKindDirection(kind string) (string, bool) {
	switch kind {
	case CanteenKindCharge, CanteenKindPurchase:
		return CanteenDebit, true
	case CanteenKindTopUp, CanteenKindRefund:
		return CanteenCredit, true
	case CanteenKindAdjustment:
		return "", false
	}
	return "", false
}

// CanteenAccount is one pupil's purse for one term. Balance, TopUps, Spent
// and Charged are derived by the handler from the ledger; the store persists
// only the identity and the term fee that was charged.
type CanteenAccount struct {
	ID          string `json:"id"`
	StudentID   string `json:"studentId"`
	StudentName string `json:"studentName,omitempty"`
	ClassID     string `json:"classId"`
	ClassName   string `json:"className,omitempty"`
	Term        string `json:"term"`
	TermFee     int    `json:"termFee"` // charged on opening, GHS
	Status      string `json:"status"`  // active | closed

	// Derived from the ledger (read-only).
	Balance           int    `json:"balance"`
	Charged           int    `json:"charged"`
	TopUps            int    `json:"topUps"`
	Spent             int    `json:"spent"`
	Transactions      int    `json:"transactions"`
	LastTransactionAt string `json:"lastTransactionAt,omitempty"`

	CreatedAt string `json:"createdAt,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

func (a CanteenAccount) Key() string { return a.ID }

// CanteenTransaction is one append-only ledger line. Amount is always a
// positive magnitude; Direction decides whether it adds or subtracts.
type CanteenTransaction struct {
	ID         string `json:"id"`
	AccountID  string `json:"accountId"`
	StudentID  string `json:"studentId"`
	Term       string `json:"term"`
	Kind       string `json:"kind"`
	Direction  string `json:"direction"`
	Amount     int    `json:"amount"`
	Method     string `json:"method,omitempty"`
	Reference  string `json:"reference,omitempty"`
	Note       string `json:"note,omitempty"`
	RecordedBy string `json:"recordedBy,omitempty"`
	At         string `json:"at"`
}

func (t CanteenTransaction) Key() string { return t.ID }

// Signed is the amount as a signed balance movement.
func (t CanteenTransaction) Signed() int {
	if t.Direction == CanteenCredit {
		return t.Amount
	}
	return -t.Amount
}

// CanteenSummary is the derived state of one purse (or a set of purses).
type CanteenSummary struct {
	Credits           int    `json:"credits"`
	Debits            int    `json:"debits"`
	Balance           int    `json:"balance"`
	Charged           int    `json:"charged"`
	TopUps            int    `json:"topUps"`
	Spent             int    `json:"spent"`
	Transactions      int    `json:"transactions"`
	LastTransactionAt string `json:"lastTransactionAt,omitempty"`
}

// SummariseCanteen folds a ledger into its derived totals.
func SummariseCanteen(txs []CanteenTransaction) CanteenSummary {
	var s CanteenSummary
	for _, t := range txs {
		s.Transactions++
		if t.At > s.LastTransactionAt {
			s.LastTransactionAt = t.At
		}
		if t.Direction == CanteenCredit {
			s.Credits += t.Amount
			if t.Kind == CanteenKindTopUp {
				s.TopUps += t.Amount
			}
		} else {
			s.Debits += t.Amount
			switch t.Kind {
			case CanteenKindCharge:
				s.Charged += t.Amount
			case CanteenKindPurchase:
				s.Spent += t.Amount
			}
		}
	}
	s.Balance = s.Credits - s.Debits
	return s
}

// CanteenTermFee is the charge a class's purses open with for a term.
type CanteenTermFee struct {
	ID        string `json:"id"`
	ClassID   string `json:"classId"` // AllClasses for every class
	Term      string `json:"term"`
	Amount    int    `json:"amount"`
	CreatedAt string `json:"createdAt,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

func (f CanteenTermFee) Key() string { return f.ID }

// Applies reports whether the fee charges a pupil in classID.
func (f CanteenTermFee) Applies(classID string) bool {
	return f.ClassID == AllClasses || f.ClassID == classID
}

// --- Analytics shapes ------------------------------------------------------

// CanteenOverview is the school/term headline. Owing is the absolute sum of
// negative balances; a pupil with money on the purse is not "owing" merely
// because they have not spent it.
type CanteenOverview struct {
	Term            string `json:"term"`
	Accounts        int    `json:"accounts"`
	Active          int    `json:"active"`
	Credits         int    `json:"credits"`
	Debits          int    `json:"debits"`
	Balance         int    `json:"balance"`
	Charged         int    `json:"charged"`
	TopUps          int    `json:"topUps"`
	Spent           int    `json:"spent"`
	Transactions    int    `json:"transactions"`
	OwingStudents   int    `json:"owingStudents"`
	Owing           int    `json:"owing"`
	FundedStudents  int    `json:"fundedStudents"`
	AverageBalance  int    `json:"averageBalance"`
	AverageTopUp    int    `json:"averageTopUp"`
	TermFeesPosted  int    `json:"termFeesPosted"`
	HighestBalance  int    `json:"highestBalance"`
	LowestBalance   int    `json:"lowestBalance"`
	StudentsWithTop int    `json:"studentsWithTopUp"`
}

// CanteenClassRow is one class's slice of the same totals.
type CanteenClassRow struct {
	ClassID        string `json:"classId"`
	ClassName      string `json:"className"`
	Accounts       int    `json:"accounts"`
	Credits        int    `json:"credits"`
	Debits         int    `json:"debits"`
	Balance        int    `json:"balance"`
	OwingStudents  int    `json:"owingStudents"`
	Owing          int    `json:"owing"`
	FundedStudents int    `json:"fundedStudents"`
}

// CanteenMethodRow groups top-ups by payment method.
type CanteenMethodRow struct {
	Method string `json:"method"`
	Count  int    `json:"count"`
	Amount int    `json:"amount"`
	Share  int    `json:"share"` // percentage of all top-ups, rounded
}

// CanteenStudentRow is one debtor or funder row.
type CanteenStudentRow struct {
	AccountID      string   `json:"accountId"`
	StudentID      string   `json:"studentId"`
	StudentName    string   `json:"studentName"`
	ClassID        string   `json:"classId"`
	ClassName      string   `json:"className"`
	Balance        int      `json:"balance"`
	Owed           int      `json:"owed"`
	TermFee        int      `json:"termFee"`
	TopUps         int      `json:"topUps"`
	Spent          int      `json:"spent"`
	Charged        int      `json:"charged"`
	LastActivity   string   `json:"lastActivity,omitempty"`
	GuardianName   string   `json:"guardianName,omitempty"`
	GuardianPhone  string   `json:"guardianPhone,omitempty"`
	GuardianPhones []string `json:"guardianPhones,omitempty"`
}

// CanteenGroupRow groups balances by class (the "group" a canteen manager
// thinks in when chasing arrears).
type CanteenGroupRow struct {
	Group          string `json:"group"`
	ClassID        string `json:"classId,omitempty"`
	Accounts       int    `json:"accounts"`
	OwingStudents  int    `json:"owingStudents"`
	Owing          int    `json:"owing"`
	Balance        int    `json:"balance"`
	FundedStudents int    `json:"fundedStudents"`
}

// CanteenOwingSummary is the arrears headline for reminders.
type CanteenOwingSummary struct {
	Term          string `json:"term"`
	OwingStudents int    `json:"owingStudents"`
	Owing         int    `json:"owing"`
	LargestDebt   int    `json:"largestDebt"`
	AverageDebt   int    `json:"averageDebt"`
	Contactable   int    `json:"contactable"` // debtors with at least one guardian number
}

// CanteenTrendPoint is one period of money in/out.
type CanteenTrendPoint struct {
	Period  string `json:"period"`
	Credits int    `json:"credits"`
	Debits  int    `json:"debits"`
	Net     int    `json:"net"`
	Count   int    `json:"count"`
	TopUps  int    `json:"topUps"`
	Spent   int    `json:"spent"`
	Charged int    `json:"charged"`
}

// CanteenTermSummary rolls one term's ledger up.
type CanteenTermSummary struct {
	Term         string `json:"term"`
	Accounts     int    `json:"accounts"`
	Credits      int    `json:"credits"`
	Debits       int    `json:"debits"`
	Balance      int    `json:"balance"`
	Transactions int    `json:"transactions"`
}

// CanteenStudentReport is one pupil's term account with its ledger.
type CanteenStudentReport struct {
	Account      CanteenAccount       `json:"account"`
	Summary      CanteenSummary       `json:"summary"`
	Transactions []CanteenTransaction `json:"transactions"`
}

// CanteenBatchReport is the class (or school) version of the same, with each
// pupil's summary and no per-pupil ledger (the batch export is a table).
type CanteenBatchReport struct {
	Term    string                 `json:"term"`
	ClassID string                 `json:"classId,omitempty"`
	Rows    []CanteenStudentReport `json:"rows"`
	Totals  CanteenSummary         `json:"totals"`
	Owing   int                    `json:"owing"`
}

// SortCanteenTransactions orders a ledger newest first, then id, so a replay
// of the same ledger always renders identically.
func SortCanteenTransactions(txs []CanteenTransaction) {
	sort.SliceStable(txs, func(i, j int) bool {
		if txs[i].At != txs[j].At {
			return txs[i].At > txs[j].At
		}
		return txs[i].ID > txs[j].ID
	})
}
