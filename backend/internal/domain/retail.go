package domain

import "sort"

// Retail POS (parity Phase 6c).
//
// The shop counter and the school shop's stock share one ledger: a retail sale
// writes its stock-out movements and its till movement in the same transaction,
// so the shelf and the cash drawer can never disagree. Stock itself is never
// stored here — it remains the fold of inventory_movements (Phase 6b).
//
// Money is whole GHS integers, like fees, the canteen and inventory sales.

const (
	RetailDiscountPercent = "percent" // a percentage of the basket
	RetailDiscountAmount  = "amount"  // a flat cedi reduction

	RetailDirectionIn  = "in"
	RetailDirectionOut = "out"
)

// RetailDiscount is a basket-level promotion: unlike an inventory discount
// (which prices one product, category or group), it reduces the whole sale
// once the subtotal reaches MinSubtotal. A blank window means always.
type RetailDiscount struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"` // percent | amount
	Value       int    `json:"value"`
	MinSubtotal int    `json:"minSubtotal"`
	Active      bool   `json:"active"`
	StartsAt    string `json:"startsAt,omitempty"`
	EndsAt      string `json:"endsAt,omitempty"`
	CreatedAt   string `json:"createdAt,omitempty"`
	UpdatedAt   string `json:"updatedAt,omitempty"`
}

func (d RetailDiscount) Key() string { return d.ID }

// ActiveOn reports whether the promotion applies on the date (yyyy-MM-dd).
func (d RetailDiscount) ActiveOn(date string) bool {
	if !d.Active {
		return false
	}
	if d.StartsAt != "" && date < d.StartsAt {
		return false
	}
	if d.EndsAt != "" && date > d.EndsAt {
		return false
	}
	return true
}

// Reduction is the cedi amount this promotion takes off a subtotal, capped so
// a percentage or a flat amount can never make a sale negative.
func (d RetailDiscount) Reduction(subtotal int) int {
	if subtotal <= 0 {
		return 0
	}
	amount := d.Value
	if d.Kind == RetailDiscountPercent {
		amount = DiscountAmount(subtotal, d.Value)
	}
	if amount > subtotal {
		amount = subtotal
	}
	if amount < 0 {
		amount = 0
	}
	return amount
}

// RetailBasketDiscount returns the best promotion live on the date for a
// subtotal: the largest reduction, ties to the first in stable id order, so a
// receipt and a re-read agree. The discount returned is zero-valued when no
// promotion applies.
func RetailBasketDiscount(discounts []RetailDiscount, subtotal int, date string) (RetailDiscount, int, bool) {
	var best RetailDiscount
	bestAmount := 0
	found := false
	for _, d := range discounts {
		if !d.ActiveOn(date) || subtotal < d.MinSubtotal {
			continue
		}
		amount := d.Reduction(subtotal)
		if amount <= 0 {
			continue
		}
		if !found || amount > bestAmount ||
			(amount == bestAmount && d.ID < best.ID) {
			best, bestAmount, found = d, amount, true
		}
	}
	return best, bestAmount, found
}

// RetailSale is one counter transaction. The line prices and discounts come
// from the catalogue; BasketDiscount comes from the retail promotion
// catalogue; the client sends products and quantities only.
type RetailSale struct {
	ID        string `json:"id"`
	Reference string `json:"reference,omitempty"`
	Note      string `json:"note,omitempty"`

	Customer  string `json:"customer,omitempty"`
	StudentID string `json:"studentId,omitempty"`

	Lines          []InventorySaleLine `json:"lines"`
	Subtotal       int                 `json:"subtotal"`
	LineDiscount   int                 `json:"lineDiscount"`
	BasketDiscount int                 `json:"basketDiscount"`
	Discount       int                 `json:"discount"`
	Total          int                 `json:"total"`

	Method     string `json:"method"`
	AmountPaid int    `json:"amountPaid"`
	Change     int    `json:"change"`
	Status     string `json:"status"`

	TillMovementID string `json:"tillMovementId,omitempty"`
	SoldBy         string `json:"soldBy,omitempty"`
	At             string `json:"at"`
	CreatedAt      string `json:"createdAt,omitempty"`
}

