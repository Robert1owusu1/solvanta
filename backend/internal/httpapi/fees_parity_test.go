package httpapi

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
)

// Finance parity (Phase 2): the fee type catalogue, bulk invoice generation /
// voiding, bulk fee structures and the analytics projections. Every test runs
// against the seeded in-memory store so the same behaviour is exercised
// without Postgres; the store interface is shared, so the Postgres
// implementation answers the same shapes.

func financeHdr(t *testing.T, r *gin.Engine, email, pw string) map[string]string {
	t.Helper()
	return map[string]string{"Authorization": "Bearer " + login(t, r, email, pw)}
}

func fetchJSON(t *testing.T, r *gin.Engine, path string, hdr map[string]string, v any) {
	t.Helper()
	rec := do(r, http.MethodGet, path, "", hdr)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: got %d %s", path, rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
		t.Fatalf("decode GET %s: %v — %s", path, err, rec.Body.String())
	}
}

func TestFeeTypeCatalogueCRUD(t *testing.T) {
	r, st := newFeesServer(t)
	bursar := financeHdr(t, r, "bursar@school.gh", "bursar123")

	var types []domain.FeeType
	fetchJSON(t, r, "/api/fees/types", bursar, &types)
	if len(types) != 4 {
		t.Fatalf("seed catalogue has %d fee types, want 4: %+v", len(types), types)
	}

	rec := do(r, http.MethodPost, "/api/fees/types",
		`{"name":"Boarding fee","defaultAmount":900,"appliesTo":"class","classId":"JHS2A","description":"Termly boarding"}`,
		bursar)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create fee type: got %d %s", rec.Code, rec.Body.String())
	}
	var created domain.FeeType
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created: %v", err)
	}
	if created.ID == "" || !created.Active || created.DefaultAmount != 900 {
		t.Fatalf("created fee type is wrong: %+v", created)
	}

	rec = do(r, http.MethodPut, "/api/fees/types/"+created.ID,
		`{"name":"Boarding fee (termly)","defaultAmount":950,"appliesTo":"class","classId":"JHS2A"}`,
		bursar)
	if rec.Code != http.StatusOK {
		t.Fatalf("update fee type: got %d %s", rec.Code, rec.Body.String())
	}
	got, ok := st.FeeTypeByID(created.ID)
	if !ok || got.Name != "Boarding fee (termly)" || got.DefaultAmount != 950 || !got.Active {
		t.Fatalf("stored fee type after update: %+v (found=%v)", got, ok)
	}

	// Validation is at the boundary, before anything is written.
	for name, body := range map[string]string{
		"missing name":   `{"defaultAmount":10}`,
		"negative money": `{"name":"Bad","defaultAmount":-5}`,
		"bad scope":      `{"name":"Bad","appliesTo":"everyone"}`,
	} {
		rec := do(r, http.MethodPost, "/api/fees/types", body, bursar)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: got %d %s, want 400", name, rec.Code, rec.Body.String())
		}
	}

	rec = do(r, http.MethodDelete, "/api/fees/types/"+created.ID, "", bursar)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete fee type: got %d %s", rec.Code, rec.Body.String())
	}
	if _, ok := st.FeeTypeByID(created.ID); ok {
		t.Fatal("deleted fee type is still in the store")
	}
}

