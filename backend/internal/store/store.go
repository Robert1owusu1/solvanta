// Package store provides persistence for the backend. A Store interface keeps
// the API layer independent of storage, with two implementations: the in-memory
// one, seeded with the same data the Flutter app generates locally so the API
// is instantly runnable for development, and a PostgreSQL one — chosen when
// POSTGRES_DSN is set — over the schema in migrations/.
package store

import (
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"solvanta/backend/internal/domain"
)

// Inventory write errors. Exported so the API can answer 409 for a request
// that is valid but impossible (stock on the shelf, a batch that belongs to
// another product) instead of a generic 500.
var (
	ErrInsufficientStock       = errors.New("insufficient stock")
	ErrInventoryBatchProduct   = errors.New("batch belongs to another product")
	ErrInventoryMovementExists = errors.New("movement already recorded")
	ErrRetailTillExists        = errors.New("till movement already recorded")
)

// Store is the persistence contract used by the API handlers.
//
// Writes that ARE the request's payload return an error, so a handler can
// answer 500 rather than claim success for a row that was never written.
// Reads stay void: a stale read and a lost write are different problems, and
// only the latter silently corrupts school records.
//
// AddAudit and AddNotification are the deliberate exception. They are incurred
// after the primary write by *other* operations, so failing the parent for
// them would make a client replay a request that already succeeded — a
// duplicate announcement or message. They stay best-effort and are reported
// through Postgres.StoreErrors(), which /health exposes.
type Store interface {
	// School & term
	School() domain.School
	SaveSchool(s domain.School) error
	Term() domain.SchoolTerm
	SaveTerm(t domain.SchoolTerm) error

	// Grading: one config per school; ok is false until its admin saves one.
	GradingConfig(schoolID string) (cfg domain.GradingConfig, ok bool)
	SaveGradingConfig(g domain.GradingConfig) error

	// Finished terms per school, oldest first; saving one with the same start
	// date replaces it.
	FinishedTerms(schoolID string) []domain.FinishedTerm
	SaveFinishedTerm(schoolID string, t domain.FinishedTerm) error

	// Users (doc §9)
	Users() []domain.User
	UserByID(id string) (domain.User, bool)
	UserByEmail(email string) (domain.User, bool)
	SaveUser(u domain.User) error
	// DeleteUser removes an account (data-protection erasure). The caller also
	// forgets the email in the directory (Tenants.ForgetEmail).
	DeleteUser(id string) error

	// Structure & people (parity Phase 1). These are school configuration
	// rows, not synchronised per-student records.
	AcademicYears() []domain.AcademicYear
	AcademicYearByID(id string) (domain.AcademicYear, bool)
	SaveAcademicYear(y domain.AcademicYear) error
	DeleteAcademicYear(id string) error
	// SetCurrentAcademicYear makes exactly one year current (clearing others).
	SetCurrentAcademicYear(id string) error

	ClassSubjects() []domain.ClassSubject
	SaveClassSubject(cs domain.ClassSubject) error
	DeleteClassSubject(classID, subjectID, academicYearID string) error

	Departments() []domain.Department
	DepartmentByID(id string) (domain.Department, bool)
	SaveDepartment(d domain.Department) error
	DeleteDepartment(id string) error

	StaffAssignments() []domain.StaffAssignment
	StaffAssignmentByID(id string) (domain.StaffAssignment, bool)
	StaffAssignmentsForUser(userID string) []domain.StaffAssignment
	SaveStaffAssignment(a domain.StaffAssignment) error
	DeleteStaffAssignment(id string) error

	GuardianLinkRequests() []domain.GuardianLinkRequest
	GuardianLinkRequestByID(id string) (domain.GuardianLinkRequest, bool)
	SaveGuardianLinkRequest(r domain.GuardianLinkRequest) error

	// Classes
	Classes() []domain.ClassRoom
	ClassByID(id string) (domain.ClassRoom, bool)
	SaveClass(c domain.ClassRoom) error
	DeleteClass(id string) error

	// Students (doc §10)
	Students() []domain.Student
	StudentByID(id string) (domain.Student, bool)
	StudentsByParentUser(id string) []domain.Student
	SaveStudent(s domain.Student) error

	// Attendance (doc §12)
	Attendance() []domain.AttendanceRecord
	AttendanceForClassDate(classID, date string) []domain.AttendanceRecord
	SaveAttendance(records []domain.AttendanceRecord) error                // merge (bootstrap/seed), never deletes
	SaveDay(classID, date string, records []domain.AttendanceRecord) error // replace one day

	// Gate (doc §13)
	GateEvents() []domain.GateEvent
	GateForStudent(id string) []domain.GateEvent
	AddGateEvent(e domain.GateEvent) error

	// Questions + AI generation (doc §17, §43)
	Questions() []domain.Question
	QuestionByID(id string) (domain.Question, bool)
	SaveQuestion(q domain.Question) error
	DeleteQuestion(id string) error
	AIRequests() []domain.GenRequest
	AIRequestByID(id string) (domain.GenRequest, bool)
	SaveAIRequest(r domain.GenRequest) error

	// Assessments (doc §16)
	Assessments() []domain.Assessment
	AssessmentByID(id string) (domain.Assessment, bool)
	SaveAssessment(a domain.Assessment) error
	// SaveAssessmentWithMarks writes a new assessment and its marks as one
	// unit: either every row lands or none does (parity Phase 5 bulk create).
	SaveAssessmentWithMarks(a domain.Assessment, subs []domain.Submission) error

	// Submissions (doc §26)
	Submissions() []domain.Submission
	SubmissionFor(assessmentID, studentID string) (domain.Submission, bool)
	SaveSubmission(s domain.Submission) error

	// Marking Schemes (AI Marking — Phase 1)
	MarkingSchemes() []domain.MarkingScheme
	MarkingSchemeByID(id string) (domain.MarkingScheme, bool)
	MarkingSchemesByAssessment(assessmentID string) []domain.MarkingScheme
	MarkingSchemesByAssignment(assignmentID string) []domain.MarkingScheme
	SaveMarkingScheme(ms domain.MarkingScheme) error
	DeleteMarkingScheme(id string) error
	LatestSchemeVersion(assessmentID, assignmentID string) int
	SubmissionsByScheme(schemeID string) []domain.Submission

	// Scheme Questions
	SchemeQuestions(schemeID string) []domain.SchemeQuestion
	SchemeQuestionByID(id string) (domain.SchemeQuestion, bool)
	SaveSchemeQuestion(sq domain.SchemeQuestion) error
	DeleteSchemeQuestion(id string) error

	// Accepted Answers
	AcceptedAnswers(schemeQuestionID string) []domain.AcceptedAnswer
	SaveAcceptedAnswer(aa domain.AcceptedAnswer) error
	DeleteAcceptedAnswer(id int64) error

	// Misconceptions
	Misconceptions(schemeQuestionID string) []domain.Misconception
	SaveMisconception(m domain.Misconception) error
	DeleteMisconception(id int64) error

	// Marking drafts (Phase 5): the matching engine's proposals, kept apart
	// from real marks. SaveMarkingDraft writes the draft and replaces its
	// answers as one unit.
	SaveMarkingDraft(d domain.MarkingDraft) error
	MarkingDraftByID(id string) (domain.MarkingDraft, bool)
	MarkingDraftsForSubmission(submissionID string) []domain.MarkingDraft
	// MarkingDraftsByScheme returns draft headers only (Answers nil): it is
	// asked whether a scheme has been marked against, not for the marks.
	MarkingDraftsByScheme(schemeID string) []domain.MarkingDraft
	SetMarkingDraftStatus(id, status string) error
	// MarkingDraftsWithStatus returns draft headers (Answers nil) in one
	// status — the review queue asks for those still waiting.
	MarkingDraftsWithStatus(status string) []domain.MarkingDraft

	// AI usage ledger: one append-only row per provider attempt.
	AIUsage() []domain.AIUsage
	SaveAIUsage(u domain.AIUsage) error

	// Durable AI job queue. ClaimAIJob atomically moves one queued row (or a
	// processing row older than staleBefore) to processing and returns it.
	AIJobs() []domain.AIJob
	SaveAIJob(j domain.AIJob) error
	ClaimAIJob(staleBefore string) (domain.AIJob, bool)

	// Scan Pages
	ScanPages(submissionID string) []domain.ScanPage
	ScanPageByID(id string) (domain.ScanPage, bool)
	SaveScanPage(sp domain.ScanPage) error
	DeleteScanPage(id string) error

	// Interventions (doc §31)
	Interventions() []domain.Intervention
	InterventionByID(id string) (domain.Intervention, bool)
	InterventionsForStudent(id string) []domain.Intervention
	SaveIntervention(i domain.Intervention) error

	// Communication (doc §40)
	Messages() []domain.Message
	SaveMessage(m domain.Message) error
	Announcements() []domain.Announcement
	AddAnnouncement(a domain.Announcement) error
	DeleteAnnouncement(id string) error
	Notifications() []domain.Notification
	AddNotification(n domain.Notification) // best-effort side effect, see above
	SetNotificationRead(id string) error
	// Per-reader read state for notifications addressed to no single user
	// (student-scoped ones reach every parent of that student).
	MarkNotificationReadBy(id, userID string) error
	NotificationReadsBy(userID string) map[string]bool
	SetMessageReceipt(id, deliveredAt, readAt string) error

	// Assignments (doc §41)
	Assignments() []domain.Assignment
	AssignmentByID(id string) (domain.Assignment, bool)
	SaveAssignment(a domain.Assignment) error
	DeleteAssignment(id string) error

	// Fees & payments (client's fees module). The handler scopes these per
	// student, so like Students() the store hands back whole collections;
	// invoice amounts and statuses are derived (payments summed, status
	// computed) rather than stored — see domain.Invoice.
	//
	// Fee types and structures are school configuration (parity Phase 2):
	// reusable charge definitions and the per-class/term templates a bursar
	// publishes before bulk-generating invoices.
	FeeTypes() []domain.FeeType
	FeeTypeByID(id string) (domain.FeeType, bool)
	SaveFeeType(f domain.FeeType) error
	DeleteFeeType(id string) error

	FeeStructures() []domain.FeeStructure
	FeeStructureByID(id string) (domain.FeeStructure, bool)
	SaveFeeStructure(f domain.FeeStructure) error
	DeleteFeeStructure(id string) error

	// Canteen (parity Phase 6a): one prepaid purse per pupil per term and its
	// append-only ledger. The store persists movements, never a balance — the
	// handler derives it with domain.SummariseCanteen, so a replay can only
	// ever add one ledger row and no two readers can disagree.
	CanteenAccounts() []domain.CanteenAccount
	CanteenAccountByID(id string) (domain.CanteenAccount, bool)
	CanteenAccountFor(studentID, term string) (domain.CanteenAccount, bool)
	SaveCanteenAccount(a domain.CanteenAccount) error

	CanteenTransactions() []domain.CanteenTransaction
	CanteenTransactionsForAccount(accountID string) []domain.CanteenTransaction
	SaveCanteenTransaction(t domain.CanteenTransaction) error

	CanteenTermFees() []domain.CanteenTermFee
	CanteenTermFeeByID(id string) (domain.CanteenTermFee, bool)
	CanteenTermFeeFor(classID, term string) (domain.CanteenTermFee, bool)
	SaveCanteenTermFee(f domain.CanteenTermFee) error
	DeleteCanteenTermFee(id string) error

	// Inventory (parity Phase 6b). Stock is never stored on a product: it is
	// the fold of append-only movements. A batch and its opening receipt are
	// one write, and a sale writes its stock-out rows in the same transaction.
	InventoryCategories() []domain.InventoryCategory
	InventoryCategoryByID(id string) (domain.InventoryCategory, bool)
	SaveInventoryCategory(c domain.InventoryCategory) error
	DeleteInventoryCategory(id string) error

	InventoryProducts() []domain.InventoryProduct
	InventoryProductByID(id string) (domain.InventoryProduct, bool)
	SaveInventoryProduct(p domain.InventoryProduct) error
	DeleteInventoryProduct(id string) error

	InventoryBatches() []domain.InventoryBatch
	InventoryBatchByID(id string) (domain.InventoryBatch, bool)
	SaveInventoryBatch(b domain.InventoryBatch, opening domain.InventoryMovement) error
	InventoryMovements() []domain.InventoryMovement
	InventoryMovementsForProduct(productID string) []domain.InventoryMovement
	InventoryMovementsForBatch(batchID string) []domain.InventoryMovement
	SaveInventoryMovement(m domain.InventoryMovement) error

	InventoryGroups() []domain.InventoryGroup
	InventoryGroupByID(id string) (domain.InventoryGroup, bool)
	SaveInventoryGroup(g domain.InventoryGroup) error
	DeleteInventoryGroup(id string) error

	InventoryDiscounts() []domain.InventoryDiscount
	InventoryDiscountByID(id string) (domain.InventoryDiscount, bool)
	SaveInventoryDiscount(d domain.InventoryDiscount) error
	DeleteInventoryDiscount(id string) error

	InventorySales() []domain.InventorySale
	InventorySaleByID(id string) (domain.InventorySale, bool)
	SaveInventorySale(s domain.InventorySale, movements []domain.InventoryMovement) error

	// Retail POS (parity Phase 6c). A retail sale, its stock-out movements
	// and its till movement are one atomic write: a failed stock line rolls
	// the money entry back too, so the shelf and the drawer cannot disagree.
	RetailDiscounts() []domain.RetailDiscount
	RetailDiscountByID(id string) (domain.RetailDiscount, bool)
	SaveRetailDiscount(d domain.RetailDiscount) error
	DeleteRetailDiscount(id string) error

	RetailSales() []domain.RetailSale
	RetailSaleByID(id string) (domain.RetailSale, bool)
	RetailTillMovements() []domain.RetailTillMovement
	SaveRetailSale(s domain.RetailSale, stock []domain.InventoryMovement, till domain.RetailTillMovement) error

	// OMR bubble sheets (parity Phase 6d). A scanned page is a job; its reading
	// and a reviewer's corrections are kept apart, and a score is derived from
	// the answer key rather than stored by the detector.
	OmrTemplates() []domain.OmrTemplate
	OmrTemplateByID(id string) (domain.OmrTemplate, bool)
	SaveOmrTemplate(t domain.OmrTemplate) error

	OmrAssessments() []domain.OmrAssessment
	OmrAssessmentByID(id string) (domain.OmrAssessment, bool)
	SaveOmrAssessment(a domain.OmrAssessment) error
	DeleteOmrAssessment(id string) error

	OmrAnswerKeys() []domain.OmrAnswerKey
	OmrAnswerKeyByID(id string) (domain.OmrAnswerKey, bool)
	OmrAnswerKeyForAssessment(assessmentID string) (domain.OmrAnswerKey, bool)
	SaveOmrAnswerKey(k domain.OmrAnswerKey) error
	DeleteOmrAnswerKey(id string) error

	OmrJobs() []domain.OmrJob
	OmrJobByID(id string) (domain.OmrJob, bool)
	OmrJobsForAssessment(assessmentID string) []domain.OmrJob
	SaveOmrJob(j domain.OmrJob) error

	OmrScores() []domain.OmrScore
	OmrScoresForAssessment(assessmentID string) []domain.OmrScore
	SaveOmrScore(s domain.OmrScore) error

	// Compliance reports (parity Phase 6e). A report is a stored snapshot: it
	// is written once and read afterwards, never edited, so a filed return
	// keeps the enrolment it was built from.
	ComplianceReports() []domain.ComplianceReport
	ComplianceReportByID(id string) (domain.ComplianceReport, bool)
	SaveComplianceReport(r domain.ComplianceReport) error

	// Records, report cards & transcripts (parity Phase 3). Official documents
	// and shared configuration: transcripts (revocable, never edited),
	// transcript batches, published report-card versions, server-managed
	// templates and the reusable remarks bank.
	Transcripts() []domain.Transcript
	TranscriptByID(id string) (domain.Transcript, bool)
	SaveTranscript(t domain.Transcript) error
	TranscriptBatches() []domain.TranscriptBatch
	TranscriptBatchByID(id string) (domain.TranscriptBatch, bool)
	SaveTranscriptBatch(b domain.TranscriptBatch) error
	PublishedReportCards() []domain.PublishedReportCard
	PublishedReportCardByID(id string) (domain.PublishedReportCard, bool)
	SavePublishedReportCard(r domain.PublishedReportCard) error
	ReportCardTemplates() []domain.ReportCardTemplate
	ReportCardTemplateByID(id string) (domain.ReportCardTemplate, bool)
	SaveReportCardTemplate(t domain.ReportCardTemplate) error
	DeleteReportCardTemplate(id string) error
	ReportCardRemarks() []domain.ReportCardRemark
	ReportCardRemarkByID(id string) (domain.ReportCardRemark, bool)
	SaveReportCardRemark(r domain.ReportCardRemark) error
	DeleteReportCardRemark(id string) error

	// Analytics (parity Phase 4). The analytic endpoints are projections of
	// existing marks/attendance/audit rows; the scoring-profile catalogue and
	// its department links are the only new stored configuration.
	ScoringProfiles() []domain.ScoringProfile
	ScoringProfileByID(id string) (domain.ScoringProfile, bool)
	SaveScoringProfile(p domain.ScoringProfile) error
	DeleteScoringProfile(id string) error
	ScoringProfileLinks() []domain.ScoringProfileLink
	ScoringProfileLinkByID(id string) (domain.ScoringProfileLink, bool)
	SaveScoringProfileLink(l domain.ScoringProfileLink) error
	DeleteScoringProfileLink(id string) error

	// Notifications & platform (parity Phase 5). Push subscriptions and
	// preferences are per-user and outlive a device reinstall; the SMS credit
	// ledger is append-only so its balance is always SUM(delta).
	PushSubscriptions(ownerID string) []domain.PushSubscription
	PushSubscriptionByID(ownerID, id string) (domain.PushSubscription, bool)
	SavePushSubscription(s domain.PushSubscription) error
	DeletePushSubscription(ownerID, id string) error
	NotificationPreferences(userID string) (domain.NotificationPreferences, bool)
	SaveNotificationPreferences(p domain.NotificationPreferences) error
	SMSCreditEntries() []domain.SMSCreditEntry
	// AddSMSCreditEntry appends one ledger row. An id already present is a
	// no-op, so replaying a send's debit cannot charge twice.
	AddSMSCreditEntry(e domain.SMSCreditEntry) error

	Invoices() []domain.Invoice
	InvoiceByID(id string) (domain.Invoice, bool)
	SaveInvoice(inv domain.Invoice) error
	Payments() []domain.Payment
	SavePayment(p domain.Payment) error // idempotent: the client owns the id

	// Records the client keeps for screens with no modelled table (see
	// domain.Record), and the image behind a scan page.
	Records(kind string) []domain.Record
	RecordByID(kind, id string) (domain.Record, bool)
	SaveRecord(r domain.Record) error
	DeleteRecord(kind, id string) error
	SaveScanImage(id, contentType string, data []byte) error
	ScanImage(id string) (contentType string, data []byte, ok bool)

	// Audit (doc §49)
	AuditLogs() []domain.AuditEntry
	AddAudit(e domain.AuditEntry) // best-effort side effect, see above

	// Refresh-token sessions (auth state, opaque + stored hashed)
	SaveRefreshToken(hash, userID string, expiresAt int64) error
	RefreshTokenLookup(hash string) (userID string, expiresAt int64, ok bool)
	DeleteRefreshToken(hash string) error
	DeleteRefreshTokensForUser(userID string) error
}

