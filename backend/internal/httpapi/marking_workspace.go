package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
	"solvanta/backend/internal/matching"
	"solvanta/backend/internal/ocr"
)

// =============================================================================
// Student-by-student marking workspace
// =============================================================================
//
// The workspace endpoint is a read-only projection of the assessment's roster
// plus the student's scans, drafts and recorded result. It gives the teacher
// one place to see who is not started, who is uploaded, who is processing, who
// is waiting for review and who is complete — without opening every paper.
//
// The process endpoint is the whole-paper action: it reads every captured
// page for one student, OCRs the pages, associates the answers with the
// scheme's questions, and creates either an AI draft or a matching draft. The
// teacher still reviews and finalizes every mark.

type workspaceStudent struct {
	Student      domain.Student `json:"student"`
	Status       string         `json:"status"`
	ScanCount    int            `json:"scanCount"`
	DraftID      string         `json:"draftId,omitempty"`
	DraftStatus  string         `json:"draftStatus,omitempty"`
	Evaluator    string         `json:"evaluator,omitempty"`
	Earned       float64        `json:"earned"`
	Total        float64        `json:"total"`
	NeedsReview  int            `json:"needsReview"`
	Submitted    bool           `json:"submitted"`
	Finalized    bool           `json:"finalized"`
	LastActivity string         `json:"lastActivity,omitempty"`
}

type workspaceProgress struct {
	Total             int `json:"total"`
	NotStarted        int `json:"notStarted"`
	Uploaded          int `json:"uploaded"`
	Processing        int `json:"processing"`
	AwaitingReview    int `json:"awaitingReview"`
	RequiresAttention int `json:"requiresAttention"`
	Completed         int `json:"completed"`
}

type scanRecord struct {
	ID           string
	AssessmentID string
	StudentID    string
	PageNumber   int
	Status       string
	CapturedAt   string
}

