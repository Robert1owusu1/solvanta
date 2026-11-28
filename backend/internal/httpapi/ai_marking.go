package httpapi

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/ai"
	"solvanta/backend/internal/domain"
	"solvanta/backend/internal/matching"
	"solvanta/backend/internal/store"
)

// aiJob is one student's whole paper waiting for provider-backed evaluation.
// The durable queue stores only the draft id; the worker reloads the scheme and
// answers so a restart never depends on in-memory state.
type aiJob struct {
	st      store.Store
	actor   string
	draftID string
}

// pendingAIDraft builds the placeholder draft the teacher sees while the
// provider runs. It contains no proposed marks: only the question, the
// student's answer and the scheme's expected answer. A processing draft is
// never finalizable.
func (s *Server) pendingAIDraft(id string, scheme domain.MarkingScheme, kind, submissionID string,
	st domain.Student, classID string, u domain.User, source string, ocrJobIDs []string,
	questions []domain.SchemeQuestion, answers []matching.Answer, unassigned []string) domain.MarkingDraft {

	byNumber := map[int]matching.Answer{}
	var extra []string
	known := map[int]bool{}
	for _, q := range questions {
		known[q.QuestionNumber] = true
	}
	for _, a := range answers {
		if !known[a.QuestionNumber] {
			extra = append(extra, fmt.Sprintf("Q%d (not in the scheme): %s", a.QuestionNumber, a.Text))
			continue
		}
		byNumber[a.QuestionNumber] = a // a later answer is the student's correction
	}

	out := make([]domain.MarkingDraftAnswer, 0, len(questions))
	maxTotal := 0.0
	for _, q := range questions {
		a := byNumber[q.QuestionNumber]
		maxTotal += q.TotalMarks
		out = append(out, domain.MarkingDraftAnswer{
			SchemeQuestionID: q.ID,
			QuestionNumber:   q.QuestionNumber,
			StudentAnswer:    strings.TrimSpace(a.Text),
			Working:          append([]string{}, a.Working...),
			DraftMarks:       0,
			TotalMarks:       q.TotalMarks,
			Method:           "ai_pending",
			NeedsReview:      true,
			Reasons:          []string{"AI evaluation queued. No mark has been proposed yet."},
			ExpectedAnswer:   expectedAnswerText(q),
			Steps:            []domain.DraftStep{},
		})
	}
	return domain.MarkingDraft{
		ID:            id,
		SchemeID:      scheme.ID,
		SchemeVersion: scheme.Version,
		TargetKind:    kind,
		SubmissionID:  submissionID,
		StudentID:     st.ID,
		ClassID:       classID,
		SourceText:    source,
		OcrJobIDs:     append([]string{}, ocrJobIDs...),
		Unassigned:    append(append([]string{}, unassigned...), extra...),
		Status:        domain.DraftStatusProcessing,
		DraftTotal:    0,
		MaxTotal:      maxTotal,
		NeedsReview:   len(questions),
		CreatedBy:     u.ID,
		CreatedAt:     now(),
		Evaluator:     domain.DraftEvaluatorAI,
		Warnings:      []string{},
		Answers:       out,
	}
}

// enqueueAIJob persists a durable queue row. With AIInline it runs inside
// the request (tests and single-user development).
func (s *Server) enqueueAIJob(j aiJob) string {
	if s.ai == nil || !s.ai.Ready() {
		return "AI marking is not configured on this server."
	}
	if s.cfg.AIInline {
		s.runAIJob(j)
		return ""
	}
	job := domain.AIJob{
		ID:        newID("AIJ"),
		DraftID:   j.draftID,
		Status:    domain.AIJobQueued,
		CreatedAt: now(),
	}
	if err := j.st.SaveAIJob(job); err != nil {
		return "Could not queue the AI evaluation."
	}
	return ""
}

