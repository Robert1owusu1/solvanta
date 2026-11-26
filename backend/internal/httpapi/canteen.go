package httpapi

import (
	"encoding/csv"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
)

// Canteen (parity Phase 6a).
//
// The canteen is a prepaid purse per pupil per term, backed by an append-only
// ledger. Every write is one ledger row; a balance is only ever derived, so a
// replayed top-up (or a retried bulk upload) cannot spend the family's money
// twice. Reads are scoped per pupil exactly like fees: staff see everyone, a
// parent their own children, a pupil only themselves.
//
// The server's term fee catalogue is optional: initialising a class posts the
// catalogue amount for that class/term when one exists, otherwise the amount
// sent with the request, otherwise nothing.

// canteenWriters may move canteen money: leaders, the bursar and canteen
// (support) staff. Teachers may read the purse of a pupil they can see, but do
// not post money.
var canteenWriters = []string{
	domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher,
	domain.RoleAccountant, domain.RoleStaff,
}

// canteenManagers configure term fees, initialise a class and read the
// school-wide analytics: the leaders and the bursar.
var canteenManagers = []string{
	domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher,
	domain.RoleAccountant,
}

// --- account helpers -------------------------------------------------------

// canteenTerm resolves the query's term or the current school term.
func (s *Server) canteenTerm(c *gin.Context, want string) string {
	if t := strings.TrimSpace(want); t != "" {
		return t
	}
	return s.db(c).Term().Label()
}

// canteenView fills a stored account's derived fields: the pupil and class
// names plus the ledger summary. Derivation happens on every read, which is
// what keeps the balance honest.
func (s *Server) canteenView(c *gin.Context, a domain.CanteenAccount) domain.CanteenAccount {
	if st, ok := s.db(c).StudentByID(a.StudentID); ok {
		a.StudentName = st.FullName()
		if st.ClassID != "" {
			a.ClassID = st.ClassID
		}
	}
	if a.ClassID != "" {
		if cl, ok := s.db(c).ClassByID(a.ClassID); ok {
			a.ClassName = cl.Name
		}
	}
	sum := domain.SummariseCanteen(s.db(c).CanteenTransactionsForAccount(a.ID))
	a.Balance = sum.Balance
	a.Charged = sum.Charged
	a.TopUps = sum.TopUps
	a.Spent = sum.Spent
	a.Transactions = sum.Transactions
	a.LastTransactionAt = sum.LastTransactionAt
	return a
}

// canteenAccountFor resolves a purse by account id, or by pupil + term.
func (s *Server) canteenAccountFor(c *gin.Context, accountID, studentID, term string) (domain.CanteenAccount, bool) {
	if accountID != "" {
		return s.db(c).CanteenAccountByID(accountID)
	}
	if studentID == "" {
		return domain.CanteenAccount{}, false
	}
	return s.db(c).CanteenAccountFor(studentID, s.canteenTerm(c, term))
}

// --- accounts --------------------------------------------------------------

// listCanteenAccounts returns the purses the caller may see, optionally
// narrowed by ?term=, ?classId=, ?studentId= or a name search ?q=.
func (s *Server) listCanteenAccounts(c *gin.Context) {
	u := currentUser(c)
	term := strings.TrimSpace(c.Query("term"))
	classID := strings.TrimSpace(c.Query("classId"))
	wantStudent := strings.TrimSpace(c.Query("studentId"))
	q := strings.ToLower(strings.TrimSpace(c.Query("q")))

	out := make([]domain.CanteenAccount, 0)
	for _, a := range s.db(c).CanteenAccounts() {
		if term != "" && a.Term != term {
			continue
		}
		if classID != "" && a.ClassID != classID {
			continue
		}
		if !studentVisible(u, a.StudentID, wantStudent) {
			continue
		}
		view := s.canteenView(c, a)
		if q != "" && !strings.Contains(strings.ToLower(view.StudentName+" "+view.ClassID+" "+view.ClassName), q) {
			continue
		}
		out = append(out, view)
	}
	sendJSON(c, out)
}

func (s *Server) canteenAccountDetail(c *gin.Context) {
	a, ok := s.db(c).CanteenAccountByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Canteen account not found")
		return
	}
	if !studentVisible(currentUser(c), a.StudentID, "") {
		fail(c, http.StatusForbidden, "Not your student")
		return
	}
	sendJSON(c, s.canteenView(c, a))
}