// Memory is an in-memory Store seeded identically to the client app.
type Memory struct {
	mu sync.RWMutex

	school             domain.School
	term               domain.SchoolTerm
	grading            map[string][]byte // schoolID → JSON, so callers get a copy
	finished           map[string][]byte // schoolID → JSON list, oldest first
	users              []domain.User
	classes            []domain.ClassRoom
	academicYears      []domain.AcademicYear
	classSubjects      []domain.ClassSubject
	departments        []domain.Department
	staffAssignments   []domain.StaffAssignment
	guardianLinks      []domain.GuardianLinkRequest
	students           []domain.Student
	attendance         []domain.AttendanceRecord
	gate               []domain.GateEvent
	questions          []domain.Question
	aiRequests         []domain.GenRequest
	assessments        []domain.Assessment
	submissions        []domain.Submission
	interventions      []domain.Intervention
	messages           []domain.Message
	announcements      []domain.Announcement
	notifications      []domain.Notification
	assignments        []domain.Assignment
	feeTypes           []domain.FeeType
	feeStructures      []domain.FeeStructure
	canteenAccounts    []domain.CanteenAccount
	canteenTxns        []domain.CanteenTransaction
	canteenTermFees    []domain.CanteenTermFee
	inventoryCats      []domain.InventoryCategory
	inventoryProducts  []domain.InventoryProduct
	inventoryBatches   []domain.InventoryBatch
	inventoryMoves     []domain.InventoryMovement
	inventoryGroups    []domain.InventoryGroup
	inventoryDiscounts []domain.InventoryDiscount
	inventorySales     []domain.InventorySale
	retailDiscounts    []domain.RetailDiscount
	retailSales        []domain.RetailSale
	retailTill         []domain.RetailTillMovement
	omrTemplates       []domain.OmrTemplate
	omrAssessments     []domain.OmrAssessment
	omrKeys            []domain.OmrAnswerKey
	omrJobs            []domain.OmrJob
	omrScores          []domain.OmrScore
	complianceReports  []domain.ComplianceReport
	invoices           []domain.Invoice
	payments           []domain.Payment
	transcripts        []domain.Transcript
	transcriptBatches  []domain.TranscriptBatch
	reportCards        []domain.PublishedReportCard
	cardTemplates      []domain.ReportCardTemplate
	cardRemarks        []domain.ReportCardRemark
	scoringProfiles    []domain.ScoringProfile
	scoringLinks       []domain.ScoringProfileLink
	pushSubs           []domain.PushSubscription
	notifPrefs         map[string]domain.NotificationPreferences
	smsCredits         []domain.SMSCreditEntry
	audit              []domain.AuditEntry
	refreshTokens      map[string]refreshRecord
	notifReads         map[string]map[string]bool // userID → notification ids
	records            map[string][]domain.Record // kind → records
	scanImages         map[string]scanImage
	markingSchemes     []domain.MarkingScheme
	schemeQuestions    []domain.SchemeQuestion
	acceptedAnswers    []domain.AcceptedAnswer
	misconceptions     []domain.Misconception
	scanPages          []domain.ScanPage
	markingDrafts      []domain.MarkingDraft
	aiUsage            []domain.AIUsage
	aiJobs             []domain.AIJob
}

