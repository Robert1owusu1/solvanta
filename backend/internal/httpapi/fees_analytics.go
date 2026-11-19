package httpapi

import (
	"sort"
	"time"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
)

// Fee analytics (parity Phase 2). Everything here is a read-only projection of
// the invoice + payment ledger: no analytics table is written, so the figures
// a bursar reports can never disagree with the bills a parent sees. Voided
// invoices are excluded; a term filter narrows every endpoint the same way.

// feeScope resolves the invoices and payments the analytics endpoint may read.
// `term` is an exact match on Invoice.Term (the client sends the label it
// shows); `classId` narrows to one class when supplied.
type feeScope struct {
	invoices []domain.Invoice
	payments []domain.Payment
	students map[string]domain.Student
	classes  map[string]domain.ClassRoom
	term     string
	today    string
	paidBy   map[string]int
}

func (s *Server) feeScope(c *gin.Context) feeScope {
	db := s.db(c)
	term := c.Query("term")
	classID := c.Query("classId")
	sc := feeScope{
		students: map[string]domain.Student{},
		classes:  map[string]domain.ClassRoom{},
		term:     term,
		today:    today(),
		paidBy:   map[string]int{},
	}
	for _, st := range db.Students() {
		sc.students[st.ID] = st
	}
	for _, cl := range db.Classes() {
		sc.classes[cl.ID] = cl
	}
	for _, p := range db.Payments() {
		sc.paidBy[p.InvoiceID] += p.Amount
	}
	seen := map[string]bool{}
	for _, inv := range db.Invoices() {
		if inv.Voided {
			continue
		}
		if term != "" && inv.Term != term {
			continue
		}
		if classID != "" && sc.students[inv.StudentID].ClassID != classID {
			continue
		}
		// Recompute amountPaid from the scoped payment index so a payment
		// logged against a voided invoice cannot leak into a live total.
		inv.AmountPaid = sc.paidBy[inv.ID]
		inv.Status = inv.ResolveStatus(sc.today)
		sc.invoices = append(sc.invoices, inv)
		seen[inv.ID] = true
	}
	for _, p := range db.Payments() {
		if seen[p.InvoiceID] {
			sc.payments = append(sc.payments, p)
		}
	}
	return sc
}

func classLabel(cl domain.ClassRoom) string {
	if cl.Stream == "" {
		return cl.Name
	}
	return cl.Name + " " + cl.Stream
}

func (s *Server) feesOverview(c *gin.Context) {
	sc := s.feeScope(c)
	out := domain.FeesOverview{Term: sc.term, GeneratedAt: now()}
	students := map[string]bool{}
	for _, inv := range sc.invoices {
		out.Billed += inv.Total()
		out.Collected += inv.AmountPaid
		out.Outstanding += inv.Balance()
		out.InvoiceCount++
		students[inv.StudentID] = true
		switch inv.Status {
		case domain.InvoiceStatusPaid:
			out.PaidCount++
		case domain.InvoiceStatusPartial:
			out.PartialCount++
		case domain.InvoiceStatusOverdue:
			out.OverdueCount++
			out.OverdueAmount += inv.Balance()
		default:
			out.DueCount++
		}
	}
	out.StudentCount = len(students)
	if out.Billed > 0 {
		out.CollectionRate = out.Collected * 100 / out.Billed
	}
	sendJSON(c, out)
}

func (s *Server) feesByClass(c *gin.Context) {
	sc := s.feeScope(c)
	rows := map[string]*domain.FeeClassRow{}
	for _, inv := range sc.invoices {
		classID := sc.students[inv.StudentID].ClassID
		row := rows[classID]
		if row == nil {
			cl := sc.classes[classID]
			row = &domain.FeeClassRow{ClassID: classID, ClassName: classLabel(cl), Stream: cl.Stream}
			rows[classID] = row
		}
		row.Invoices++
		row.Billed += inv.Total()
		row.Collected += inv.AmountPaid
		row.Outstanding += inv.Balance()
		if inv.Status == domain.InvoiceStatusOverdue {
			row.OverdueCount++
		}
	}
	// Students per class come from the roster, not from who happens to have
	// an invoice, so a class with no bill still shows its roll.
	for _, st := range sc.students {
		if row := rows[st.ClassID]; row != nil {
			row.Students++
		}
	}
	out := make([]domain.FeeClassRow, 0, len(rows))
	for _, row := range rows {
		if row.ClassName == "" {
			row.ClassName = "Unassigned"
		}
		out = append(out, *row)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ClassID < out[j].ClassID })
	sendJSON(c, out)
}