type canteenAccountBody struct {
	ID        string `json:"id"`
	StudentID string `json:"studentId"`
	Term      string `json:"term"`
	TermFee   int    `json:"termFee"`
	Status    string `json:"status"`
}

// saveCanteenAccount opens (or updates) one pupil's purse. It is idempotent on
// pupil + term: asking twice returns the existing account rather than opening
// a second one, and the term fee is only charged when the purse is new.
func (s *Server) saveCanteenAccount(c *gin.Context) {
	var body canteenAccountBody
	if !bind(c, &body) {
		return
	}
	body.StudentID = strings.TrimSpace(body.StudentID)
	if body.StudentID == "" {
		fail(c, http.StatusBadRequest, "studentId is required")
		return
	}
	st, ok := s.db(c).StudentByID(body.StudentID)
	if !ok {
		fail(c, http.StatusBadRequest, "Unknown student "+body.StudentID)
		return
	}
	term := s.canteenTerm(c, body.Term)
	if body.TermFee < 0 {
		fail(c, http.StatusBadRequest, "termFee cannot be negative")
		return
	}
	status := strings.TrimSpace(body.Status)
	if status == "" {
		status = domain.CanteenStatusActive
	}
	if status != domain.CanteenStatusActive && status != domain.CanteenStatusClosed {
		fail(c, http.StatusBadRequest, "status must be active or closed")
		return
	}

	a, exists := s.db(c).CanteenAccountFor(st.ID, term)
	if exists {
		// An explicit id never renames an existing purse; the natural key wins.
		if a.Status != status {
			a.Status = status
			a.UpdatedAt = now()
			if writeFailed(c, s.db(c).SaveCanteenAccount(a)) {
				return
			}
			s.audit(c, "canteen.account.update", a.ID,
				"Purse for "+st.FullName()+" set "+status, term)
		}
		sendJSON(c, s.canteenView(c, a))
		return
	}

	fee := body.TermFee
	if fee == 0 {
		if tf, ok := s.db(c).CanteenTermFeeFor(st.ClassID, term); ok {
			fee = tf.Amount
		}
	}
	a = domain.CanteenAccount{
		ID:        firstNonEmpty(body.ID, newID("CAN")),
		StudentID: st.ID,
		ClassID:   st.ClassID,
		Term:      term,
		TermFee:   fee,
		Status:    status,
		CreatedAt: now(),
		UpdatedAt: now(),
	}
	if writeFailed(c, s.db(c).SaveCanteenAccount(a)) {
		return
	}
	if fee > 0 {
		if err := s.postCanteenCharge(c, a, fee, "Term canteen fee"); err != nil {
			fail(c, http.StatusInternalServerError, "Could not post the term fee")
			return
		}
	}
	s.audit(c, "canteen.account.create", a.ID,
		"Opened canteen purse for "+st.FullName()+" with a "+itoa(fee)+" GHS term fee", term)
	sendCreated(c, s.canteenView(c, a))
}

type canteenInitBody struct {
	ClassID string `json:"classId"`
	Term    string `json:"term"`
	TermFee int    `json:"termFee"` // 0: use the catalogue
}

type canteenInitRow struct {
	StudentID string `json:"studentId"`
	AccountID string `json:"accountId,omitempty"`
	Status    string `json:"status"` // created | existing | error
	TermFee   int    `json:"termFee,omitempty"`
	Balance   int    `json:"balance"`
	Message   string `json:"message,omitempty"`
}

