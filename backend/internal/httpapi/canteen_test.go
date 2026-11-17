package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"solvanta/backend/internal/domain"
)

// Canteen (parity Phase 6a).
//
// These tests pin the two properties that matter for money: a balance is the
// sum of an append-only ledger (so a replayed write cannot spend twice), and a
// family can only ever see its own purse.

func TestCanteenInitializeIsIdempotentAndChargesTheTermFeeOnce(t *testing.T) {
	_, r := phase5Server(t)
	head := login(t, r, "head@school.gh", "head123")
	hdr := bearerTok(head)

	// The term-fee catalogue is one row per class+term, updated rather than
	// duplicated when the bursar corrects the amount.
	for _, amount := range []string{"25", "30"} {
		rec := do(r, "POST", "/api/canteen/term-fees",
			`{"classId":"JHS2A","amount":`+amount+`}`, hdr)
		if rec.Code != http.StatusOK {
			t.Fatalf("save term fee: %d %s", rec.Code, rec.Body.String())
		}
	}
	var fees []domain.CanteenTermFee
	rec := do(r, "GET", "/api/canteen/term-fees", "", hdr)
	if rec.Code != http.StatusOK {
		t.Fatalf("list term fees: %d", rec.Code)
	}
	json.Unmarshal(rec.Body.Bytes(), &fees)
	if len(fees) != 1 || fees[0].Amount != 30 {
		t.Fatalf("term fee catalogue = %+v, want one row at 30", fees)
	}

	rec = do(r, "POST", "/api/canteen/accounts/initialize", `{"classId":"JHS2A"}`, hdr)
	if rec.Code != http.StatusOK {
		t.Fatalf("initialize: %d %s", rec.Code, rec.Body.String())
	}
	var init struct {
		Term     string `json:"term"`
		Created  int    `json:"created"`
		Existing int    `json:"existing"`
		Failed   int    `json:"failed"`
		Results  []struct {
			StudentID string `json:"studentId"`
			AccountID string `json:"accountId"`
			Status    string `json:"status"`
			TermFee   int    `json:"termFee"`
			Balance   int    `json:"balance"`
		} `json:"results"`
	}
	decodeRec(t, rec, &init)
	if init.Created != 6 || init.Existing != 0 || init.Failed != 0 {
		t.Fatalf("first initialise = %+v, want 6 created", init)
	}
	if init.Term == "" {
		t.Fatal("initialize did not name the term it used")
	}
	for _, row := range init.Results {
		if row.Status != "created" || row.TermFee != 30 || row.Balance != -30 {
			t.Fatalf("row %+v, want created with a 30 GHS fee and -30 balance", row)
		}
	}

	// A second run opens nothing and must not post the fee again.
	rec = do(r, "POST", "/api/canteen/accounts/initialize", `{"classId":"JHS2A"}`, hdr)
	decodeRec(t, rec, &init)
	if init.Created != 0 || init.Existing != 6 {
		t.Fatalf("second initialise = %+v, want 0 created / 6 existing", init)
	}

	accountID := init.Results[0].AccountID
	if accountID == "" {
		// The second response reports existing rows; the first one's id is
		// still addressable through the list.
		var accounts []domain.CanteenAccount
		doRec := do(r, "GET", "/api/canteen/accounts?classId=JHS2A", "", hdr)
		json.Unmarshal(doRec.Body.Bytes(), &accounts)
		if len(accounts) != 6 {
			t.Fatalf("accounts = %+v", accounts)
		}
		accountID = accounts[0].ID
	}
	rec = do(r, "GET", "/api/canteen/transactions?accountId="+accountID, "", hdr)
	var txns []domain.CanteenTransaction
	decodeRec(t, rec, &txns)
	if len(txns) != 1 || txns[0].Kind != domain.CanteenKindCharge || txns[0].Amount != 30 {
		t.Fatalf("ledger = %+v, want exactly one 30 GHS charge", txns)
	}
}

