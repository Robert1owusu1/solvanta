package httpapi

import (
	"net/http"
	"testing"

	"solvanta/backend/internal/domain"
)

// Inventory (parity Phase 6b).
//
// These tests pin the properties that matter for a shop: on-hand stock is the
// fold of movements, a sale takes the goods exactly once even when the request
// is replayed, and a price or discount is the server's, never the client's.

func inventoryCatalogue(t *testing.T, r http.Handler, hdr map[string]string) (string, string) {
	t.Helper()
	rec := do(r, "POST", "/api/inventory/categories", `{"name":"Stationery"}`, hdr)
	if rec.Code != http.StatusOK {
		t.Fatalf("create category: %d %s", rec.Code, rec.Body.String())
	}
	var cat domain.InventoryCategory
	decodeRec(t, rec, &cat)

	rec = do(r, "POST", "/api/inventory/products",
		`{"name":"Exercise book","sku":"EXB-1","categoryId":"`+cat.ID+
			`","unit":"book","costPrice":3,"salePrice":5,"reorderLevel":2}`, hdr)
	if rec.Code != http.StatusOK {
		t.Fatalf("create product: %d %s", rec.Code, rec.Body.String())
	}
	var p domain.InventoryProduct
	decodeRec(t, rec, &p)
	return cat.ID, p.ID
}

func receiveInto(t *testing.T, r http.Handler, hdr map[string]string, productID string, qty int) string {
	t.Helper()
	rec := do(r, "POST", "/api/inventory/batches",
		`{"productId":"`+productID+`","batchNo":"B-1","unitCost":3,"quantity":`+
			itoa(qty)+`}`, hdr)
	if rec.Code != http.StatusCreated {
		t.Fatalf("receive batch: %d %s", rec.Code, rec.Body.String())
	}
	var b domain.InventoryBatch
	decodeRec(t, rec, &b)
	if b.Quantity != qty {
		t.Fatalf("batch quantity = %d, want %d", b.Quantity, qty)
	}
	return b.ID
}

