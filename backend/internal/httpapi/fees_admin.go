package httpapi

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
)

// Finance configuration & bulk money writes (parity Phase 2).
//
// Fee types and fee structures are school configuration, written straight to
// the server (never the offline queue). Bulk invoice generation is idempotent
// per student + term + fee type: a bursar can press the button twice, or two
// bursars can press it at once, and a pupil is not billed twice. Voiding keeps
// the invoice for the audit trail and refuses to erase recorded money.

// financeManagers may configure fees, generate/void invoices and read the
// school-wide money analytics: the leaders and the bursar. financeReaders adds
// teachers and support staff, who may read the catalogue (a payment screen may
// name a charge) but not change it.
var financeManagers = []string{
	domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher,
	domain.RoleAccountant,
}

var financeReaders = append(append([]string{}, financeManagers...),
	domain.RoleTeacher, domain.RoleStaff)

// feeTypeBody is the writable subset of a fee type. Active is a pointer so a
// create defaults to active while an explicit `false` still deactivates.
type feeTypeBody struct {
	Name          string `json:"name"`
	DefaultAmount int    `json:"defaultAmount"`
	AppliesTo     string `json:"appliesTo"`
	ClassID       string `json:"classId"`
	Description   string `json:"description"`
	Active        *bool  `json:"active"`
}

func (b *feeTypeBody) apply(f *domain.FeeType, create bool) string {
	b.Name = strings.TrimSpace(b.Name)
	if b.Name == "" {
		return "name is required"
	}
	if len(b.Name) > 120 {
		return "name is too long"
	}
	if b.DefaultAmount < 0 {
		return "defaultAmount cannot be negative"
	}
	if b.AppliesTo == "" {
		b.AppliesTo = domain.FeeAppliesAll
	}
	switch b.AppliesTo {
	case domain.FeeAppliesAll, domain.FeeAppliesClass, domain.FeeAppliesStudent:
	default:
		return "appliesTo must be all, class or student"
	}
	f.Name = b.Name
	f.DefaultAmount = b.DefaultAmount
	f.AppliesTo = b.AppliesTo
	f.ClassID = strings.TrimSpace(b.ClassID)
	f.Description = strings.TrimSpace(b.Description)
	if b.Active != nil {
		f.Active = *b.Active
	} else if create {
		f.Active = true
	}
	return ""
}

func (s *Server) listFeeTypes(c *gin.Context) {
	sendJSON(c, s.db(c).FeeTypes())
}

func (s *Server) saveFeeType(c *gin.Context) {
	var body feeTypeBody
	if !bind(c, &body) {
		return
	}
	id := c.Param("id")
	var f domain.FeeType
	if id == "" {
		f.ID = newID("FEE")
		f.CreatedAt = now()
	} else {
		existing, ok := s.db(c).FeeTypeByID(id)
		if !ok {
			fail(c, http.StatusNotFound, "Fee type not found")
			return
		}
		f = existing
	}
	if msg := body.apply(&f, id == ""); msg != "" {
		fail(c, http.StatusBadRequest, msg)
		return
	}
	f.UpdatedAt = now()
	if writeFailed(c, s.db(c).SaveFeeType(f)) {
		return
	}
	action := "fee_type.create"
	if id != "" {
		action = "fee_type.update"
	}
	s.audit(c, action, f.ID, "Saved fee type "+f.Name, "")
	if id == "" {
		sendCreated(c, f)
		return
	}
	sendJSON(c, f)
}

func (s *Server) deleteFeeType(c *gin.Context) {
	f, ok := s.db(c).FeeTypeByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Fee type not found")
		return
	}
	if writeFailed(c, s.db(c).DeleteFeeType(f.ID)) {
		return
	}
	// Existing invoice lines keep their snapshotted name and amount, so
	// deleting the catalogue row never rewrites history.
	s.audit(c, "fee_type.delete", f.ID, "Deleted fee type "+f.Name, "")
	sendJSON(c, gin.H{"status": "deleted"})
}

