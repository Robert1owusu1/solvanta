package httpapi

import (
	"net/http"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
)

// Canteen analytics (parity Phase 6a, item 2).
//
// Every projection reads the same append-only ledger; none of them stores a
// figure. A term or class filter narrows both the purses and their movements,
// so a class view can never count another class's top-ups. "Owing" means a
// negative derived balance (the term fee, or food taken on credit); a pupil
// with money still on the purse is funded, not owing.

type canteenScope struct {
	term     string
	classID  string
	accounts []domain.CanteenAccount
	views    []domain.CanteenAccount
	summary  map[string]domain.CanteenSummary
	txns     []domain.CanteenTransaction
}

// canteenScopeOf resolves the purses/movements a projection may read.
func (s *Server) canteenScopeOf(c *gin.Context, term, classID string) canteenScope {
	sc := canteenScope{
		term:    s.canteenTerm(c, term),
		classID: strings.TrimSpace(classID),
		summary: map[string]domain.CanteenSummary{},
	}
	for _, a := range s.db(c).CanteenAccounts() {
		if a.Term != sc.term {
			continue
		}
		if sc.classID != "" && a.ClassID != sc.classID {
			continue
		}
		sc.accounts = append(sc.accounts, a)
	}
	for _, a := range sc.accounts {
		v := s.canteenView(c, a)
		sc.views = append(sc.views, v)
		sc.summary[a.ID] = domain.SummariseCanteen(s.db(c).CanteenTransactionsForAccount(a.ID))
	}
	for _, t := range s.db(c).CanteenTransactions() {
		if _, ok := sc.summary[t.AccountID]; ok {
			sc.txns = append(sc.txns, t)
		}
	}
	return sc
}

// overview is the headline the canteen dashboard opens on.
func (s *Server) canteenOverview(c *gin.Context) {
	sc := s.canteenScopeOf(c, c.Query("term"), c.Query("classId"))
	var out domain.CanteenOverview
	out.Term = sc.term
	out.Accounts = len(sc.views)
	var credits, debits, spent, charged, topUps, txnCount int
	totalBalance := 0
	topUpCount := 0
	for _, a := range sc.views {
		sum := sc.summary[a.ID]
		credits += sum.Credits
		debits += sum.Debits
		spent += sum.Spent
		charged += sum.Charged
		topUps += sum.TopUps
		txnCount += sum.Transactions
		totalBalance += sum.Balance
		if sum.TopUps > 0 {
			topUpCount++
		}
		if a.Status == domain.CanteenStatusActive {
			out.Active++
		}
		if sum.Balance < 0 {
			out.OwingStudents++
			out.Owing += -sum.Balance
		} else {
			out.FundedStudents++
		}
		if sum.Balance > out.HighestBalance {
			out.HighestBalance = sum.Balance
		}
		if sum.Balance < out.LowestBalance {
			out.LowestBalance = sum.Balance
		}
	}
	out.Credits, out.Debits, out.Spent, out.Charged = credits, debits, spent, charged
	out.TopUps, out.Transactions = topUps, txnCount
	out.Balance = totalBalance
	out.TermFeesPosted = charged
	out.StudentsWithTop = topUpCount
	if out.Accounts > 0 {
		out.AverageBalance = totalBalance / out.Accounts
	}
	if topUpCount > 0 {
		out.AverageTopUp = topUps / topUpCount
	}
	sendJSON(c, out)
}

func (s *Server) canteenByClass(c *gin.Context) {
	sc := s.canteenScopeOf(c, c.Query("term"), c.Query("classId"))
	byClass := map[string]*domain.CanteenClassRow{}
	for _, a := range sc.views {
		row := byClass[a.ClassID]
		if row == nil {
			row = &domain.CanteenClassRow{ClassID: a.ClassID, ClassName: a.ClassName}
			byClass[a.ClassID] = row
		}
		sum := sc.summary[a.ID]
		row.Accounts++
		row.Credits += sum.Credits
		row.Debits += sum.Debits
		row.Balance += sum.Balance
		if sum.Balance < 0 {
			row.OwingStudents++
			row.Owing += -sum.Balance
		} else {
			row.FundedStudents++
		}
	}
	out := make([]domain.CanteenClassRow, 0, len(byClass))
	for _, row := range byClass {
		out = append(out, *row)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ClassID < out[j].ClassID })
	sendJSON(c, out)
}