func TestBulkGenerateInvoicesIsIdempotentPerStudentTermType(t *testing.T) {
	r, st := newFeesServer(t)
	bursar := financeHdr(t, r, "bursar@school.gh", "bursar123")
	before := len(st.Invoices())

	payload := `{"classId":"JHS2A","term":"Term 2 · 2026/2027",` +
		`"issueDate":"2027-01-11","dueDate":"2027-02-10",` +
		`"feeTypeIds":["FEE-EXAM","FEE-FEEDING"]}`

	rec := do(r, http.MethodPost, "/api/fees/invoices/bulk-generate", payload, bursar)
	if rec.Code != http.StatusOK {
		t.Fatalf("bulk generate: got %d %s", rec.Code, rec.Body.String())
	}
	var first bulkReport
	if err := json.Unmarshal(rec.Body.Bytes(), &first); err != nil {
		t.Fatalf("decode bulk report: %v", err)
	}
	if first.Created != 6 || first.Skipped != 0 || first.Failed != 0 {
		t.Fatalf("first run = %+v, want 6 created for JHS2A", first)
	}
	if got := len(st.Invoices()); got != before+6 {
		t.Fatalf("invoices after first run = %d, want %d", got, before+6)
	}
	for _, inv := range st.Invoices() {
		if inv.Term != "Term 2 · 2026/2027" {
			continue
		}
		if len(inv.LineItems) != 2 {
			t.Fatalf("generated invoice has %d lines, want 2: %+v", len(inv.LineItems), inv)
		}
		if inv.Total() != 600 {
			t.Fatalf("generated invoice total = %d, want 600 (150 exam + 450 feeding)", inv.Total())
		}
		for _, li := range inv.LineItems {
			if li.FeeTypeID == "" {
				t.Fatalf("generated line lost its fee type id: %+v", li)
			}
		}
	}

	// Pressing the button again must not bill the same pupil twice.
	rec = do(r, http.MethodPost, "/api/fees/invoices/bulk-generate", payload, bursar)
	if rec.Code != http.StatusOK {
		t.Fatalf("bulk generate replay: got %d %s", rec.Code, rec.Body.String())
	}
	var replay bulkReport
	if err := json.Unmarshal(rec.Body.Bytes(), &replay); err != nil {
		t.Fatalf("decode replay: %v", err)
	}
	if replay.Created != 0 || replay.Skipped != 6 {
		t.Fatalf("replay = %+v, want 0 created and 6 skipped", replay)
	}
	if got := len(st.Invoices()); got != before+6 {
		t.Fatalf("replay added invoices: %d, want %d", got, before+6)
	}

	// A dry run reports but writes nothing.
	rec = do(r, http.MethodPost, "/api/fees/invoices/bulk-generate",
		`{"classId":"JHS1A","term":"Term 3 · 2026/2027","issueDate":"2027-04-12",`+
			`"dueDate":"2027-05-12","feeTypeIds":["FEE-EXAM"],"dryRun":true}`, bursar)
	if rec.Code != http.StatusOK {
		t.Fatalf("dry run: got %d %s", rec.Code, rec.Body.String())
	}
	var dry bulkReport
	_ = json.Unmarshal(rec.Body.Bytes(), &dry)
	if !dry.DryRun || dry.Created != 2 {
		t.Fatalf("dry run = %+v, want a 2-row preview", dry)
	}
	if got := len(st.Invoices()); got != before+6 {
		t.Fatalf("dry run wrote invoices: %d, want %d", got, before+6)
	}
}