type scanImage struct {
	contentType string
	data        []byte
}

type refreshRecord struct {
	UserID    string
	ExpiresAt int64
}

// New returns a fresh in-memory store, seeded with development data.
// New returns a store loaded with the demo dataset (dev default).
func New() *Memory {
	m := NewUnseeded()
	m.seed()
	return m
}

// NewUnseeded returns an empty store. Production boots from this so a server
// never materialises the demo accounts (super@solvanta.app/super123,
// admin@solvanta.app/admin123, …) unless seeding was explicitly requested.
func NewUnseeded() *Memory {
	return &Memory{}
}

func (m *Memory) GradingConfig(schoolID string) (domain.GradingConfig, bool) {
	m.mu.RLock()
	raw, ok := m.grading[schoolID]
	m.mu.RUnlock()
	var g domain.GradingConfig
	if !ok || json.Unmarshal(raw, &g) != nil {
		return g, false
	}
	return g, true
}

func (m *Memory) SaveGradingConfig(g domain.GradingConfig) error {
	raw, err := json.Marshal(g)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.grading == nil {
		m.grading = map[string][]byte{}
	}
	m.grading[g.SchoolID] = raw
	return nil
}

func (m *Memory) FinishedTerms(schoolID string) []domain.FinishedTerm {
	m.mu.RLock()
	raw, ok := m.finished[schoolID]
	m.mu.RUnlock()
	var out []domain.FinishedTerm
	if ok {
		_ = json.Unmarshal(raw, &out)
	}
	return out
}

func (m *Memory) SaveFinishedTerm(schoolID string, t domain.FinishedTerm) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var list []domain.FinishedTerm
	if raw, ok := m.finished[schoolID]; ok {
		_ = json.Unmarshal(raw, &list)
	}
	kept := list[:0]
	for _, x := range list {
		if x.Start != t.Start {
			kept = append(kept, x)
		}
	}
	kept = append(kept, t)
	sort.Slice(kept, func(i, j int) bool { return kept[i].Start < kept[j].Start })
	raw, err := json.Marshal(kept)
	if err != nil {
		return err
	}
	if m.finished == nil {
		m.finished = map[string][]byte{}
	}
	m.finished[schoolID] = raw
	return nil
}

func (m *Memory) School() domain.School {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.school
}

func (m *Memory) SaveSchool(s domain.School) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.school = s

	return nil
}

func (m *Memory) Term() domain.SchoolTerm {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.term
}

func (m *Memory) SaveTerm(t domain.SchoolTerm) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.term = t

	return nil
}

func (m *Memory) Users() []domain.User {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.users)
}

func (m *Memory) UserByID(id string) (domain.User, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, u := range m.users {
		if u.ID == id {
			return u, true
		}
	}
	return domain.User{}, false
}

func (m *Memory) UserByEmail(email string) (domain.User, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, u := range m.users {
		if strings.EqualFold(u.Email, email) {
			return u, true
		}
	}
	return domain.User{}, false
}

func (m *Memory) SaveUser(u domain.User) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.users = upsert(m.users, u.ID, u)

	return nil
}

func (m *Memory) DeleteUser(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.User, 0, len(m.users))
	for _, u := range m.users {
		if u.ID != id {
			out = append(out, u)
		}
	}
	m.users = out
	return nil
}

// --- Structure & people (parity Phase 1) ---

func cloneYear(y domain.AcademicYear) domain.AcademicYear {
	y.Terms = slices.Clone(y.Terms)
	return y
}

func (m *Memory) AcademicYears() []domain.AcademicYear {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.AcademicYear, 0, len(m.academicYears))
	for _, y := range m.academicYears {
		out = append(out, cloneYear(y))
	}
	return out
}

func (m *Memory) AcademicYearByID(id string) (domain.AcademicYear, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, y := range m.academicYears {
		if y.ID == id {
			return cloneYear(y), true
		}
	}
	return domain.AcademicYear{}, false
}

func (m *Memory) SaveAcademicYear(y domain.AcademicYear) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.academicYears = upsert(m.academicYears, y.ID, cloneYear(y))
	return nil
}

func (m *Memory) DeleteAcademicYear(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.AcademicYear, 0, len(m.academicYears))
	for _, y := range m.academicYears {
		if y.ID != id {
			out = append(out, y)
		}
	}
	m.academicYears = out
	return nil
}

func (m *Memory) SetCurrentAcademicYear(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.academicYears {
		m.academicYears[i].Current = m.academicYears[i].ID == id
	}
	return nil
}

func (m *Memory) ClassSubjects() []domain.ClassSubject {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.classSubjects)
}

func (m *Memory) SaveClassSubject(cs domain.ClassSubject) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.classSubjects {
		e := m.classSubjects[i]
		if e.ClassID == cs.ClassID && e.SubjectID == cs.SubjectID && e.AcademicYearID == cs.AcademicYearID {
			m.classSubjects[i] = cs
			return nil
		}
	}
	m.classSubjects = append(m.classSubjects, cs)
	return nil
}

func (m *Memory) DeleteClassSubject(classID, subjectID, academicYearID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.ClassSubject, 0, len(m.classSubjects))
	for _, e := range m.classSubjects {
		if e.ClassID == classID && e.SubjectID == subjectID && e.AcademicYearID == academicYearID {
			continue
		}
		out = append(out, e)
	}
	m.classSubjects = out
	return nil
}

func cloneDepartment(d domain.Department) domain.Department {
	d.SubjectIDs = slices.Clone(d.SubjectIDs)
	return d
}

func (m *Memory) Departments() []domain.Department {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.Department, 0, len(m.departments))
	for _, d := range m.departments {
		out = append(out, cloneDepartment(d))
	}
	return out
}

func (m *Memory) DepartmentByID(id string) (domain.Department, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, d := range m.departments {
		if d.ID == id {
			return cloneDepartment(d), true
		}
	}
	return domain.Department{}, false
}

func (m *Memory) SaveDepartment(d domain.Department) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.departments = upsert(m.departments, d.ID, cloneDepartment(d))
	return nil
}

func (m *Memory) DeleteDepartment(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.Department, 0, len(m.departments))
	for _, d := range m.departments {
		if d.ID != id {
			out = append(out, d)
		}
	}
	m.departments = out
	return nil
}

func (m *Memory) StaffAssignments() []domain.StaffAssignment {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.staffAssignments)
}

func (m *Memory) StaffAssignmentByID(id string) (domain.StaffAssignment, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, a := range m.staffAssignments {
		if a.ID == id {
			return a, true
		}
	}
	return domain.StaffAssignment{}, false
}

func (m *Memory) StaffAssignmentsForUser(userID string) []domain.StaffAssignment {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []domain.StaffAssignment
	for _, a := range m.staffAssignments {
		if a.UserID == userID {
			out = append(out, a)
		}
	}
	return out
}

func (m *Memory) SaveStaffAssignment(a domain.StaffAssignment) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.staffAssignments = upsert(m.staffAssignments, a.ID, a)
	return nil
}

func (m *Memory) DeleteStaffAssignment(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.StaffAssignment, 0, len(m.staffAssignments))
	for _, a := range m.staffAssignments {
		if a.ID != id {
			out = append(out, a)
		}
	}
	m.staffAssignments = out
	return nil
}

func (m *Memory) GuardianLinkRequests() []domain.GuardianLinkRequest {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.guardianLinks)
}

func (m *Memory) GuardianLinkRequestByID(id string) (domain.GuardianLinkRequest, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, r := range m.guardianLinks {
		if r.ID == id {
			return r, true
		}
	}
	return domain.GuardianLinkRequest{}, false
}

func (m *Memory) SaveGuardianLinkRequest(r domain.GuardianLinkRequest) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.guardianLinks = upsert(m.guardianLinks, r.ID, r)
	return nil
}

func (m *Memory) Classes() []domain.ClassRoom {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.classes)
}

func (m *Memory) ClassByID(id string) (domain.ClassRoom, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, c := range m.classes {
		if c.ID == id {
			return c, true
		}
	}
	return domain.ClassRoom{}, false
}

func (m *Memory) SaveClass(c domain.ClassRoom) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.classes = upsert(m.classes, c.ID, c)

	return nil
}

func (m *Memory) Students() []domain.Student {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.students)
}

func (m *Memory) StudentByID(id string) (domain.Student, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, s := range m.students {
		if s.ID == id {
			return s, true
		}
	}
	return domain.Student{}, false
}

func (m *Memory) StudentsByParentUser(id string) []domain.Student {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []domain.Student
	for _, s := range m.students {
		if s.ParentUserID == id {
			out = append(out, s)
		}
	}
	return out
}

func (m *Memory) SaveStudent(s domain.Student) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.students = upsert(m.students, s.ID, s)

	return nil
}

func (m *Memory) Attendance() []domain.AttendanceRecord {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.attendance)
}

func (m *Memory) AttendanceForClassDate(classID, date string) []domain.AttendanceRecord {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []domain.AttendanceRecord
	for _, r := range m.attendance {
		if r.ClassID == classID && r.Date == date {
			out = append(out, r)
		}
	}
	return out
}

