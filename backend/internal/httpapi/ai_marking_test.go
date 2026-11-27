package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"solvanta/backend/internal/ai"
	"solvanta/backend/internal/domain"
)

// fakeAIProvider turns the prompt back into a deterministic full-mark JSON
// evaluation. It exercises the real prompt, parser, validator and worker
// without a network call or an API key.
type fakeAIProvider struct {
	lowConfidence bool
}

var (
	fakeQuestionRE  = regexp.MustCompile(`(?m)^Question number:\s*(\d+)`)
	fakeMaxMarksRE  = regexp.MustCompile(`(?m)^Maximum marks:\s*([0-9.]+)`)
	fakeCriterionRE = regexp.MustCompile(`(?m)^- (\S+) \| .* \| ([0-9.]+) marks$`)
)

func (f fakeAIProvider) Generate(_ context.Context, model string, p ai.Prompt) (*ai.ProviderResponse, error) {
	number := 0
	if m := fakeQuestionRE.FindStringSubmatch(p.User); m != nil {
		number, _ = strconv.Atoi(m[1])
	}
	max := 0.0
	if m := fakeMaxMarksRE.FindStringSubmatch(p.User); m != nil {
		max, _ = strconv.ParseFloat(m[1], 64)
	}
	type criterion struct {
		CriterionID string  `json:"criterionId"`
		Awarded     float64 `json:"awarded"`
		Met         bool    `json:"met"`
	}
	criteria := []criterion{}
	total := 0.0
	for _, m := range fakeCriterionRE.FindAllStringSubmatch(p.User, -1) {
		marks, _ := strconv.ParseFloat(m[2], 64)
		criteria = append(criteria, criterion{CriterionID: m[1], Awarded: marks, Met: true})
		total += marks
	}
	if len(criteria) == 0 {
		total = max
	}
	confidence := 0.93
	if f.lowConfidence {
		confidence = 0.45
	}
	body, _ := json.Marshal(map[string]any{
		"questionNumber":             number,
		"interpretation":             "Answer read as written.",
		"proposedMarks":              total,
		"confidence":                 confidence,
		"needsReview":                f.lowConfidence,
		"explanation":                "Applied the marking scheme to the answer.",
		"mistakes":                   []string{},
		"alternativeInterpretations": []string{},
		"criteria":                   criteria,
	})
	return &ai.ProviderResponse{
		Text:         string(body),
		PromptTokens: 120,
		OutputTokens: 40,
		TotalTokens:  160,
		DurationMS:   9,
		RequestID:    "fake-" + model,
	}, nil
}

func aiTestConfig() ai.Config {
	return ai.Config{
		ComplexModel:   "fake-complex",
		EconomyModel:   "fake-economy",
		RoutingMode:    ai.RoutingAuto,
		MinConfidence:  0.72,
		RequestTimeout: 5 * time.Second,
		PaperTimeout:   10 * time.Second,
		Concurrency:    2,
	}
}

