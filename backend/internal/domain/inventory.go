package domain

// Inventory (parity Phase 6b).
//
// Stock is never stored as a number on a product. Every unit that enters or
// leaves the store is one append-only movement row; on-hand quantity and value
// are derived by folding those rows. A sale writes its stock-out movements in
// the same transaction as the sale itself, so a replayed sale cannot take the
// goods twice and two readers can never disagree about the shelf.
//
// Money is whole GHS integers, matching fees, payments and the canteen.

const (
	InventoryStatusActive   = "active"
	InventoryStatusArchived = "archived"

	InventoryDirectionIn  = "in"
	InventoryDirectionOut = "out"

	InventoryReasonReceipt    = "receipt"    // goods received into a batch
	InventoryReasonSale       = "sale"       // sold at the counter
	InventoryReasonIssue      = "issue"      // issued to a department/class
	InventoryReasonReturn     = "return"     // returned to stock
	InventoryReasonDamage     = "damage"     // written off
	InventoryReasonTransfer   = "transfer"   // moved between locations
	InventoryReasonAdjustment = "adjustment" // stock-take correction

	InventoryDiscountProduct  = "product"
	InventoryDiscountCategory = "category"
	InventoryDiscountGroup    = "group"

	InventoryMethodCash  = "cash"
	InventoryMethodMoMo  = "momo"
	InventoryMethodBank  = "bank"
	InventoryMethodOther = "other"
)

// InventoryReasonDirection is the direction a reason implies. Adjustment has
// no implied direction: a stock-take can correct either way, so the caller
// must send one.
func InventoryReasonDirection(reason string) (string, bool) {
	switch reason {
	case InventoryReasonReceipt, InventoryReasonReturn:
		return InventoryDirectionIn, true
	case InventoryReasonSale, InventoryReasonIssue, InventoryReasonDamage, InventoryReasonTransfer:
		return InventoryDirectionOut, true
	case InventoryReasonAdjustment:
		return "", false
	}
	return "", false
}

// InventoryCategory groups products on the shelf and in reports.
type InventoryCategory struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Active      bool   `json:"active"`
	CreatedAt   string `json:"createdAt,omitempty"`
	UpdatedAt   string `json:"updatedAt,omitempty"`
}

func (c InventoryCategory) Key() string { return c.ID }

// InventoryProduct is one sellable line. Stock, StockValue and Status are
// derived from movements and the reorder level; the store persists only the
// catalogue facts.
type InventoryProduct struct {
	ID           string `json:"id"`
	SKU          string `json:"sku,omitempty"`
	Name         string `json:"name"`
	CategoryID   string `json:"categoryId,omitempty"`
	CategoryName string `json:"categoryName,omitempty"`
	Unit         string `json:"unit,omitempty"`
	CostPrice    int    `json:"costPrice"`
	SalePrice    int    `json:"salePrice"`
	ReorderLevel int    `json:"reorderLevel"`
	Active       bool   `json:"active"`

	// Derived from movements (read-only).
	Stock      int    `json:"stock"`
	StockValue int    `json:"stockValue"`
	Status     string `json:"status"`
	LastMoved  string `json:"lastMoved,omitempty"`

	CreatedAt string `json:"createdAt,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

func (p InventoryProduct) Key() string { return p.ID }

// InventoryBatch is a received lot of one product. Its quantity is derived
// from the movements that name it; the batch itself records what was paid and
// when it expires, never how much is left.
type InventoryBatch struct {
	ID          string `json:"id"`
	ProductID   string `json:"productId"`
	ProductName string `json:"productName,omitempty"`
	BatchNo     string `json:"batchNo"`
	UnitCost    int    `json:"unitCost"`
	ReceivedAt  string `json:"receivedAt"`
	ExpiryDate  string `json:"expiryDate,omitempty"`
	Note        string `json:"note,omitempty"`

	Quantity int `json:"quantity"`

	CreatedAt string `json:"createdAt,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

func (b InventoryBatch) Key() string { return b.ID }

// InventoryMovement is one append-only stock movement. Quantity is always a
// positive magnitude; Direction decides whether it enters or leaves stock.
type InventoryMovement struct {
	ID         string `json:"id"`
	ProductID  string `json:"productId"`
	BatchID    string `json:"batchId,omitempty"`
	Direction  string `json:"direction"`
	Quantity   int    `json:"quantity"`
	Reason     string `json:"reason"`
	Reference  string `json:"reference,omitempty"`
	Note       string `json:"note,omitempty"`
	RecordedBy string `json:"recordedBy,omitempty"`
	At         string `json:"at"`
}

func (m InventoryMovement) Key() string { return m.ID }

// Signed is the quantity as a signed stock movement.
func (m InventoryMovement) Signed() int {
	if m.Direction == InventoryDirectionIn {
		return m.Quantity
	}
	return -m.Quantity
}

// InventoryGroup bundles products so one discount can target them together.
type InventoryGroup struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	ProductIDs  []string `json:"productIds"`
	DiscountPct int      `json:"discountPct"`
	Active      bool     `json:"active"`
	CreatedAt   string   `json:"createdAt,omitempty"`
	UpdatedAt   string   `json:"updatedAt,omitempty"`
}