// SaveAttendance merges records into the log, mirroring the Postgres bootstrap
// path: a student/day that already has a record is left alone and nothing is
// deleted, so re-running the seed is idempotent instead of replacing (and so
// wiping) every attendance record the store holds.
func (m *Memory) SaveAttendance(records []domain.AttendanceRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	type dayKey struct{ student, date string }
	present := make(map[dayKey]bool, len(m.attendance))
	for _, r := range m.attendance {
		present[dayKey{r.StudentID, r.Date}] = true
	}
	for _, r := range records {
		k := dayKey{r.StudentID, r.Date}
		if present[k] {
			continue
		}
		present[k] = true
		m.attendance = append(m.attendance, r)
	}

	return nil
}

func (m *Memory) SaveDay(classID, date string, records []domain.AttendanceRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.AttendanceRecord, 0, len(m.attendance))
	for _, r := range m.attendance {
		if !(r.ClassID == classID && r.Date == date) {
			out = append(out, r)
		}
	}
	out = append(out, records...)
	m.attendance = out

	return nil
}

func (m *Memory) GateEvents() []domain.GateEvent {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.gate)
}

func (m *Memory) GateForStudent(id string) []domain.GateEvent {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []domain.GateEvent
	for _, e := range m.gate {
		if e.StudentID == id {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[j].Date+out[j].Time < out[i].Date+out[i].Time })
	return out
}

// AddGateEvent appends an event unless one with that id already exists,
// mirroring Postgres' `ON CONFLICT (id) DO NOTHING`. The gate device records
// offline and pushes later, so a replayed push must not produce a second
// record — and the dev store has to behave as the production one does or the
// difference only shows up after deployment.
func (m *Memory) AddGateEvent(e domain.GateEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, g := range m.gate {
		if g.ID == e.ID {
			return nil
		}
	}
	m.gate = append(m.gate, e)

	return nil
}

func (m *Memory) Questions() []domain.Question {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.questions)
}

func (m *Memory) QuestionByID(id string) (domain.Question, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, q := range m.questions {
		if q.ID == id {
			return q, true
		}
	}
	return domain.Question{}, false
}

func (m *Memory) SaveQuestion(q domain.Question) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.questions = upsert(m.questions, q.ID, q)

	return nil
}

func (m *Memory) DeleteQuestion(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.questions = deleteByID(m.questions, id)

	return nil
}

func (m *Memory) AIRequests() []domain.GenRequest {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.aiRequests)
}

func (m *Memory) AIRequestByID(id string) (domain.GenRequest, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, r := range m.aiRequests {
		if r.ID == id {
			return r, true
		}
	}
	return domain.GenRequest{}, false
}

func (m *Memory) SaveAIRequest(r domain.GenRequest) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.aiRequests = upsert(m.aiRequests, r.ID, r)

	return nil
}

func (m *Memory) Assessments() []domain.Assessment {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.assessments)
}

func (m *Memory) AssessmentByID(id string) (domain.Assessment, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, a := range m.assessments {
		if a.ID == id {
			return a, true
		}
	}
	return domain.Assessment{}, false
}

func (m *Memory) SaveAssessment(a domain.Assessment) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.assessments = upsert(m.assessments, a.ID, a)

	return nil
}

// SaveAssessmentWithMarks applies exactly the writes a successful bulk row
// needs, under one lock: the assessment plus one submission per pupil. A
// failure to apply any row leaves the store untouched, matching the Postgres
// transaction the same call opens.
func (m *Memory) SaveAssessmentWithMarks(a domain.Assessment, subs []domain.Submission) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	assessments := upsert(m.assessments, a.ID, a)
	submissions := m.submissions
	for _, s := range subs {
		if s.MarkingSchemeID == "" {
			for _, prev := range submissions {
				if prev.AssessmentID == s.AssessmentID && prev.StudentID == s.StudentID {
					s.MarkingSchemeID, s.MarkingSchemeVersion = prev.MarkingSchemeID, prev.MarkingSchemeVersion
				}
			}
		}
		submissions = removeMatch(submissions, s.AssessmentID, s.StudentID)
		submissions = append(submissions, s)
	}
	m.assessments = assessments
	m.submissions = submissions
	return nil
}

func (m *Memory) Submissions() []domain.Submission {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.submissions)
}

func (m *Memory) SubmissionFor(assessmentID, studentID string) (domain.Submission, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, s := range m.submissions {
		if s.AssessmentID == assessmentID && s.StudentID == studentID {
			return s, true
		}
	}
	return domain.Submission{}, false
}

func (m *Memory) SaveSubmission(s domain.Submission) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	// Same rule as Postgres: a save naming no scheme keeps the link it had,
	// so resubmitting cannot hide marked work from scheme versioning.
	if s.MarkingSchemeID == "" {
		for _, prev := range m.submissions {
			if prev.AssessmentID == s.AssessmentID && prev.StudentID == s.StudentID {
				s.MarkingSchemeID, s.MarkingSchemeVersion = prev.MarkingSchemeID, prev.MarkingSchemeVersion
			}
		}
	}
	m.submissions = removeMatch(m.submissions, s.AssessmentID, s.StudentID)
	m.submissions = append(m.submissions, s)

	return nil
}

func (m *Memory) Interventions() []domain.Intervention {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.interventions)
}

func (m *Memory) InterventionByID(id string) (domain.Intervention, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, i := range m.interventions {
		if i.ID == id {
			return i, true
		}
	}
	return domain.Intervention{}, false
}

func (m *Memory) InterventionsForStudent(id string) []domain.Intervention {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []domain.Intervention
	for _, i := range m.interventions {
		if i.StudentID == id {
			out = append(out, i)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[b].CreatedDate < out[a].CreatedDate })
	return out
}

func (m *Memory) SaveIntervention(i domain.Intervention) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.interventions = upsert(m.interventions, i.ID, i)

	return nil
}

func (m *Memory) Messages() []domain.Message {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.messages)
}

func (m *Memory) SaveMessage(msg domain.Message) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.messages = append(m.messages, msg)

	return nil
}

func (m *Memory) Announcements() []domain.Announcement {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.announcements)
}

func (m *Memory) AddAnnouncement(a domain.Announcement) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.announcements = append([]domain.Announcement{a}, m.announcements...)

	return nil
}

func (m *Memory) DeleteClass(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := m.classes[:0:0]
	for _, c := range m.classes {
		if c.ID != id {
			out = append(out, c)
		}
	}
	m.classes = out

	return nil
}

func (m *Memory) DeleteAnnouncement(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := m.announcements[:0:0]
	for _, a := range m.announcements {
		if a.ID != id {
			out = append(out, a)
		}
	}
	m.announcements = out

	return nil
}

func (m *Memory) Notifications() []domain.Notification {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.notifications)
}

func (m *Memory) SetNotificationRead(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.notifications {
		if m.notifications[i].ID == id {
			m.notifications[i].Read = true
			return nil
		}
	}

	return nil
}

func (m *Memory) MarkNotificationReadBy(id, userID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.notifReads == nil {
		m.notifReads = map[string]map[string]bool{}
	}
	if m.notifReads[userID] == nil {
		m.notifReads[userID] = map[string]bool{}
	}
	m.notifReads[userID][id] = true

	return nil
}

func (m *Memory) NotificationReadsBy(userID string) map[string]bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := map[string]bool{}
	for id := range m.notifReads[userID] {
		out[id] = true
	}
	return out
}

func (m *Memory) SetMessageReceipt(id, deliveredAt, readAt string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.Message, len(m.messages))
	copy(out, m.messages)
	for i := range out {
		if out[i].ID != id {
			continue
		}
		if deliveredAt != "" && out[i].DeliveredAt == "" {
			out[i].DeliveredAt = deliveredAt
		}
		if readAt != "" && out[i].ReadAt == "" {
			out[i].ReadAt = readAt
			out[i].Read = true
		}
	}
	m.messages = out

	return nil
}

func (m *Memory) Records(kind string) []domain.Record {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]domain.Record(nil), m.records[kind]...)
}

func (m *Memory) RecordByID(kind, id string) (domain.Record, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, r := range m.records[kind] {
		if r.ID == id {
			return r, true
		}
	}
	return domain.Record{}, false
}

func (m *Memory) SaveRecord(r domain.Record) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.records == nil {
		m.records = map[string][]domain.Record{}
	}
	list := m.records[r.Kind]
	out := make([]domain.Record, 0, len(list)+1)
	added := false
	for _, e := range list {
		if e.ID == r.ID {
			out = append(out, r)
			added = true
		} else {
			out = append(out, e)
		}
	}
	if !added {
		out = append(out, r)
	}
	m.records[r.Kind] = out

	return nil
}

func (m *Memory) DeleteRecord(kind, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.Record
	for _, e := range m.records[kind] {
		if e.ID != id {
			out = append(out, e)
		}
	}
	m.records[kind] = out
	if kind == domain.RecordScans {
		delete(m.scanImages, id)
	}

	return nil
}

func (m *Memory) SaveScanImage(id, contentType string, data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.scanImages == nil {
		m.scanImages = map[string]scanImage{}
	}
	m.scanImages[id] = scanImage{contentType, append([]byte(nil), data...)}

	return nil
}

func (m *Memory) ScanImage(id string) (string, []byte, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	img, ok := m.scanImages[id]
	return img.contentType, img.data, ok
}

func (m *Memory) AddNotification(n domain.Notification) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.notifications = append([]domain.Notification{n}, m.notifications...)
}

func (m *Memory) Assignments() []domain.Assignment {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.assignments)
}

func (m *Memory) AssignmentByID(id string) (domain.Assignment, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, a := range m.assignments {
		if a.ID == id {
			return a, true
		}
	}
	return domain.Assignment{}, false
}

func (m *Memory) SaveAssignment(a domain.Assignment) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.assignments = upsert(m.assignments, a.ID, a)

	return nil
}

func (m *Memory) DeleteAssignment(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := m.assignments[:0:0]
	for _, a := range m.assignments {
		if a.ID != id {
			out = append(out, a)
		}
	}
	m.assignments = out

	return nil
}

// todayString is the 'yyyy-MM-dd' the derived invoice status is judged
// against — the same zero-padded ISO format the client compares against.
func todayString() string { return time.Now().Format("2006-01-02") }

func (m *Memory) FeeTypes() []domain.FeeType {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.feeTypes)
}

func (m *Memory) FeeTypeByID(id string) (domain.FeeType, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, f := range m.feeTypes {
		if f.ID == id {
			return f, true
		}
	}
	return domain.FeeType{}, false
}

func (m *Memory) SaveFeeType(f domain.FeeType) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.feeTypes = upsert(m.feeTypes, f.ID, f)
	return nil
}

func (m *Memory) DeleteFeeType(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := m.feeTypes[:0]
	for _, f := range m.feeTypes {
		if f.ID != id {
			kept = append(kept, f)
		}
	}
	m.feeTypes = kept
	return nil
}

func (m *Memory) FeeStructures() []domain.FeeStructure {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.feeStructures)
}

