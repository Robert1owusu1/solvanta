package httpapi

import (
	"net/http"
	"testing"

	"solvanta/backend/internal/domain"
)

// Retail POS (parity Phase 6c).
//
// The counter's contract is that one sale moves stock and money together:
// there is no state in which the shelf is short but the drawer is untouched.
// These tests sell the Phase 6b catalogue and pin the totals, the replay and
// the refused oversell against the derived till.

func TestRetailSalePostsStockAndTillOnce(t *testing.T) {
	_, r := phase5Server(t)
	hdr := bearerTok(login(t, r, "head@school.gh", "head123"))
	_, productID := inventoryCatalogue(t, r, hdr) // sale 5, cost 3
	receiveInto(t, r, hdr, productID, 10)

	// A 10% basket promotion with no minimum: 2 books = 10 GHS, 1 GHS off.
	rec := do(r, "POST", "/api/retail/discounts",
		`{"name":"Launch week","kind":"percent","value":10,"minSubtotal":0}`, hdr)
	if rec.Code != http.StatusOK {
		t.Fatalf("create retail discount: %d %s", rec.Code, rec.Body.String())
	}

	saleBody := `{"id":"RTLS-FIXED-1","reference":"T-1","method":"cash",` +
		`"amountPaid":20,"lines":[{"productId":"` + productID + `","quantity":2}]}`
	rec = do(r, "POST", "/api/retail/sales", saleBody, hdr)
	if rec.Code != http.StatusCreated {
		t.Fatalf("retail sale: %d %s", rec.Code, rec.Body.String())
	}
	var sale domain.RetailSale
	decodeRec(t, rec, &sale)
	if sale.Subtotal != 10 || sale.LineDiscount != 0 ||
		sale.BasketDiscount != 1 || sale.Discount != 1 ||
		sale.Total != 9 || sale.Change != 11 {
		t.Fatalf("sale totals = %+v, want 10 / 0 / 1 / 9 / change 11", sale)
	}
	if sale.TillMovementID == "" {
		t.Fatal("sale did not name its till movement")
	}
	if len(sale.Lines) != 1 || sale.Lines[0].UnitPrice != 5 ||
		sale.Lines[0].StockAfterSale != 8 {
		t.Fatalf("sale line = %+v, want price 5 and 8 left", sale.Lines[0])
	}

	// The stock ledger and the drawer both moved by exactly one sale.
	var product domain.InventoryProduct
	rec = do(r, "GET", "/api/inventory/products/"+productID, "", hdr)
	decodeRec(t, rec, &product)
	if product.Stock != 8 {
		t.Fatalf("stock = %d, want 8", product.Stock)
	}
	var till domain.RetailTill
	rec = do(r, "GET", "/api/retail/till", "", hdr)
	if rec.Code != http.StatusOK {
		t.Fatalf("till: %d %s", rec.Code, rec.Body.String())
	}
	decodeRec(t, rec, &till)
	if till.Balance != 9 || till.In != 9 || till.Out != 0 ||
		till.Sales != 1 || till.Revenue != 9 {
		t.Fatalf("till = %+v, want balance/in 9, revenue 9, one sale", till)
	}
	if len(till.ByMethod) != 1 || till.ByMethod[0].Method != "cash" ||
		till.ByMethod[0].Balance != 9 {
		t.Fatalf("till by method = %+v", till.ByMethod)
	}
	if len(till.Entries) != 1 || till.Entries[0].SaleID != sale.ID ||
		till.Entries[0].Amount != 9 {
		t.Fatalf("till entries = %+v", till.Entries)
	}

	// The replay is the same sale: no second stock-out, no second till row.
	rec = do(r, "POST", "/api/retail/sales", saleBody, hdr)
	if rec.Code != http.StatusOK {
		t.Fatalf("replayed sale: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(r, "GET", "/api/retail/sales", "", hdr)
	var sales []domain.RetailSale
	decodeRec(t, rec, &sales)
	if len(sales) != 1 {
		t.Fatalf("sales = %d, want one", len(sales))
	}
	rec = do(r, "GET", "/api/inventory/products/"+productID, "", hdr)
	decodeRec(t, rec, &product)
	if product.Stock != 8 {
		t.Fatalf("stock after replay = %d, want 8", product.Stock)
	}
	rec = do(r, "GET", "/api/retail/till", "", hdr)
	decodeRec(t, rec, &till)
	if till.Balance != 9 || len(till.Entries) != 1 {
		t.Fatalf("till after replay = %+v", till)
	}

	// An oversell is refused and leaves both the shelf and the drawer alone.
	rec = do(r, "POST", "/api/retail/sales",
		`{"lines":[{"productId":"`+productID+`","quantity":99}]}`, hdr)
	if rec.Code != http.StatusConflict {
		t.Fatalf("oversell = %d %s, want 409", rec.Code, rec.Body.String())
	}
	rec = do(r, "GET", "/api/retail/till", "", hdr)
	decodeRec(t, rec, &till)
	if till.Balance != 9 || till.Sales != 1 {
		t.Fatalf("till after failed sale = %+v, want unchanged", till)
	}

	// Paying less than the total is rejected before any write.
	rec = do(r, "POST", "/api/retail/sales",
		`{"amountPaid":1,"lines":[{"productId":"`+productID+`","quantity":1}]}`, hdr)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("underpay = %d %s, want 400", rec.Code, rec.Body.String())
	}
}

func TestRetailBasketDiscountRespectsMinimumAndLineDiscounts(t *testing.T) {
	_, r := phase5Server(t)
	hdr := bearerTok(login(t, r, "head@school.gh", "head123"))
	_, productID := inventoryCatalogue(t, r, hdr)
	receiveInto(t, r, hdr, productID, 20)

	// 20% off the product from the Phase 6b catalogue, then GHS 5 off a
	// basket of at least GHS 12.
	if rec := do(r, "POST", "/api/inventory/discounts",
		`{"name":"Book week","scope":"product","targetId":"`+productID+`","percent":20}`, hdr); rec.Code != http.StatusOK {
		t.Fatalf("inventory discount: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(r, "POST", "/api/retail/discounts",
		`{"name":"Big basket","kind":"amount","value":5,"minSubtotal":12}`, hdr); rec.Code != http.StatusOK {
		t.Fatalf("retail discount: %d %s", rec.Code, rec.Body.String())
	}

	sell := func(qty int) domain.RetailSale {
		t.Helper()
		rec := do(r, "POST", "/api/retail/sales",
			`{"lines":[{"productId":"`+productID+`","quantity":`+itoa(qty)+`}]}`, hdr)
		if rec.Code != http.StatusCreated {
			t.Fatalf("sale %d: %d %s", qty, rec.Code, rec.Body.String())
		}
		var sale domain.RetailSale
		decodeRec(t, rec, &sale)
		return sale
	}

	// 2 books: 10 GHS, line discount 2, after lines 8 — below the minimum.
	small := sell(2)
	if small.Subtotal != 10 || small.LineDiscount != 2 ||
		small.BasketDiscount != 0 || small.Total != 8 {
		t.Fatalf("small sale = %+v, want 10 / 2 / 0 / 8", small)
	}

	// 3 books: 15 GHS, line discount 3, after lines 12 — the minimum is met,
	// so the flat GHS 5 promotion applies on top.
	large := sell(3)
	if large.Subtotal != 15 || large.LineDiscount != 3 ||
		large.BasketDiscount != 5 || large.Discount != 8 || large.Total != 7 {
		t.Fatalf("large sale = %+v, want 15 / 3 / 5 / 8 / 7", large)
	}

	// A future-dated promotion is not live, and an archived one is ignored.
	if rec := do(r, "POST", "/api/retail/discounts",
		`{"name":"Next term","kind":"percent","value":50,"startsAt":"2999-01-01"}`, hdr); rec.Code != http.StatusOK {
		t.Fatalf("future discount: %d %s", rec.Code, rec.Body.String())
	}
	none := sell(1)
	if none.BasketDiscount != 0 {
		t.Fatalf("future promotion applied: %+v", none)
	}

	// Validation: a percentage over 100, a zero amount and a duplicate name.
	if rec := do(r, "POST", "/api/retail/discounts",
		`{"name":"Too much","kind":"percent","value":101}`, hdr); rec.Code != http.StatusBadRequest {
		t.Fatalf("percent 101 = %d, want 400", rec.Code)
	}
	if rec := do(r, "POST", "/api/retail/discounts",
		`{"name":"Nothing","kind":"amount","value":0}`, hdr); rec.Code != http.StatusBadRequest {
		t.Fatalf("amount 0 = %d, want 400", rec.Code)
	}
	if rec := do(r, "POST", "/api/retail/discounts",
		`{"name":"big BASKET","kind":"percent","value":5}`, hdr); rec.Code != http.StatusConflict {
		t.Fatalf("duplicate name = %d, want 409", rec.Code)
	}

	// A sale for a product that is not on sale is refused.
	if rec := do(r, "PUT", "/api/inventory/products/"+productID,
		`{"name":"Exercise book","costPrice":3,"salePrice":5,"active":false}`, hdr); rec.Code != http.StatusOK {
		t.Fatalf("archive product: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(r, "POST", "/api/retail/sales",
		`{"lines":[{"productId":"`+productID+`","quantity":1}]}`, hdr); rec.Code != http.StatusConflict {
		t.Fatalf("archived product sale = %d, want 409", rec.Code)
	}
}