func TestCanteenTopUpPurchaseAndReplay(t *testing.T) {
	_, r := phase5Server(t)
	bursar := login(t, r, "bursar@school.gh", "bursar123")
	hdr := bearerTok(bursar)

	rec := do(r, "POST", "/api/canteen/accounts",
		`{"studentId":"STU-001","termFee":20,"term":"Term 1 · 2026/2027"}`, hdr)
	if rec.Code != http.StatusCreated {
		t.Fatalf("open purse: %d %s", rec.Code, rec.Body.String())
	}
	var account domain.CanteenAccount
	decodeRec(t, rec, &account)
	if account.Balance != -20 {
		t.Fatalf("balance after opening = %d, want -20", account.Balance)
	}

	// The client chooses the ledger id, so the same top-up replayed after a
	// timeout is the same row — not the family's money twice.
	topUp := `{"id":"CTX-TOP-1","accountId":"` + account.ID +
		`","amount":50,"method":"momo","reference":"MOMO-1"}`
	rec = do(r, "POST", "/api/canteen/top-ups", topUp, hdr)
	if rec.Code != http.StatusCreated {
		t.Fatalf("top up: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(r, "POST", "/api/canteen/top-ups", topUp, hdr)
	if rec.Code != http.StatusCreated {
		t.Fatalf("replay top up: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(r, "GET", "/api/canteen/accounts/"+account.ID, "", hdr)
	decodeRec(t, rec, &account)
	if account.Balance != 30 || account.TopUps != 50 {
		t.Fatalf("after top up: balance=%d topUps=%d, want 30/50", account.Balance, account.TopUps)
	}

	rec = do(r, "POST", "/api/canteen/transactions",
		`{"accountId":"`+account.ID+`","kind":"purchase","amount":15,"note":"Rice"}`, hdr)
	if rec.Code != http.StatusCreated {
		t.Fatalf("purchase: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(r, "POST", "/api/canteen/transactions",
		`{"accountId":"`+account.ID+`","kind":"adjustment","direction":"debit","amount":5}`, hdr)
	if rec.Code != http.StatusCreated {
		t.Fatalf("adjustment: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(r, "GET", "/api/canteen/accounts/"+account.ID, "", hdr)
	decodeRec(t, rec, &account)
	if account.Balance != 10 || account.Spent != 15 || account.Charged != 20 {
		t.Fatalf("after spending: %+v", account)
	}

	// Ambiguous or contradictory money is refused rather than guessed.
	for name, body := range map[string]string{
		"zero amount":       `{"accountId":"` + account.ID + `","kind":"purchase","amount":0}`,
		"contradictory way": `{"accountId":"` + account.ID + `","kind":"purchase","direction":"credit","amount":5}`,
		"adjustment no way": `{"accountId":"` + account.ID + `","kind":"adjustment","amount":5}`,
		"unknown kind":      `{"accountId":"` + account.ID + `","kind":"gift","amount":5}`,
		"unknown account":   `{"accountId":"CAN-NOPE","kind":"purchase","amount":5}`,
		"negative top-up":   `{"accountId":"` + account.ID + `","amount":-5}`,
	} {
		if rec := do(r, "POST", "/api/canteen/transactions", body, hdr); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: got %d, want 400 (%s)", name, rec.Code, rec.Body.String())
		}
	}
}

func TestCanteenReadsAreScopedPerFamilyAndMoneyIsFinanceOnly(t *testing.T) {
	_, r := phase5Server(t)
	head := login(t, r, "head@school.gh", "head123")
	hdr := bearerTok(head)

	var ids []string
	for _, student := range []string{"STU-001", "STU-002"} {
		rec := do(r, "POST", "/api/canteen/accounts",
			`{"studentId":"`+student+`","termFee":10}`, hdr)
		if rec.Code != http.StatusCreated {
			t.Fatalf("open %s: %d", student, rec.Code)
		}
		var a domain.CanteenAccount
		decodeRec(t, rec, &a)
		ids = append(ids, a.ID)
	}

	// Ama is linked to STU-001 only.
	parent := bearerTok(login(t, r, "ama.owusu@school.gh", "parent123"))
	rec := do(r, "GET", "/api/canteen/accounts", "", parent)
	var accounts []domain.CanteenAccount
	decodeRec(t, rec, &accounts)
	if len(accounts) != 1 || accounts[0].StudentID != "STU-001" {
		t.Fatalf("parent accounts = %+v, want only STU-001", accounts)
	}
	if rec := do(r, "GET", "/api/canteen/accounts/"+ids[1], "", parent); rec.Code != http.StatusForbidden {
		t.Fatalf("another family's purse: got %d, want 403", rec.Code)
	}
	if rec := do(r, "GET", "/api/canteen/accounts/"+ids[0], "", parent); rec.Code != http.StatusOK {
		t.Fatalf("own purse: got %d", rec.Code)
	}

	student := bearerTok(login(t, r, "kojo.owusu@school.gh", "student123"))
	rec = do(r, "GET", "/api/canteen/transactions?studentId=STU-002", "", student)
	var txns []domain.CanteenTransaction
	decodeRec(t, rec, &txns)
	if len(txns) != 0 {
		t.Fatalf("a pupil read another pupil's ledger: %+v", txns)
	}

	// Arrears and payment mix are school-wide money views.
	for _, path := range []string{"/api/canteen-analytics/overview",
		"/api/canteen-analytics/owing-students", "/api/canteen/accounts/export"} {
		if rec := do(r, "GET", path, "", parent); rec.Code != http.StatusForbidden {
			t.Fatalf("parent %s: got %d, want 403", path, rec.Code)
		}
	}

	// A teacher can see a purse but may not move money; support staff (the
	// canteen desk) may.
	teacher := bearerTok(login(t, r, "efua.mensah@school.gh", "teacher123"))
	if rec := do(r, "POST", "/api/canteen/top-ups",
		`{"accountId":"`+ids[0]+`","amount":5}`, teacher); rec.Code != http.StatusForbidden {
		t.Fatalf("teacher top-up: got %d, want 403", rec.Code)
	}
	if rec := do(r, "GET", "/api/canteen/accounts/"+ids[0], "", teacher); rec.Code != http.StatusOK {
		t.Fatalf("teacher read: got %d", rec.Code)
	}
	staff := bearerTok(login(t, r, "staff@school.gh", "staff123"))
	if rec := do(r, "POST", "/api/canteen/top-ups",
		`{"accountId":"`+ids[0]+`","amount":5}`, staff); rec.Code != http.StatusCreated {
		t.Fatalf("canteen staff top-up: got %d %s", rec.Code, rec.Body.String())
	}
}

func TestCanteenBulkAndAnalyticsDeriveFromOneLedger(t *testing.T) {
	_, r := phase5Server(t)
	bursar := bearerTok(login(t, r, "bursar@school.gh", "bursar123"))

	rec := do(r, "POST", "/api/canteen/accounts/initialize",
		`{"classId":"JHS2A","termFee":10}`, bursar)
	if rec.Code != http.StatusOK {
		t.Fatalf("initialize: %d %s", rec.Code, rec.Body.String())
	}
	var accounts []domain.CanteenAccount
	rec = do(r, "GET", "/api/canteen/accounts?classId=JHS2A", "", bursar)
	decodeRec(t, rec, &accounts)
	byStudent := map[string]domain.CanteenAccount{}
	for _, a := range accounts {
		byStudent[a.StudentID] = a
	}

	// One good row, one unknown account: the good row must survive.
	bulk := `{"transactions":[` +
		`{"accountId":"` + byStudent["STU-001"].ID + `","kind":"topup","amount":40,"method":"momo"},` +
		`{"accountId":"CAN-NOPE","kind":"topup","amount":10},` +
		`{"accountId":"` + byStudent["STU-002"].ID + `","kind":"topup","amount":20,"method":"cash"}` +
		`]}`
	rec = do(r, "POST", "/api/canteen/transactions/bulk", bulk, bursar)
	if rec.Code != http.StatusOK {
		t.Fatalf("bulk: %d %s", rec.Code, rec.Body.String())
	}
	var bulkResp struct {
		Posted  int `json:"posted"`
		Failed  int `json:"failed"`
		Skipped int `json:"skipped"`
		Results []struct {
			Status  string `json:"status"`
			Balance int    `json:"balance"`
		} `json:"results"`
	}
	decodeRec(t, rec, &bulkResp)
	if bulkResp.Posted != 2 || bulkResp.Failed != 1 {
		t.Fatalf("bulk report = %+v", bulkResp)
	}
	if bulkResp.Results[0].Balance != 30 {
		t.Fatalf("STU-001 balance after 40 top-up = %d, want 30", bulkResp.Results[0].Balance)
	}

	// A pupil spends, so one purse is funded and the term-fee-only purses owe.
	rec = do(r, "POST", "/api/canteen/transactions",
		`{"accountId":"`+byStudent["STU-001"].ID+`","kind":"purchase","amount":15}`, bursar)
	if rec.Code != http.StatusCreated {
		t.Fatalf("purchase: %d %s", rec.Code, rec.Body.String())
	}

	var overview domain.CanteenOverview
	rec = do(r, "GET", "/api/canteen-analytics/overview?classId=JHS2A", "", bursar)
	decodeRec(t, rec, &overview)
	if overview.Accounts != 6 || overview.Credits != 60 ||
		overview.Debits != 75 || overview.Balance != -15 {
		t.Fatalf("overview = %+v", overview)
	}
	if overview.OwingStudents != 4 || overview.Owing != 40 {
		t.Fatalf("owing = %d students / %d GHS, want 4/40", overview.OwingStudents, overview.Owing)
	}
	if overview.FundedStudents != 2 {
		t.Fatalf("funded = %d, want 2", overview.FundedStudents)
	}

	var byMethod []domain.CanteenMethodRow
	rec = do(r, "GET", "/api/canteen-analytics/by-payment-method?classId=JHS2A", "", bursar)
	decodeRec(t, rec, &byMethod)
	if len(byMethod) != 2 || byMethod[0].Method != "momo" || byMethod[0].Amount != 40 {
		t.Fatalf("payment mix = %+v", byMethod)
	}

	var owing []domain.CanteenStudentRow
	rec = do(r, "GET", "/api/canteen-analytics/owing-students?classId=JHS2A", "", bursar)
	decodeRec(t, rec, &owing)
	if len(owing) != 4 || owing[0].Owed != 10 {
		t.Fatalf("owing rows = %+v", owing)
	}
	for _, row := range owing {
		if row.GuardianPhone == "" {
			t.Fatalf("debtor %s has no guardian contact for a reminder", row.StudentName)
		}
		if row.Owed != -row.Balance {
			t.Fatalf("owed %d does not match balance %d", row.Owed, row.Balance)
		}
	}

	var funded []domain.CanteenStudentRow
	rec = do(r, "GET", "/api/canteen-analytics/top-funded-students?classId=JHS2A", "", bursar)
	decodeRec(t, rec, &funded)
	if len(funded) != 2 || funded[0].StudentID != "STU-001" || funded[0].TopUps != 40 {
		t.Fatalf("top funded = %+v", funded)
	}

	var trends []domain.CanteenTrendPoint
	rec = do(r, "GET", "/api/canteen-analytics/transaction-trends?classId=JHS2A", "", bursar)
	decodeRec(t, rec, &trends)
	if len(trends) == 0 || trends[len(trends)-1].Credits != 60 {
		t.Fatalf("trends = %+v", trends)
	}

	// The class export is a real CSV with a row per purse.
	rec = do(r, "GET", "/api/canteen/accounts/export?classId=JHS2A", "", bursar)
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/csv") {
		t.Fatalf("export: %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	lines := strings.Split(strings.TrimSpace(rec.Body.String()), "\n")
	if len(lines) != 7 {
		t.Fatalf("export has %d lines, want header + 6 purses", len(lines))
	}

	// A student's term report joins the purse with its ledger.
	var report domain.CanteenStudentReport
	rec = do(r, "GET", "/api/canteen-analytics/student-term-report?studentId=STU-001&classId=JHS2A", "", bursar)
	if rec.Code != http.StatusOK {
		t.Fatalf("student report: %d %s", rec.Code, rec.Body.String())
	}
	decodeRec(t, rec, &report)
	if report.Account.StudentID != "STU-001" || report.Summary.Balance != 15 {
		t.Fatalf("student report = %+v", report)
	}
	if len(report.Transactions) != 3 {
		t.Fatalf("student ledger = %d rows, want charge+topup+purchase", len(report.Transactions))
	}
}
