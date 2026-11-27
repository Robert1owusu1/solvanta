package main

import "testing"

func TestComputeMetrics(t *testing.T) {
	outcomes := []questionOutcome{
		{Paper: "P1", Question: 1, Proposed: 4, Reference: 4, Confidence: .95, PromptTokens: 10, OutputTokens: 2, CostPesewas: 1},
		{Paper: "P1", Question: 2, Proposed: 2, Reference: 3, NeedsReview: true, PromptTokens: 10, OutputTokens: 2, CostPesewas: 1},
		{Paper: "P1", Question: 3, Proposed: 0, Reference: 0, Error: "provider"},
	}
	m := computeMetrics(1, outcomes)
	if m.Questions != 3 || m.Evaluated != 2 || m.Errors != 1 {
		t.Fatalf("counts = %+v", m)
	}
	if m.Exact != 1 || m.MissedMarks != 1 || m.FalseAwards != 0 {
		t.Fatalf("agreement = %+v", m)
	}
	if m.MeanAbsError != 0.5 || m.ReviewRate != 0.5 {
		t.Fatalf("mae/review = %v/%v", m.MeanAbsError, m.ReviewRate)
	}
}