// --- Fee structures --------------------------------------------------------

type feeStructureBody struct {
	Name           string `json:"name"`
	ClassID        string `json:"classId"`
	Amount         int    `json:"amount"`
	Term           string `json:"term"`
	DueDate        string `json:"dueDate"`
	FeeTypeID      string `json:"feeTypeId"`
	AcademicYearID string `json:"academicYearId"`
	Active         *bool  `json:"active"`
}

func (s *Server) applyStructure(c *gin.Context, b feeStructureBody, f *domain.FeeStructure, create bool) string {
	b.Name = strings.TrimSpace(b.Name)
	if b.Name == "" {
		return "name is required"
	}
	if b.Amount <= 0 {
		return "amount must be greater than zero"
	}
	classID := strings.TrimSpace(b.ClassID)
	if classID == "" {
		classID = domain.AllClasses
	}
	if classID != domain.AllClasses {
		if _, ok := s.db(c).ClassByID(classID); !ok {
			return "Unknown class " + classID
		}
	}
	if b.DueDate != "" && !isISODate(b.DueDate) {
		return "dueDate must be yyyy-mm-dd"
	}
	if b.FeeTypeID != "" {
		if _, ok := s.db(c).FeeTypeByID(b.FeeTypeID); !ok {
			return "Unknown fee type " + b.FeeTypeID
		}
	}
	term := strings.TrimSpace(b.Term)
	if term == "" {
		term = s.db(c).Term().Label()
	}
	f.Name = b.Name
	f.ClassID = classID
	f.Amount = b.Amount
	f.Term = term
	f.DueDate = b.DueDate
	f.FeeTypeID = b.FeeTypeID
	f.AcademicYearID = b.AcademicYearID
	if b.Active != nil {
		f.Active = *b.Active
	} else if create {
		f.Active = true
	}
	return ""
}

func (s *Server) listFeeStructures(c *gin.Context) {
	all := s.db(c).FeeStructures()
	term := c.Query("term")
	classID := c.Query("classId")
	out := make([]domain.FeeStructure, 0, len(all))
	for _, f := range all {
		if term != "" && f.Term != term {
			continue
		}
		if classID != "" && !f.Applies(classID) {
			continue
		}
		out = append(out, f)
	}
	sendJSON(c, out)
}

func (s *Server) saveFeeStructure(c *gin.Context) {
	var body feeStructureBody
	if !bind(c, &body) {
		return
	}
	id := c.Param("id")
	var f domain.FeeStructure
	if id == "" {
		f.ID = newID("FS")
		f.CreatedAt = now()
	} else {
		existing, ok := s.db(c).FeeStructureByID(id)
		if !ok {
			fail(c, http.StatusNotFound, "Fee structure not found")
			return
		}
		f = existing
	}
	if msg := s.applyStructure(c, body, &f, id == ""); msg != "" {
		fail(c, http.StatusBadRequest, msg)
		return
	}
	f.UpdatedAt = now()
	if writeFailed(c, s.db(c).SaveFeeStructure(f)) {
		return
	}
	action := "fee_structure.create"
	if id != "" {
		action = "fee_structure.update"
	}
	s.audit(c, action, f.ID, "Saved fee structure "+f.Name+" ("+f.ClassID+")", "")
	if id == "" {
		sendCreated(c, f)
		return
	}
	sendJSON(c, f)
}

func (s *Server) deleteFeeStructure(c *gin.Context) {
	f, ok := s.db(c).FeeStructureByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Fee structure not found")
		return
	}
	if writeFailed(c, s.db(c).DeleteFeeStructure(f.ID)) {
		return
	}
	s.audit(c, "fee_structure.delete", f.ID, "Deleted fee structure "+f.Name, "")
	sendJSON(c, gin.H{"status": "deleted"})
}