func scanRecordsFor(st interface {
	Records(string) []domain.Record
}, assessmentID, studentID string) []scanRecord {
	var out []scanRecord
	for _, r := range st.Records(domain.RecordScans) {
		if r.StudentID != studentID {
			continue
		}
		var data struct {
			AssessmentID string `json:"assessmentId"`
			StudentID    string `json:"studentId"`
			PageNumber   int    `json:"pageNumber"`
			Status       string `json:"status"`
			CapturedAt   string `json:"capturedAt"`
		}
		if json.Unmarshal(r.Data, &data) != nil {
			continue
		}
		if data.AssessmentID != assessmentID || data.StudentID != studentID {
			continue
		}
		if data.PageNumber <= 0 {
			data.PageNumber = 1
		}
		out = append(out, scanRecord{
			ID: r.ID, AssessmentID: data.AssessmentID, StudentID: data.StudentID,
			PageNumber: data.PageNumber, Status: data.Status, CapturedAt: data.CapturedAt,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].PageNumber != out[j].PageNumber {
			return out[i].PageNumber < out[j].PageNumber
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// latestDraft returns the newest draft that is not discarded.
func latestDraft(drafts []domain.MarkingDraft) *domain.MarkingDraft {
	var best *domain.MarkingDraft
	for i := range drafts {
		d := drafts[i]
		if d.Status == domain.DraftStatusDiscarded {
			continue
		}
		if best == nil || d.CreatedAt >= best.CreatedAt {
			best = &d
		}
	}
	return best
}

func (s *Server) markingWorkspace(c *gin.Context) {
	a, ok := s.db(c).AssessmentByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Assessment not found")
		return
	}
	u := currentUser(c)
	if !s.teacherCoversClass(c, u, a.ClassID) {
		fail(c, http.StatusForbidden, "You may only mark work for your own class")
		return
	}
	total := a.EffectiveTotal()
	progress := workspaceProgress{}
	rows := []workspaceStudent{}
	for _, st := range s.db(c).Students() {
		if st.ClassID != a.ClassID {
			continue
		}
		progress.Total++
		scans := scanRecordsFor(s.db(c), a.ID, st.ID)
		row := workspaceStudent{
			Student: st, ScanCount: len(scans), Total: total,
		}
		if len(scans) > 0 {
			row.LastActivity = scans[len(scans)-1].CapturedAt
		}
		if sub, has := s.db(c).SubmissionFor(a.ID, st.ID); has {
			row.Earned = sub.Earned
			row.Submitted = len(sub.Answers) > 0 || sub.Source == domain.SourceAI ||
				sub.Source == domain.SourceManual
			row.Finalized = row.Submitted
			if d := latestDraft(s.db(c).MarkingDraftsForSubmission(sub.ID)); d != nil {
				row.DraftID = d.ID
				row.DraftStatus = d.Status
				row.Evaluator = d.Evaluator
				row.NeedsReview = d.NeedsReview
				if d.FinalizedAt != "" {
					row.LastActivity = d.FinalizedAt
				}
			}
		}
		switch {
		case row.DraftStatus == domain.DraftStatusProcessing:
			row.Status = "processing"
			progress.Processing++
		case row.DraftStatus == domain.DraftStatusFailed:
			row.Status = "requiresAttention"
			progress.RequiresAttention++
		case row.DraftStatus == domain.DraftStatusDraft:
			row.Status = "awaitingReview"
			progress.AwaitingReview++
		case row.DraftStatus == domain.DraftStatusFinalized:
			row.Status = "completed"
			row.Finalized = true
			progress.Completed++
		case row.Finalized:
			row.Status = "completed"
			progress.Completed++
		case row.ScanCount > 0:
			row.Status = "uploaded"
			progress.Uploaded++
		default:
			row.Status = "notStarted"
			progress.NotStarted++
		}
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Student.FullName() < rows[j].Student.FullName() })
	sendJSON(c, gin.H{
		"assessment": a,
		"students":   rows,
		"progress":   progress,
	})
}

// processStudentPaper OCRs every captured page for one student, splits the
// text into answers, and creates a whole-paper draft. AI is used when it is
// configured; otherwise the deterministic matching engine produces the draft.
// The teacher still reviews and finalizes.
func (s *Server) processStudentPaper(c *gin.Context) {
	a, ok := s.db(c).AssessmentByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Assessment not found")
		return
	}
	u := currentUser(c)
	st, ok := s.db(c).StudentByID(c.Param("studentId"))
	if !ok || st.ClassID != a.ClassID {
		fail(c, http.StatusNotFound, "That student is not in this assessment's class")
		return
	}
	if !s.teacherCoversClass(c, u, a.ClassID) {
		fail(c, http.StatusForbidden, "You may only mark work for your own class")
		return
	}
	schemes := s.db(c).MarkingSchemesByAssessment(a.ID)
	if len(schemes) == 0 {
		fail(c, http.StatusConflict, "This assessment has no marking scheme yet")
		return
	}
	scheme := schemes[0]
	for _, x := range schemes[1:] {
		if x.Version > scheme.Version {
			scheme = x
		}
	}
	questions := s.db(c).SchemeQuestions(scheme.ID)
	if len(questions) == 0 {
		fail(c, http.StatusConflict, "The marking scheme has no questions")
		return
	}
	scans := scanRecordsFor(s.db(c), a.ID, st.ID)
	if len(scans) == 0 {
		fail(c, http.StatusBadRequest, "Capture at least one page for this student first")
		return
	}

	provider := s.ocrs.Provider(a.SubjectID, "")
	if provider.Kind() == ocr.KindMock {
		fail(c, http.StatusServiceUnavailable,
			"OCR is not configured on this server. Set MATHPIX_APP_ID/MATHPIX_APP_KEY or GOOGLE_VISION_API_KEY before processing a paper.")
		return
	}
	var texts []string
	var warnings []string
	for _, scan := range scans {
		ct, image, found, err := s.objects.Get(c.Request.Context(), s.db(c).School().ID, scan.ID)
		if err != nil {
			fail(c, http.StatusInternalServerError, "Could not read the captured pages")
			return
		}
		if !found || len(image) == 0 {
			fail(c, http.StatusConflict, fmt.Sprintf(
				"Page %d has not reached the server yet. Check the connection and try again.", scan.PageNumber))
			return
		}
		res, err := provider.Recognize(c.Request.Context(), ocr.Input{
			PageID: scan.ID, Image: image, ContentType: ct, SubjectID: a.SubjectID,
		})
		if err != nil {
			fail(c, http.StatusBadGateway, fmt.Sprintf("Page %d could not be read: %s", scan.PageNumber, err.Error()))
			return
		}
		texts = append(texts, strings.TrimSpace(res.Text))
		for _, w := range res.Warnings {
			warnings = append(warnings, fmt.Sprintf("Page %d: %s", scan.PageNumber, w))
		}
		if res.Confidence > 0 && res.Confidence < 0.70 {
			warnings = append(warnings, fmt.Sprintf("Page %d: the reader reported low confidence (%.0f%%). Check the answers against the photo.",
				scan.PageNumber, res.Confidence*100))
		}
	}
	source := strings.Join(texts, "\n")
	if strings.TrimSpace(source) == "" {
		fail(c, http.StatusUnprocessableEntity, "No readable text was found on the captured pages")
		return
	}
	single := 0
	if len(questions) == 1 {
		single = questions[0].QuestionNumber
	}
	answers, unassigned := matching.SplitAnswers(source, single)

	// A paper needs a submission to hang its draft and recorded marks on.
	// A placeholder is created once; finalization fills in the teacher's marks.
	sub, has := s.db(c).SubmissionFor(a.ID, st.ID)
	if has {
		if len(sub.Answers) > 0 || sub.Source == domain.SourceAI || sub.Source == domain.SourceManual {
			fail(c, http.StatusConflict, "This student already has a recorded result. Correct it in the score/review screen instead.")
			return
		}
	}
	if !has {
		sub = domain.Submission{
			ID:           newID("SUB"),
			AssessmentID: a.ID,
			StudentID:    st.ID,
			ClassID:      st.ClassID,
			Date:         today(),
			Answers:      map[string]string{},
			TeacherMarks: map[string]float64{},
		}
		if writeFailed(c, s.db(c).SaveSubmission(sub)) {
			return
		}
		if saved, ok := s.db(c).SubmissionFor(a.ID, st.ID); ok {
			sub = saved
		}
	}
	previous := s.db(c).MarkingDraftsForSubmission(sub.ID)
	for _, d := range previous {
		if d.Status == domain.DraftStatusFinalized {
			fail(c, http.StatusConflict, "This paper's marks are already finalized; change them in the review screen")
			return
		}
		if d.Status == domain.DraftStatusProcessing {
			fail(c, http.StatusConflict, "This paper is already being evaluated")
			return
		}
	}

	draftID := newID("MD")
	if s.ai != nil && s.ai.Ready() {
		if !s.planAllowsMore(c, domain.LimitAIPagesPerMonth, s.aiPagesThisMonth(c)) {
			refusePlanLimit(c, domain.LimitAIPagesPerMonth)
			return
		}
		if !s.reserveAICredit(c, draftID) {
			return
		}
		draft := s.pendingAIDraft(draftID, scheme, domain.DraftTargetAssessment, sub.ID, st, st.ClassID, u,
			source, nil, questions, answers, unassigned)
		draft.Warnings = append(draft.Warnings, warnings...)
		if writeFailed(c, s.db(c).SaveMarkingDraft(draft)) {
			s.settleAICredit(draftID, false, "draft could not be saved")
			return
		}
		s.discardDrafts(c, previous)
		s.audit(c, "marking.paper.process", draft.ID,
			fmt.Sprintf("Queued AI evaluation for %s's whole paper (%d pages, %d questions)", st.FullName(), len(scans), len(questions)), "")
		if msg := s.enqueueAIJob(aiJob{
			st: s.db(c), actor: u.Name, draftID: draft.ID,
		}); msg != "" {
			draft.Status = domain.DraftStatusFailed
			draft.Warnings = append(draft.Warnings, msg)
			_ = s.db(c).SaveMarkingDraft(draft)
			s.settleAICredit(draft.ID, false, "AI job could not be queued")
			fail(c, http.StatusServiceUnavailable, msg)
			return
		}
		if s.cfg.AIInline {
			if done, ok := s.db(c).MarkingDraftByID(draft.ID); ok {
				draft = done
			}
			respondDraft(c, http.StatusOK, draft)
			return
		}
		respondDraft(c, http.StatusAccepted, draft)
		return
	}

	// Deterministic fallback: the same whole-paper read, marked by the
	// matching engine. The review is identical.
	result := matching.MarkScript(questions, answers, unassigned)
	draft := domain.MarkingDraft{
		ID:            draftID,
		SchemeID:      scheme.ID,
		SchemeVersion: scheme.Version,
		TargetKind:    domain.DraftTargetAssessment,
		SubmissionID:  sub.ID,
		StudentID:     st.ID,
		ClassID:       st.ClassID,
		SourceText:    source,
		OcrJobIDs:     []string{},
		Unassigned:    result.Unassigned,
		Status:        domain.DraftStatusDraft,
		DraftTotal:    result.DraftTotal,
		MaxTotal:      result.MaxTotal,
		NeedsReview:   result.NeedsReview,
		CreatedBy:     u.ID,
		CreatedAt:     now(),
		Evaluator:     domain.DraftEvaluatorMatching,
		Warnings:      append([]string{}, warnings...),
		Answers:       draftAnswers(result),
	}
	attachExpectedAnswers(&draft, questions)
	if writeFailed(c, s.db(c).SaveMarkingDraft(draft)) {
		return
	}
	s.discardDrafts(c, previous)
	s.audit(c, "marking.paper.process", draft.ID,
		fmt.Sprintf("Read and drafted %s's whole paper (%d pages, %d questions)", st.FullName(), len(scans), len(questions)), "")
	respondDraft(c, http.StatusCreated, draft)
}

func (s *Server) discardDrafts(c *gin.Context, drafts []domain.MarkingDraft) {
	for _, d := range drafts {
		if d.Status == domain.DraftStatusDraft || d.Status == domain.DraftStatusProcessing {
			_ = s.db(c).SetMarkingDraftStatus(d.ID, domain.DraftStatusDiscarded)
			s.settleAICredit(d.ID, false, "draft discarded")
		}
	}
}