func (s *Server) canteenByPaymentMethod(c *gin.Context) {
	sc := s.canteenScopeOf(c, c.Query("term"), c.Query("classId"))
	byMethod := map[string]*domain.CanteenMethodRow{}
	total := 0
	for _, t := range sc.txns {
		if t.Kind != domain.CanteenKindTopUp {
			continue
		}
		m := t.Method
		if m == "" {
			m = domain.CanteenMethodCash
		}
		row := byMethod[m]
		if row == nil {
			row = &domain.CanteenMethodRow{Method: m}
			byMethod[m] = row
		}
		row.Count++
		row.Amount += t.Amount
		total += t.Amount
	}
	out := make([]domain.CanteenMethodRow, 0, len(byMethod))
	for _, row := range byMethod {
		if total > 0 {
			row.Share = (row.Amount*100 + total/2) / total
		}
		out = append(out, *row)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Amount != out[j].Amount {
			return out[i].Amount > out[j].Amount
		}
		return out[i].Method < out[j].Method
	})
	sendJSON(c, out)
}

// canteenOwingRows builds the debtor rows used by three projections.
func (s *Server) canteenOwingRows(c *gin.Context, sc canteenScope) []domain.CanteenStudentRow {
	out := make([]domain.CanteenStudentRow, 0)
	for _, a := range sc.views {
		sum := sc.summary[a.ID]
		if sum.Balance >= 0 {
			continue
		}
		row := domain.CanteenStudentRow{
			AccountID: a.ID, StudentID: a.StudentID, StudentName: a.StudentName,
			ClassID: a.ClassID, ClassName: a.ClassName, Balance: sum.Balance,
			Owed: -sum.Balance, TermFee: a.TermFee, TopUps: sum.TopUps,
			Spent: sum.Spent, Charged: sum.Charged, LastActivity: sum.LastTransactionAt,
		}
		if st, ok := s.db(c).StudentByID(a.StudentID); ok {
			row.GuardianName, row.GuardianPhones = guardianContacts(s, c, st)
			if len(row.GuardianPhones) > 0 {
				row.GuardianPhone = row.GuardianPhones[0]
			}
		}
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Owed != out[j].Owed {
			return out[i].Owed > out[j].Owed
		}
		return out[i].StudentName < out[j].StudentName
	})
	return out
}

// guardianContacts returns one display name and every phone number a reminder
// could reach: the linked account first (it has a paid SMS setting), then any
// guardian recorded on the pupil's profile.
func guardianContacts(s *Server, c *gin.Context, st domain.Student) (string, []string) {
	name := ""
	phones := make([]string, 0, 2)
	seen := map[string]bool{}
	add := func(n, p string) {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		phones = append(phones, p)
		if name == "" {
			name = n
		}
	}
	if st.ParentUserID != "" {
		if u, ok := s.db(c).UserByID(st.ParentUserID); ok {
			add(u.Name, u.Phone)
		}
	}
	for _, g := range st.Guardians {
		add(g.Name, g.Phone)
	}
	return name, phones
}

func (s *Server) canteenOwingStudents(c *gin.Context) {
	sc := s.canteenScopeOf(c, c.Query("term"), c.Query("classId"))
	sendJSON(c, s.canteenOwingRows(c, sc))
}

// canteenOwingReport is the reminder-ready view: the same debtors with the
// contact details needed to text a family. It never sends anything itself.
func (s *Server) canteenOwingReport(c *gin.Context) {
	sc := s.canteenScopeOf(c, c.Query("term"), c.Query("classId"))
	rows := s.canteenOwingRows(c, sc)
	contactable := 0
	total := 0
	for _, r := range rows {
		total += r.Owed
		if len(r.GuardianPhones) > 0 {
			contactable++
		}
	}
	sendJSON(c, gin.H{
		"term": sc.term, "classId": sc.classID,
		"owingStudents": len(rows), "owing": total, "contactable": contactable,
		"students": rows,
	})
}

