package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
	"solvanta/backend/internal/marking"
	"solvanta/backend/internal/matching"
)

// =============================================================================
// Marking drafts — Phase 5
// =============================================================================
//
// A draft is the matching engine's proposal for one student's paper. It is
// built only from text a teacher has confirmed (a confirmed OCR reading, or
// answers the teacher typed), it is stored apart from the real marks, and it
// is never final: turning it into marks is an explicit teacher action in the
// review screen (Phase 6). Drafting is grading, so it follows the marking
// rule — a teacher for their own class, school leaders for any.

type draftAnswerInput struct {
	QuestionNumber int      `json:"questionNumber"`
	Text           string   `json:"text"`
	Working        []string `json:"working"`
}

type createDraftRequest struct {
	SchemeID string `json:"schemeId"`
	// RequestID makes a retried create idempotent: the client's own request id
	// becomes the draft id, so a lost response cannot buy the same AI paper
	// twice. Optional for older clients.
	RequestID string `json:"requestId"`
	// SubmissionID names the paper. Required for an assignment; optional for
	// an assessment, whose one paper per student is found from the scheme's
	// assessment and the student — the app's local id for a captured paper
	// is not the server's.
	SubmissionID string `json:"submissionId"`
	StudentID    string `json:"studentId"`
	// UseAI asks for provider-backed evaluation instead of the deterministic
	// matching engine. The teacher still reviews and finalizes every mark.
	UseAI bool `json:"useAi"`
	// Exactly one source: confirmed OCR readings (read from the teacher's
	// own ocr_jobs records, never from this body), or answers typed by the
	// teacher — the manual route when there is no usable photo.
	OcrJobIDs []string           `json:"ocrJobIds"`
	Answers   []draftAnswerInput `json:"answers"`
}

// draftResponse adds what every client must respect: whether these are
// recorded marks (only once a teacher has finalized), and their total.
type draftResponse struct {
	domain.MarkingDraft
	Final      bool    `json:"final"`
	FinalTotal float64 `json:"finalTotal"`
}

func toDraftResponse(d domain.MarkingDraft) draftResponse {
	final := d.Status == domain.DraftStatusFinalized
	r := draftResponse{MarkingDraft: d, Final: final}
	if final {
		r.FinalTotal = d.FinalTotal()
	}
	return r
}

func respondDraft(c *gin.Context, status int, d domain.MarkingDraft) {
	c.JSON(status, toDraftResponse(d))
}