func TestBulkVoidKeepsHistoryAndRefusesPaidMoney(t *testing.T) {
	r, st := newFeesServer(t)
	bursar := financeHdr(t, r, "bursar@school.gh", "bursar123")
	parentOf3 := financeHdr(t, r, "adwoa.adjei@school.gh", "parent123")

	paid, unpaid, missing := "", "", "INV-DOES-NOT-EXIST"
	for _, inv := range st.Invoices() {
		switch inv.StudentID {
		case "STU-001":
			paid = inv.ID
		case "STU-003":
			unpaid = inv.ID
		}
	}
	if paid == "" || unpaid == "" {
		t.Fatalf("seed invoices missing (paid=%q unpaid=%q)", paid, unpaid)
	}

	// A reason is mandatory: voiding money is never anonymous.
	rec := do(r, http.MethodPost, "/api/fees/invoices/bulk-void",
		`{"invoiceIds":["`+unpaid+`"]}`, bursar)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("void without reason: got %d %s, want 400", rec.Code, rec.Body.String())
	}

	rec = do(r, http.MethodPost, "/api/fees/invoices/bulk-void",
		`{"invoiceIds":["`+paid+`","`+unpaid+`","`+missing+`"],"reason":"Duplicate term run"}`,
		bursar)
	if rec.Code != http.StatusOK {
		t.Fatalf("bulk void: got %d %s", rec.Code, rec.Body.String())
	}
	var report bulkReport
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatalf("decode void report: %v", err)
	}
	if report.Skipped != 1 || report.Failed != 2 {
		t.Fatalf("void report = %+v, want 1 voided and 2 failures (paid + missing)", report)
	}
	got, ok := st.InvoiceByID(unpaid)
	if !ok || !got.Voided || got.VoidReason != "Duplicate term run" || got.VoidedAt == "" {
		t.Fatalf("voided invoice was not recorded: %+v", got)
	}

	// The family stops seeing a cancelled bill; finance still sees the history.
	var family []domain.Invoice
	fetchJSON(t, r, "/api/invoices", parentOf3, &family)
	for _, inv := range family {
		if inv.ID == unpaid {
			t.Fatalf("voided invoice still visible to the family: %+v", inv)
		}
	}
	rec = do(r, http.MethodGet, "/api/invoices/"+unpaid, "", parentOf3)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("voided invoice detail for family: got %d, want 404", rec.Code)
	}
	var finance []domain.Invoice
	fetchJSON(t, r, "/api/invoices", bursar, &finance)
	found := false
	for _, inv := range finance {
		if inv.ID == unpaid && inv.Voided {
			found = true
		}
	}
	if !found {
		t.Fatal("bursar cannot see the void history")
	}

	// No money may land on a voided bill, and a replayed raise must not
	// resurrect it.
	rec = do(r, http.MethodPost, "/api/payments",
		`{"invoiceId":"`+unpaid+`","studentId":"STU-003","amount":10,"method":"cash",`+
			`"paidAt":"2026-10-01 10:00","recordedBy":"Bursar"}`, bursar)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("payment on voided invoice: got %d %s, want 400", rec.Code, rec.Body.String())
	}
	rec = do(r, http.MethodPost, "/api/invoices",
		`{"id":"`+unpaid+`","studentId":"STU-003","issueDate":"2026-09-07",`+
			`"dueDate":"2026-10-07","term":"Term 1 · 2026/2027",`+
			`"lineItems":[{"name":"Tuition","amount":100}]}`, bursar)
	if rec.Code != http.StatusConflict {
		t.Fatalf("re-raising a voided invoice: got %d %s, want 409", rec.Code, rec.Body.String())
	}
}

