package ai

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

// Criterion is one scoring line from the teacher's marking scheme.
type Criterion struct {
	ID    string
	Text  string
	Marks float64
}

// Question is one question to evaluate. It carries no student name or other
// personal data: the provider sees the question, the scheme and the answer.
type Question struct {
	Number          int
	Type            string
	TotalMarks      float64
	StudentAnswer   string
	Working         []string
	Criteria        []Criterion
	ExpectedAnswers []string
	Misconceptions  []string
}

// PaperRequest is one student's whole paper.
type PaperRequest struct {
	AssessmentID string
	StudentID    string
	SubjectID    string
	Questions    []Question
}

// Prompt is split so the provider can send the trusted instructions as a
// system instruction and the untrusted answer as user content.
type Prompt struct {
	System string
	User   string
}

// ProviderResponse is one raw model response and its meter.
type ProviderResponse struct {
	Text         string
	PromptTokens int
	OutputTokens int
	TotalTokens  int
	DurationMS   int64
	RequestID    string
	Retries      int
}

// Provider is the replaceable AI transport. It must not interpret the answer.
type Provider interface {
	Generate(ctx context.Context, model string, p Prompt) (*ProviderResponse, error)
}

// ProviderError carries the HTTP status so routing can distinguish a missing
// model from a transient outage.
type ProviderError struct {
	StatusCode int
	Message    string
}

func (e *ProviderError) Error() string {
	return fmt.Sprintf("ai provider: %s", e.Message)
}

// EvaluationUsage is one attempt's usage, including a failed attempt.
type EvaluationUsage struct {
	Model        string
	PromptTokens int
	OutputTokens int
	TotalTokens  int
	CostPesewas  int
	DurationMS   int64
	Retries      int
	Status       string // ok | invalid | error
	Error        string
}

// CriterionDecision is the model's decision on one scoring line.
type CriterionDecision struct {
	CriterionID string  `json:"criterionId"`
	Awarded     float64 `json:"awarded"`
	Met         bool    `json:"met"`
	Comment     string  `json:"comment,omitempty"`
}

// Evaluation is a validated, structured assessment of one answer.
type Evaluation struct {
	QuestionNumber             int                 `json:"questionNumber"`
	Interpretation             string              `json:"interpretation"`
	ProposedMarks              float64             `json:"proposedMarks"`
	Confidence                 float64             `json:"confidence"`
	NeedsReview                bool                `json:"needsReview"`
	Explanation                string              `json:"explanation"`
	Mistakes                   []string            `json:"mistakes"`
	AlternativeInterpretations []string            `json:"alternativeInterpretations"`
	Criteria                   []CriterionDecision `json:"criteria"`
	Model                      string              `json:"model"`
	PromptVersion              string              `json:"promptVersion"`
	Warnings                   []string            `json:"warnings"`
	Usage                      EvaluationUsage     `json:"-"`
}

// Usage is the whole-paper meter.
type Usage struct {
	Models       []string `json:"models"`
	Requests     int      `json:"requests"`
	PromptTokens int      `json:"promptTokens"`
	OutputTokens int      `json:"outputTokens"`
	TotalTokens  int      `json:"totalTokens"`
	CostPesewas  int      `json:"costPesewas"`
	DurationMS   int64    `json:"durationMs"`
	Warnings     []string `json:"warnings,omitempty"`
}

// Result is a whole-paper evaluation. Evaluations are in question order.
type Result struct {
	Evaluations []Evaluation
	Usage       Usage
}

// Engine routes and validates evaluations.
type Engine struct {
	cfg      Config
	provider Provider
}

// New builds an engine. With no API key it is not ready and refuses work;
// the deterministic matching draft remains available.
func New(cfg Config) *Engine {
	e := &Engine{cfg: cfg}
	if strings.TrimSpace(cfg.APIKey) != "" {
		e.provider = NewGemini(cfg)
	}
	return e
}

// NewWithProvider builds an engine over a supplied provider. Used by tests and
// by deployments that wrap Gemini behind their own gateway.
func NewWithProvider(cfg Config, p Provider) *Engine {
	return &Engine{cfg: cfg, provider: p}
}

// Config returns the engine's configuration.
func (e *Engine) Config() Config {
	if e == nil {
		return Config{}
	}
	return e.cfg
}