func (s *Server) createMarkingDraft(c *gin.Context) {
	u := currentUser(c)
	var body createDraftRequest
	if !bind(c, &body) {
		return
	}
	if body.SchemeID == "" || body.StudentID == "" {
		fail(c, http.StatusBadRequest, "schemeId and studentId are required")
		return
	}
	if (len(body.OcrJobIDs) > 0) == (len(body.Answers) > 0) {
		fail(c, http.StatusBadRequest, "Send either ocrJobIds or answers, not both")
		return
	}

	scheme, ok := s.db(c).MarkingSchemeByID(body.SchemeID)
	if !ok {
		fail(c, http.StatusNotFound, "Marking scheme not found")
		return
	}
	classID, _ := s.schemeTarget(c, scheme)
	if classID == "" {
		fail(c, http.StatusNotFound, "The scheme's assessment or assignment no longer exists")
		return
	}
	if !s.teacherCoversClass(c, u, classID) {
		fail(c, http.StatusForbidden, "You may only mark work for your own class")
		return
	}
	if latest := s.db(c).LatestSchemeVersion(scheme.AssessmentID, scheme.AssignmentID); scheme.Version < latest {
		fail(c, http.StatusConflict, fmt.Sprintf(
			"This is version %d of the scheme; mark against the latest, version %d", scheme.Version, latest))
		return
	}

	st, ok := s.db(c).StudentByID(body.StudentID)
	if !ok || st.ClassID != classID {
		fail(c, http.StatusBadRequest, "That student is not in the class this scheme is for")
		return
	}
	kind, submissionID, msg := s.checkDraftSubmission(c, scheme, body.SubmissionID, st.ID)
	if msg != "" {
		fail(c, http.StatusNotFound, msg)
		return
	}
	body.SubmissionID = submissionID

	questions := s.db(c).SchemeQuestions(scheme.ID)
	if len(questions) == 0 {
		fail(c, http.StatusConflict, "The scheme has no questions to mark against")
		return
	}

	// Build the answers from the chosen, teacher-confirmed source.
	var answers []matching.Answer
	var unassigned []string
	var source string
	if len(body.OcrJobIDs) > 0 {
		text, msg := s.confirmedReading(c, u, body.OcrJobIDs)
		if msg != "" {
			fail(c, http.StatusConflict, msg)
			return
		}
		source = text
		single := 0
		if len(questions) == 1 {
			single = questions[0].QuestionNumber
		}
		answers, unassigned = matching.SplitAnswers(text, single)
	} else {
		var lines []string
		for _, a := range body.Answers {
			answers = append(answers, matching.Answer{QuestionNumber: a.QuestionNumber, Text: a.Text, Working: a.Working})
			lines = append(lines, fmt.Sprintf("%d. %s", a.QuestionNumber, a.Text))
		}
		source = strings.Join(lines, "\n")
	}

	// One live draft per paper: an earlier draft is discarded, and a paper
	// already finalized is changed in the review screen, not re-drafted.
	previous := s.db(c).MarkingDraftsForSubmission(body.SubmissionID)
	for _, d := range previous {
		if d.Status == domain.DraftStatusFinalized {
			fail(c, http.StatusConflict, "This paper's marks are already finalized; change them in the review screen")
			return
		}
	}

	// AI usage is a billable resource. Count distinct papers processed this
	// month (a paper with ten questions is still one page) and let the plan's
	// ai_pages_per_month limit decide. Testing mode and an unlimited plan pass.
	draftID := newID("MD")
	if body.RequestID != "" {
		if len(body.RequestID) > 80 || strings.ContainsAny(body.RequestID, " \t\r\n/") {
			fail(c, http.StatusBadRequest, "requestId must be a short identifier without spaces or slashes")
			return
		}
		if existing, ok := s.db(c).MarkingDraftByID(body.RequestID); ok {
			if existing.StudentID != st.ID || existing.SchemeID != scheme.ID {
				fail(c, http.StatusConflict, "That requestId belongs to a different paper")
				return
			}
			// A retried create is the same operation: return the draft that
			// already exists instead of buying a second AI evaluation.
			respondDraft(c, http.StatusOK, existing)
			return
		}
		draftID = body.RequestID
	}

	if body.UseAI {
		if s.ai == nil || !s.ai.Ready() {
			fail(c, http.StatusServiceUnavailable,
				"AI marking is not configured on this server. Set GEMINI_API_KEY, or use the matching engine.")
			return
		}
		if !s.planAllowsMore(c, domain.LimitAIPagesPerMonth, s.aiPagesThisMonth(c)) {
			refusePlanLimit(c, domain.LimitAIPagesPerMonth)
			return
		}
		if !s.reserveAICredit(c, draftID) {
			return
		}
		draft := s.pendingAIDraft(draftID, scheme, kind, body.SubmissionID, st, classID, u,
			source, body.OcrJobIDs, questions, answers, unassigned)
		if writeFailed(c, s.db(c).SaveMarkingDraft(draft)) {
			s.settleAICredit(draftID, false, "draft could not be saved")
			return
		}
		for _, d := range previous {
			if d.Status == domain.DraftStatusDraft || d.Status == domain.DraftStatusProcessing {
				_ = s.db(c).SetMarkingDraftStatus(d.ID, domain.DraftStatusDiscarded)
				s.settleAICredit(d.ID, false, "draft replaced")
			}
		}
		s.audit(c, "marking.ai.queued", draft.ID,
			fmt.Sprintf("Queued AI evaluation for %s against scheme v%d (%d questions)",
				st.FullName(), scheme.Version, len(questions)), "")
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

	result := matching.MarkScript(questions, answers, unassigned)
	draft := domain.MarkingDraft{
		ID:            draftID,
		SchemeID:      scheme.ID,
		SchemeVersion: scheme.Version,
		TargetKind:    kind,
		SubmissionID:  body.SubmissionID,
		StudentID:     st.ID,
		ClassID:       classID,
		SourceText:    source,
		OcrJobIDs:     append([]string{}, body.OcrJobIDs...),
		Unassigned:    result.Unassigned,
		Status:        domain.DraftStatusDraft,
		DraftTotal:    result.DraftTotal,
		MaxTotal:      result.MaxTotal,
		NeedsReview:   result.NeedsReview,
		CreatedBy:     u.ID,
		CreatedAt:     now(),
		Evaluator:     domain.DraftEvaluatorMatching,
		Answers:       draftAnswers(result),
	}
	attachExpectedAnswers(&draft, questions)
	if writeFailed(c, s.db(c).SaveMarkingDraft(draft)) {
		return
	}
	for _, d := range previous {
		if d.Status == domain.DraftStatusDraft || d.Status == domain.DraftStatusProcessing {
			_ = s.db(c).SetMarkingDraftStatus(d.ID, domain.DraftStatusDiscarded)
		}
	}
	s.audit(c, "marking.draft", draft.ID, fmt.Sprintf("Drafted %s/%s for %s against scheme v%d (%d to review)",
		formatMarks(draft.DraftTotal), formatMarks(draft.MaxTotal), st.FullName(), scheme.Version, draft.NeedsReview), "")
	respondDraft(c, http.StatusCreated, draft)
}

// checkDraftSubmission confirms the paper exists, belongs to this student and
// is for the scheme's assessment or assignment. It returns the draft's target
// kind and the paper's server id, or a message saying what is wrong.
func (s *Server) checkDraftSubmission(c *gin.Context, scheme domain.MarkingScheme, submissionID, studentID string) (string, string, string) {
	if scheme.AssessmentID != "" {
		sub, ok := s.db(c).SubmissionFor(scheme.AssessmentID, studentID)
		if !ok || (submissionID != "" && sub.ID != submissionID) {
			return "", "", "No such submission from this student for the scheme's assessment"
		}
		return domain.DraftTargetAssessment, sub.ID, ""
	}
	if submissionID == "" {
		return "", "", "submissionId is required for an assignment"
	}
	rec, ok := s.db(c).RecordByID(domain.RecordAssignmentSubmissions, submissionID)
	if !ok {
		return "", "", "No such submission from this student for the scheme's assignment"
	}
	var data struct {
		AssignmentID string `json:"assignmentId"`
		StudentID    string `json:"studentId"`
	}
	if json.Unmarshal(rec.Data, &data) != nil || data.AssignmentID != scheme.AssignmentID || data.StudentID != studentID {
		return "", "", "No such submission from this student for the scheme's assignment"
	}
	return domain.DraftTargetAssignment, submissionID, ""
}

// confirmedReading joins the teacher-confirmed text of the caller's own OCR
// jobs, in the order given. A reading nobody has confirmed is refused, never
// marked: OCR output is not trusted as an answer until a teacher says so.
func (s *Server) confirmedReading(c *gin.Context, u domain.User, ids []string) (string, string) {
	var parts []string
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		rec, ok := s.db(c).RecordByID(domain.RecordOcrJobs, id)
		if !ok || rec.OwnerID != u.ID {
			return "", fmt.Sprintf("OCR reading %s was not found among your readings; it may not have synced yet", id)
		}
		var job struct {
			Status       string  `json:"status"`
			Text         string  `json:"text"`
			ReviewedText *string `json:"reviewedText"`
			ConfirmedAt  *string `json:"confirmedAt"`
		}
		if json.Unmarshal(rec.Data, &job) != nil {
			return "", fmt.Sprintf("OCR reading %s could not be read", id)
		}
		if job.Status != "confirmed" || job.ConfirmedAt == nil || *job.ConfirmedAt == "" {
			return "", fmt.Sprintf("OCR reading %s has not been confirmed by a teacher yet", id)
		}
		text := job.Text
		if job.ReviewedText != nil {
			text = *job.ReviewedText
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, "\n"), ""
}

// draftAnswers converts the engine's result to the stored form.
func draftAnswers(r matching.Result) []domain.MarkingDraftAnswer {
	out := make([]domain.MarkingDraftAnswer, 0, len(r.Questions))
	for _, q := range r.Questions {
		steps := make([]domain.DraftStep, 0, len(q.Steps))
		for _, st := range q.Steps {
			steps = append(steps, domain.DraftStep{StepID: st.StepID, Type: st.Type, Criteria: st.Criteria,
				Marks: st.Marks, Awarded: st.Awarded, Status: string(st.Status)})
		}
		working := q.Working
		if working == nil {
			working = []string{}
		}
		out = append(out, domain.MarkingDraftAnswer{
			SchemeQuestionID: q.SchemeQuestionID,
			QuestionNumber:   q.QuestionNumber,
			StudentAnswer:    q.StudentAnswer,
			Working:          working,
			DraftMarks:       q.DraftMarks,
			TotalMarks:       q.TotalMarks,
			Method:           string(q.Method),
			MatchedText:      q.MatchedText,
			MatchedAnswerID:  q.MatchedAnswerID,
			MisconceptionID:  q.MisconceptionID,
			LikelyCause:      q.LikelyCause,
			NeedsReview:      q.NeedsReview,
			Reasons:          q.Reasons,
			Steps:            steps,
		})
	}
	return out
}

// attachExpectedAnswers puts the scheme's expected answer beside each drafted
// question, so the review screen can show the evidence without a second read.
func attachExpectedAnswers(d *domain.MarkingDraft, questions []domain.SchemeQuestion) {
	byID := map[string]string{}
	for _, q := range questions {
		byID[q.ID] = expectedAnswerText(q)
	}
	for i := range d.Answers {
		d.Answers[i].ExpectedAnswer = byID[d.Answers[i].SchemeQuestionID]
	}
}

// listMarkingDrafts returns a paper's drafts (?submissionId=, with answers,
// newest last) or the review queue (?status=draft, headers only) for the
// classes the caller marks.
func (s *Server) listMarkingDrafts(c *gin.Context) {
	u := currentUser(c)
	submissionID, status := c.Query("submissionId"), c.Query("status")
	var drafts []domain.MarkingDraft
	switch {
	case submissionID != "":
		drafts = s.db(c).MarkingDraftsForSubmission(submissionID)
	case status == domain.DraftStatusDraft || status == domain.DraftStatusFinalized ||
		status == domain.DraftStatusProcessing || status == domain.DraftStatusFailed:
		drafts = s.db(c).MarkingDraftsWithStatus(status)
	default:
		fail(c, http.StatusBadRequest, "Give submissionId, or status=draft|finalized|processing|failed")
		return
	}
	out := []draftResponse{}
	for _, d := range drafts {
		if s.teacherCoversClass(c, u, d.ClassID) {
			out = append(out, toDraftResponse(d))
		}
	}
	sendJSON(c, out)
}

// finalizeRequest carries the teacher's decision for every question.
type finalizeRequest struct {
	Marks []struct {
		SchemeQuestionID string  `json:"schemeQuestionId"`
		Marks            float64 `json:"marks"`
		Note             string  `json:"note"`
		// Answer is the teacher's correction of the extracted text. Optional;
		// empty leaves the engine's reading untouched.
		Answer string `json:"answer"`
	} `json:"marks"`
}

// finalizeMarkingDraft records a reviewed draft as the paper's marks. It is
// the only way a draft becomes marks, and it needs an explicit mark for
// every question: there is no "accept the draft" shortcut on the server, so
// a client cannot finalize what the teacher has not seen.
func (s *Server) finalizeMarkingDraft(c *gin.Context) {
	u := currentUser(c)
	d, ok := s.db(c).MarkingDraftByID(c.Param("id"))
	if !ok || !s.teacherCoversClass(c, u, d.ClassID) {
		fail(c, http.StatusNotFound, "Draft not found")
		return
	}
	// Authorization comes first: finalizing writes the marks, so it is scoped
	// by the assessment type as well as by class — classroom work stays with
	// its owning teacher (canFinalizeDraft), exam work stays with the leaders
	// who may create it.
	scheme, ok := s.db(c).MarkingSchemeByID(d.SchemeID)
	if !ok {
		fail(c, http.StatusConflict, "The scheme this draft used no longer exists")
		return
	}
	_, assessmentType := s.schemeTarget(c, scheme)
	if !canFinalizeDraft(u, d.ClassID, assessmentType) {
		// A leader who reopened this paper is allowed to finish the correction
		// even when the paper would normally be the owning teacher's alone.
		if !(isLeader(u) && d.ReopenedBy != "") {
			if assessmentType == "" {
				fail(c, http.StatusForbidden,
					"Classroom work is finalized by the teacher whose class it is")
			} else {
				fail(c, http.StatusForbidden,
					"Only the teacher whose class this is can finalize a "+assessmentType+" draft")
			}
			return
		}
	}
	if d.Status != domain.DraftStatusDraft {
		fail(c, http.StatusConflict, "Only a current draft can be finalized (this one is "+d.Status+")")
		return
	}
	var body finalizeRequest
	if !bind(c, &body) {
		return
	}
	decided := map[string]int{}
	for i, m := range body.Marks {
		if _, dup := decided[m.SchemeQuestionID]; dup {
			fail(c, http.StatusBadRequest, "Each question may be given only one mark")
			return
		}
		decided[m.SchemeQuestionID] = i
	}
	if len(decided) != len(d.Answers) {
		fail(c, http.StatusBadRequest, "Give a final mark for every question before finalizing")
		return
	}
	for i := range d.Answers {
		a := &d.Answers[i]
		j, ok := decided[a.SchemeQuestionID]
		if !ok {
			fail(c, http.StatusBadRequest, fmt.Sprintf("Question %d has no final mark", a.QuestionNumber))
			return
		}
		m := body.Marks[j]
		if _, cents := cents(m.Marks); !cents || m.Marks < 0 || m.Marks > a.TotalMarks {
			fail(c, http.StatusBadRequest, fmt.Sprintf(
				"Question %d: the mark must be between 0 and %s, with at most two decimal places",
				a.QuestionNumber, formatMarks(a.TotalMarks)))
			return
		}
		v := m.Marks
		a.FinalMarks = &v
		a.TeacherNote = strings.TrimSpace(m.Note)
		a.CorrectedAnswer = strings.TrimSpace(m.Answer)
	}

	d.Status = domain.DraftStatusFinalized
	d.FinalizedBy = u.ID
	d.FinalizedAt = now()

	// An assessment paper's recorded score is updated to exactly what the
	// teacher finalized. An assignment has no other mark store: the
	// finalized draft is its record.
	var previous *domain.Submission
	if d.TargetKind == domain.DraftTargetAssessment {
		sub, msg := s.finalizedSubmission(c, scheme, d)
		if msg != "" {
			fail(c, http.StatusConflict, msg)
			return
		}
		if old, found := s.db(c).SubmissionFor(sub.AssessmentID, sub.StudentID); found {
			previous = &old
		}
		if writeFailed(c, s.db(c).SaveSubmission(sub)) {
			return
		}
	}
	if err := s.db(c).SaveMarkingDraft(d); err != nil {
		if previous != nil {
			_ = s.db(c).SaveSubmission(*previous) // keep the recorded marks as they were
		}
		writeFailed(c, err)
		return
	}

	st, _ := s.db(c).StudentByID(d.StudentID)
	total := d.FinalTotal()
	if st.ParentUserID != "" {
		body := ""
		if s.db(c).School().ParentsWaitForPublication() {
			body = "Marks for " + st.FullName() + " have been recorded. They will appear after the school releases the report card."
		} else {
			var pct float64
			if d.MaxTotal > 0 {
				pct = 100 * total / d.MaxTotal
			}
			scheme := gradingSchemeFor(s.db(c), st.ID, d.ClassID, s.db(c).Term())
			body = st.FullName() + " scored " + formatMarks(total) + "/" + formatMarks(d.MaxTotal) +
				" (" + scheme.BandFor(pct).Grade + ")."
		}
		s.notify(c, st.ParentUserID, domain.NotifMarking, "Work marked", body, st.ID)
	}
	if d.TargetKind == domain.DraftTargetAssessment {
		if a, ok := s.db(c).AssessmentByID(scheme.AssessmentID); ok {
			s.notifyReportCardStale(c, st, termForDate(s.db(c), st.SchoolID, a.Date), u.ID)
		}
	} else {
		s.notifyReportCardStale(c, st, s.db(c).Term(), u.ID)
	}
	overridden := 0
	for _, a := range d.Answers {
		if *a.FinalMarks != a.DraftMarks {
			overridden++
		}
	}
	s.audit(c, "marking.finalize", d.ID, fmt.Sprintf("Finalized %s/%s for %s (%d of %d marks changed from the draft)",
		formatMarks(total), formatMarks(d.MaxTotal), st.FullName(), overridden, len(d.Answers)), "")
	respondDraft(c, http.StatusOK, d)
}

// reopenMarkingDraft returns a finalized paper to review so a teacher can
// correct an approved mark. The recorded result stays in place until the paper
// is finalized again; reopening only changes the draft's status and records
// the previous marks in the audit trail.
func (s *Server) reopenMarkingDraft(c *gin.Context) {
	u := currentUser(c)
	d, ok := s.db(c).MarkingDraftByID(c.Param("id"))
	if !ok || !s.teacherCoversClass(c, u, d.ClassID) {
		fail(c, http.StatusNotFound, "Draft not found")
		return
	}
	scheme, ok := s.db(c).MarkingSchemeByID(d.SchemeID)
	if !ok {
		fail(c, http.StatusConflict, "The scheme this draft used no longer exists")
		return
	}
	_, assessmentType := s.schemeTarget(c, scheme)
	// A leader may authorize a correction of a paper they would not normally
	// finalize (for example a classroom exercise in a finished term). The
	// ReopenedBy marker below lets the finalize step accept that correction.
	if !canFinalizeDraft(u, d.ClassID, assessmentType) && !isLeader(u) {
		fail(c, http.StatusForbidden, "Only the teacher whose class this is, or a school leader, can reopen this paper")
		return
	}
	if d.Status != domain.DraftStatusFinalized {
		fail(c, http.StatusConflict, "Only a finalized paper can be reopened")
		return
	}

	// A finished term is a historical record. A leader may still authorize a
	// correction, but not every teacher may edit a closed term.
	previous := ""
	if scheme.AssessmentID != "" {
		a, ok := s.db(c).AssessmentByID(scheme.AssessmentID)
		if !ok {
			fail(c, http.StatusConflict, "The assessment this draft marks no longer exists")
			return
		}
		if s.termFinished(c, a.Date) && !isLeader(u) {
			fail(c, http.StatusForbidden, "This term is finished; ask a school leader to authorize the correction")
			return
		}
		if sub, found := s.db(c).SubmissionFor(a.ID, d.StudentID); found {
			marks, _ := json.Marshal(sub.TeacherMarks)
			previous = fmt.Sprintf(" (previous %s/%s, question marks %s)",
				formatMarks(sub.Earned), formatMarks(a.EffectiveTotal()), string(marks))
		}
	} else {
		previous = fmt.Sprintf(" (previous %s/%s)",
			formatMarks(d.FinalTotal()), formatMarks(d.MaxTotal))
	}

	d.Status = domain.DraftStatusDraft
	d.FinalizedBy = ""
	d.FinalizedAt = ""
	if isLeader(u) {
		d.ReopenedBy = u.ID
		d.ReopenedAt = now()
	} else {
		d.ReopenedBy = ""
		d.ReopenedAt = ""
	}
	if writeFailed(c, s.db(c).SaveMarkingDraft(d)) {
		return
	}
	auditAs(s.db(c), u.Name, "marking.reopen", d.ID,
		"Reopened a finalized paper for correction"+previous, "")
	respondDraft(c, http.StatusOK, d)
}

// finalizedSubmission applies a finalized draft to the paper's submission.
// Scheme question n is the assessment's question n, so the scheme must have
// the same number of questions with the same marks — otherwise the recorded
// score could not equal what the teacher finalized, and nothing is written.
func (s *Server) finalizedSubmission(c *gin.Context, scheme domain.MarkingScheme, d domain.MarkingDraft) (domain.Submission, string) {
	a, ok := s.db(c).AssessmentByID(scheme.AssessmentID)
	if !ok {
		return domain.Submission{}, "The assessment this draft marks no longer exists"
	}
	sub, ok := s.db(c).SubmissionFor(a.ID, d.StudentID)
	if !ok || sub.ID != d.SubmissionID {
		return domain.Submission{}, "The paper this draft marks has been replaced; draft it again"
	}
	if len(d.Answers) != len(a.Questions) {
		return domain.Submission{}, fmt.Sprintf(
			"The scheme has %d questions but the assessment has %d, so the marks cannot be recorded against it",
			len(d.Answers), len(a.Questions))
	}
	marks := map[string]float64{}
	for k, v := range sub.TeacherMarks {
		marks[k] = v
	}
	for _, ans := range d.Answers {
		n := ans.QuestionNumber
		if n < 1 || n > len(a.Questions) {
			return domain.Submission{}, fmt.Sprintf("Scheme question %d has no matching assessment question", n)
		}
		q := a.Questions[n-1]
		if q.Marks != ans.TotalMarks {
			return domain.Submission{}, fmt.Sprintf(
				"Question %d is worth %s in the scheme but %s in the assessment, so the mark cannot be recorded",
				n, formatMarks(ans.TotalMarks), formatMarks(q.Marks))
		}
		marks[q.ID] = *ans.FinalMarks
	}
	sub.TeacherMarks = marks
	sub.MarkingSchemeID = scheme.ID
	sub.MarkingSchemeVersion = scheme.Version
	if d.Evaluator == domain.DraftEvaluatorAI {
		sub.Source = domain.SourceAI
	} else if sub.Source == "" {
		sub.Source = domain.SourceOnline
	}
	sub.Earned = marking.ComputeEarned(a.Questions, sub.Answers, sub.TeacherMarks)
	return sub, ""
}

func (s *Server) getMarkingDraft(c *gin.Context) {
	d, ok := s.db(c).MarkingDraftByID(c.Param("id"))
	if !ok || !s.teacherCoversClass(c, currentUser(c), d.ClassID) {
		fail(c, http.StatusNotFound, "Draft not found")
		return
	}
	respondDraft(c, http.StatusOK, d)
}