func TestFeeAnalyticsAgreeWithTheLedger(t *testing.T) {
	r, st := newFeesServer(t)
	bursar := financeHdr(t, r, "bursar@school.gh", "bursar123")
	term := "Term 1 · 2026/2027"

	var overview domain.FeesOverview
	fetchJSON(t, r, "/api/fees-analytics/overview?term="+url.QueryEscape(term), bursar, &overview)

	// Compute the same numbers straight from the seeded ledger.
	billed, collected, outstanding := 0, 0, 0
	invoiceCount := 0
	for _, inv := range st.Invoices() {
		if inv.Voided || inv.Term != term {
			continue
		}
		billed += inv.Total()
		collected += inv.AmountPaid
		outstanding += inv.Balance()
		invoiceCount++
	}
	if overview.Billed != billed || overview.Collected != collected ||
		overview.Outstanding != outstanding || overview.InvoiceCount != invoiceCount {
		t.Fatalf("overview %+v disagrees with ledger billed=%d collected=%d outstanding=%d invoices=%d",
			overview, billed, collected, outstanding, invoiceCount)
	}
	if overview.StudentCount != 8 {
		t.Fatalf("overview sees %d students, want 8", overview.StudentCount)
	}
	if overview.CollectionRate != collected*100/billed {
		t.Fatalf("collection rate %d, want %d", overview.CollectionRate, collected*100/billed)
	}

	var classes []domain.FeeClassRow
	fetchJSON(t, r, "/api/fees-analytics/by-class?term="+url.QueryEscape(term), bursar, &classes)
	sum := domain.FeeClassRow{}
	for _, row := range classes {
		sum.Billed += row.Billed
		sum.Collected += row.Collected
		sum.Outstanding += row.Outstanding
	}
	if sum.Billed != overview.Billed || sum.Collected != overview.Collected ||
		sum.Outstanding != overview.Outstanding {
		t.Fatalf("by-class totals %+v disagree with overview %+v", sum, overview)
	}
	if len(classes) == 0 {
		t.Fatal("by-class returned no classes")
	}

	var types []domain.FeeTypeRow
	fetchJSON(t, r, "/api/fees-analytics/by-fee-type?term="+url.QueryEscape(term), bursar, &types)
	typeSum := domain.FeeTypeRow{}
	for _, row := range types {
		typeSum.Billed += row.Billed
		typeSum.Collected += row.Collected
		typeSum.Outstanding += row.Outstanding
	}
	if typeSum.Billed != overview.Billed || typeSum.Collected != overview.Collected ||
		typeSum.Outstanding != overview.Outstanding {
		t.Fatalf("by-fee-type totals %+v disagree with overview %+v", typeSum, overview)
	}
	// The seeded catalogue means every type is named, not "name:"-keyed.
	for _, row := range types {
		if row.FeeTypeID == "" || row.Name == "" {
			t.Fatalf("fee type row lost its catalogue identity: %+v", row)
		}
	}

	var debtors []domain.OutstandingBalance
	fetchJSON(t, r, "/api/fees-analytics/outstanding-balances?term="+url.QueryEscape(term), bursar, &debtors)
	debtorSum := 0
	for _, row := range debtors {
		debtorSum += row.Outstanding
		if row.StudentID == "" || row.StudentName == "" || row.Ageing == "" {
			t.Fatalf("incomplete debtor row: %+v", row)
		}
	}
	if debtorSum != overview.Outstanding {
		t.Fatalf("debtor outstanding sums to %d, overview says %d", debtorSum, overview.Outstanding)
	}

	var trends domain.FeePaymentTrends
	fetchJSON(t, r, "/api/fees-analytics/payment-trends?term="+url.QueryEscape(term), bursar, &trends)
	if trends.Total != overview.Collected {
		t.Fatalf("payment trends total %d, overview collected %d", trends.Total, overview.Collected)
	}
	if len(trends.Months) == 0 || len(trends.Methods) == 0 {
		t.Fatalf("payment trends missing points: %+v", trends)
	}
	for _, m := range trends.Methods {
		if m.Method == "" {
			t.Fatalf("trend method row has no key: %+v", m)
		}
	}

	// A term with no bills is all zeroes, not an error and not last term's
	// figures.
	var empty domain.FeesOverview
	fetchJSON(t, r, "/api/fees-analytics/overview?term="+url.QueryEscape("Term 9 · 2099/2100"), bursar, &empty)
	if empty.Billed != 0 || empty.Collected != 0 || empty.Outstanding != 0 {
		t.Fatalf("empty term returned money: %+v", empty)
	}
}

func TestBulkFeeStructuresReportsPerRow(t *testing.T) {
	r, st := newFeesServer(t)
	bursar := financeHdr(t, r, "bursar@school.gh", "bursar123")

	rec := do(r, http.MethodPost, "/api/fees/structures/bulk",
		`{"structures":[`+
			`{"name":"Sports levy","classId":"JHS2A","amount":75,"term":"Term 1 · 2026/2027","dueDate":"2026-10-07","feeTypeId":"FEE-PTA"},`+
			`{"name":"Broken levy","classId":"JHS2A","amount":0},`+
			`{"name":"Ghost class","classId":"JHS9Z","amount":10}`+
			`]}`, bursar)
	if rec.Code != http.StatusOK {
		t.Fatalf("bulk structures: got %d %s", rec.Code, rec.Body.String())
	}
	var report bulkReport
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatalf("decode structure report: %v", err)
	}
	if report.Created != 1 || report.Failed != 2 {
		t.Fatalf("structure report = %+v, want 1 created and 2 errors", report)
	}
	created := report.Results[0]
	if created.ID == "" || created.Amount != 75 {
		t.Fatalf("created structure result is wrong: %+v", created)
	}
	if _, ok := st.FeeStructureByID(created.ID); !ok {
		t.Fatal("created structure is not in the store")
	}
	// The good row survives even when its neighbours fail.
	if len(st.FeeStructures()) < 10 {
		t.Fatalf("seeded + created structures = %d, want at least 10", len(st.FeeStructures()))
	}
}