func (g InventoryGroup) Key() string { return g.ID }

// Includes reports whether the group contains productID.
func (g InventoryGroup) Includes(productID string) bool {
	for _, id := range g.ProductIDs {
		if id == productID {
			return true
		}
	}
	return false
}

// InventoryDiscount is a percentage reduction scoped to one product, one
// category or one group. A blank StartsAt/EndsAt means always; a discount
// outside its window is not applied.
type InventoryDiscount struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Scope     string `json:"scope"` // product | category | group
	TargetID  string `json:"targetId"`
	Percent   int    `json:"percent"`
	Active    bool   `json:"active"`
	StartsAt  string `json:"startsAt,omitempty"`
	EndsAt    string `json:"endsAt,omitempty"`
	CreatedAt string `json:"createdAt,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

func (d InventoryDiscount) Key() string { return d.ID }

// ActiveOn reports whether the discount applies on the date (yyyy-MM-dd).
func (d InventoryDiscount) ActiveOn(date string) bool {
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

// Applies reports whether the discount scopes this product, given its
// category and the groups that contain it.
func (d InventoryDiscount) Applies(product InventoryProduct, groups []InventoryGroup) bool {
	switch d.Scope {
	case InventoryDiscountProduct:
		return d.TargetID == product.ID
	case InventoryDiscountCategory:
		return d.TargetID != "" && d.TargetID == product.CategoryID
	case InventoryDiscountGroup:
		for _, g := range groups {
			if g.ID == d.TargetID && g.Includes(product.ID) {
				return true
			}
		}
	}
	return false
}

// InventorySaleLine is one product on a sale. UnitPrice, Discount and Total
// are computed by the server from the catalogue and active discounts; a client
// cannot invent a price.
type InventorySaleLine struct {
	ProductID      string `json:"productId"`
	ProductName    string `json:"productName,omitempty"`
	BatchID        string `json:"batchId,omitempty"`
	Quantity       int    `json:"quantity"`
	UnitPrice      int    `json:"unitPrice"`
	DiscountPct    int    `json:"discountPct"`
	Discount       int    `json:"discount"`
	Total          int    `json:"total"`
	CostPrice      int    `json:"costPrice,omitempty"`
	MovementID     string `json:"movementId,omitempty"`
	StockAfterSale int    `json:"stockAfterSale,omitempty"`
}

// InventorySale is one counter transaction. The totals are derived from the
// lines (which are derived from the catalogue), never taken from the client.
type InventorySale struct {
	ID         string              `json:"id"`
	Reference  string              `json:"reference,omitempty"`
	Customer   string              `json:"customer,omitempty"`
	StudentID  string              `json:"studentId,omitempty"`
	Lines      []InventorySaleLine `json:"lines"`
	Subtotal   int                 `json:"subtotal"`
	Discount   int                 `json:"discount"`
	Total      int                 `json:"total"`
	Method     string              `json:"method"`
	AmountPaid int                 `json:"amountPaid"`
	Change     int                 `json:"change"`
	Status     string              `json:"status"`
	SoldBy     string              `json:"soldBy,omitempty"`
	At         string              `json:"at"`
	CreatedAt  string              `json:"createdAt,omitempty"`
}

func (s InventorySale) Key() string { return s.ID }

// DiscountAmount rounds a percentage of a subtotal to whole GHS.
func DiscountAmount(subtotal, percent int) int {
	if subtotal <= 0 || percent <= 0 {
		return 0
	}
	if percent > 100 {
		percent = 100
	}
	return (subtotal*percent + 50) / 100
}

// BestDiscount returns the highest applicable percentage for a product on a
// date. A group's own DiscountPct is a standing discount for its members, so
// it competes with the dated rules. Ties go to the first in stable id order,
// so a preview and a posted sale agree.
func BestDiscount(product InventoryProduct, groups []InventoryGroup, discounts []InventoryDiscount, date string) (InventoryDiscount, bool) {
	var best InventoryDiscount
	found := false
	consider := func(d InventoryDiscount) {
		if !found || d.Percent > best.Percent ||
			(d.Percent == best.Percent && d.ID < best.ID) {
			best, found = d, true
		}
	}
	// The group default is a discount row in every way except that it lives
	// on the group, so it is normalised here rather than applied twice.
	for _, g := range groups {
		if !g.Active || g.DiscountPct <= 0 || !g.Includes(product.ID) {
			continue
		}
		consider(InventoryDiscount{ID: g.ID, Name: g.Name,
			Scope: InventoryDiscountGroup, TargetID: g.ID,
			Percent: g.DiscountPct, Active: true})
	}
	for _, d := range discounts {
		if d.ActiveOn(date) && d.Applies(product, groups) {
			consider(d)
		}
	}
	return best, found
}

// InventorySummary folds movements into the derived stock position of one
// product (or a set of products).
type InventorySummary struct {
	In        int    `json:"in"`
	Out       int    `json:"out"`
	Stock     int    `json:"stock"`
	Moves     int    `json:"moves"`
	LastMoved string `json:"lastMoved,omitempty"`
}

// SummariseInventory folds movements into one stock position.
func SummariseInventory(movements []InventoryMovement) InventorySummary {
	var s InventorySummary
	for _, m := range movements {
		s.Moves++
		if m.At > s.LastMoved {
			s.LastMoved = m.At
		}
		if m.Direction == InventoryDirectionIn {
			s.In += m.Quantity
		} else {
			s.Out += m.Quantity
		}
	}
	s.Stock = s.In - s.Out
	return s
}

// --- Analytics shapes ------------------------------------------------------

// InventoryOverview is the school's stock and sales headline for a window.
type InventoryOverview struct {
	Products       int    `json:"products"`
	ActiveProducts int    `json:"activeProducts"`
	StockUnits     int    `json:"stockUnits"`
	StockValue     int    `json:"stockValue"`
	LowStock       int    `json:"lowStock"`
	OutOfStock     int    `json:"outOfStock"`
	Movements      int    `json:"movements"`
	Sales          int    `json:"sales"`
	Revenue        int    `json:"revenue"`
	Discounts      int    `json:"discounts"`
	UnitsSold      int    `json:"unitsSold"`
	From           string `json:"from"`
	To             string `json:"to"`
}

// InventoryStockRow is one product's position in a stock report.
type InventoryStockRow struct {
	ProductID    string `json:"productId"`
	SKU          string `json:"sku,omitempty"`
	Name         string `json:"name"`
	CategoryID   string `json:"categoryId,omitempty"`
	CategoryName string `json:"categoryName,omitempty"`
	Unit         string `json:"unit,omitempty"`
	Stock        int    `json:"stock"`
	ReorderLevel int    `json:"reorderLevel"`
	CostPrice    int    `json:"costPrice"`
	SalePrice    int    `json:"salePrice"`
	StockValue   int    `json:"stockValue"`
	Status       string `json:"status"`
}

// InventoryTrendPoint is one day of sales.
type InventoryTrendPoint struct {
	Period   string `json:"period"`
	Sales    int    `json:"sales"`
	Units    int    `json:"units"`
	Revenue  int    `json:"revenue"`
	Discount int    `json:"discount"`
}

// InventoryProductRow is one product's sales performance.
type InventoryProductRow struct {
	ProductID   string `json:"productId"`
	ProductName string `json:"productName"`
	Units       int    `json:"units"`
	Revenue     int    `json:"revenue"`
	Discount    int    `json:"discount"`
	Sales       int    `json:"sales"`
	Stock       int    `json:"stock"`
}

// InventoryCategoryRow is one category's stock position in a report.
type InventoryCategoryRow struct {
	CategoryID   string `json:"categoryId,omitempty"`
	CategoryName string `json:"categoryName"`
	Products     int    `json:"products"`
	Units        int    `json:"units"`
	Value        int    `json:"value"`
	LowStock     int    `json:"lowStock"`
}