// aiPagesThisMonth counts distinct student papers with an AI usage row in the
// current billing month. A paper with many questions is still one page; a
// retry on the same paper does not consume a second allowance.
func (s *Server) aiPagesThisMonth(c *gin.Context) int {
	prefix := billingMonth()
	seen := map[string]bool{}
	for _, u := range s.db(c).AIUsage() {
		if u.StudentID == "" || !strings.HasPrefix(u.CreatedAt, prefix) {
			continue
		}
		key := u.AssessmentID + "|" + u.StudentID
		seen[key] = true
	}
	// A paper that is still being evaluated has not written a usage row yet.
	// Count it from the draft so a burst cannot start more papers than the
	// allowance before the first one finishes.
	for _, d := range s.db(c).MarkingDraftsWithStatus(domain.DraftStatusProcessing) {
		if d.Evaluator == domain.DraftEvaluatorAI && strings.HasPrefix(d.CreatedAt, prefix) {
			seen["draft|"+d.SubmissionID] = true
		}
	}
	return len(seen)
}

// aiWorker polls every tenant's durable queue. ClaimAIJob is atomic, so
// multiple processes may run this loop safely.
func (s *Server) aiWorker() {
	for {
		worked := false
		staleBefore := time.Now().Add(-10 * time.Minute).Format("2006-01-02 15:04")
		for _, schoolID := range s.tenants.Schools() {
			st, err := s.tenants.For(schoolID)
			if err != nil {
				continue
			}
			job, ok := st.ClaimAIJob(staleBefore)
			if !ok {
				continue
			}
			worked = true
			s.runQueuedAIJob(st, job)
		}
		if !worked {
			time.Sleep(2 * time.Second)
		}
	}
}

func (s *Server) runQueuedAIJob(st store.Store, job domain.AIJob) {
	defer func() {
		if r := recover(); r != nil {
			s.finishAIJob(st, job, fmt.Sprintf("panic: %v", r))
		}
	}()
	s.runAIJob(aiJob{st: st, actor: "worker", draftID: job.DraftID})
	d, ok := st.MarkingDraftByID(job.DraftID)
	if ok && (d.Status == domain.DraftStatusDraft || d.Status == domain.DraftStatusFailed) {
		job.Status = domain.AIJobDone
		job.LastError = ""
		job.FinishedAt = now()
		_ = st.SaveAIJob(job)
		return
	}
	s.finishAIJob(st, job, "the draft was not completed")
}

func (s *Server) finishAIJob(st store.Store, job domain.AIJob, message string) {
	job.LastError = message
	job.FinishedAt = now()
	if job.Attempts < 3 {
		job.Status = domain.AIJobQueued
		job.StartedAt = ""
	} else {
		job.Status = domain.AIJobFailed
		s.settleAICredit(job.DraftID, false, "AI job failed after retries")
	}
	_ = st.SaveAIJob(job)
}

// recoverAIJobs turns processing drafts left by an upgrade or crash into
// durable queue rows. Inline mode runs them immediately.
func (s *Server) recoverAIJobs(st store.Store) {
	for _, header := range st.MarkingDraftsWithStatus(domain.DraftStatusProcessing) {
		d, ok := st.MarkingDraftByID(header.ID)
		if !ok || d.Status != domain.DraftStatusProcessing || d.Evaluator != domain.DraftEvaluatorAI {
			continue
		}
		if s.cfg.AIInline {
			s.runAIJob(aiJob{st: st, actor: "recovery", draftID: d.ID})
			continue
		}
		exists := false
		for _, j := range st.AIJobs() {
			if j.DraftID == d.ID && (j.Status == domain.AIJobQueued || j.Status == domain.AIJobProcessing) {
				exists = true
				break
			}
		}
		if exists {
			continue
		}
		_ = st.SaveAIJob(domain.AIJob{
			ID: "AIJ-RECOVER-" + d.ID, DraftID: d.ID,
			Status: domain.AIJobQueued, CreatedAt: now(),
		})
	}
}

func (s *Server) recoverAllAIJobs() {
	for _, schoolID := range s.tenants.Schools() {
		if st, err := s.tenants.For(schoolID); err == nil {
			s.recoverAIJobs(st)
		}
	}
}