// feesByType allocates each invoice's collected money across its lines in
// proportion to their billed share, with the rounding remainder going to the
// final line. Payments settle bills, not line items, so any per-type collected
// figure is necessarily a derived allocation — this is that rule, applied
// identically on every read.
func (s *Server) feesByType(c *gin.Context) {
	sc := s.feeScope(c)
	rows := map[string]*domain.FeeTypeRow{}
	var order []string
	for _, inv := range sc.invoices {
		total := inv.Total()
		if total <= 0 {
			continue
		}
		remaining := inv.AmountPaid
		for i, li := range inv.LineItems {
			key := li.FeeTypeID
			if key == "" {
				key = "name:" + li.Name
			}
			row := rows[key]
			if row == nil {
				name := li.Name
				if li.FeeTypeID != "" {
					if ft, ok := s.db(c).FeeTypeByID(li.FeeTypeID); ok {
						name = ft.Name
					}
				}
				row = &domain.FeeTypeRow{FeeTypeID: li.FeeTypeID, Name: name}
				rows[key] = row
				order = append(order, key)
			}
			share := inv.AmountPaid * li.Amount / total
			if i == len(inv.LineItems)-1 {
				share = remaining
			}
			if share > inv.AmountPaid {
				share = inv.AmountPaid
			}
			remaining -= share
			row.LineCount++
			row.Billed += li.Amount
			row.Collected += share
		}
	}
	out := make([]domain.FeeTypeRow, 0, len(order))
	for _, key := range order {
		row := rows[key]
		row.Outstanding = row.Billed - row.Collected
		if row.Outstanding < 0 {
			row.Outstanding = 0
		}
		out = append(out, *row)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Billed > out[j].Billed })
	sendJSON(c, out)
}

func (s *Server) feesOutstandingBalances(c *gin.Context) {
	sc := s.feeScope(c)
	type acc struct {
		row      domain.OutstandingBalance
		balance  int
		earliest string
	}
	byStudent := map[string]*acc{}
	for _, inv := range sc.invoices {
		bal := inv.Balance()
		if bal <= 0 {
			continue
		}
		st := sc.students[inv.StudentID]
		a := byStudent[inv.StudentID]
		if a == nil {
			cl := sc.classes[st.ClassID]
			a = &acc{row: domain.OutstandingBalance{
				StudentID: inv.StudentID, StudentName: st.FullName(),
				ClassID: st.ClassID, ClassName: classLabel(cl),
			}}
			byStudent[inv.StudentID] = a
		}
		a.row.Invoices++
		a.row.Billed += inv.Total()
		a.row.Collected += inv.AmountPaid
		a.balance += bal
		if a.earliest == "" || inv.DueDate < a.earliest {
			a.earliest = inv.DueDate
		}
	}
	out := make([]domain.OutstandingBalance, 0, len(byStudent))
	for _, a := range byStudent {
		a.row.Outstanding = a.balance
		a.row.OldestDueDate = a.earliest
		a.row.DaysOverdue = daysOverdue(a.earliest, sc.today)
		a.row.Ageing = domain.AgeingBucket(a.row.DaysOverdue)
		if a.row.ClassName == "" {
			a.row.ClassName = "Unassigned"
		}
		out = append(out, a.row)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].DaysOverdue != out[j].DaysOverdue {
			return out[i].DaysOverdue > out[j].DaysOverdue
		}
		return out[i].Outstanding > out[j].Outstanding
	})
	sendJSON(c, out)
}

// daysOverdue is whole days from due to today (0 when not yet due or when the
// date is not a calendar date).
func daysOverdue(due, today string) int {
	d, err := time.Parse("2006-01-02", due)
	if err != nil {
		return 0
	}
	t, err := time.Parse("2006-01-02", today)
	if err != nil {
		return 0
	}
	days := int(t.Sub(d).Hours() / 24)
	if days < 0 {
		return 0
	}
	return days
}

func (s *Server) feesPaymentTrends(c *gin.Context) {
	sc := s.feeScope(c)
	months := map[string]*domain.PaymentTrendPoint{}
	methods := map[string]*domain.PaymentMethodTotal{}
	total := 0
	for _, p := range sc.payments {
		month := p.PaidAt
		if len(month) >= 7 {
			month = month[:7]
		}
		if month == "" {
			month = "unknown"
		}
		point := months[month]
		if point == nil {
			point = &domain.PaymentTrendPoint{Month: month}
			months[month] = point
		}
		point.Collected += p.Amount
		point.Payments++
		total += p.Amount

		method := p.Method
		if method == "" {
			method = "cash"
		}
		m := methods[method]
		if m == nil {
			m = &domain.PaymentMethodTotal{Method: method}
			methods[method] = m
		}
		m.Collected += p.Amount
		m.Payments++
	}
	out := domain.FeePaymentTrends{Term: sc.term, Total: total}
	for _, m := range months {
		out.Months = append(out.Months, *m)
	}
	sort.Slice(out.Months, func(i, j int) bool { return out.Months[i].Month < out.Months[j].Month })
	for _, m := range methods {
		out.Methods = append(out.Methods, *m)
	}
	sort.Slice(out.Methods, func(i, j int) bool { return out.Methods[i].Collected > out.Methods[j].Collected })
	sendJSON(c, out)
}
