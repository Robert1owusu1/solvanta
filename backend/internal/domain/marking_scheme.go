// Package domain holds the backend's data models. The JSON field names and
// enum string keys mirror the Flutter client's core/models exactly, so the
// mobile app and this API share one contract (camelCase JSON like the app's
// toJson(), enum values stored as their Dart enum .name strings).
package domain

// MarkingScheme mirrors the structured grading template for an assessment or assignment.
type MarkingScheme struct {
	ID             string           `json:"id"`
	AssessmentID   string           `json:"assessmentId,omitempty"`
	AssignmentID   string           `json:"assignmentId,omitempty"`
	Version        int              `json:"version"`
	ParentSchemeID string           `json:"parentSchemeId,omitempty"`
	CreatedBy      string           `json:"createdBy"`
	CreatedAt      string           `json:"createdAt"`
	Questions      []SchemeQuestion `json:"questions,omitempty"`
}

// SchemeQuestion is one question in the marking scheme.
type SchemeQuestion struct {
	ID              string              `json:"id"`
	SchemeID        string              `json:"schemeId"`
	QuestionNumber  int                 `json:"questionNumber"`
	TotalMarks      float64             `json:"totalMarks"`
	MarkBreakdown   []MarkBreakdownStep `json:"markBreakdown"`
	AcceptedAnswers []AcceptedAnswer    `json:"acceptedAnswers"`
	Misconceptions  []Misconception     `json:"misconceptions"`
	CreatedAt       string              `json:"createdAt"`
}

// MarkBreakdownStep is one partial-credit step in a question's mark breakdown.
type MarkBreakdownStep struct {
	ID       string  `json:"id"`   // stable key: "step-1", "step-2"
	Type     string  `json:"type"` // "method" | "final_answer" | "working" | "other"
	Criteria string  `json:"criteria"`
	Marks    float64 `json:"marks"`
}

// AcceptedAnswer is one valid answer variant for a scheme question.
type AcceptedAnswer struct {
	ID               int64   `json:"id"`
	SchemeQuestionID string  `json:"schemeQuestionId"`
	AnswerText       string  `json:"answerText"`
	NormalizedForm   string  `json:"normalizedForm"`
	MarksAwarded     float64 `json:"marksAwarded"`
	IsPrimary        bool    `json:"isPrimary"`
	CreatedAt        string  `json:"createdAt"`
}

// Misconception is a common wrong-answer pattern with likely cause.
type Misconception struct {
	ID                 int64   `json:"id"`
	SchemeQuestionID   string  `json:"schemeQuestionId"`
	WrongAnswerPattern string  `json:"wrongAnswerPattern"`
	LikelyCause        string  `json:"likelyCause"`
	MarksAwarded       float64 `json:"marksAwarded"`
	CreatedAt          string  `json:"createdAt"`
}

// ScanPage links a photographed page to a submission and scheme.
type ScanPage struct {
	ID            string  `json:"id"`
	SubmissionID  string  `json:"submissionId"`
	SchemeID      string  `json:"schemeId,omitempty"`
	PageNumber    int     `json:"pageNumber"`
	ImageID       string  `json:"imageId,omitempty"`
	OCRText       string  `json:"ocrText,omitempty"`
	OCRConfidence float64 `json:"ocrConfidence,omitempty"`
	OCRStatus     string  `json:"ocrStatus"`             // pending|processing|ready|needs_review|failed
	OCRMetadata   string  `json:"ocrMetadata,omitempty"` // JSON string
	CreatedAt     string  `json:"createdAt"`
}

// Draft statuses. A draft is never a mark: it becomes one only when a teacher
// finalizes it (Phase 6). A newer draft for the same paper discards the old.
const (
	DraftStatusDraft      = "draft"
	DraftStatusFinalized  = "finalized"
	DraftStatusDiscarded  = "discarded"
	DraftStatusProcessing = "processing"
	DraftStatusFailed     = "failed"
)

// Draft evaluators record whether the proposal came from the deterministic
// matching engine or from an AI provider. The label is for the teacher and the
// audit trail; it never changes who may finalize.
const (
	DraftEvaluatorMatching = "matching"
	DraftEvaluatorAI       = "ai"
)

// Draft targets: which kind of paper a draft marks.
const (
	DraftTargetAssessment = "assessment"
	DraftTargetAssignment = "assignment"
)