func TestInventoryStockIsTheFoldAndASaleWritesItOnce(t *testing.T) {
	_, r := phase5Server(t)
	hdr := bearerTok(login(t, r, "head@school.gh", "head123"))

	catID, productID := inventoryCatalogue(t, r, hdr)
	receiveInto(t, r, hdr, productID, 10)

	var p domain.InventoryProduct
	rec := do(r, "GET", "/api/inventory/products/"+productID, "", hdr)
	if rec.Code != http.StatusOK {
		t.Fatalf("read product: %d %s", rec.Code, rec.Body.String())
	}
	decodeRec(t, rec, &p)
	if p.Stock != 10 || p.StockValue != 30 || p.Status != "ok" {
		t.Fatalf("product after receipt = %+v, want stock 10 / value 30 / ok", p)
	}
	if p.CategoryName != "Stationery" {
		t.Fatalf("category name = %q", p.CategoryName)
	}

	// A 20% product discount is picked up by the sale; the client sends only
	// product and quantity (and its bogus "unitPrice" is ignored).
	rec = do(r, "POST", "/api/inventory/discounts",
		`{"name":"Book week","scope":"product","targetId":"`+productID+`","percent":20}`, hdr)
	if rec.Code != http.StatusOK {
		t.Fatalf("create discount: %d %s", rec.Code, rec.Body.String())
	}

	sale := `{"id":"SAL-FIXED-1","method":"cash","amountPaid":100,` +
		`"lines":[{"productId":"` + productID + `","quantity":2,"unitPrice":1}]}`
	rec = do(r, "POST", "/api/inventory/sales", sale, hdr)
	if rec.Code != http.StatusCreated {
		t.Fatalf("sale: %d %s", rec.Code, rec.Body.String())
	}
	var got domain.InventorySale
	decodeRec(t, rec, &got)
	if got.Subtotal != 10 || got.Discount != 2 || got.Total != 8 || got.Change != 92 {
		t.Fatalf("sale totals = %+v, want 10 / 2 / 8 / 92", got)
	}
	line := got.Lines[0]
	if line.UnitPrice != 5 || line.DiscountPct != 20 || line.Discount != 2 ||
		line.Total != 8 || line.StockAfterSale != 8 {
		t.Fatalf("sale line = %+v, want catalogue price 5, 20%%, total 8, stock 8", line)
	}

	// Replaying the same sale id is the same sale, not a second one.
	rec = do(r, "POST", "/api/inventory/sales", sale, hdr)
	if rec.Code != http.StatusOK {
		t.Fatalf("replayed sale: %d %s", rec.Code, rec.Body.String())
	}
	var sales []domain.InventorySale
	rec = do(r, "GET", "/api/inventory/sales", "", hdr)
	decodeRec(t, rec, &sales)
	if len(sales) != 1 {
		t.Fatalf("sales = %d, want one (replay is idempotent)", len(sales))
	}
	rec = do(r, "GET", "/api/inventory/products/"+productID, "", hdr)
	decodeRec(t, rec, &p)
	if p.Stock != 8 {
		t.Fatalf("stock after replay = %d, want 8", p.Stock)
	}

	// Overselling is refused and leaves the shelf untouched.
	rec = do(r, "POST", "/api/inventory/sales",
		`{"lines":[{"productId":"`+productID+`","quantity":99}]}`, hdr)
	if rec.Code != http.StatusConflict {
		t.Fatalf("oversell = %d %s, want 409", rec.Code, rec.Body.String())
	}
	rec = do(r, "GET", "/api/inventory/products/"+productID, "", hdr)
	decodeRec(t, rec, &p)
	if p.Stock != 8 {
		t.Fatalf("stock after failed sale = %d, want 8", p.Stock)
	}

	// An adjustment out is a movement like any other, and the derived status
	// follows the reorder level.
	rec = do(r, "POST", "/api/inventory/movements",
		`{"productId":"`+productID+`","reason":"adjustment","direction":"out","quantity":6}`,
		hdr)
	if rec.Code != http.StatusCreated {
		t.Fatalf("adjustment: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(r, "GET", "/api/inventory/products/"+productID, "", hdr)
	decodeRec(t, rec, &p)
	if p.Stock != 2 || p.Status != "low" {
		t.Fatalf("product after adjustment = stock %d / %s, want 2 / low", p.Stock, p.Status)
	}

	var low []domain.InventoryStockRow
	rec = do(r, "GET", "/api/inventory/reports/low-stock", "", hdr)
	decodeRec(t, rec, &low)
	if len(low) != 1 || low[0].ProductID != productID {
		t.Fatalf("low stock report = %+v", low)
	}

	// The category is in use, so it cannot be deleted (the history would be
	// orphaned); the product has movements too, so it must be archived.
	if rec = do(r, "DELETE", "/api/inventory/categories/"+catID, "", hdr); rec.Code != http.StatusConflict {
		t.Fatalf("delete used category = %d, want 409", rec.Code)
	}
	if rec = do(r, "DELETE", "/api/inventory/products/"+productID, "", hdr); rec.Code != http.StatusConflict {
		t.Fatalf("delete used product = %d, want 409", rec.Code)
	}
}

func TestInventoryBatchMustBelongToItsProduct(t *testing.T) {
	_, r := phase5Server(t)
	hdr := bearerTok(login(t, r, "head@school.gh", "head123"))
	_, first := inventoryCatalogue(t, r, hdr)
	rec := do(r, "POST", "/api/inventory/products",
		`{"name":"Pen","costPrice":1,"salePrice":2}`, hdr)
	var second domain.InventoryProduct
	decodeRec(t, rec, &second)
	batchID := receiveInto(t, r, hdr, first, 4)

	rec = do(r, "POST", "/api/inventory/movements",
		`{"productId":"`+second.ID+`","batchId":"`+batchID+
			`","reason":"adjustment","direction":"in","quantity":1}`, hdr)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("cross-product batch = %d %s, want 400", rec.Code, rec.Body.String())
	}

	// A sale price cannot be supplied by the client: the catalogue decides.
	rec = do(r, "POST", "/api/inventory/sales",
		`{"lines":[{"productId":"`+second.ID+`","quantity":2}]}`, hdr)
	if rec.Code != http.StatusConflict {
		t.Fatalf("sale with no stock = %d %s, want 409", rec.Code, rec.Body.String())
	}
	receiveInto(t, r, hdr, second.ID, 3)
	rec = do(r, "POST", "/api/inventory/sales",
		`{"lines":[{"productId":"`+second.ID+`","quantity":2,"unitPrice":999}]}`, hdr)
	if rec.Code != http.StatusCreated {
		t.Fatalf("sale: %d %s", rec.Code, rec.Body.String())
	}
	var sale domain.InventorySale
	decodeRec(t, rec, &sale)
	if sale.Lines[0].UnitPrice != 2 || sale.Total != 4 {
		t.Fatalf("client price leaked: %+v", sale.Lines[0])
	}
}

func TestInventoryAnalyticsProjectTheSameRows(t *testing.T) {
	_, r := phase5Server(t)
	hdr := bearerTok(login(t, r, "head@school.gh", "head123"))
	catID, productID := inventoryCatalogue(t, r, hdr)
	receiveInto(t, r, hdr, productID, 10)
	if rec := do(r, "POST", "/api/inventory/sales",
		`{"method":"cash","lines":[{"productId":"`+productID+`","quantity":4}]}`,
		hdr); rec.Code != http.StatusCreated {
		t.Fatalf("sale: %d %s", rec.Code, rec.Body.String())
	}

	var overview domain.InventoryOverview
	rec := do(r, "GET", "/api/inventory-analytics/overview", "", hdr)
	if rec.Code != http.StatusOK {
		t.Fatalf("overview: %d %s", rec.Code, rec.Body.String())
	}
	decodeRec(t, rec, &overview)
	if overview.Sales != 1 || overview.Revenue != 20 || overview.UnitsSold != 4 ||
		overview.StockUnits != 6 || overview.StockValue != 18 {
		t.Fatalf("overview = %+v", overview)
	}
	if overview.From == "" || overview.To == "" {
		t.Fatalf("overview did not name its window: %+v", overview)
	}

	var byCat []domain.InventoryCategoryRow
	rec = do(r, "GET", "/api/inventory-analytics/by-category", "", hdr)
	decodeRec(t, rec, &byCat)
	if len(byCat) != 1 || byCat[0].CategoryID != catID || byCat[0].Units != 6 ||
		byCat[0].Value != 18 {
		t.Fatalf("by category = %+v", byCat)
	}

	var trends []domain.InventoryTrendPoint
	rec = do(r, "GET", "/api/inventory-analytics/sales-trends", "", hdr)
	decodeRec(t, rec, &trends)
	if len(trends) != 1 || trends[0].Sales != 1 || trends[0].Units != 4 ||
		trends[0].Revenue != 20 {
		t.Fatalf("trends = %+v", trends)
	}

	var top []domain.InventoryProductRow
	rec = do(r, "GET", "/api/inventory-analytics/top-products", "", hdr)
	decodeRec(t, rec, &top)
	if len(top) != 1 || top[0].ProductID != productID || top[0].Units != 4 ||
		top[0].Revenue != 20 || top[0].Stock != 6 {
		t.Fatalf("top products = %+v", top)
	}
}