// runAIJob evaluates a processing draft and turns the validated result into
// draft marks. It never finalizes anything: the teacher still reviews and
// approves every mark.
func (s *Server) runAIJob(j aiJob) {
	draft, ok := j.st.MarkingDraftByID(j.draftID)
	if !ok || draft.Status != domain.DraftStatusProcessing {
		return
	}

	scheme, ok := j.st.MarkingSchemeByID(draft.SchemeID)
	if !ok {
		draft.Status = domain.DraftStatusFailed
		draft.Warnings = append(draft.Warnings, "The marking scheme this paper used no longer exists.")
		_ = j.st.SaveMarkingDraft(draft)
		s.settleAICredit(draft.ID, false, "marking scheme disappeared")
		return
	}
	questions := j.st.SchemeQuestions(scheme.ID)
	if len(questions) == 0 {
		draft.Status = domain.DraftStatusFailed
		draft.Warnings = append(draft.Warnings, "The marking scheme has no questions.")
		_ = j.st.SaveMarkingDraft(draft)
		s.settleAICredit(draft.ID, false, "marking scheme has no questions")
		return
	}
	types := map[int]string{}
	if scheme.AssessmentID != "" {
		if a, ok := j.st.AssessmentByID(scheme.AssessmentID); ok {
			for i, q := range a.Questions {
				types[i+1] = q.Type
			}
		}
	}

	timeout := s.ai.Config().PaperTimeout
	if timeout <= 0 {
		timeout = 8 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout+time.Minute)
	defer cancel()

	req := ai.PaperRequest{
		AssessmentID: scheme.AssessmentID,
		StudentID:    draft.StudentID,
		Questions:    make([]ai.Question, 0, len(questions)),
	}
	bySchemeID := map[string]domain.MarkingDraftAnswer{}
	for _, a := range draft.Answers {
		bySchemeID[a.SchemeQuestionID] = a
	}
	for _, q := range questions {
		a := bySchemeID[q.ID]
		typ := types[q.QuestionNumber]
		if typ == "" {
			typ = "shortAnswer"
		}
		req.Questions = append(req.Questions, ai.Question{
			Number:          q.QuestionNumber,
			Type:            typ,
			TotalMarks:      q.TotalMarks,
			StudentAnswer:   a.StudentAnswer,
			Working:         a.Working,
			Criteria:        criteriaFor(q),
			ExpectedAnswers: acceptedAnswerTexts(q),
			Misconceptions:  misconceptionTexts(q),
		})
	}

	res, err := s.ai.EvaluatePaper(ctx, req)
	// Save one usage row per attempt, even when the paper failed. The ledger
	// must show what was spent.
	for _, ev := range res.Evaluations {
		u := ev.Usage
		status := u.Status
		if status == "" {
			status = "error"
		}
		if e := j.st.SaveAIUsage(domain.AIUsage{
			ID:             newID("AIU"),
			AssessmentID:   scheme.AssessmentID,
			StudentID:      draft.StudentID,
			QuestionNumber: ev.QuestionNumber,
			Provider:       ai.ProviderGemini,
			Model:          firstNonEmpty(u.Model, ev.Model),
			PromptTokens:   u.PromptTokens,
			OutputTokens:   u.OutputTokens,
			TotalTokens:    u.TotalTokens,
			CostPesewas:    u.CostPesewas,
			DurationMS:     u.DurationMS,
			Retries:        u.Retries,
			Status:         status,
			Error:          u.Error,
			CreatedBy:      draft.CreatedBy,
			CreatedAt:      now(),
		}); e != nil {
			log.Printf("ai marking: usage row for draft %s: %v", draft.ID, e)
		}
	}

	// Apply evaluations by question number. A question the provider could not
	// evaluate stays at 0 with NeedsReview true; it is never a silent zero.
	byNumber := map[int]ai.Evaluation{}
	for _, ev := range res.Evaluations {
		byNumber[ev.QuestionNumber] = ev
	}
	okCount := 0
	confidenceSum := 0.0
	for i := range draft.Answers {
		a := &draft.Answers[i]
		ev, found := byNumber[a.QuestionNumber]
		if !found || ev.Usage.Status != "ok" {
			a.DraftMarks = 0
			a.Method = "ai_failed"
			a.Confidence = 0
			a.NeedsReview = true
			a.Reasons = []string{"AI evaluation did not complete for this question. No mark was proposed; review it manually."}
			a.Steps = []domain.DraftStep{}
			continue
		}
		okCount++
		confidenceSum += ev.Confidence
		a.DraftMarks = ev.ProposedMarks
		a.Method = "ai"
		a.Confidence = ev.Confidence
		a.NeedsReview = ev.NeedsReview
		a.Explanation = ev.Explanation
		a.Reasons = []string{}
		for _, m := range ev.Mistakes {
			if strings.TrimSpace(m) != "" {
				a.Reasons = append(a.Reasons, "Mistake: "+m)
			}
		}
		a.Steps = criterionSteps(questions, ev)
	}

	draft.DraftTotal = 0
	draft.NeedsReview = 0
	for _, a := range draft.Answers {
		draft.DraftTotal += a.DraftMarks
		if a.NeedsReview {
			draft.NeedsReview++
		}
	}
	draft.Evaluator = domain.DraftEvaluatorAI
	draft.AIModel = strings.Join(res.Usage.Models, ", ")
	draft.AICostPesewas = res.Usage.CostPesewas
	if okCount > 0 {
		draft.AIConfidence = round3(confidenceSum / float64(okCount))
	}
	draft.Warnings = append([]string{}, res.Usage.Warnings...)
	if err != nil {
		draft.Warnings = append(draft.Warnings, err.Error())
	}
	if okCount == 0 {
		draft.Status = domain.DraftStatusFailed
		if len(draft.Warnings) == 0 {
			draft.Warnings = []string{"AI evaluation failed. No marks were proposed."}
		}
	} else {
		draft.Status = domain.DraftStatusDraft
	}

	if err := j.st.SaveMarkingDraft(draft); err != nil {
		log.Printf("ai marking: save draft %s: %v", draft.ID, err)
		s.settleAICredit(draft.ID, false, "AI result could not be saved")
		return
	}
	if okCount > 0 {
		s.settleAICredit(draft.ID, true, "AI marking completed")
	} else {
		s.settleAICredit(draft.ID, false, "AI marking produced no marks")
	}
	auditAs(j.st, j.actor, "marking.ai.completed", draft.ID,
		fmt.Sprintf("AI evaluated %d of %d questions for %s against scheme v%d (%s/%s, %d pesewas)",
			okCount, len(draft.Answers), draft.StudentID, draft.SchemeVersion,
			formatMarks(draft.DraftTotal), formatMarks(draft.MaxTotal), draft.AICostPesewas), "")
	if okCount > 0 {
		j.st.AddNotification(domain.Notification{
			ID:        newID("NOTIF"),
			Kind:      domain.NotifMarking,
			Title:     "AI marks ready to review",
			Body:      fmt.Sprintf("%d of %d questions evaluated. Review and finalize the paper.", okCount, len(draft.Answers)),
			Timestamp: now(),
			StudentID: draft.StudentID,
			UserID:    draft.CreatedBy,
		})
	}
}