// bulkRowResult is one line of a bulk report. Good rows are never discarded
// because another row failed — the bursar gets created / skipped / error per
// pupil.
type bulkRowResult struct {
	StudentID string `json:"studentId,omitempty"`
	ClassID   string `json:"classId,omitempty"`
	InvoiceID string `json:"invoiceId,omitempty"`
	ID        string `json:"id,omitempty"`
	Status    string `json:"status"` // created | updated | skipped | error | voided
	Amount    int    `json:"amount,omitempty"`
	Message   string `json:"message,omitempty"`
}

type bulkReport struct {
	Results []bulkRowResult `json:"results"`
	Created int             `json:"created"`
	Updated int             `json:"updated"`
	Skipped int             `json:"skipped"`
	Failed  int             `json:"failed"`
	DryRun  bool            `json:"dryRun"`
}

func (r *bulkReport) add(row bulkRowResult) {
	switch row.Status {
	case "created":
		r.Created++
	case "updated":
		r.Updated++
	case "skipped":
		r.Skipped++
	case "voided":
		r.Skipped++
	default:
		r.Failed++
	}
	r.Results = append(r.Results, row)
}

func (s *Server) bulkFeeStructures(c *gin.Context) {
	var body struct {
		Structures []feeStructureBody `json:"structures"`
	}
	if !bind(c, &body) {
		return
	}
	if len(body.Structures) == 0 {
		fail(c, http.StatusBadRequest, "structures is required")
		return
	}
	if len(body.Structures) > 500 {
		fail(c, http.StatusBadRequest, "at most 500 structures per request")
		return
	}
	var report bulkReport
	for _, row := range body.Structures {
		f := domain.FeeStructure{ID: newID("FS"), CreatedAt: now()}
		if msg := s.applyStructure(c, row, &f, true); msg != "" {
			report.add(bulkRowResult{Status: "error", Message: msg})
			continue
		}
		f.UpdatedAt = now()
		if err := s.db(c).SaveFeeStructure(f); err != nil {
			report.add(bulkRowResult{Status: "error", Message: "Could not save this row"})
			continue
		}
		report.add(bulkRowResult{ID: f.ID, Status: "created",
			Amount: f.Amount, Message: f.Name + " · " + f.ClassID})
	}
	if report.Created > 0 {
		s.audit(c, "fee_structure.bulk_create", newID("FSB"),
			"Created "+itoa(report.Created)+" fee structures", "")
	}
	sendJSON(c, report)
}

// --- Bulk invoices ---------------------------------------------------------

// bulkFeeItem is one charge requested by a bulk run. An amount of zero takes
// the catalogue's DefaultAmount; a positive one overrides it (a school may
// price JHS 3 tuition above the catalogue default).
type bulkFeeItem struct {
	FeeTypeID string `json:"feeTypeId"`
	Name      string `json:"name"`
	Amount    int    `json:"amount"`
}

type bulkGenerateBody struct {
	ClassID      string        `json:"classId"`
	StudentIDs   []string      `json:"studentIds"`
	Term         string        `json:"term"`
	IssueDate    string        `json:"issueDate"`
	DueDate      string        `json:"dueDate"`
	FeeTypeIDs   []string      `json:"feeTypeIds"`
	Items        []bulkFeeItem `json:"items"`
	StructureIDs []string      `json:"structureIds"`
	DryRun       bool          `json:"dryRun"`
}

// resolvedFee is one requested line after catalogue/structure resolution.
type resolvedFee struct {
	Key       string // fee type id, or the line name when there is no id
	FeeTypeID string
	Name      string
	Amount    int
	ClassID   string // structure scope; empty for catalogue items
}