func (m *Memory) FeeStructureByID(id string) (domain.FeeStructure, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, f := range m.feeStructures {
		if f.ID == id {
			return f, true
		}
	}
	return domain.FeeStructure{}, false
}

func (m *Memory) SaveFeeStructure(f domain.FeeStructure) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.feeStructures = upsert(m.feeStructures, f.ID, f)
	return nil
}

func (m *Memory) DeleteFeeStructure(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := m.feeStructures[:0]
	for _, f := range m.feeStructures {
		if f.ID != id {
			kept = append(kept, f)
		}
	}
	m.feeStructures = kept
	return nil
}

// --- Canteen (parity Phase 6a) --------------------------------------------

func (m *Memory) CanteenAccounts() []domain.CanteenAccount {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.canteenAccounts)
}

func (m *Memory) CanteenAccountByID(id string) (domain.CanteenAccount, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, a := range m.canteenAccounts {
		if a.ID == id {
			return a, true
		}
	}
	return domain.CanteenAccount{}, false
}

func (m *Memory) CanteenAccountFor(studentID, term string) (domain.CanteenAccount, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, a := range m.canteenAccounts {
		if a.StudentID == studentID && a.Term == term {
			return a, true
		}
	}
	return domain.CanteenAccount{}, false
}

func (m *Memory) SaveCanteenAccount(a domain.CanteenAccount) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.canteenAccounts = upsert(m.canteenAccounts, a.ID, a)
	return nil
}

func (m *Memory) CanteenTransactions() []domain.CanteenTransaction {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.canteenTxns)
}

func (m *Memory) CanteenTransactionsForAccount(accountID string) []domain.CanteenTransaction {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.CanteenTransaction, 0)
	for _, t := range m.canteenTxns {
		if t.AccountID == accountID {
			out = append(out, t)
		}
	}
	return out
}

// SaveCanteenTransaction is idempotent on the client-chosen id: the ledger is
// append-only and a replayed top-up must not charge the family twice.
func (m *Memory) SaveCanteenTransaction(t domain.CanteenTransaction) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.canteenTxns {
		if existing.ID == t.ID {
			return nil
		}
	}
	m.canteenTxns = append(m.canteenTxns, t)
	return nil
}

func (m *Memory) CanteenTermFees() []domain.CanteenTermFee {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.canteenTermFees)
}

func (m *Memory) CanteenTermFeeByID(id string) (domain.CanteenTermFee, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, f := range m.canteenTermFees {
		if f.ID == id {
			return f, true
		}
	}
	return domain.CanteenTermFee{}, false
}

func (m *Memory) CanteenTermFeeFor(classID, term string) (domain.CanteenTermFee, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, f := range m.canteenTermFees {
		if f.Applies(classID) && f.Term == term {
			return f, true
		}
	}
	return domain.CanteenTermFee{}, false
}

func (m *Memory) SaveCanteenTermFee(f domain.CanteenTermFee) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	// One fee per class + term: a second save updates the first rather than
	// leaving two competing charges for the same purse.
	for i, existing := range m.canteenTermFees {
		if existing.ClassID == f.ClassID && existing.Term == f.Term {
			f.ID = existing.ID
			m.canteenTermFees[i] = f
			return nil
		}
	}
	m.canteenTermFees = upsert(m.canteenTermFees, f.ID, f)
	return nil
}

func (m *Memory) DeleteCanteenTermFee(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := m.canteenTermFees[:0]
	for _, f := range m.canteenTermFees {
		if f.ID != id {
			kept = append(kept, f)
		}
	}
	m.canteenTermFees = kept
	return nil
}

// --- Inventory (parity Phase 6b) ------------------------------------------

func (m *Memory) InventoryCategories() []domain.InventoryCategory {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.inventoryCats)
}

func (m *Memory) InventoryCategoryByID(id string) (domain.InventoryCategory, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, c := range m.inventoryCats {
		if c.ID == id {
			return c, true
		}
	}
	return domain.InventoryCategory{}, false
}

func (m *Memory) SaveInventoryCategory(c domain.InventoryCategory) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inventoryCats = upsert(m.inventoryCats, c.ID, c)
	return nil
}

func (m *Memory) DeleteInventoryCategory(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := m.inventoryCats[:0]
	for _, c := range m.inventoryCats {
		if c.ID != id {
			kept = append(kept, c)
		}
	}
	m.inventoryCats = kept
	return nil
}

func (m *Memory) InventoryProducts() []domain.InventoryProduct {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.inventoryProducts)
}

func (m *Memory) InventoryProductByID(id string) (domain.InventoryProduct, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, p := range m.inventoryProducts {
		if p.ID == id {
			return p, true
		}
	}
	return domain.InventoryProduct{}, false
}

func (m *Memory) SaveInventoryProduct(p domain.InventoryProduct) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inventoryProducts = upsert(m.inventoryProducts, p.ID, p)
	return nil
}

func (m *Memory) DeleteInventoryProduct(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := m.inventoryProducts[:0]
	for _, p := range m.inventoryProducts {
		if p.ID != id {
			kept = append(kept, p)
		}
	}
	m.inventoryProducts = kept
	return nil
}

func (m *Memory) InventoryBatches() []domain.InventoryBatch {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.inventoryBatches)
}

func (m *Memory) InventoryBatchByID(id string) (domain.InventoryBatch, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, b := range m.inventoryBatches {
		if b.ID == id {
			return b, true
		}
	}
	return domain.InventoryBatch{}, false
}

// SaveInventoryBatch appends a new batch and its opening receipt as one write:
// a batch never exists without the stock it received.
func (m *Memory) SaveInventoryBatch(b domain.InventoryBatch, opening domain.InventoryMovement) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.inventoryBatches {
		if existing.ID == b.ID {
			return nil
		}
	}
	if opening.Direction != domain.InventoryDirectionIn {
		opening.Direction = domain.InventoryDirectionIn
	}
	if opening.Reason == "" {
		opening.Reason = domain.InventoryReasonReceipt
	}
	opening.BatchID = b.ID
	opening.ProductID = b.ProductID
	m.inventoryBatches = append(m.inventoryBatches, b)
	m.inventoryMoves = append(m.inventoryMoves, opening)
	return nil
}

func (m *Memory) InventoryMovements() []domain.InventoryMovement {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.inventoryMoves)
}

func (m *Memory) InventoryMovementsForProduct(productID string) []domain.InventoryMovement {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.InventoryMovement, 0)
	for _, mv := range m.inventoryMoves {
		if mv.ProductID == productID {
			out = append(out, mv)
		}
	}
	return out
}

func (m *Memory) InventoryMovementsForBatch(batchID string) []domain.InventoryMovement {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.InventoryMovement, 0)
	for _, mv := range m.inventoryMoves {
		if mv.BatchID == batchID {
			out = append(out, mv)
		}
	}
	return out
}

// SaveInventoryMovement appends one movement. An id already present is a
// no-op (a retried receipt cannot double the stock), and a movement that would
// take stock below zero is refused.
func (m *Memory) SaveInventoryMovement(mv domain.InventoryMovement) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.appendInventoryMovementLocked(mv)
}

func (m *Memory) appendInventoryMovementLocked(mv domain.InventoryMovement) error {
	for _, existing := range m.inventoryMoves {
		if existing.ID == mv.ID {
			return nil
		}
	}
	if mv.Direction == domain.InventoryDirectionOut {
		if stock := inventoryStock(m.inventoryMoves, mv.ProductID, ""); stock < mv.Quantity {
			return ErrInsufficientStock
		}
		if mv.BatchID != "" {
			for _, b := range m.inventoryBatches {
				if b.ID == mv.BatchID && b.ProductID != mv.ProductID {
					return ErrInventoryBatchProduct
				}
			}
			if stock := inventoryStock(m.inventoryMoves, mv.ProductID, mv.BatchID); stock < mv.Quantity {
				return ErrInsufficientStock
			}
		}
	}
	m.inventoryMoves = append(m.inventoryMoves, mv)
	return nil
}

func (m *Memory) InventoryGroups() []domain.InventoryGroup {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.inventoryGroups)
}

func (m *Memory) InventoryGroupByID(id string) (domain.InventoryGroup, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, g := range m.inventoryGroups {
		if g.ID == id {
			return g, true
		}
	}
	return domain.InventoryGroup{}, false
}

func (m *Memory) SaveInventoryGroup(g domain.InventoryGroup) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inventoryGroups = upsert(m.inventoryGroups, g.ID, g)
	return nil
}

func (m *Memory) DeleteInventoryGroup(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := m.inventoryGroups[:0]
	for _, g := range m.inventoryGroups {
		if g.ID != id {
			kept = append(kept, g)
		}
	}
	m.inventoryGroups = kept
	return nil
}

func (m *Memory) InventoryDiscounts() []domain.InventoryDiscount {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.inventoryDiscounts)
}

func (m *Memory) InventoryDiscountByID(id string) (domain.InventoryDiscount, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, d := range m.inventoryDiscounts {
		if d.ID == id {
			return d, true
		}
	}
	return domain.InventoryDiscount{}, false
}

func (m *Memory) SaveInventoryDiscount(d domain.InventoryDiscount) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inventoryDiscounts = upsert(m.inventoryDiscounts, d.ID, d)
	return nil
}

func (m *Memory) DeleteInventoryDiscount(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := m.inventoryDiscounts[:0]
	for _, d := range m.inventoryDiscounts {
		if d.ID != id {
			kept = append(kept, d)
		}
	}
	m.inventoryDiscounts = kept
	return nil
}

func (m *Memory) InventorySales() []domain.InventorySale {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.inventorySales)
}

func (m *Memory) InventorySaleByID(id string) (domain.InventorySale, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, s := range m.inventorySales {
		if s.ID == id {
			return s, true
		}
	}
	return domain.InventorySale{}, false
}

// SaveInventorySale writes the sale and its stock-out rows under one lock. A
// replayed id returns the existing sale without touching stock; a row that
// would oversell rolls the whole sale back.
func (m *Memory) SaveInventorySale(s domain.InventorySale, movements []domain.InventoryMovement) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.inventorySales {
		if existing.ID == s.ID {
			return nil
		}
	}
	// Stage on a copy so a failed line cannot leave a partial sale.
	staged := slices.Clone(m.inventoryMoves)
	for _, mv := range movements {
		for _, existing := range staged {
			if existing.ID == mv.ID {
				return ErrInventoryMovementExists
			}
		}
		if mv.Direction == domain.InventoryDirectionOut {
			if stock := inventoryStock(staged, mv.ProductID, ""); stock < mv.Quantity {
				return ErrInsufficientStock
			}
			if mv.BatchID != "" {
				if stock := inventoryStock(staged, mv.ProductID, mv.BatchID); stock < mv.Quantity {
					return ErrInsufficientStock
				}
			}
		}
		staged = append(staged, mv)
	}
	m.inventoryMoves = staged
	m.inventorySales = append(m.inventorySales, s)
	return nil
}