// MarkingDraft is the matching engine's proposal for one student's paper
// against one exact scheme version (Phase 5).
type MarkingDraft struct {
	ID            string   `json:"id"`
	SchemeID      string   `json:"schemeId"`
	SchemeVersion int      `json:"schemeVersion"`
	TargetKind    string   `json:"targetKind"`
	SubmissionID  string   `json:"submissionId"`
	StudentID     string   `json:"studentId"`
	ClassID       string   `json:"classId"`
	SourceText    string   `json:"sourceText"`
	OcrJobIDs     []string `json:"ocrJobIds"`
	Unassigned    []string `json:"unassigned"`
	Status        string   `json:"status"`
	DraftTotal    float64  `json:"draftTotal"`
	MaxTotal      float64  `json:"maxTotal"`
	NeedsReview   int      `json:"needsReview"`
	CreatedBy     string   `json:"createdBy"`
	CreatedAt     string   `json:"createdAt"`
	FinalizedBy   string   `json:"finalizedBy,omitempty"`
	FinalizedAt   string   `json:"finalizedAt,omitempty"`
	// ReopenedBy/At record a leader-authorized correction of a paper the
	// leader could not normally finalize (a classroom exercise in a finished
	// term, for example). Finalization is allowed while this is set.
	ReopenedBy string `json:"reopenedBy,omitempty"`
	ReopenedAt string `json:"reopenedAt,omitempty"`
	// Evaluator is "matching" for the deterministic engine or "ai" for a
	// provider-backed evaluation. A processing/failed AI draft is never
	// finalizable.
	Evaluator string `json:"evaluator,omitempty"`
	// AIModel, AICostPesewas and AIConfidence are set only for AI drafts.
	AIModel       string               `json:"aiModel,omitempty"`
	AICostPesewas int                  `json:"aiCostPesewas,omitempty"`
	AIConfidence  float64              `json:"aiConfidence,omitempty"`
	Warnings      []string             `json:"warnings,omitempty"`
	Answers       []MarkingDraftAnswer `json:"answers"`
}

// FinalTotal is the sum of the teacher's final marks — what was recorded —
// or 0 while the draft is not finalized.
func (d MarkingDraft) FinalTotal() float64 {
	var total float64
	for _, a := range d.Answers {
		if a.FinalMarks != nil {
			total += *a.FinalMarks
		}
	}
	return total
}

// MarkingDraftAnswer is one question of a draft: what was read, the proposed
// mark, and why. SchemeQuestionID is the per-question link to the scheme.
type MarkingDraftAnswer struct {
	SchemeQuestionID string      `json:"schemeQuestionId"`
	QuestionNumber   int         `json:"questionNumber"`
	StudentAnswer    string      `json:"studentAnswer"`
	Working          []string    `json:"working"`
	DraftMarks       float64     `json:"draftMarks"`
	TotalMarks       float64     `json:"totalMarks"`
	Method           string      `json:"method"`
	MatchedText      string      `json:"matchedText,omitempty"`
	MatchedAnswerID  int64       `json:"matchedAnswerId,omitempty"`
	MisconceptionID  int64       `json:"misconceptionId,omitempty"`
	LikelyCause      string      `json:"likelyCause,omitempty"`
	NeedsReview      bool        `json:"needsReview"`
	Reasons          []string    `json:"reasons"`
	Steps            []DraftStep `json:"steps"`
	// Confidence is the evaluator's calibrated confidence (0..1). For a
	// deterministic match it is 0 unless the engine set a flag; for AI it is
	// the provider's reported confidence after validation.
	Confidence float64 `json:"confidence,omitempty"`
	// Explanation and ExpectedAnswer are shown beside the proposed mark so a
	// teacher can judge the evidence without opening the scheme.
	Explanation    string `json:"explanation,omitempty"`
	ExpectedAnswer string `json:"expectedAnswer,omitempty"`
	// CorrectedAnswer is the teacher's correction of the OCR/transcribed text.
	// The engine's StudentAnswer is never overwritten; this sits beside it so
	// the original reading remains auditable.
	CorrectedAnswer string `json:"correctedAnswer,omitempty"`
	// FinalMarks is the teacher's decision (Phase 6), nil until the draft is
	// finalized. DraftMarks, the proposal, is never overwritten.
	FinalMarks *float64 `json:"finalMarks"`
	// TeacherNote says why the teacher changed the proposed mark.
	TeacherNote string `json:"teacherNote,omitempty"`
}

// DraftStep is one mark-breakdown step of a drafted question.
type DraftStep struct {
	StepID   string  `json:"stepId"`
	Type     string  `json:"type"`
	Criteria string  `json:"criteria"`
	Marks    float64 `json:"marks"`
	Awarded  float64 `json:"awarded"`
	Status   string  `json:"status"` // awarded | not_awarded | needs_review | set_by_answer
}

// AIUsage is one provider attempt, recorded per question so AI spend can be
// reported per question, student, assessment and school. It is an append-only
// ledger: a retry is a new row, never an overwrite of the first.
type AIUsage struct {
	ID             string `json:"id"`
	AssessmentID   string `json:"assessmentId,omitempty"`
	StudentID      string `json:"studentId,omitempty"`
	QuestionNumber int    `json:"questionNumber,omitempty"`
	Provider       string `json:"provider"`
	Model          string `json:"model"`
	PromptTokens   int    `json:"promptTokens"`
	OutputTokens   int    `json:"outputTokens"`
	TotalTokens    int    `json:"totalTokens"`
	CostPesewas    int    `json:"costPesewas"`
	DurationMS     int64  `json:"durationMs"`
	Retries        int    `json:"retries"`
	Status         string `json:"status"` // ok | invalid | error
	Error          string `json:"error,omitempty"`
	CreatedBy      string `json:"createdBy,omitempty"`
	CreatedAt      string `json:"createdAt"`
}