// EvaluatePaper evaluates every question, preserving order. It returns a
// result even when some questions fail: those carry NeedsReview and a warning.
// It only returns an error when the whole paper could not be attempted.
func (e *Engine) EvaluatePaper(ctx context.Context, req PaperRequest) (Result, error) {
	if !e.Ready() {
		return Result{}, errors.New("AI marking is not configured")
	}
	if len(req.Questions) == 0 {
		return Result{}, errors.New("there are no questions to evaluate")
	}
	timeout := e.cfg.PaperTimeout
	if timeout <= 0 {
		timeout = 8 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	out := make([]Evaluation, len(req.Questions))
	usage := Usage{Models: []string{}}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, max(1, e.cfg.Concurrency))

	for i, q := range req.Questions {
		i, q := i, q
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				out[i] = failedEvaluation(q, "AI evaluation was cancelled before it ran")
				return
			}
			ev, eu := e.evaluateOne(ctx, q)
			out[i] = ev
			mu.Lock()
			usage.Requests++
			usage.PromptTokens += eu.PromptTokens
			usage.OutputTokens += eu.OutputTokens
			usage.TotalTokens += eu.TotalTokens
			usage.CostPesewas += eu.CostPesewas
			usage.DurationMS += eu.DurationMS
			if eu.Model != "" && !containsString(usage.Models, eu.Model) {
				usage.Models = append(usage.Models, eu.Model)
			}
			if ev.Usage.Error != "" {
				usage.Warnings = append(usage.Warnings, fmt.Sprintf("Q%d: %s", q.Number, ev.Usage.Error))
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	sort.Strings(usage.Models)

	// If every question failed, there is nothing a teacher can review; say so
	// rather than presenting a paper of zeroes as an AI result.
	ok := 0
	for _, ev := range out {
		if ev.Usage.Status == "ok" {
			ok++
		}
	}
	if ok == 0 {
		return Result{Evaluations: out, Usage: usage}, errors.New("AI evaluation failed for every question")
	}
	return Result{Evaluations: out, Usage: usage}, nil
}

// evaluateOne performs the economy attempt, validation, escalation and the
// explicitly configured fallback. It never silently substitutes a model.
func (e *Engine) evaluateOne(ctx context.Context, q Question) (Evaluation, EvaluationUsage) {
	model := e.chooseModel(q)
	ev, eu, err := e.attempt(ctx, q, model)

	// A good, confident result is done.
	if err == nil && !ev.NeedsReview && ev.Confidence >= e.cfg.MinConfidence {
		return ev, eu
	}

	// If the first attempt was already the complex model (or routing is
	// economy-only), there is no economy→complex escalation to make.
	if model == e.cfg.ComplexModel || e.cfg.RoutingMode == RoutingEconomy {
		if err != nil && isModelUnavailable(err) && e.canFallback(model) {
			return e.tryFallback(ctx, q, eu)
		}
		if err == nil {
			return ev, eu
		}
		return failedEvaluationWithUsage(q, err, eu), eu
	}

	// Escalate low-confidence or invalid economy results to the complex model.
	complexEv, complexUsage, complexErr := e.attempt(ctx, q, e.cfg.ComplexModel)
	combined := combineUsage(eu, complexUsage)
	if complexErr == nil {
		complexEv.Usage = combined
		return complexEv, combined
	}
	if isModelUnavailable(complexErr) && e.canFallback(e.cfg.ComplexModel) {
		fbEv, fbUsage, fbErr := e.attempt(ctx, q, e.cfg.FallbackModel)
		combined = combineUsage(combined, fbUsage)
		if fbErr == nil {
			fbEv.Usage = combined
			fbEv.Warnings = append(fbEv.Warnings,
				fmt.Sprintf("%s was unavailable; the configured fallback %s produced this evaluation.", e.cfg.ComplexModel, e.cfg.FallbackModel))
			return fbEv, combined
		}
	}
	return failedEvaluationWithUsage(q, complexErr, combined), combined
}

// tryFallback handles a first attempt that was already the complex model.
func (e *Engine) tryFallback(ctx context.Context, q Question, previous EvaluationUsage) (Evaluation, EvaluationUsage) {
	fbEv, fbUsage, fbErr := e.attempt(ctx, q, e.cfg.FallbackModel)
	combined := combineUsage(previous, fbUsage)
	if fbErr == nil {
		fbEv.Usage = combined
		fbEv.Warnings = append(fbEv.Warnings,
			fmt.Sprintf("The primary model was unavailable; the configured fallback %s produced this evaluation.", e.cfg.FallbackModel))
		return fbEv, combined
	}
	return failedEvaluationWithUsage(q, fbErr, combined), combined
}

func (e *Engine) canFallback(model string) bool {
	return e.cfg.FallbackModel != "" && e.cfg.FallbackModel != model
}

func combineUsage(a, b EvaluationUsage) EvaluationUsage {
	a.Model = b.Model
	a.PromptTokens += b.PromptTokens
	a.OutputTokens += b.OutputTokens
	a.TotalTokens += b.TotalTokens
	a.CostPesewas += b.CostPesewas
	a.DurationMS += b.DurationMS
	a.Retries += b.Retries
	a.Status = b.Status
	a.Error = b.Error
	return a
}

func isModelUnavailable(err error) bool {
	var pe *ProviderError
	if !errors.As(err, &pe) {
		return false
	}
	return pe.StatusCode == 404 || strings.Contains(strings.ToLower(pe.Message), "not found") ||
		strings.Contains(strings.ToLower(pe.Message), "not supported")
}

func (e *Engine) attempt(ctx context.Context, q Question, model string) (Evaluation, EvaluationUsage, error) {
	if model == "" {
		return Evaluation{}, EvaluationUsage{}, errors.New("no AI model is configured")
	}
	reqCtx := ctx
	cancel := func() {}
	if e.cfg.RequestTimeout > 0 {
		reqCtx, cancel = context.WithTimeout(ctx, e.cfg.RequestTimeout)
	}
	defer cancel()

	start := time.Now()
	resp, err := e.provider.Generate(reqCtx, model, buildPrompt(q))
	if err != nil {
		eu := EvaluationUsage{
			Model:      model,
			DurationMS: time.Since(start).Milliseconds(),
			Status:     "error",
			Error:      humanProviderError(err, model),
		}
		return Evaluation{}, eu, err
	}
	eu := EvaluationUsage{
		Model:        model,
		PromptTokens: resp.PromptTokens,
		OutputTokens: resp.OutputTokens,
		TotalTokens:  resp.TotalTokens,
		DurationMS:   resp.DurationMS,
		Retries:      resp.Retries,
		Status:       "ok",
	}
	if eu.DurationMS == 0 {
		eu.DurationMS = time.Since(start).Milliseconds()
	}
	// Tokens were billed whether or not the output validates.
	eu.CostPesewas = costPesewas(e.cfg, model, eu.PromptTokens, eu.OutputTokens)
	ev, err := parseEvaluation(resp.Text, q)
	if err != nil {
		eu.Status = "invalid"
		eu.Error = err.Error()
		return Evaluation{}, eu, err
	}
	if err := e.validate(q, ev); err != nil {
		eu.Status = "invalid"
		eu.Error = err.Error()
		return Evaluation{}, eu, err
	}
	ev.Model = model
	ev.PromptVersion = PromptVersion
	ev.Usage = eu
	if ev.Confidence < e.cfg.MinConfidence && !ev.NeedsReview {
		ev.NeedsReview = true
		ev.Warnings = append(ev.Warnings, fmt.Sprintf("Confidence %.0f%% is below the review threshold.", ev.Confidence*100))
	}
	return ev, eu, nil
}

// validate enforces the scoring rules the model must obey. AI never sets an
// official mark; this only decides whether a proposal is safe to show.
func (e *Engine) validate(q Question, ev Evaluation) error {
	if ev.QuestionNumber != q.Number {
		return fmt.Errorf("the model answered question %d instead of %d", ev.QuestionNumber, q.Number)
	}
	if ev.ProposedMarks < 0 || ev.ProposedMarks > q.TotalMarks+1e-9 {
		return fmt.Errorf("proposed mark %s is outside 0..%s", fmtMarks(ev.ProposedMarks), fmtMarks(q.TotalMarks))
	}
	if ev.Confidence < 0 || ev.Confidence > 1 {
		return fmt.Errorf("confidence %.2f is outside 0..1", ev.Confidence)
	}
	if strings.TrimSpace(ev.Explanation) == "" {
		return errors.New("the model gave no explanation")
	}
	if strings.TrimSpace(q.StudentAnswer) == "" && ev.ProposedMarks > 0 {
		return errors.New("a blank answer cannot receive marks")
	}
	if len(q.Criteria) > 0 {
		if len(ev.Criteria) != len(q.Criteria) {
			return fmt.Errorf("the model returned %d criterion decisions for %d criteria", len(ev.Criteria), len(q.Criteria))
		}
		sum := 0.0
		seen := map[string]bool{}
		allowed := map[string]float64{}
		for _, c := range q.Criteria {
			allowed[c.ID] = c.Marks
		}
		for _, c := range ev.Criteria {
			if seen[c.CriterionID] {
				return fmt.Errorf("criterion %s appears more than once", c.CriterionID)
			}
			seen[c.CriterionID] = true
			max, ok := allowed[c.CriterionID]
			if !ok {
				return fmt.Errorf("criterion %s is not in the marking scheme", c.CriterionID)
			}
			if c.Awarded < 0 || c.Awarded > max+1e-9 {
				return fmt.Errorf("criterion %s award %s is outside 0..%s", c.CriterionID, fmtMarks(c.Awarded), fmtMarks(max))
			}
			sum += c.Awarded
		}
		if math.Abs(sum-ev.ProposedMarks) > 0.011 {
			return fmt.Errorf("criterion awards total %s but the proposed mark is %s", fmtMarks(sum), fmtMarks(ev.ProposedMarks))
		}
	}
	return nil
}

func (e *Engine) chooseModel(q Question) string {
	switch e.cfg.RoutingMode {
	case RoutingEconomy:
		return e.cfg.EconomyModel
	case RoutingComplex:
		return e.cfg.ComplexModel
	}
	if isComplexQuestion(q) {
		return e.cfg.ComplexModel
	}
	return e.cfg.EconomyModel
}

func isComplexQuestion(q Question) bool {
	switch strings.ToLower(strings.TrimSpace(q.Type)) {
	case "essay", "structured", "practical", "diagram":
		return true
	case "math", "mathematics":
		return len(q.Working) > 0 || q.TotalMarks >= 4 || len(q.StudentAnswer) > 120
	}
	if q.TotalMarks >= 6 {
		return true
	}
	if len(q.Working) > 0 {
		return true
	}
	if len(q.Criteria) >= 3 {
		return true
	}
	if len(q.StudentAnswer) > 280 {
		return true
	}
	return false
}

func costPesewas(cfg Config, model string, promptTokens, outputTokens int) int {
	p := Price{Input: cfg.InputPricePesewasPerMTok, Output: cfg.OutputPricePesewasPerMTok}
	if v, ok := cfg.Pricing[model]; ok {
		if v.Input == 0 && v.Output == 0 {
			return 0
		}
		p = v
	}
	if p.Input == 0 && p.Output == 0 {
		return 0
	}
	// Integer arithmetic keeps the ledger stable across processes.
	cost := (promptTokens*p.Input + outputTokens*p.Output + 500_000) / 1_000_000
	return cost
}

func failedEvaluation(q Question, reason string) Evaluation {
	return Evaluation{
		QuestionNumber: q.Number,
		Interpretation: "",
		ProposedMarks:  0,
		Confidence:     0,
		NeedsReview:    true,
		Explanation:    "AI evaluation did not complete. No mark was proposed; review this answer manually.",
		Warnings:       []string{reason},
		Model:          "",
		PromptVersion:  PromptVersion,
		Usage: EvaluationUsage{
			Status: "error",
			Error:  reason,
		},
	}
}

func failedEvaluationWithUsage(q Question, err error, eu EvaluationUsage) Evaluation {
	ev := failedEvaluation(q, err.Error())
	ev.Usage = eu
	if ev.Usage.Status == "" {
		ev.Usage.Status = "error"
	}
	return ev
}

func humanProviderError(err error, model string) string {
	var pe *ProviderError
	if errors.As(err, &pe) {
		switch {
		case pe.StatusCode == 404:
			return fmt.Sprintf("model %s was not available: %s. Set AI_MODEL_COMPLEX/AI_MODEL_ECONOMY to a model your key can use.", model, pe.Message)
		case pe.StatusCode == 429:
			return "the AI provider rate-limited this request; try again shortly"
		default:
			return fmt.Sprintf("%s (HTTP %d)", pe.Message, pe.StatusCode)
		}
	}
	return err.Error()
}

func containsString(xs []string, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}

func fmtMarks(v float64) string {
	if math.Abs(v-math.Round(v)) < 1e-9 {
		return fmt.Sprintf("%.0f", v)
	}
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", v), "0"), ".")
}