// initializeCanteenAccounts opens a purse for every active pupil in a class
// (or the whole school) for one term, posting the term fee once per purse.
// Running it again is safe: existing purses are reported, not re-charged.
func (s *Server) initializeCanteenAccounts(c *gin.Context) {
	var body canteenInitBody
	if !bind(c, &body) {
		return
	}
	term := s.canteenTerm(c, body.Term)
	if body.TermFee < 0 {
		fail(c, http.StatusBadRequest, "termFee cannot be negative")
		return
	}
	classID := strings.TrimSpace(body.ClassID)
	if classID != "" && classID != domain.AllClasses {
		if _, ok := s.db(c).ClassByID(classID); !ok {
			fail(c, http.StatusBadRequest, "Unknown class "+classID)
			return
		}
	}

	rows := make([]canteenInitRow, 0)
	created, existing, failed := 0, 0, 0
	for _, st := range s.db(c).Students() {
		if classID != "" && classID != domain.AllClasses && st.ClassID != classID {
			continue
		}
		if st.Status != "" && st.Status != "active" {
			continue
		}
		if _, ok := s.db(c).CanteenAccountFor(st.ID, term); ok {
			existing++
			a, _ := s.db(c).CanteenAccountFor(st.ID, term)
			rows = append(rows, canteenInitRow{StudentID: st.ID, AccountID: a.ID,
				Status: "existing", TermFee: a.TermFee, Balance: s.canteenView(c, a).Balance})
			continue
		}
		fee := body.TermFee
		if fee == 0 {
			if tf, ok := s.db(c).CanteenTermFeeFor(st.ClassID, term); ok {
				fee = tf.Amount
			}
		}
		a := domain.CanteenAccount{
			ID: newID("CAN"), StudentID: st.ID, ClassID: st.ClassID, Term: term,
			TermFee: fee, Status: domain.CanteenStatusActive,
			CreatedAt: now(), UpdatedAt: now(),
		}
		if err := s.db(c).SaveCanteenAccount(a); err != nil {
			failed++
			rows = append(rows, canteenInitRow{StudentID: st.ID, Status: "error",
				Message: "Could not open this purse"})
			continue
		}
		if fee > 0 {
			if err := s.postCanteenCharge(c, a, fee, "Term canteen fee"); err != nil {
				failed++
				rows = append(rows, canteenInitRow{StudentID: st.ID, AccountID: a.ID,
					Status: "error", Message: "Purse opened but the term fee could not be posted"})
				continue
			}
		}
		created++
		rows = append(rows, canteenInitRow{StudentID: st.ID, AccountID: a.ID,
			Status: "created", TermFee: fee, Balance: -fee})
	}
	if created > 0 {
		s.audit(c, "canteen.account.initialize", newID("CANB"),
			"Opened "+itoa(created)+" canteen purses for "+term+
				" ("+itoa(existing)+" already open)", "")
	}
	sendJSON(c, gin.H{"term": term, "classId": classID, "created": created,
		"existing": existing, "failed": failed, "results": rows})
}

// --- term fees -------------------------------------------------------------

func (s *Server) listCanteenTermFees(c *gin.Context) {
	all := s.db(c).CanteenTermFees()
	term := strings.TrimSpace(c.Query("term"))
	out := make([]domain.CanteenTermFee, 0, len(all))
	for _, f := range all {
		if term != "" && f.Term != term {
			continue
		}
		out = append(out, f)
	}
	sendJSON(c, out)
}

type canteenTermFeeBody struct {
	ClassID string `json:"classId"`
	Term    string `json:"term"`
	Amount  int    `json:"amount"`
}

// saveCanteenTermFee upserts the opening charge for a class and term.
func (s *Server) saveCanteenTermFee(c *gin.Context) {
	var body canteenTermFeeBody
	if !bind(c, &body) {
		return
	}
	amount := body.Amount
	if amount < 0 {
		fail(c, http.StatusBadRequest, "amount cannot be negative")
		return
	}
	classID := strings.TrimSpace(body.ClassID)
	if classID == "" {
		classID = domain.AllClasses
	}
	if classID != domain.AllClasses {
		if _, ok := s.db(c).ClassByID(classID); !ok {
			fail(c, http.StatusBadRequest, "Unknown class "+classID)
			return
		}
	}
	term := s.canteenTerm(c, body.Term)
	// Reuse the natural key's id so a save is an update, not a second row.
	f := domain.CanteenTermFee{ClassID: classID, Term: term, Amount: amount}
	if existing, ok := s.db(c).CanteenTermFeeFor(classID, term); ok && existing.ClassID == classID {
		f.ID = existing.ID
		f.CreatedAt = existing.CreatedAt
	}
	if f.ID == "" {
		f.ID = newID("CTF")
		f.CreatedAt = now()
	}
	f.UpdatedAt = now()
	if writeFailed(c, s.db(c).SaveCanteenTermFee(f)) {
		return
	}
	s.audit(c, "canteen.term_fee.save", f.ID,
		"Set "+classID+" canteen term fee to "+itoa(amount)+" GHS", term)
	sendJSON(c, f)
}