func criteriaFor(q domain.SchemeQuestion) []ai.Criterion {
	out := make([]ai.Criterion, 0, len(q.MarkBreakdown))
	for _, step := range q.MarkBreakdown {
		out = append(out, ai.Criterion{ID: step.ID, Text: step.Criteria, Marks: step.Marks})
	}
	return out
}

func acceptedAnswerTexts(q domain.SchemeQuestion) []string {
	out := make([]string, 0, len(q.AcceptedAnswers))
	for _, a := range q.AcceptedAnswers {
		if strings.TrimSpace(a.AnswerText) != "" {
			out = append(out, a.AnswerText)
		}
	}
	return out
}

func expectedAnswerText(q domain.SchemeQuestion) string {
	texts := acceptedAnswerTexts(q)
	if len(texts) == 0 {
		return ""
	}
	return strings.Join(texts, "; ")
}

func misconceptionTexts(q domain.SchemeQuestion) []string {
	out := make([]string, 0, len(q.Misconceptions))
	for _, m := range q.Misconceptions {
		if strings.TrimSpace(m.WrongAnswerPattern) != "" {
			out = append(out, m.WrongAnswerPattern+" — "+m.LikelyCause)
		}
	}
	return out
}

func criterionSteps(questions []domain.SchemeQuestion, ev ai.Evaluation) []domain.DraftStep {
	byID := map[string]domain.MarkBreakdownStep{}
	for _, q := range questions {
		if q.QuestionNumber != ev.QuestionNumber {
			continue
		}
		for _, step := range q.MarkBreakdown {
			byID[step.ID] = step
		}
	}
	out := make([]domain.DraftStep, 0, len(ev.Criteria))
	for _, c := range ev.Criteria {
		step, ok := byID[c.CriterionID]
		if !ok {
			continue
		}
		status := "not_awarded"
		if c.Awarded > 0 {
			status = "awarded"
		}
		if ev.NeedsReview {
			status = "needs_review"
		}
		out = append(out, domain.DraftStep{
			StepID:   step.ID,
			Type:     "criterion",
			Criteria: step.Criteria,
			Marks:    step.Marks,
			Awarded:  c.Awarded,
			Status:   status,
		})
	}
	return out
}