func inventoryStock(moves []domain.InventoryMovement, productID, batchID string) int {
	total := 0
	for _, mv := range moves {
		if mv.ProductID != productID {
			continue
		}
		if batchID != "" && mv.BatchID != batchID {
			continue
		}
		total += mv.Signed()
	}
	return total
}

// --- Retail POS (parity Phase 6c) -----------------------------------------

func (m *Memory) RetailDiscounts() []domain.RetailDiscount {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.retailDiscounts)
}

func (m *Memory) RetailDiscountByID(id string) (domain.RetailDiscount, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, d := range m.retailDiscounts {
		if d.ID == id {
			return d, true
		}
	}
	return domain.RetailDiscount{}, false
}

func (m *Memory) SaveRetailDiscount(d domain.RetailDiscount) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.retailDiscounts = upsert(m.retailDiscounts, d.ID, d)
	return nil
}

func (m *Memory) DeleteRetailDiscount(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := m.retailDiscounts[:0]
	for _, d := range m.retailDiscounts {
		if d.ID != id {
			kept = append(kept, d)
		}
	}
	m.retailDiscounts = kept
	return nil
}

func (m *Memory) RetailSales() []domain.RetailSale {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.retailSales)
}

func (m *Memory) RetailSaleByID(id string) (domain.RetailSale, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, s := range m.retailSales {
		if s.ID == id {
			return s, true
		}
	}
	return domain.RetailSale{}, false
}

func (m *Memory) RetailTillMovements() []domain.RetailTillMovement {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.retailTill)
}

// SaveRetailSale writes the sale, its stock-out rows and its till movement
// under one lock. A replayed id returns the existing sale without touching
// stock or money; a row that would oversell rolls the whole sale back, so a
// failed sale never leaves the drawer ahead of the shelf.
func (m *Memory) SaveRetailSale(s domain.RetailSale, stock []domain.InventoryMovement, till domain.RetailTillMovement) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.retailSales {
		if existing.ID == s.ID {
			return nil
		}
	}
	for _, existing := range m.retailTill {
		if existing.ID == till.ID {
			return ErrRetailTillExists
		}
	}
	// Stage on copies so a failed line cannot leave a partial sale or a
	// phantom till entry.
	stagedMoves := slices.Clone(m.inventoryMoves)
	stagedTill := slices.Clone(m.retailTill)
	for _, mv := range stock {
		for _, existing := range stagedMoves {
			if existing.ID == mv.ID {
				return ErrInventoryMovementExists
			}
		}
		if mv.Direction == domain.InventoryDirectionOut {
			if stock := inventoryStock(stagedMoves, mv.ProductID, ""); stock < mv.Quantity {
				return ErrInsufficientStock
			}
			if mv.BatchID != "" {
				if stock := inventoryStock(stagedMoves, mv.ProductID, mv.BatchID); stock < mv.Quantity {
					return ErrInsufficientStock
				}
			}
		}
		stagedMoves = append(stagedMoves, mv)
	}
	m.inventoryMoves = stagedMoves
	m.retailTill = append(stagedTill, till)
	m.retailSales = append(m.retailSales, s)
	return nil
}

// --- OMR bubble sheets (parity Phase 6d) -----------------------------------

func (m *Memory) OmrTemplates() []domain.OmrTemplate {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.omrTemplates)
}

func (m *Memory) OmrTemplateByID(id string) (domain.OmrTemplate, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, t := range m.omrTemplates {
		if t.ID == id {
			return t, true
		}
	}
	return domain.OmrTemplate{}, false
}

func (m *Memory) SaveOmrTemplate(t domain.OmrTemplate) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.omrTemplates = upsert(m.omrTemplates, t.ID, t)
	return nil
}

func (m *Memory) OmrAssessments() []domain.OmrAssessment {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := slices.Clone(m.omrAssessments)
	// Newest first, matching the Postgres ordering.
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt > out[j].CreatedAt
		}
		return out[i].ID > out[j].ID
	})
	return out
}

func (m *Memory) OmrAssessmentByID(id string) (domain.OmrAssessment, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, a := range m.omrAssessments {
		if a.ID == id {
			return a, true
		}
	}
	return domain.OmrAssessment{}, false
}

func (m *Memory) SaveOmrAssessment(a domain.OmrAssessment) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.omrAssessments = upsert(m.omrAssessments, a.ID, a)
	return nil
}

// DeleteOmrAssessment removes the paper and everything that only exists to
// mark it: its key, its scanned jobs and its recorded scores.
func (m *Memory) DeleteOmrAssessment(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	keepAssessments := m.omrAssessments[:0]
	for _, a := range m.omrAssessments {
		if a.ID != id {
			keepAssessments = append(keepAssessments, a)
		}
	}
	m.omrAssessments = keepAssessments
	keepKeys := m.omrKeys[:0]
	for _, k := range m.omrKeys {
		if k.AssessmentID != id {
			keepKeys = append(keepKeys, k)
		}
	}
	m.omrKeys = keepKeys
	keepJobs := m.omrJobs[:0]
	for _, j := range m.omrJobs {
		if j.AssessmentID != id {
			keepJobs = append(keepJobs, j)
		}
	}
	m.omrJobs = keepJobs
	keepScores := m.omrScores[:0]
	for _, s := range m.omrScores {
		if s.AssessmentID != id {
			keepScores = append(keepScores, s)
		}
	}
	m.omrScores = keepScores
	return nil
}

func (m *Memory) OmrAnswerKeys() []domain.OmrAnswerKey {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.omrKeys)
}

func (m *Memory) OmrAnswerKeyByID(id string) (domain.OmrAnswerKey, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, k := range m.omrKeys {
		if k.ID == id {
			return k, true
		}
	}
	return domain.OmrAnswerKey{}, false
}

func (m *Memory) OmrAnswerKeyForAssessment(assessmentID string) (domain.OmrAnswerKey, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, k := range m.omrKeys {
		if k.AssessmentID == assessmentID {
			return k, true
		}
	}
	return domain.OmrAnswerKey{}, false
}

func (m *Memory) SaveOmrAnswerKey(k domain.OmrAnswerKey) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.omrKeys = upsert(m.omrKeys, k.ID, k)
	return nil
}

func (m *Memory) DeleteOmrAnswerKey(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := m.omrKeys[:0]
	for _, k := range m.omrKeys {
		if k.ID != id {
			kept = append(kept, k)
		}
	}
	m.omrKeys = kept
	return nil
}

func (m *Memory) OmrJobs() []domain.OmrJob {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := slices.Clone(m.omrJobs)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].At != out[j].At {
			return out[i].At > out[j].At
		}
		return out[i].ID > out[j].ID
	})
	return out
}

func (m *Memory) OmrJobByID(id string) (domain.OmrJob, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, j := range m.omrJobs {
		if j.ID == id {
			return j, true
		}
	}
	return domain.OmrJob{}, false
}

func (m *Memory) OmrJobsForAssessment(assessmentID string) []domain.OmrJob {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.OmrJob, 0)
	for _, j := range m.omrJobs {
		if j.AssessmentID == assessmentID {
			out = append(out, j)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].At != out[j].At {
			return out[i].At > out[j].At
		}
		return out[i].ID > out[j].ID
	})
	return out
}

func (m *Memory) SaveOmrJob(j domain.OmrJob) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.omrJobs = upsert(m.omrJobs, j.ID, j)
	return nil
}

func (m *Memory) OmrScores() []domain.OmrScore {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.omrScores)
}

func (m *Memory) OmrScoresForAssessment(assessmentID string) []domain.OmrScore {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.OmrScore, 0)
	for _, s := range m.omrScores {
		if s.AssessmentID == assessmentID {
			out = append(out, s)
		}
	}
	return out
}

// SaveOmrScore keeps one current mark per pupil per assessment. A re-mark
// replaces the row rather than adding a second "latest" answer; the audit chain
// records what changed.
func (m *Memory) SaveOmrScore(s domain.OmrScore) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, existing := range m.omrScores {
		if existing.AssessmentID == s.AssessmentID && existing.StudentID == s.StudentID {
			if s.ID == "" {
				s.ID = existing.ID
			}
			m.omrScores[i] = s
			return nil
		}
	}
	m.omrScores = append(m.omrScores, s)
	return nil
}

// --- Compliance reports (parity Phase 6e) ----------------------------------

func (m *Memory) ComplianceReports() []domain.ComplianceReport {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := slices.Clone(m.complianceReports)
	// Newest first, matching the Postgres ordering.
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].GeneratedAt != out[j].GeneratedAt {
			return out[i].GeneratedAt > out[j].GeneratedAt
		}
		return out[i].ID > out[j].ID
	})
	return out
}

func (m *Memory) ComplianceReportByID(id string) (domain.ComplianceReport, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, r := range m.complianceReports {
		if r.ID == id {
			return r, true
		}
	}
	return domain.ComplianceReport{}, false
}

func (m *Memory) SaveComplianceReport(r domain.ComplianceReport) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.complianceReports = upsert(m.complianceReports, r.ID, r)
	return nil
}

// --- Records, report cards & transcripts (parity Phase 3) -----------------

func (m *Memory) Transcripts() []domain.Transcript {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.Transcript, len(m.transcripts))
	copy(out, m.transcripts)
	// Newest first, matching the Postgres ordering.
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].GeneratedAt > out[j].GeneratedAt
	})
	return out
}

func (m *Memory) TranscriptByID(id string) (domain.Transcript, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, t := range m.transcripts {
		if t.ID == id {
			return t, true
		}
	}
	return domain.Transcript{}, false
}

func (m *Memory) SaveTranscript(t domain.Transcript) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.transcripts = upsert(m.transcripts, t.ID, t)
	return nil
}

func (m *Memory) TranscriptBatches() []domain.TranscriptBatch {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.TranscriptBatch, len(m.transcriptBatches))
	copy(out, m.transcriptBatches)
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].CreatedAt > out[j].CreatedAt
	})
	return out
}

func (m *Memory) TranscriptBatchByID(id string) (domain.TranscriptBatch, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, b := range m.transcriptBatches {
		if b.ID == id {
			return b, true
		}
	}
	return domain.TranscriptBatch{}, false
}

func (m *Memory) SaveTranscriptBatch(b domain.TranscriptBatch) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.transcriptBatches = upsert(m.transcriptBatches, b.ID, b)
	return nil
}

func (m *Memory) PublishedReportCards() []domain.PublishedReportCard {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.PublishedReportCard, len(m.reportCards))
	copy(out, m.reportCards)
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].PublishedAt > out[j].PublishedAt
	})
	return out
}

