package domain

import "testing"

// Inventory (parity Phase 6b), domain rules. These pin the two decisions a
// counter depends on: stock is a fold of signed movements, and the discount a
// sale applies is the best one that is actually live on that date.

func TestSummariseInventoryFoldsSignedMovements(t *testing.T) {
	moves := []InventoryMovement{
		{ID: "a", ProductID: "p", Direction: InventoryDirectionIn, Quantity: 10, At: "2026-11-01"},
		{ID: "b", ProductID: "p", Direction: InventoryDirectionOut, Quantity: 3, At: "2026-11-02"},
		{ID: "c", ProductID: "p", Direction: InventoryDirectionIn, Quantity: 2, At: "2026-11-03"},
	}
	got := SummariseInventory(moves)
	if got.In != 12 || got.Out != 3 || got.Stock != 9 || got.Moves != 3 {
		t.Fatalf("summary = %+v, want in 12 / out 3 / stock 9 / 3 moves", got)
	}
	if got.LastMoved != "2026-11-03" {
		t.Fatalf("last moved = %q", got.LastMoved)
	}
	if empty := SummariseInventory(nil); empty.Stock != 0 || empty.Moves != 0 {
		t.Fatalf("empty summary = %+v", empty)
	}
}

func TestInventoryReasonDirection(t *testing.T) {
	cases := map[string]string{
		InventoryReasonReceipt:  InventoryDirectionIn,
		InventoryReasonReturn:   InventoryDirectionIn,
		InventoryReasonSale:     InventoryDirectionOut,
		InventoryReasonIssue:    InventoryDirectionOut,
		InventoryReasonDamage:   InventoryDirectionOut,
		InventoryReasonTransfer: InventoryDirectionOut,
	}
	for reason, want := range cases {
		got, ok := InventoryReasonDirection(reason)
		if !ok || got != want {
			t.Errorf("%s = %q/%v, want %q", reason, got, ok, want)
		}
	}
	if _, ok := InventoryReasonDirection(InventoryReasonAdjustment); ok {
		t.Error("adjustment must not imply a direction")
	}
	if _, ok := InventoryReasonDirection("nonsense"); ok {
		t.Error("unknown reason must not resolve")
	}
}

func TestDiscountAmountRoundsToWholeGHS(t *testing.T) {
	cases := []struct{ subtotal, percent, want int }{
		{0, 10, 0},
		{10, 0, 0},
		{10, 20, 2},
		{5, 10, 1},      // 0.5 rounds up, never a fraction of a cedi
		{3, 50, 2},      // 1.5 rounds up
		{100, 150, 100}, // clamped
	}
	for _, c := range cases {
		if got := DiscountAmount(c.subtotal, c.percent); got != c.want {
			t.Errorf("DiscountAmount(%d, %d) = %d, want %d",
				c.subtotal, c.percent, got, c.want)
		}
	}
}

func TestBestDiscountPicksTheHighestLiveRule(t *testing.T) {
	product := InventoryProduct{ID: "P1", CategoryID: "C1", SalePrice: 10}
	groups := []InventoryGroup{
		{ID: "G1", ProductIDs: []string{"P1"}, DiscountPct: 5, Active: true},
		{ID: "G2", ProductIDs: []string{"P1"}, DiscountPct: 40, Active: false},
	}
	discounts := []InventoryDiscount{
		{ID: "D1", Scope: InventoryDiscountProduct, TargetID: "P1", Percent: 10, Active: true},
		{ID: "D2", Scope: InventoryDiscountCategory, TargetID: "C1", Percent: 25, Active: true,
			StartsAt: "2026-11-01", EndsAt: "2026-11-30"},
		{ID: "D3", Scope: InventoryDiscountGroup, TargetID: "G1", Percent: 15, Active: true},
	}

	best, ok := BestDiscount(product, groups, discounts, "2026-11-17")
	if !ok || best.Percent != 25 || best.ID != "D2" {
		t.Fatalf("in window = %+v/%v, want D2 at 25%%", best, ok)
	}

	// Outside the category window the next best live rule wins: the group
	// default, which is not a dated row but still a discount.
	best, ok = BestDiscount(product, groups, discounts, "2026-12-02")
	if !ok || best.Percent != 15 || best.ID != "D3" {
		t.Fatalf("after window = %+v/%v, want D3 at 15%%", best, ok)
	}

	// With only the standing group default left, it still applies.
	best, ok = BestDiscount(product, groups, nil, "2026-12-02")
	if !ok || best.Percent != 5 || best.ID != "G1" {
		t.Fatalf("group default = %+v/%v, want G1 at 5%%", best, ok)
	}

	// An archived product group is not a live discount.
	if _, ok := BestDiscount(product, groups[1:], nil, "2026-12-02"); ok {
		t.Fatal("inactive group must not discount")
	}

	// A product no rule names has no discount.
	other := InventoryProduct{ID: "P2", CategoryID: "C2"}
	if _, ok := BestDiscount(other, groups, discounts, "2026-11-17"); ok {
		t.Fatal("unrelated product must not inherit a discount")
	}
}