func (s *Server) canteenOwingSummary(c *gin.Context) {
	sc := s.canteenScopeOf(c, c.Query("term"), c.Query("classId"))
	rows := s.canteenOwingRows(c, sc)
	out := domain.CanteenOwingSummary{Term: sc.term, OwingStudents: len(rows)}
	for _, r := range rows {
		out.Owing += r.Owed
		if r.Owed > out.LargestDebt {
			out.LargestDebt = r.Owed
		}
		if len(r.GuardianPhones) > 0 {
			out.Contactable++
		}
	}
	if len(rows) > 0 {
		out.AverageDebt = out.Owing / len(rows)
	}
	sendJSON(c, out)
}

func (s *Server) canteenOwingByGroup(c *gin.Context) {
	sc := s.canteenScopeOf(c, c.Query("term"), c.Query("classId"))
	byGroup := map[string]*domain.CanteenGroupRow{}
	for _, a := range sc.views {
		row := byGroup[a.ClassID]
		if row == nil {
			row = &domain.CanteenGroupRow{Group: a.ClassName, ClassID: a.ClassID}
			if row.Group == "" {
				row.Group = a.ClassID
			}
			byGroup[a.ClassID] = row
		}
		sum := sc.summary[a.ID]
		row.Accounts++
		row.Balance += sum.Balance
		if sum.Balance < 0 {
			row.OwingStudents++
			row.Owing += -sum.Balance
		} else {
			row.FundedStudents++
		}
	}
	out := make([]domain.CanteenGroupRow, 0, len(byGroup))
	for _, row := range byGroup {
		out = append(out, *row)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Owing != out[j].Owing {
			return out[i].Owing > out[j].Owing
		}
		return out[i].Group < out[j].Group
	})
	sendJSON(c, out)
}

func (s *Server) canteenTopFundedStudents(c *gin.Context) {
	sc := s.canteenScopeOf(c, c.Query("term"), c.Query("classId"))
	rows := make([]domain.CanteenStudentRow, 0)
	for _, a := range sc.views {
		sum := sc.summary[a.ID]
		if sum.TopUps <= 0 {
			continue
		}
		rows = append(rows, domain.CanteenStudentRow{
			AccountID: a.ID, StudentID: a.StudentID, StudentName: a.StudentName,
			ClassID: a.ClassID, ClassName: a.ClassName, Balance: sum.Balance,
			TermFee: a.TermFee, TopUps: sum.TopUps, Spent: sum.Spent,
			Charged: sum.Charged, LastActivity: sum.LastTransactionAt,
		})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].TopUps != rows[j].TopUps {
			return rows[i].TopUps > rows[j].TopUps
		}
		return rows[i].StudentName < rows[j].StudentName
	})
	limit := len(rows)
	if limit > 20 {
		limit = 20
	}
	sendJSON(c, rows[:limit])
}

func (s *Server) canteenTransactionTrends(c *gin.Context) {
	sc := s.canteenScopeOf(c, c.Query("term"), c.Query("classId"))
	period := strings.TrimSpace(c.Query("period"))
	if period != "month" {
		period = "day"
	}
	byPeriod := map[string]*domain.CanteenTrendPoint{}
	for _, t := range sc.txns {
		p := t.At
		if len(p) >= 7 && period == "month" {
			p = p[:7]
		} else if len(p) > 10 {
			p = p[:10]
		}
		row := byPeriod[p]
		if row == nil {
			row = &domain.CanteenTrendPoint{Period: p}
			byPeriod[p] = row
		}
		row.Count++
		if t.Direction == domain.CanteenCredit {
			row.Credits += t.Amount
			if t.Kind == domain.CanteenKindTopUp {
				row.TopUps += t.Amount
			}
		} else {
			row.Debits += t.Amount
			switch t.Kind {
			case domain.CanteenKindCharge:
				row.Charged += t.Amount
			case domain.CanteenKindPurchase:
				row.Spent += t.Amount
			}
		}
	}
	out := make([]domain.CanteenTrendPoint, 0, len(byPeriod))
	for _, row := range byPeriod {
		row.Net = row.Credits - row.Debits
		out = append(out, *row)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Period < out[j].Period })
	sendJSON(c, out)
}

