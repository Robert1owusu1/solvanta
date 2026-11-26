package domain

import "encoding/json"

// Records, report cards & transcripts (parity Phase 3).
//
// These are school records, not client-authored sync records: a transcript is
// an official document, a published report card is an immutable snapshot, and
// templates/remarks are shared school configuration. They therefore live in
// server-side tables (see migration 019), never in the offline outbox.

// Transcript statuses. A revoked transcript is kept for the audit chain but
// fails public verification from the moment it is revoked.
const (
	TranscriptActive  = "active"
	TranscriptRevoked = "revoked"
)

// Report-card layouts the server can render. The client's designer offers the
// same three, so a server-rendered card and an on-device one agree.
const (
	LayoutTerminal   = "terminal"
	LayoutModern     = "modern"
	LayoutTranscript = "transcript"
)

// Transcript is one student's official academic record, generated from the
// marks already in the ledger. Snapshot is frozen at generation time: later
// mark corrections never rewrite a document that has left the school.
type Transcript struct {
	ID          string          `json:"id"`
	StudentID   string          `json:"studentId"`
	StudentName string          `json:"studentName"`
	ClassID     string          `json:"classId"`
	Year        string          `json:"year"`
	Status      string          `json:"status"` // active | revoked
	Reason      string          `json:"reason,omitempty"`
	Snapshot    json.RawMessage `json:"snapshot"`
	GeneratedBy string          `json:"generatedBy"`
	GeneratedAt string          `json:"generatedAt"`
	RevokedBy   string          `json:"revokedBy,omitempty"`
	RevokedAt   string          `json:"revokedAt,omitempty"`
}

func (t Transcript) Key() string { return t.ID }

// TranscriptTerm is one term's page: the subject results and attendance that
// term, with the term's own grading applied.
type TranscriptTerm struct {
	Year              string              `json:"year"`
	Name              string              `json:"name"`
	Subjects          []TranscriptSubject `json:"subjects"`
	Average           float64             `json:"average"`
	Grade             string              `json:"grade"`
	AttendancePercent float64             `json:"attendancePercent"`
	TotalDays         int                 `json:"totalDays"`
}

// TranscriptSubject is one subject line on a transcript term.
type TranscriptSubject struct {
	SubjectID   string  `json:"subjectId"`
	SubjectName string  `json:"subjectName"`
	Average     float64 `json:"average"`
	Grade       string  `json:"grade"`
	Assessments int     `json:"assessments"`
}

// TranscriptSnapshot is the frozen document behind a transcript.
type TranscriptSnapshot struct {
	SchoolName  string `json:"schoolName"`
	SchoolMotto string `json:"schoolMotto,omitempty"`
	StudentID   string `json:"studentId"`
	StudentName string `json:"studentName"`
	ClassID     string `json:"classId"`
	Year        string `json:"year"`
	// TranscriptID is the document's own number; the id doubles as the public
	// verification token, so it is printed on the PDF and checked by the
	// public verify endpoint.
	TranscriptID string           `json:"transcriptId,omitempty"`
	Terms        []TranscriptTerm `json:"terms"`
	GeneratedAt  string           `json:"generatedAt"`
}

// TranscriptBatch is one bulk generation run: a whole class's transcripts,
// downloadable as a ZIP.
type TranscriptBatch struct {
	ID            string   `json:"id"`
	ClassID       string   `json:"classId"`
	Term          string   `json:"term"`
	TranscriptIDs []string `json:"transcriptIds"`
	Count         int      `json:"count"`
	CreatedBy     string   `json:"createdBy"`
	CreatedAt     string   `json:"createdAt"`
}

func (b TranscriptBatch) Key() string { return b.ID }

// PublishedReportCard is one immutable report-card snapshot. Publishing the
// same student and term again creates version+1; older versions stay
// downloadable, so a PDF handed out yesterday can be reproduced byte for byte.
type PublishedReportCard struct {
	ID          string          `json:"id"`
	StudentID   string          `json:"studentId"`
	StudentName string          `json:"studentName"`
	ClassID     string          `json:"classId"`
	Term        string          `json:"term"`
	Year        string          `json:"year"`
	Version     int             `json:"version"`
	TemplateID  string          `json:"templateId,omitempty"`
	Snapshot    json.RawMessage `json:"snapshot"`
	PublishedBy string          `json:"publishedBy"`
	PublishedAt string          `json:"publishedAt"`
}