func (s RetailSale) Key() string { return s.ID }

// RetailTillMovement is one append-only money movement in the shop's drawer.
// A sale posts one direction-in row for its total; a future refund posts the
// opposite. The balance is derived, never stored.
type RetailTillMovement struct {
	ID         string `json:"id"`
	SaleID     string `json:"saleId,omitempty"`
	Direction  string `json:"direction"` // in | out
	Method     string `json:"method"`    // cash | momo | bank | other
	Amount     int    `json:"amount"`
	Reference  string `json:"reference,omitempty"`
	RecordedBy string `json:"recordedBy,omitempty"`
	At         string `json:"at"`
}

func (m RetailTillMovement) Key() string { return m.ID }

// Signed is the amount as a signed drawer movement.
func (m RetailTillMovement) Signed() int {
	if m.Direction == RetailDirectionIn {
		return m.Amount
	}
	return -m.Amount
}

// RetailMethodTotal is one payment method's drawer position.
type RetailMethodTotal struct {
	Method  string `json:"method"`
	In      int    `json:"in"`
	Out     int    `json:"out"`
	Balance int    `json:"balance"`
}

// RetailTill is the derived drawer view: all-time balance, the sale revenue
// the till entries correspond to, one row per payment method and the entries
// themselves (newest first).
type RetailTill struct {
	Balance  int                  `json:"balance"`
	In       int                  `json:"in"`
	Out      int                  `json:"out"`
	Sales    int                  `json:"sales"`
	Revenue  int                  `json:"revenue"`
	ByMethod []RetailMethodTotal  `json:"byMethod"`
	Entries  []RetailTillMovement `json:"entries"`
}

// retailMethodOrder keeps the drawer's method list stable between reads.
var retailMethodOrder = []string{
	InventoryMethodCash, InventoryMethodMoMo,
	InventoryMethodBank, InventoryMethodOther,
}

func nonNegative(n int) int {
	if n < 0 {
		return 0
	}
	return n
}

// SummariseRetailTill folds the append-only drawer ledger and the sales it
// settles. A sale's revenue and its till movement should agree; both are
// reported so a mismatch (a manual adjustment, a future refund) is visible
// rather than hidden.
func SummariseRetailTill(moves []RetailTillMovement, sales []RetailSale) RetailTill {
	var out RetailTill
	perMethod := map[string]*RetailMethodTotal{}
	for _, m := range moves {
		signed := m.Signed()
		out.In += nonNegative(signed)
		out.Out += nonNegative(-signed)
		out.Balance += signed
		row, ok := perMethod[m.Method]
		if !ok {
			row = &RetailMethodTotal{Method: m.Method}
			perMethod[m.Method] = row
		}
		row.In += nonNegative(signed)
		row.Out += nonNegative(-signed)
		row.Balance += signed
	}
	seen := map[string]bool{}
	for _, method := range retailMethodOrder {
		if row, ok := perMethod[method]; ok {
			out.ByMethod = append(out.ByMethod, *row)
			seen[method] = true
		}
	}
	extra := make([]string, 0)
	for method := range perMethod {
		if !seen[method] {
			extra = append(extra, method)
		}
	}
	sort.Strings(extra)
	for _, method := range extra {
		out.ByMethod = append(out.ByMethod, *perMethod[method])
	}
	for _, s := range sales {
		out.Sales++
		out.Revenue += s.Total
	}
	out.Entries = append([]RetailTillMovement(nil), moves...)
	sort.SliceStable(out.Entries, func(i, j int) bool {
		if out.Entries[i].At != out.Entries[j].At {
			return out.Entries[i].At > out.Entries[j].At
		}
		return out.Entries[i].ID > out.Entries[j].ID
	})
	return out
}