func (m *Memory) PublishedReportCardByID(id string) (domain.PublishedReportCard, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, r := range m.reportCards {
		if r.ID == id {
			return r, true
		}
	}
	return domain.PublishedReportCard{}, false
}

func (m *Memory) SavePublishedReportCard(r domain.PublishedReportCard) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reportCards = upsert(m.reportCards, r.ID, r)
	return nil
}

func (m *Memory) ReportCardTemplates() []domain.ReportCardTemplate {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.ReportCardTemplate, len(m.cardTemplates))
	copy(out, m.cardTemplates)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Active != out[j].Active {
			return out[i].Active
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func (m *Memory) ReportCardTemplateByID(id string) (domain.ReportCardTemplate, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, t := range m.cardTemplates {
		if t.ID == id {
			return t, true
		}
	}
	return domain.ReportCardTemplate{}, false
}

func (m *Memory) SaveReportCardTemplate(t domain.ReportCardTemplate) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cardTemplates = upsert(m.cardTemplates, t.ID, t)
	return nil
}

func (m *Memory) DeleteReportCardTemplate(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := m.cardTemplates[:0]
	for _, t := range m.cardTemplates {
		if t.ID != id {
			kept = append(kept, t)
		}
	}
	m.cardTemplates = kept
	return nil
}

func (m *Memory) ReportCardRemarks() []domain.ReportCardRemark {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.ReportCardRemark, len(m.cardRemarks))
	copy(out, m.cardRemarks)
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].CreatedAt > out[j].CreatedAt
	})
	return out
}

func (m *Memory) ReportCardRemarkByID(id string) (domain.ReportCardRemark, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, r := range m.cardRemarks {
		if r.ID == id {
			return r, true
		}
	}
	return domain.ReportCardRemark{}, false
}

func (m *Memory) SaveReportCardRemark(r domain.ReportCardRemark) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cardRemarks = upsert(m.cardRemarks, r.ID, r)
	return nil
}

func (m *Memory) DeleteReportCardRemark(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := m.cardRemarks[:0]
	for _, r := range m.cardRemarks {
		if r.ID != id {
			kept = append(kept, r)
		}
	}
	m.cardRemarks = kept
	return nil
}

// --- Analytics (parity Phase 4) -------------------------------------------

func (m *Memory) ScoringProfiles() []domain.ScoringProfile {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.ScoringProfile, len(m.scoringProfiles))
	copy(out, m.scoringProfiles)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Active != out[j].Active {
			return out[i].Active
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func (m *Memory) ScoringProfileByID(id string) (domain.ScoringProfile, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, p := range m.scoringProfiles {
		if p.ID == id {
			return p, true
		}
	}
	return domain.ScoringProfile{}, false
}

func (m *Memory) SaveScoringProfile(p domain.ScoringProfile) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.scoringProfiles = upsert(m.scoringProfiles, p.ID, p)
	return nil
}

func (m *Memory) DeleteScoringProfile(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := m.scoringProfiles[:0]
	for _, p := range m.scoringProfiles {
		if p.ID != id {
			kept = append(kept, p)
		}
	}
	m.scoringProfiles = kept
	// A link to a deleted profile is meaningless; drop it with the profile.
	links := m.scoringLinks[:0]
	for _, l := range m.scoringLinks {
		if l.ProfileID != id {
			links = append(links, l)
		}
	}
	m.scoringLinks = links
	return nil
}

func (m *Memory) ScoringProfileLinks() []domain.ScoringProfileLink {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.ScoringProfileLink, len(m.scoringLinks))
	copy(out, m.scoringLinks)
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (m *Memory) ScoringProfileLinkByID(id string) (domain.ScoringProfileLink, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, l := range m.scoringLinks {
		if l.ID == id {
			return l, true
		}
	}
	return domain.ScoringProfileLink{}, false
}

func (m *Memory) SaveScoringProfileLink(l domain.ScoringProfileLink) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.scoringLinks = upsert(m.scoringLinks, l.ID, l)
	return nil
}

func (m *Memory) DeleteScoringProfileLink(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := m.scoringLinks[:0]
	for _, l := range m.scoringLinks {
		if l.ID != id {
			kept = append(kept, l)
		}
	}
	m.scoringLinks = kept
	return nil
}

// --- Notifications & platform (Phase 5) ---

// PushSubscriptions returns one account's registered web-push endpoints,
// newest first. Another account's rows are never included.
func (m *Memory) PushSubscriptions(ownerID string) []domain.PushSubscription {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.PushSubscription, 0, len(m.pushSubs))
	for _, s := range m.pushSubs {
		if s.OwnerID == ownerID {
			out = append(out, s)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].UpdatedAt != out[j].UpdatedAt {
			return out[i].UpdatedAt > out[j].UpdatedAt
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (m *Memory) PushSubscriptionByID(ownerID, id string) (domain.PushSubscription, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, s := range m.pushSubs {
		if s.ID == id && s.OwnerID == ownerID {
			return s, true
		}
	}
	return domain.PushSubscription{}, false
}

func (m *Memory) SavePushSubscription(s domain.PushSubscription) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pushSubs = upsert(m.pushSubs, s.ID, s)
	return nil
}

// DeletePushSubscription removes one of the caller's own endpoints. A row
// belonging to another account is left untouched.
func (m *Memory) DeletePushSubscription(ownerID, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := make([]domain.PushSubscription, 0, len(m.pushSubs))
	for _, s := range m.pushSubs {
		if s.OwnerID == ownerID && s.ID == id {
			continue
		}
		kept = append(kept, s)
	}
	m.pushSubs = kept
	return nil
}

func (m *Memory) NotificationPreferences(userID string) (domain.NotificationPreferences, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	p, ok := m.notifPrefs[userID]
	return p, ok
}

func (m *Memory) SaveNotificationPreferences(p domain.NotificationPreferences) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.notifPrefs == nil {
		m.notifPrefs = map[string]domain.NotificationPreferences{}
	}
	// Copy the kind map: the caller keeps its own reference and must not be
	// able to mutate what the store later hands back.
	if p.Kinds != nil {
		kinds := make(map[string]bool, len(p.Kinds))
		for k, v := range p.Kinds {
			kinds[k] = v
		}
		p.Kinds = kinds
	}
	m.notifPrefs[p.UserID] = p
	return nil
}

// SMSCreditEntries returns the ledger oldest first, so a running balance can
// be accumulated in one pass.
func (m *Memory) SMSCreditEntries() []domain.SMSCreditEntry {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.SMSCreditEntry, len(m.smsCredits))
	copy(out, m.smsCredits)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].At != out[j].At {
			return out[i].At < out[j].At
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (m *Memory) AddSMSCreditEntry(e domain.SMSCreditEntry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.smsCredits {
		if existing.ID == e.ID {
			return nil // idempotent: the debit is already recorded
		}
	}
	m.smsCredits = append(m.smsCredits, e)
	return nil
}

// Invoices returns every invoice with AmountPaid and Status already derived —
// the memory store mirrors what Postgres does by joining payments, so a test
// written against one store holds for the other.
func (m *Memory) Invoices() []domain.Invoice {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.Invoice, 0, len(m.invoices))
	for _, inv := range m.invoices {
		out = append(out, inv.WithDerived(m.payments, todayString()))
	}
	return out
}

func (m *Memory) InvoiceByID(id string) (domain.Invoice, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, inv := range m.invoices {
		if inv.ID == id {
			return inv.WithDerived(m.payments, todayString()), true
		}
	}
	return domain.Invoice{}, false
}

// SaveInvoice upserts on the client-chosen id: an invoice's terms are edited,
// not minted, so a corrected version replaces the old one (and a replayed
// POST of the same invoice is a no-op).
func (m *Memory) SaveInvoice(inv domain.Invoice) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.invoices = upsert(m.invoices, inv.ID, inv)

	return nil
}

func (m *Memory) Payments() []domain.Payment {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.payments)
}

// SavePayment skips a payment whose id is already recorded, mirroring
// Postgres' `ON CONFLICT (id) DO NOTHING`. The device firm-commits locally and
// replays through the outbox, so a replayed payment is the same collection
// seen twice — recording it again would pay the same money in twice, and the
// dev store must behave as the production one does or the difference only
// shows up after deployment.
func (m *Memory) SavePayment(p domain.Payment) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range m.payments {
		if x.ID == p.ID {
			return nil
		}
	}
	m.payments = append(m.payments, p)

	return nil
}

func (m *Memory) AuditLogs() []domain.AuditEntry {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.audit)
}

func (m *Memory) AddAudit(e domain.AuditEntry) {
	m.mu.Lock()
	defer m.mu.Unlock()
	prev := ""
	if n := len(m.audit); n > 0 {
		prev = m.audit[n-1].Hash
	}
	e.Hash = domain.AuditChainHash(prev, e)
	m.audit = append(m.audit, e)
}

func (m *Memory) SaveRefreshToken(hash, userID string, expiresAt int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.refreshTokens == nil {
		m.refreshTokens = map[string]refreshRecord{}
	}
	m.refreshTokens[hash] = refreshRecord{UserID: userID, ExpiresAt: expiresAt}

	return nil
}

func (m *Memory) RefreshTokenLookup(hash string) (string, int64, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rec, ok := m.refreshTokens[hash]
	return rec.UserID, rec.ExpiresAt, ok
}

func (m *Memory) DeleteRefreshToken(hash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.refreshTokens, hash)

	return nil
}

func (m *Memory) DeleteRefreshTokensForUser(userID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for h, rec := range m.refreshTokens {
		if rec.UserID == userID {
			delete(m.refreshTokens, h)
		}
	}

	return nil
}

// =============================================================================
// Marking Schemes (Memory implementation)
// =============================================================================

func (m *Memory) MarkingSchemes() []domain.MarkingScheme {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]domain.MarkingScheme(nil), m.markingSchemes...)
}

func (m *Memory) MarkingSchemeByID(id string) (domain.MarkingScheme, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, ms := range m.markingSchemes {
		if ms.ID == id {
			return ms, true
		}
	}
	return domain.MarkingScheme{}, false
}

func (m *Memory) MarkingSchemesByAssessment(assessmentID string) []domain.MarkingScheme {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []domain.MarkingScheme
	for _, ms := range m.markingSchemes {
		if ms.AssessmentID == assessmentID {
			out = append(out, ms)
		}
	}
	return out
}

func (m *Memory) MarkingSchemesByAssignment(assignmentID string) []domain.MarkingScheme {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []domain.MarkingScheme
	for _, ms := range m.markingSchemes {
		if ms.AssignmentID == assignmentID {
			out = append(out, ms)
		}
	}
	return out
}

func (m *Memory) SaveMarkingScheme(ms domain.MarkingScheme) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.markingSchemes = upsert(m.markingSchemes, ms.ID, ms)
	return nil
}