func (s *Server) deleteCanteenTermFee(c *gin.Context) {
	f, ok := s.db(c).CanteenTermFeeByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Canteen term fee not found")
		return
	}
	if writeFailed(c, s.db(c).DeleteCanteenTermFee(f.ID)) {
		return
	}
	s.audit(c, "canteen.term_fee.delete", f.ID,
		"Deleted canteen term fee for "+f.ClassID, f.Term)
	sendJSON(c, gin.H{"status": "deleted"})
}

// --- ledger ----------------------------------------------------------------

// postCanteenCharge posts the opening/term charge for a purse.
func (s *Server) postCanteenCharge(c *gin.Context, a domain.CanteenAccount, amount int, note string) error {
	t := domain.CanteenTransaction{
		ID: newID("CTX"), AccountID: a.ID, StudentID: a.StudentID, Term: a.Term,
		Kind: domain.CanteenKindCharge, Direction: domain.CanteenDebit,
		Amount: amount, Note: note, RecordedBy: currentUser(c).Name, At: now(),
	}
	return s.db(c).SaveCanteenTransaction(t)
}

// canteenTxFilter is the shared read filter for the ledger and its export.
func (s *Server) canteenTxFilter(c *gin.Context, accountID string) []domain.CanteenTransaction {
	u := currentUser(c)
	wantStudent := strings.TrimSpace(c.Query("studentId"))
	term := strings.TrimSpace(c.Query("term"))
	kind := strings.TrimSpace(c.Query("kind"))
	from := strings.TrimSpace(c.Query("from"))
	to := strings.TrimSpace(c.Query("to"))

	out := make([]domain.CanteenTransaction, 0)
	for _, t := range s.db(c).CanteenTransactions() {
		if accountID != "" && t.AccountID != accountID {
			continue
		}
		if term != "" && t.Term != term {
			continue
		}
		if kind != "" && t.Kind != kind {
			continue
		}
		day := t.At
		if len(day) > 10 {
			day = day[:10]
		}
		if from != "" && day < from {
			continue
		}
		if to != "" && day > to {
			continue
		}
		if !studentVisible(u, t.StudentID, wantStudent) {
			continue
		}
		out = append(out, t)
	}
	domain.SortCanteenTransactions(out)
	return out
}

func (s *Server) listCanteenTransactions(c *gin.Context) {
	accountID := strings.TrimSpace(c.Query("accountId"))
	if accountID != "" {
		if _, ok := s.db(c).CanteenAccountByID(accountID); !ok {
			fail(c, http.StatusNotFound, "Canteen account not found")
			return
		}
	}
	sendJSON(c, s.canteenTxFilter(c, accountID))
}

type canteenTxnBody struct {
	ID        string `json:"id"`
	AccountID string `json:"accountId"`
	StudentID string `json:"studentId"`
	Term      string `json:"term"`
	Kind      string `json:"kind"`
	Direction string `json:"direction"`
	Amount    int    `json:"amount"`
	Method    string `json:"method"`
	Reference string `json:"reference"`
	Note      string `json:"note"`
}