func (r PublishedReportCard) Key() string { return r.ID }

// ReportCardSubject is one subject row on a report card.
type ReportCardSubject struct {
	SubjectID   string  `json:"subjectId"`
	SubjectName string  `json:"subjectName"`
	Average     float64 `json:"average"`
	Grade       string  `json:"grade"`
	Remark      string  `json:"remark,omitempty"`
	Assessments int     `json:"assessments"`
}

// ReportCardAttendance is the term's attendance summary.
type ReportCardAttendance struct {
	Present    int     `json:"present"`
	Late       int     `json:"late"`
	Absent     int     `json:"absent"`
	Excused    int     `json:"excused"`
	TotalDays  int     `json:"totalDays"`
	Percentage float64 `json:"percentage"`
}

// ReportCardSnapshot is the frozen card behind a published report.
type ReportCardSnapshot struct {
	SchoolName    string               `json:"schoolName"`
	SchoolMotto   string               `json:"schoolMotto,omitempty"`
	StudentID     string               `json:"studentId"`
	StudentName   string               `json:"studentName"`
	ClassID       string               `json:"classId"`
	Term          string               `json:"term"`
	Year          string               `json:"year"`
	Subjects      []ReportCardSubject  `json:"subjects"`
	Overall       float64              `json:"overallAverage"`
	OverallGrade  string               `json:"overallGrade"`
	Attendance    ReportCardAttendance `json:"attendance"`
	TeacherRemark string               `json:"teacherRemark,omitempty"`
	HeadRemark    string               `json:"headRemark,omitempty"`
	Conduct       string               `json:"conduct,omitempty"`
	Attitude      string               `json:"attitude,omitempty"`
	Interest      string               `json:"interest,omitempty"`
	TemplateID    string               `json:"templateId,omitempty"`
	TemplateName  string               `json:"templateName,omitempty"`
	Layout        string               `json:"layout,omitempty"`
	// The grading policy used for this snapshot. A published card is frozen;
	// these fields make the policy it was calculated under explicit and keep
	// old results readable after the school changes its live configuration.
	GradingSchemeID   string  `json:"gradingSchemeId,omitempty"`
	GradingSchemeName string  `json:"gradingSchemeName,omitempty"`
	ClassWeight       float64 `json:"classWeight,omitempty"`
	ExamWeight        float64 `json:"examWeight,omitempty"`
	PublishedAt       string  `json:"publishedAt"`
}

// ReportCardTemplate is a server-managed layout. Config is the layout's own
// JSON (headings, toggles, footer); the renderer ignores keys it does not
// know, so a new toggle does not invalidate saved templates.
type ReportCardTemplate struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Layout    string          `json:"layout"` // terminal | modern | transcript
	Config    json.RawMessage `json:"config"`
	Active    bool            `json:"active"`
	CreatedAt string          `json:"createdAt,omitempty"`
	UpdatedAt string          `json:"updatedAt,omitempty"`
}

func (t ReportCardTemplate) Key() string { return t.ID }

// ReportCardRemark is one reusable remark in the bank, filterable by subject,
// term and level so a teacher can find the right sentence quickly.
type ReportCardRemark struct {
	ID         string   `json:"id"`
	Text       string   `json:"text"`
	SubjectID  string   `json:"subjectId,omitempty"`
	Term       string   `json:"term,omitempty"`
	Level      string   `json:"level,omitempty"`
	Tags       []string `json:"tags,omitempty"`
	AuthorID   string   `json:"authorId,omitempty"`
	AuthorName string   `json:"authorName,omitempty"`
	CreatedAt  string   `json:"createdAt,omitempty"`
	UpdatedAt  string   `json:"updatedAt,omitempty"`
}

func (r ReportCardRemark) Key() string { return r.ID }
