// Command markingaccuracy runs Solvanta's AI evaluator against a fixture of
// anonymized scripts with independently teacher-approved reference marks.
//
// It is not a unit test: it calls the configured provider (Gemini) and reports
// exact agreement, mean absolute error, false awards, missed marks, review
// rate, token usage and estimated cost. The teacher-approved fixture and the
// provider key are supplied by the operator; no reference marks are invented
// here.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"log"
	"math"
	"os"
	"time"

	"solvanta/backend/internal/ai"
)

type fixture struct {
	Papers []fixturePaper `json:"papers"`
}

type fixturePaper struct {
	ID           string            `json:"id"`
	StudentID    string            `json:"studentId"`
	AssessmentID string            `json:"assessmentId"`
	Questions    []fixtureQuestion `json:"questions"`
}

type fixtureQuestion struct {
	Number          int                `json:"number"`
	Type            string             `json:"type"`
	TotalMarks      float64            `json:"totalMarks"`
	StudentAnswer   string             `json:"studentAnswer"`
	Working         []string           `json:"working"`
	Criteria        []fixtureCriterion `json:"criteria"`
	ExpectedAnswers []string           `json:"expectedAnswers"`
	Misconceptions  []string           `json:"misconceptions"`
	ReferenceMarks  float64            `json:"referenceMarks"`
}

type fixtureCriterion struct {
	ID    string  `json:"id"`
	Text  string  `json:"text"`
	Marks float64 `json:"marks"`
}

type questionOutcome struct {
	Paper        string  `json:"paper"`
	Question     int     `json:"question"`
	Proposed     float64 `json:"proposed"`
	Reference    float64 `json:"reference"`
	Confidence   float64 `json:"confidence"`
	NeedsReview  bool    `json:"needsReview"`
	Model        string  `json:"model"`
	Error        string  `json:"error,omitempty"`
	PromptTokens int     `json:"promptTokens"`
	OutputTokens int     `json:"outputTokens"`
	CostPesewas  int     `json:"costPesewas"`
	DurationMS   int64   `json:"durationMs"`
}

type metrics struct {
	Papers         int               `json:"papers"`
	Questions      int               `json:"questions"`
	Evaluated      int               `json:"evaluated"`
	Errors         int               `json:"errors"`
	Exact          int               `json:"exact"`
	WithinHalfMark int               `json:"withinHalfMark"`
	FalseAwards    int               `json:"falseAwards"`
	MissedMarks    int               `json:"missedMarks"`
	ReviewFlagged  int               `json:"reviewFlagged"`
	MeanAbsError   float64           `json:"meanAbsoluteError"`
	ReviewRate     float64           `json:"reviewRate"`
	PromptTokens   int               `json:"promptTokens"`
	OutputTokens   int               `json:"outputTokens"`
	CostPesewas    int               `json:"costPesewas"`
	DurationMS     int64             `json:"durationMs"`
	ByModel        map[string]int    `json:"byModel"`
	Outcomes       []questionOutcome `json:"outcomes"`
}

func main() {
	path := flag.String("fixture", os.Getenv("AI_ACCURACY_FIXTURE"), "path to the reference-script fixture JSON")
	flag.Parse()
	if *path == "" {
		log.Fatal("set -fixture or AI_ACCURACY_FIXTURE to a reference-script fixture")
	}
	raw, err := os.ReadFile(*path)
	if err != nil {
		log.Fatalf("read fixture: %v", err)
	}
	var f fixture
	if err := json.Unmarshal(raw, &f); err != nil {
		log.Fatalf("parse fixture: %v", err)
	}
	engine := ai.FromEnv()
	if !engine.Ready() {
		log.Fatal("GEMINI_API_KEY is not set; live accuracy evaluation needs the provider")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	var outcomes []questionOutcome
	for _, p := range f.Papers {
		req := ai.PaperRequest{AssessmentID: p.AssessmentID, StudentID: p.StudentID}
		refs := map[int]float64{}
		for _, q := range p.Questions {
			refs[q.Number] = q.ReferenceMarks
			aiQ := ai.Question{
				Number: q.Number, Type: q.Type, TotalMarks: q.TotalMarks,
				StudentAnswer: q.StudentAnswer, Working: q.Working,
				ExpectedAnswers: q.ExpectedAnswers, Misconceptions: q.Misconceptions,
			}
			for _, c := range q.Criteria {
				aiQ.Criteria = append(aiQ.Criteria, ai.Criterion{ID: c.ID, Text: c.Text, Marks: c.Marks})
			}
			req.Questions = append(req.Questions, aiQ)
		}
		res, err := engine.EvaluatePaper(ctx, req)
		for _, ev := range res.Evaluations {
			o := questionOutcome{
				Paper: p.ID, Question: ev.QuestionNumber,
				Proposed: ev.ProposedMarks, Reference: refs[ev.QuestionNumber],
				Confidence: ev.Confidence, NeedsReview: ev.NeedsReview, Model: ev.Model,
				PromptTokens: ev.Usage.PromptTokens, OutputTokens: ev.Usage.OutputTokens,
				CostPesewas: ev.Usage.CostPesewas, DurationMS: ev.Usage.DurationMS,
			}
			if ev.Usage.Status != "ok" {
				o.Error = ev.Usage.Error
				if o.Error == "" {
					o.Error = ev.Usage.Status
				}
			}
			outcomes = append(outcomes, o)
		}
		if err != nil && len(res.Evaluations) == 0 {
			log.Printf("paper %s: %v", p.ID, err)
		}
	}
	m := computeMetrics(len(f.Papers), outcomes)
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(m); err != nil {
		log.Fatal(err)
	}
}

func computeMetrics(papers int, outcomes []questionOutcome) metrics {
	m := metrics{Papers: papers, ByModel: map[string]int{}, Outcomes: outcomes}
	var absSum float64
	for _, o := range outcomes {
		m.Questions++
		if o.Error != "" {
			m.Errors++
			continue
		}
		m.Evaluated++
		diff := o.Proposed - o.Reference
		absSum += math.Abs(diff)
		if math.Abs(diff) < 0.005 {
			m.Exact++
		}
		if math.Abs(diff) <= 0.5+1e-9 {
			m.WithinHalfMark++
		}
		if diff > 0.005 {
			m.FalseAwards++
		}
		if diff < -0.005 {
			m.MissedMarks++
		}
		if o.NeedsReview {
			m.ReviewFlagged++
		}
		m.PromptTokens += o.PromptTokens
		m.OutputTokens += o.OutputTokens
		m.CostPesewas += o.CostPesewas
		m.DurationMS += o.DurationMS
		model := o.Model
		if model == "" {
			model = "unknown"
		}
		m.ByModel[model]++
	}
	if m.Evaluated > 0 {
		m.MeanAbsError = round2(absSum / float64(m.Evaluated))
		m.ReviewRate = round3(float64(m.ReviewFlagged) / float64(m.Evaluated))
	}
	return m
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
func round3(v float64) float64 { return math.Round(v*1000) / 1000 }
