package domain

import "testing"

// Retail POS (parity Phase 6c), domain rules. A basket promotion is a cedi
// reduction on the whole sale, so it must never exceed the subtotal, never
// apply below its minimum, and always be the best live rule for the date.

func TestRetailDiscountReduction(t *testing.T) {
	cases := []struct {
		name     string
		discount RetailDiscount
		subtotal int
		want     int
	}{
		{"percent rounds to whole cedi", RetailDiscount{Kind: RetailDiscountPercent, Value: 10}, 15, 2},
		{"flat amount", RetailDiscount{Kind: RetailDiscountAmount, Value: 5}, 15, 5},
		{"flat amount capped", RetailDiscount{Kind: RetailDiscountAmount, Value: 50}, 15, 15},
		{"percent capped", RetailDiscount{Kind: RetailDiscountPercent, Value: 100}, 15, 15},
		{"empty basket", RetailDiscount{Kind: RetailDiscountAmount, Value: 5}, 0, 0},
	}
	for _, c := range cases {
		if got := c.discount.Reduction(c.subtotal); got != c.want {
			t.Errorf("%s: Reduction(%d) = %d, want %d",
				c.name, c.subtotal, got, c.want)
		}
	}
}

func TestRetailBasketDiscountPicksBestLivePromotion(t *testing.T) {
	promos := []RetailDiscount{
		{ID: "R1", Name: "ten percent", Kind: RetailDiscountPercent, Value: 10, Active: true},
		{ID: "R2", Name: "five off", Kind: RetailDiscountAmount, Value: 5, MinSubtotal: 12, Active: true},
		{ID: "R3", Name: "archived", Kind: RetailDiscountAmount, Value: 50, Active: false},
		{ID: "R4", Name: "future", Kind: RetailDiscountAmount, Value: 50,
			Active: true, StartsAt: "2999-01-01"},
	}
	// GHS 20: 10% = 2, flat 5 with minimum 12 wins.
	best, amount, ok := RetailBasketDiscount(promos, 20, "2026-11-17")
	if !ok || best.ID != "R2" || amount != 5 {
		t.Fatalf("at 20 = %+v / %d / %v, want R2 5", best, amount, ok)
	}
	// GHS 10: the flat promotion's minimum is not met; 10% = 1.
	best, amount, ok = RetailBasketDiscount(promos, 10, "2026-11-17")
	if !ok || best.ID != "R1" || amount != 1 {
		t.Fatalf("at 10 = %+v / %d / %v, want R1 1", best, amount, ok)
	}
	// GHS 50 after the flat's window: 10% = 5 ties with the flat 5; the
	// lower id wins so a preview and a receipt agree.
	best, amount, ok = RetailBasketDiscount(promos, 50, "2026-11-17")
	if !ok || best.ID != "R1" || amount != 5 {
		t.Fatalf("tie at 50 = %+v / %d / %v, want R1 5", best, amount, ok)
	}
	// An archived or future promotion alone never discounts.
	if _, _, ok := RetailBasketDiscount(promos[2:], 50, "2026-11-17"); ok {
		t.Fatal("archived/future promotions must not apply")
	}
	// Empty basket or no promotions: nothing applies.
	if _, _, ok := RetailBasketDiscount(nil, 50, "2026-11-17"); ok {
		t.Fatal("no promotions must not discount")
	}
	if _, _, ok := RetailBasketDiscount(promos, 0, "2026-11-17"); ok {
		t.Fatal("an empty basket must not discount")
	}
}

func TestSummariseRetailTillFoldsDrawerAndSales(t *testing.T) {
	moves := []RetailTillMovement{
		{ID: "T1", SaleID: "S1", Direction: RetailDirectionIn, Method: "cash", Amount: 9, At: "2026-11-17 09:00"},
		{ID: "T2", SaleID: "S2", Direction: RetailDirectionIn, Method: "momo", Amount: 4, At: "2026-11-17 10:00"},
		{ID: "T3", SaleID: "S1", Direction: RetailDirectionOut, Method: "cash", Amount: 2, At: "2026-11-17 11:00"},
	}
	sales := []RetailSale{{ID: "S1", Total: 9}, {ID: "S2", Total: 4}}

	got := SummariseRetailTill(moves, sales)
	if got.In != 13 || got.Out != 2 || got.Balance != 11 {
		t.Fatalf("till totals = %+v, want in 13 / out 2 / balance 11", got)
	}
	if got.Sales != 2 || got.Revenue != 13 {
		t.Fatalf("sales = %d / revenue %d, want 2 / 13", got.Sales, got.Revenue)
	}
	if len(got.ByMethod) != 2 || got.ByMethod[0].Method != "cash" ||
		got.ByMethod[0].Balance != 7 || got.ByMethod[1].Method != "momo" ||
		got.ByMethod[1].Balance != 4 {
		t.Fatalf("by method = %+v, want cash 7 then momo 4", got.ByMethod)
	}
	if len(got.Entries) != 3 || got.Entries[0].ID != "T3" ||
		got.Entries[2].ID != "T1" {
		t.Fatalf("entries = %+v, want newest first", got.Entries)
	}
}