func (m *Memory) DeleteMarkingScheme(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.MarkingScheme, 0, len(m.markingSchemes))
	for _, ms := range m.markingSchemes {
		if ms.ID != id {
			out = append(out, ms)
		}
	}
	m.markingSchemes = out
	return nil
}

func (m *Memory) LatestSchemeVersion(assessmentID, assignmentID string) int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	maxV := 0
	for _, ms := range m.markingSchemes {
		if (assessmentID != "" && ms.AssessmentID == assessmentID) ||
			(assignmentID != "" && ms.AssignmentID == assignmentID) {
			if ms.Version > maxV {
				maxV = ms.Version
			}
		}
	}
	return maxV
}

func (m *Memory) SubmissionsByScheme(schemeID string) []domain.Submission {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []domain.Submission
	for _, sub := range m.submissions {
		if sub.MarkingSchemeID == schemeID {
			out = append(out, sub)
		}
	}
	return out
}

// =============================================================================
// Scheme Questions (Memory implementation)
// =============================================================================

func (m *Memory) SchemeQuestions(schemeID string) []domain.SchemeQuestion {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []domain.SchemeQuestion
	for _, sq := range m.schemeQuestions {
		if sq.SchemeID == schemeID {
			out = append(out, sq)
		}
	}
	return out
}

func (m *Memory) SchemeQuestionByID(id string) (domain.SchemeQuestion, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, sq := range m.schemeQuestions {
		if sq.ID == id {
			return sq, true
		}
	}
	return domain.SchemeQuestion{}, false
}

func (m *Memory) SaveSchemeQuestion(sq domain.SchemeQuestion) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.schemeQuestions = upsert(m.schemeQuestions, sq.ID, sq)
	return nil
}

func (m *Memory) DeleteSchemeQuestion(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.SchemeQuestion, 0, len(m.schemeQuestions))
	for _, sq := range m.schemeQuestions {
		if sq.ID != id {
			out = append(out, sq)
		}
	}
	m.schemeQuestions = out
	return nil
}

// =============================================================================
// Accepted Answers (Memory implementation)
// =============================================================================

func (m *Memory) AcceptedAnswers(schemeQuestionID string) []domain.AcceptedAnswer {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []domain.AcceptedAnswer
	for _, aa := range m.acceptedAnswers {
		if aa.SchemeQuestionID == schemeQuestionID {
			out = append(out, aa)
		}
	}
	return out
}

func (m *Memory) SaveAcceptedAnswer(aa domain.AcceptedAnswer) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.acceptedAnswers == nil {
		m.acceptedAnswers = []domain.AcceptedAnswer{}
	}
	// Upsert by ID
	out := make([]domain.AcceptedAnswer, 0, len(m.acceptedAnswers)+1)
	added := false
	for _, e := range m.acceptedAnswers {
		if e.ID == aa.ID {
			out = append(out, aa)
			added = true
		} else {
			out = append(out, e)
		}
	}
	if !added {
		out = append(out, aa)
	}
	m.acceptedAnswers = out
	return nil
}

func (m *Memory) DeleteAcceptedAnswer(id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.AcceptedAnswer, 0, len(m.acceptedAnswers))
	for _, aa := range m.acceptedAnswers {
		if aa.ID != id {
			out = append(out, aa)
		}
	}
	m.acceptedAnswers = out
	return nil
}

// =============================================================================
// Misconceptions (Memory implementation)
// =============================================================================

func (m *Memory) Misconceptions(schemeQuestionID string) []domain.Misconception {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []domain.Misconception
	for _, msc := range m.misconceptions {
		if msc.SchemeQuestionID == schemeQuestionID {
			out = append(out, msc)
		}
	}
	return out
}

func (m *Memory) SaveMisconception(msc domain.Misconception) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.misconceptions == nil {
		m.misconceptions = []domain.Misconception{}
	}
	out := make([]domain.Misconception, 0, len(m.misconceptions)+1)
	added := false
	for _, e := range m.misconceptions {
		if e.ID == msc.ID {
			out = append(out, msc)
			added = true
		} else {
			out = append(out, e)
		}
	}
	if !added {
		out = append(out, msc)
	}
	m.misconceptions = out
	return nil
}

func (m *Memory) DeleteMisconception(id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.Misconception, 0, len(m.misconceptions))
	for _, msc := range m.misconceptions {
		if msc.ID != id {
			out = append(out, msc)
		}
	}
	m.misconceptions = out
	return nil
}

// =============================================================================
// Scan Pages (Memory implementation)
// =============================================================================

func (m *Memory) ScanPages(submissionID string) []domain.ScanPage {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []domain.ScanPage
	for _, sp := range m.scanPages {
		if sp.SubmissionID == submissionID {
			out = append(out, sp)
		}
	}
	return out
}

func (m *Memory) ScanPageByID(id string) (domain.ScanPage, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, sp := range m.scanPages {
		if sp.ID == id {
			return sp, true
		}
	}
	return domain.ScanPage{}, false
}

func (m *Memory) SaveScanPage(sp domain.ScanPage) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.scanPages == nil {
		m.scanPages = []domain.ScanPage{}
	}
	m.scanPages = upsert(m.scanPages, sp.ID, sp)
	return nil
}

func (m *Memory) DeleteScanPage(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.ScanPage, 0, len(m.scanPages))
	for _, sp := range m.scanPages {
		if sp.ID != id {
			out = append(out, sp)
		}
	}
	m.scanPages = out
	return nil
}

// --- Marking drafts (Phase 5) ---

// copyDraft returns a draft that shares no slices with the stored one, so a
// caller editing its copy cannot change the store behind its back.
func copyDraft(d domain.MarkingDraft) domain.MarkingDraft {
	d.OcrJobIDs = append([]string{}, d.OcrJobIDs...)
	d.Unassigned = append([]string{}, d.Unassigned...)
	d.Warnings = append([]string{}, d.Warnings...)
	answers := make([]domain.MarkingDraftAnswer, len(d.Answers))
	for i, a := range d.Answers {
		a.Working = append([]string{}, a.Working...)
		a.Reasons = append([]string{}, a.Reasons...)
		a.Steps = append([]domain.DraftStep{}, a.Steps...)
		if a.FinalMarks != nil {
			v := *a.FinalMarks
			a.FinalMarks = &v
		}
		answers[i] = a
	}
	d.Answers = answers
	return d
}

func (m *Memory) SaveMarkingDraft(d domain.MarkingDraft) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d = copyDraft(d)
	for i := range m.markingDrafts {
		if m.markingDrafts[i].ID == d.ID {
			m.markingDrafts[i] = d
			return nil
		}
	}
	m.markingDrafts = append(m.markingDrafts, d)
	return nil
}

func (m *Memory) MarkingDraftByID(id string) (domain.MarkingDraft, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, d := range m.markingDrafts {
		if d.ID == id {
			return copyDraft(d), true
		}
	}
	return domain.MarkingDraft{}, false
}

func (m *Memory) MarkingDraftsForSubmission(submissionID string) []domain.MarkingDraft {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []domain.MarkingDraft
	for _, d := range m.markingDrafts {
		if d.SubmissionID == submissionID {
			out = append(out, copyDraft(d))
		}
	}
	return out
}

func (m *Memory) MarkingDraftsByScheme(schemeID string) []domain.MarkingDraft {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []domain.MarkingDraft
	for _, d := range m.markingDrafts {
		if d.SchemeID == schemeID {
			d = copyDraft(d)
			d.Answers = nil
			out = append(out, d)
		}
	}
	return out
}

func (m *Memory) MarkingDraftsWithStatus(status string) []domain.MarkingDraft {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []domain.MarkingDraft
	for _, d := range m.markingDrafts {
		if d.Status == status {
			d = copyDraft(d)
			d.Answers = nil
			out = append(out, d)
		}
	}
	return out
}

func (m *Memory) SetMarkingDraftStatus(id, status string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.markingDrafts {
		if m.markingDrafts[i].ID == id {
			m.markingDrafts[i].Status = status
			return nil
		}
	}
	return nil
}

func (m *Memory) AIUsage() []domain.AIUsage {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.AIUsage, len(m.aiUsage))
	copy(out, m.aiUsage)
	return out
}

func (m *Memory) SaveAIUsage(u domain.AIUsage) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.aiUsage {
		if existing.ID == u.ID {
			return nil // append-only: a replayed write is a no-op
		}
	}
	m.aiUsage = append(m.aiUsage, u)
	return nil
}

func (m *Memory) AIJobs() []domain.AIJob {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.AIJob, len(m.aiJobs))
	copy(out, m.aiJobs)
	return out
}

func (m *Memory) SaveAIJob(j domain.AIJob) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.aiJobs {
		if m.aiJobs[i].ID == j.ID {
			m.aiJobs[i] = j
			return nil
		}
	}
	m.aiJobs = append(m.aiJobs, j)
	return nil
}

func (m *Memory) ClaimAIJob(staleBefore string) (domain.AIJob, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.aiJobs {
		j := &m.aiJobs[i]
		if j.Status == domain.AIJobQueued ||
			(j.Status == domain.AIJobProcessing && j.StartedAt < staleBefore) {
			j.Status = domain.AIJobProcessing
			j.Attempts++
			j.StartedAt = time.Now().Format("2006-01-02 15:04")
			return *j, true
		}
	}
	return domain.AIJob{}, false
}

// --- generic helpers ---

type keyed interface{ Key() string }

func upsert[T keyed](list []T, id string, item T) []T {
	out := make([]T, 0, len(list)+1)
	added := false
	for _, e := range list {
		if e.Key() == id {
			out = append(out, item)
			added = true
		} else {
			out = append(out, e)
		}
	}
	if !added {
		out = append(out, item)
	}
	return out
}

// deleteByID builds a fresh slice. Filtering in place with list[:0] would write
// into the store's own backing array while holding the write lock — but the
// getters hand that same array to callers after releasing the lock, so an
// in-place compaction races with any reader (detected by go test -race).
func deleteByID(list []domain.Question, id string) []domain.Question {
	if len(list) == 0 {
		return list
	}
	out := make([]domain.Question, 0, len(list))
	for _, q := range list {
		if q.ID != id {
			out = append(out, q)
		}
	}
	return out
}

// removeMatch is the same as deleteByID: a fresh slice, never list[:0], so the
// store's backing array is never written to while readers hold an alias.
func removeMatch(subs []domain.Submission, assessmentID, studentID string) []domain.Submission {
	if len(subs) == 0 {
		return subs
	}
	out := make([]domain.Submission, 0, len(subs))
	for _, s := range subs {
		if s.AssessmentID != assessmentID || s.StudentID != studentID {
			out = append(out, s)
		}
	}
	return out
}