func round3(v float64) float64 {
	return float64(int(v*1000+0.5)) / 1000
}

// auditAs records an action without a Gin context, for background workers.
func auditAs(st store.Store, actor, action, target, detail, reason string) {
	st.AddAudit(domain.AuditEntry{
		ID:        newID("AUD"),
		Action:    action,
		Actor:     actor,
		Target:    target,
		Detail:    detail,
		Timestamp: now(),
		Reason:    reason,
	})
}

// aiStatus is the client's safe view of the provider configuration.
func (s *Server) aiStatus(c *gin.Context) {
	if s.ai == nil {
		sendJSON(c, ai.Status{UnavailableMessage: "AI marking is not configured"})
		return
	}
	sendJSON(c, s.ai.Status())
}

// aiUsageSummary is the administrator's view of AI spend.
type aiUsageSummary struct {
	Requests     int                      `json:"requests"`
	PromptTokens int                      `json:"promptTokens"`
	OutputTokens int                      `json:"outputTokens"`
	TotalTokens  int                      `json:"totalTokens"`
	CostPesewas  int                      `json:"costPesewas"`
	ByModel      map[string]aiUsageTotals `json:"byModel"`
	ByAssessment map[string]aiUsageTotals `json:"byAssessment"`
	ByStudent    map[string]aiUsageTotals `json:"byStudent"`
}

type aiUsageTotals struct {
	Requests     int `json:"requests"`
	PromptTokens int `json:"promptTokens"`
	OutputTokens int `json:"outputTokens"`
	TotalTokens  int `json:"totalTokens"`
	CostPesewas  int `json:"costPesewas"`
}

func (s *Server) aiUsage(c *gin.Context) {
	assessmentID := strings.TrimSpace(c.Query("assessmentId"))
	studentID := strings.TrimSpace(c.Query("studentId"))
	summary := aiUsageSummary{
		ByModel:      map[string]aiUsageTotals{},
		ByAssessment: map[string]aiUsageTotals{},
		ByStudent:    map[string]aiUsageTotals{},
	}
	for _, u := range s.db(c).AIUsage() {
		if assessmentID != "" && u.AssessmentID != assessmentID {
			continue
		}
		if studentID != "" && u.StudentID != studentID {
			continue
		}
		summary.Requests++
		summary.PromptTokens += u.PromptTokens
		summary.OutputTokens += u.OutputTokens
		summary.TotalTokens += u.TotalTokens
		summary.CostPesewas += u.CostPesewas
		model := firstNonEmpty(u.Model, "unknown")
		m := summary.ByModel[model]
		m.Requests++
		m.PromptTokens += u.PromptTokens
		m.OutputTokens += u.OutputTokens
		m.TotalTokens += u.TotalTokens
		m.CostPesewas += u.CostPesewas
		summary.ByModel[model] = m
		if u.AssessmentID != "" {
			a := summary.ByAssessment[u.AssessmentID]
			a.Requests++
			a.PromptTokens += u.PromptTokens
			a.OutputTokens += u.OutputTokens
			a.TotalTokens += u.TotalTokens
			a.CostPesewas += u.CostPesewas
			summary.ByAssessment[u.AssessmentID] = a
		}
		if u.StudentID != "" {
			st := summary.ByStudent[u.StudentID]
			st.Requests++
			st.PromptTokens += u.PromptTokens
			st.OutputTokens += u.OutputTokens
			st.TotalTokens += u.TotalTokens
			st.CostPesewas += u.CostPesewas
			summary.ByStudent[u.StudentID] = st
		}
	}
	sendJSON(c, summary)
}