func (s *Server) resolveBulkFees(c *gin.Context, body bulkGenerateBody) ([]resolvedFee, string) {
	seen := map[string]bool{}
	var out []resolvedFee
	add := func(key, feeTypeID, name string, amount int, classID string) {
		if key == "" {
			return
		}
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, resolvedFee{Key: key, FeeTypeID: feeTypeID, Name: name, Amount: amount, ClassID: classID})
	}

	for _, id := range body.FeeTypeIDs {
		ft, ok := s.db(c).FeeTypeByID(id)
		if !ok {
			return nil, "Unknown fee type " + id
		}
		if !ft.Active {
			return nil, "Fee type " + ft.Name + " is inactive"
		}
		add(ft.ID, ft.ID, ft.Name, ft.DefaultAmount, "")
	}
	for _, row := range body.Items {
		name := strings.TrimSpace(row.Name)
		ftID := strings.TrimSpace(row.FeeTypeID)
		amount := row.Amount
		if ftID != "" {
			ft, ok := s.db(c).FeeTypeByID(ftID)
			if !ok {
				return nil, "Unknown fee type " + ftID
			}
			if name == "" {
				name = ft.Name
			}
			if amount == 0 {
				amount = ft.DefaultAmount
			}
		}
		if name == "" {
			return nil, "each item needs a feeTypeId or a name"
		}
		if amount <= 0 {
			return nil, "item " + name + " needs a positive amount"
		}
		key := ftID
		if key == "" {
			key = "name:" + name
		}
		add(key, ftID, name, amount, "")
	}
	for _, id := range body.StructureIDs {
		fs, ok := s.db(c).FeeStructureByID(id)
		if !ok {
			return nil, "Unknown fee structure " + id
		}
		if !fs.Active {
			return nil, "Fee structure " + fs.Name + " is inactive"
		}
		if fs.Amount <= 0 {
			return nil, "Fee structure " + fs.Name + " has no amount"
		}
		key := fs.FeeTypeID
		if key == "" {
			key = "name:" + fs.Name
		}
		add(key, fs.FeeTypeID, fs.Name, fs.Amount, fs.ClassID)
	}
	if len(out) == 0 {
		return nil, "choose at least one fee type, item or structure"
	}
	return out, ""
}

// invoiceLineKey is the idempotency key of a billed line: the fee type id when
// known, otherwise the line name. Existing invoices from before the catalogue
// (or hand-raised lines) therefore still block a duplicate by name.
func invoiceLineKey(li domain.FeeLineItem) string {
	if li.FeeTypeID != "" {
		return li.FeeTypeID
	}
	return "name:" + li.Name
}