func TestAIDraftEvaluatesWholePaperAndRecordsUsage(t *testing.T) {
	r, st := newTestServerWithStore(t, Config{
		AI:       ai.NewWithProvider(aiTestConfig(), fakeAIProvider{}),
		AIInline: true,
	})
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")
	head := login(t, r, "head@school.gh", "head123")
	rec := do(r, "POST", "/api/assessments/ASSMT-MAT-HALF/marking-scheme",
		`{"assessmentId":"ASSMT-MAT-HALF","questions":`+matchingSchemeFixture+`}`, bearer(head))
	if rec.Code != http.StatusCreated {
		t.Fatalf("scheme: %d %s", rec.Code, rec.Body.String())
	}
	var scheme domain.MarkingScheme
	_ = json.Unmarshal(rec.Body.Bytes(), &scheme)

	body := fmt.Sprintf(`{"schemeId":%q,"studentId":"STU-002","requestId":"MDR-AI-1","useAi":true,
		"answers":[{"questionNumber":1,"text":"2/4"},{"questionNumber":2,"text":"3/8 m","working":["3/4 x 1/2"]},{"questionNumber":3,"text":"11/12"}]}`, scheme.ID)
	rec = do(r, "POST", "/api/marking-drafts", body, bearer(teacher))
	if rec.Code != http.StatusOK {
		t.Fatalf("AI draft: %d %s", rec.Code, rec.Body.String())
	}
	var d draftReply
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatalf("draft JSON: %v", err)
	}
	if d.Status != "draft" || d.Evaluator != "ai" {
		t.Fatalf("draft = %+v", d)
	}
	if len(d.Answers) != 3 || d.Answers[0].DraftMarks != 2 || d.Answers[1].DraftMarks != 3 || d.Answers[2].DraftMarks != 4 {
		t.Fatalf("AI marks = %+v", d.Answers)
	}
	if d.Answers[0].Explanation == "" || d.Answers[0].Confidence <= 0 {
		t.Fatalf("AI explanation/confidence missing: %+v", d.Answers[0])
	}
	if d.AIModel == "" || d.AIConfidence <= 0 {
		t.Fatalf("AI metadata missing: %+v", d)
	}
	usage := st.AIUsage()
	if len(usage) != 3 {
		t.Fatalf("usage rows = %d, want 3", len(usage))
	}
	if usage[0].StudentID != "STU-002" || usage[0].TotalTokens == 0 {
		t.Fatalf("usage row = %+v", usage[0])
	}

	// The same request id is idempotent: a retried create must not buy a
	// second evaluation.
	rec = do(r, "POST", "/api/marking-drafts", body, bearer(teacher))
	if rec.Code != http.StatusOK {
		t.Fatalf("retried AI draft: %d %s", rec.Code, rec.Body.String())
	}
	if got := len(st.AIUsage()); got != 3 {
		t.Fatalf("retry added usage rows: %d", got)
	}

	// The teacher still finalizes explicitly.
	rec = do(r, "POST", "/api/marking-drafts/"+d.ID+"/finalize",
		finalizeBody(d, map[int]float64{1: 2, 2: 3, 3: 4}, nil), bearer(teacher))
	if rec.Code != http.StatusOK {
		t.Fatalf("finalize AI draft: %d %s", rec.Code, rec.Body.String())
	}

	// Usage is visible to leaders, not to the teacher.
	rec = do(r, "GET", "/api/ai/usage", "", bearer(head))
	if rec.Code != http.StatusOK {
		t.Fatalf("usage as head: %d %s", rec.Code, rec.Body.String())
	}
	var summary aiUsageSummary
	_ = json.Unmarshal(rec.Body.Bytes(), &summary)
	if summary.Requests != 3 || summary.TotalTokens == 0 {
		t.Fatalf("usage summary = %+v", summary)
	}
	if rec := do(r, "GET", "/api/ai/usage", "", bearer(teacher)); rec.Code != http.StatusForbidden {
		t.Fatalf("teacher usage: %d, want 403", rec.Code)
	}
}

func TestAIDraftRefusedWhenNotConfigured(t *testing.T) {
	r := newTestServer(t, Config{})
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")
	head := login(t, r, "head@school.gh", "head123")
	scheme := createScheme(t, r, head, "ASSMT-MAT-HALF")
	rec := do(r, "POST", "/api/marking-drafts", fmt.Sprintf(
		`{"schemeId":%q,"studentId":"STU-002","useAi":true,"answers":[{"questionNumber":1,"text":"2/4"}]}`,
		scheme.ID), bearer(teacher))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured AI: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "GEMINI_API_KEY") {
		t.Fatalf("message does not say how to configure AI: %s", rec.Body.String())
	}
	// The deterministic path still works.
	rec = do(r, "POST", "/api/marking-drafts", fmt.Sprintf(
		`{"schemeId":%q,"studentId":"STU-002","answers":[{"questionNumber":1,"text":"2/4"},{"questionNumber":2,"text":"11/12"}]}`,
		scheme.ID), bearer(teacher))
	if rec.Code != http.StatusCreated {
		t.Fatalf("matching draft: %d %s", rec.Code, rec.Body.String())
	}
}

func TestAIStatusIsSafeAndUseful(t *testing.T) {
	r := newTestServer(t, Config{
		AI:       ai.NewWithProvider(aiTestConfig(), fakeAIProvider{}),
		AIInline: true,
	})
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")
	rec := do(r, "GET", "/api/ai/status", "", bearer(teacher))
	if rec.Code != http.StatusOK {
		t.Fatalf("status: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "apiKey") || strings.Contains(rec.Body.String(), "GEMINI") {
		t.Fatalf("status leaked configuration: %s", rec.Body.String())
	}
	var st ai.Status
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if !st.Ready || st.ComplexModel != "fake-complex" || st.PromptVersion == "" {
		t.Fatalf("status = %+v", st)
	}
}