func (s *Server) canteenSummaryByTerm(c *gin.Context) {
	classID := strings.TrimSpace(c.Query("classId"))
	byTerm := map[string]*domain.CanteenTermSummary{}
	accounts := map[string]bool{}
	for _, a := range s.db(c).CanteenAccounts() {
		if classID != "" && a.ClassID != classID {
			continue
		}
		row := byTerm[a.Term]
		if row == nil {
			row = &domain.CanteenTermSummary{Term: a.Term}
			byTerm[a.Term] = row
		}
		if !accounts[a.ID] {
			accounts[a.ID] = true
			row.Accounts++
		}
		sum := domain.SummariseCanteen(s.db(c).CanteenTransactionsForAccount(a.ID))
		row.Credits += sum.Credits
		row.Debits += sum.Debits
		row.Balance += sum.Balance
		row.Transactions += sum.Transactions
	}
	out := make([]domain.CanteenTermSummary, 0, len(byTerm))
	for _, row := range byTerm {
		out = append(out, *row)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Term > out[j].Term })
	sendJSON(c, out)
}

func (s *Server) canteenStudentTermReport(c *gin.Context) {
	studentID := strings.TrimSpace(c.Query("studentId"))
	if studentID == "" {
		fail(c, http.StatusBadRequest, "studentId is required")
		return
	}
	u := currentUser(c)
	if !studentVisible(u, studentID, "") {
		fail(c, http.StatusForbidden, "Not your student")
		return
	}
	a, ok := s.db(c).CanteenAccountFor(studentID, s.canteenTerm(c, c.Query("term")))
	if !ok {
		fail(c, http.StatusNotFound, "No canteen account for that pupil and term")
		return
	}
	txs := s.db(c).CanteenTransactionsForAccount(a.ID)
	domain.SortCanteenTransactions(txs)
	sendJSON(c, domain.CanteenStudentReport{
		Account: s.canteenView(c, a), Summary: domain.SummariseCanteen(txs),
		Transactions: txs,
	})
}

func (s *Server) canteenBatchStudentReport(c *gin.Context) {
	sc := s.canteenScopeOf(c, c.Query("term"), c.Query("classId"))
	out := domain.CanteenBatchReport{Term: sc.term, ClassID: sc.classID}
	for _, a := range sc.views {
		txs := s.db(c).CanteenTransactionsForAccount(a.ID)
		domain.SortCanteenTransactions(txs)
		sum := domain.SummariseCanteen(txs)
		if sum.Balance < 0 {
			out.Owing += -sum.Balance
		}
		out.Rows = append(out.Rows, domain.CanteenStudentReport{
			Account: a, Summary: sum,
		})
		out.Totals.Credits += sum.Credits
		out.Totals.Debits += sum.Debits
		out.Totals.Charged += sum.Charged
		out.Totals.TopUps += sum.TopUps
		out.Totals.Spent += sum.Spent
		out.Totals.Transactions += sum.Transactions
	}
	out.Totals.Balance = out.Totals.Credits - out.Totals.Debits
	sort.Slice(out.Rows, func(i, j int) bool {
		return out.Rows[i].Account.StudentName < out.Rows[j].Account.StudentName
	})
	sendJSON(c, out)
}

// canteenByStatus is the 13th projection: how many purses are open/closed and
// how much money sits on each.
func (s *Server) canteenByStatus(c *gin.Context) {
	sc := s.canteenScopeOf(c, c.Query("term"), c.Query("classId"))
	type row struct {
		Status   string `json:"status"`
		Accounts int    `json:"accounts"`
		Balance  int    `json:"balance"`
		Owing    int    `json:"owing"`
	}
	byStatus := map[string]*row{}
	for _, a := range sc.views {
		r := byStatus[a.Status]
		if r == nil {
			r = &row{Status: a.Status}
			byStatus[a.Status] = r
		}
		sum := sc.summary[a.ID]
		r.Accounts++
		r.Balance += sum.Balance
		if sum.Balance < 0 {
			r.Owing += -sum.Balance
		}
	}
	out := make([]row, 0, len(byStatus))
	for _, r := range byStatus {
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Status < out[j].Status })
	sendJSON(c, out)
}