func (s *Server) bulkGenerateInvoices(c *gin.Context) {
	var body bulkGenerateBody
	if !bind(c, &body) {
		return
	}
	if !isISODate(body.IssueDate) || !isISODate(body.DueDate) {
		fail(c, http.StatusBadRequest, "issueDate and dueDate must be yyyy-mm-dd")
		return
	}
	if body.DueDate < body.IssueDate {
		fail(c, http.StatusBadRequest, "dueDate must not be before issueDate")
		return
	}
	term := strings.TrimSpace(body.Term)
	if term == "" {
		term = s.db(c).Term().Label()
	}
	items, msg := s.resolveBulkFees(c, body)
	if msg != "" {
		fail(c, http.StatusBadRequest, msg)
		return
	}

	// Resolve the roll: explicit ids, otherwise every billable pupil in a class.
	var targets []domain.Student
	if len(body.StudentIDs) > 0 {
		for _, id := range body.StudentIDs {
			st, ok := s.db(c).StudentByID(id)
			if !ok {
				fail(c, http.StatusBadRequest, "Unknown student "+id)
				return
			}
			targets = append(targets, st)
		}
	} else if body.ClassID != "" {
		if _, ok := s.db(c).ClassByID(body.ClassID); !ok {
			fail(c, http.StatusBadRequest, "Unknown class "+body.ClassID)
			return
		}
		for _, st := range s.db(c).Students() {
			if st.ClassID == body.ClassID && (st.Status == "" || st.Status == "active") {
				targets = append(targets, st)
			}
		}
	} else {
		fail(c, http.StatusBadRequest, "classId or studentIds is required")
		return
	}
	if len(targets) == 0 {
		fail(c, http.StatusBadRequest, "no students match that class")
		return
	}

	// Existing billed keys per student for this term, from non-voided invoices.
	billed := map[string]map[string]bool{}
	for _, inv := range s.db(c).Invoices() {
		if inv.Voided || inv.Term != term {
			continue
		}
		if billed[inv.StudentID] == nil {
			billed[inv.StudentID] = map[string]bool{}
		}
		for _, li := range inv.LineItems {
			billed[inv.StudentID][invoiceLineKey(li)] = true
		}
	}

	report := bulkReport{DryRun: body.DryRun}
	for _, st := range targets {
		have := billed[st.ID]
		var lines []domain.FeeLineItem
		for _, f := range items {
			if f.ClassID != "" && f.ClassID != domain.AllClasses && f.ClassID != st.ClassID {
				continue
			}
			if have[f.Key] {
				continue
			}
			lines = append(lines, domain.FeeLineItem{
				FeeTypeID: f.FeeTypeID, Name: f.Name, Amount: f.Amount,
			})
		}
		if len(lines) == 0 {
			report.add(bulkRowResult{StudentID: st.ID, ClassID: st.ClassID,
				Status: "skipped", Message: "Already billed for this term"})
			continue
		}
		inv := domain.Invoice{
			ID: newID("INV"), StudentID: st.ID, IssueDate: body.IssueDate,
			DueDate: body.DueDate, LineItems: lines, Term: term,
		}
		amount := inv.Total()
		if body.DryRun {
			report.add(bulkRowResult{StudentID: st.ID, ClassID: st.ClassID,
				Status: "created", Amount: amount, Message: "Preview"})
			continue
		}
		if err := s.db(c).SaveInvoice(inv); err != nil {
			report.add(bulkRowResult{StudentID: st.ID, ClassID: st.ClassID,
				Status: "error", Message: "Could not save this invoice"})
			continue
		}
		report.add(bulkRowResult{StudentID: st.ID, ClassID: st.ClassID,
			InvoiceID: inv.ID, Status: "created", Amount: amount})
	}
	if !body.DryRun && report.Created > 0 {
		s.audit(c, "invoice.bulk_generate", newID("INVB"),
			"Generated "+itoa(report.Created)+" invoices for "+term+
				" ("+itoa(report.Skipped)+" skipped)", "")
	}
	sendJSON(c, report)
}

func (s *Server) bulkVoidInvoices(c *gin.Context) {
	var body struct {
		InvoiceIDs []string `json:"invoiceIds"`
		Reason     string   `json:"reason"`
	}
	if !bind(c, &body) {
		return
	}
	reason := strings.TrimSpace(body.Reason)
	if reason == "" {
		fail(c, http.StatusBadRequest, "reason is required")
		return
	}
	if len(body.InvoiceIDs) == 0 {
		fail(c, http.StatusBadRequest, "invoiceIds is required")
		return
	}
	if len(body.InvoiceIDs) > 500 {
		fail(c, http.StatusBadRequest, "at most 500 invoices per request")
		return
	}
	var report bulkReport
	for _, id := range body.InvoiceIDs {
		inv, ok := s.db(c).InvoiceByID(id)
		if !ok {
			report.add(bulkRowResult{InvoiceID: id, Status: "error", Message: "Invoice not found"})
			continue
		}
		if inv.Voided {
			report.add(bulkRowResult{InvoiceID: id, Status: "skipped", Message: "Already void"})
			continue
		}
		if inv.AmountPaid > 0 {
			report.add(bulkRowResult{InvoiceID: id, Status: "error",
				Message: "Reverse the recorded payment before voiding"})
			continue
		}
		inv.Voided = true
		inv.VoidedAt = now()
		inv.VoidReason = reason
		if err := s.db(c).SaveInvoice(inv); err != nil {
			report.add(bulkRowResult{InvoiceID: id, Status: "error", Message: "Could not void this invoice"})
			continue
		}
		s.audit(c, "invoice.void", inv.ID,
			"Voided "+itoa(inv.Total())+" GHS invoice for student "+inv.StudentID, reason)
		report.add(bulkRowResult{InvoiceID: id, StudentID: inv.StudentID,
			Status: "voided", Amount: inv.Total()})
	}
	sendJSON(c, report)
}