// canteenTxnFrom validates a ledger row against its purse and returns it.
func (s *Server) canteenTxnFrom(c *gin.Context, body canteenTxnBody) (domain.CanteenTransaction, domain.CanteenAccount, string) {
	a, ok := s.canteenAccountFor(c, strings.TrimSpace(body.AccountID),
		strings.TrimSpace(body.StudentID), body.Term)
	if !ok {
		return domain.CanteenTransaction{}, a, "canteen account not found for this pupil and term"
	}
	if a.Status == domain.CanteenStatusClosed {
		return domain.CanteenTransaction{}, a, "this purse is closed"
	}
	kind := strings.TrimSpace(body.Kind)
	if kind == "" {
		kind = domain.CanteenKindPurchase
	}
	direction, _ := domain.CanteenKindDirection(kind)
	if direction == "" {
		if kind != domain.CanteenKindAdjustment {
			return domain.CanteenTransaction{}, a, "kind must be charge, topup, purchase, refund or adjustment"
		}
		direction = strings.TrimSpace(body.Direction)
		if direction == "" {
			// Adjustment without a direction is ambiguous; defaulting would
			// silently invent money.
			return domain.CanteenTransaction{}, a, "direction is required for an adjustment"
		}
	} else if d := strings.TrimSpace(body.Direction); d != "" && d != direction {
		return domain.CanteenTransaction{}, a, "direction " + d + " contradicts kind " + kind
	}
	if direction != domain.CanteenCredit && direction != domain.CanteenDebit {
		return domain.CanteenTransaction{}, a, "direction must be credit or debit"
	}
	if body.Amount <= 0 {
		return domain.CanteenTransaction{}, a, "amount must be greater than zero"
	}
	method := strings.TrimSpace(body.Method)
	if method == "" && (kind == domain.CanteenKindTopUp || kind == domain.CanteenKindRefund) {
		method = domain.CanteenMethodCash
	}
	t := domain.CanteenTransaction{
		ID:         firstNonEmpty(strings.TrimSpace(body.ID), newID("CTX")),
		AccountID:  a.ID,
		StudentID:  a.StudentID,
		Term:       a.Term,
		Kind:       kind,
		Direction:  direction,
		Amount:     body.Amount,
		Method:     method,
		Reference:  strings.TrimSpace(body.Reference),
		Note:       strings.TrimSpace(body.Note),
		RecordedBy: currentUser(c).Name,
		At:         now(),
	}
	return t, a, ""
}

// createCanteenTransaction posts one movement (purchase, refund, adjustment,
// or an explicit charge). The id is honoured so a retried offline write is
// idempotent.
func (s *Server) createCanteenTransaction(c *gin.Context) {
	var body canteenTxnBody
	if !bind(c, &body) {
		return
	}
	t, a, msg := s.canteenTxnFrom(c, body)
	if msg != "" {
		fail(c, http.StatusBadRequest, msg)
		return
	}
	if writeFailed(c, s.db(c).SaveCanteenTransaction(t)) {
		return
	}
	s.audit(c, "canteen.transaction."+t.Kind, t.ID,
		t.Direction+" "+itoa(t.Amount)+" GHS for "+a.StudentID, t.Note)
	sendCreated(c, gin.H{"transaction": t, "account": s.canteenView(c, a)})
}

// canteenTopUp is the family-facing write: money in, by cash/mobile money/bank.
func (s *Server) canteenTopUp(c *gin.Context) {
	var body canteenTxnBody
	if !bind(c, &body) {
		return
	}
	body.Kind = domain.CanteenKindTopUp
	body.Direction = domain.CanteenCredit
	t, a, msg := s.canteenTxnFrom(c, body)
	if msg != "" {
		fail(c, http.StatusBadRequest, msg)
		return
	}
	if writeFailed(c, s.db(c).SaveCanteenTransaction(t)) {
		return
	}
	s.audit(c, "canteen.topup", t.ID,
		"Topped up "+itoa(t.Amount)+" GHS for "+a.StudentID+" via "+t.Method,
		t.Reference)
	sendCreated(c, gin.H{"transaction": t, "account": s.canteenView(c, a)})
}

type canteenBulkRow struct {
	StudentID string `json:"studentId"`
	AccountID string `json:"accountId"`
	Status    string `json:"status"` // posted | skipped | error
	Amount    int    `json:"amount,omitempty"`
	Balance   int    `json:"balance,omitempty"`
	Message   string `json:"message,omitempty"`
}

// bulkCanteenTransactions posts many movements in one request (a class
// canteen round, or an offline queue draining) with a per-row report. One bad
// row never discards the good ones.
func (s *Server) bulkCanteenTransactions(c *gin.Context) {
	var body struct {
		Transactions []canteenTxnBody `json:"transactions"`
	}
	if !bind(c, &body) {
		return
	}
	if len(body.Transactions) == 0 {
		fail(c, http.StatusBadRequest, "transactions is required")
		return
	}
	if len(body.Transactions) > 500 {
		fail(c, http.StatusBadRequest, "at most 500 transactions per request")
		return
	}
	rows := make([]canteenBulkRow, 0, len(body.Transactions))
	posted, skipped, failed := 0, 0, 0
	for _, row := range body.Transactions {
		t, a, msg := s.canteenTxnFrom(c, row)
		if msg != "" {
			failed++
			rows = append(rows, canteenBulkRow{StudentID: row.StudentID,
				AccountID: row.AccountID, Status: "error", Message: msg})
			continue
		}
		// A replay is reported, not re-posted: the ledger is append-only.
		exists := false
		for _, existing := range s.db(c).CanteenTransactionsForAccount(a.ID) {
			if existing.ID == t.ID {
				exists = true
				break
			}
		}
		if exists {
			skipped++
			rows = append(rows, canteenBulkRow{StudentID: a.StudentID, AccountID: a.ID,
				Status: "skipped", Amount: t.Amount,
				Balance: s.canteenView(c, a).Balance, Message: "Already posted"})
			continue
		}
		if err := s.db(c).SaveCanteenTransaction(t); err != nil {
			failed++
			rows = append(rows, canteenBulkRow{StudentID: a.StudentID, AccountID: a.ID,
				Status: "error", Message: "Could not save this row"})
			continue
		}
		posted++
		rows = append(rows, canteenBulkRow{StudentID: a.StudentID, AccountID: a.ID,
			Status: "posted", Amount: t.Amount, Balance: s.canteenView(c, a).Balance})
	}
	if posted > 0 {
		s.audit(c, "canteen.transaction.bulk", newID("CTXB"),
			"Posted "+itoa(posted)+" canteen movements ("+itoa(skipped)+
				" skipped, "+itoa(failed)+" failed)", "")
	}
	sendJSON(c, gin.H{"posted": posted, "skipped": skipped, "failed": failed,
		"results": rows})
}

// --- exports ---------------------------------------------------------------

type safeCSVWriter struct{ *csv.Writer }

// Write sanitises every cell before it reaches the file, so a pupil name,
// note or product name beginning with = + - @ cannot become a formula when a
// bursar opens the export in Excel.
func (w *safeCSVWriter) Write(fields []string) error {
	for i := range fields {
		fields[i] = csvCell(fields[i])
	}
	return w.Writer.Write(fields)
}

func csvCell(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	}
	return s
}

func csvHeader(c *gin.Context, filename string) *safeCSVWriter {
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", `attachment; filename="`+filename+`"`)
	c.Status(http.StatusOK)
	return &safeCSVWriter{csv.NewWriter(c.Writer)}
}

func (s *Server) exportCanteenAccounts(c *gin.Context) {
	w := csvHeader(c, "canteen-accounts.csv")
	_ = w.Write([]string{"Account", "Student ID", "Student", "Class", "Term",
		"Status", "Term fee", "Charged", "Top-ups", "Spent", "Balance", "Last activity"})
	for _, a := range s.listCanteenForExport(c) {
		_ = w.Write([]string{a.ID, a.StudentID, a.StudentName, a.ClassID, a.Term,
			a.Status, itoa(a.TermFee), itoa(a.Charged), itoa(a.TopUps), itoa(a.Spent),
			itoa(a.Balance), a.LastTransactionAt})
	}
	w.Flush()
}

// listCanteenForExport applies the same term/class filters as the list screen.
func (s *Server) listCanteenForExport(c *gin.Context) []domain.CanteenAccount {
	term := strings.TrimSpace(c.Query("term"))
	classID := strings.TrimSpace(c.Query("classId"))
	out := make([]domain.CanteenAccount, 0)
	for _, a := range s.db(c).CanteenAccounts() {
		if term != "" && a.Term != term {
			continue
		}
		if classID != "" && a.ClassID != classID {
			continue
		}
		out = append(out, s.canteenView(c, a))
	}
	return out
}

func (s *Server) exportCanteenTransactions(c *gin.Context) {
	w := csvHeader(c, "canteen-transactions.csv")
	_ = w.Write([]string{"Transaction", "Account", "Student", "Term", "Kind",
		"Direction", "Amount", "Method", "Reference", "Note", "Recorded by", "At"})
	for _, t := range s.canteenTxFilter(c, strings.TrimSpace(c.Query("accountId"))) {
		_ = w.Write([]string{t.ID, t.AccountID, t.StudentID, t.Term, t.Kind,
			t.Direction, itoa(t.Amount), t.Method, t.Reference, t.Note,
			t.RecordedBy, t.At})
	}
	w.Flush()
}
