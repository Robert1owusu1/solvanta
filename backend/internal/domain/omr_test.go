package domain

import "testing"

// OMR (parity Phase 6d), domain rules. These pin the two decisions a scanned
// mark depends on: the key grades a reading without inventing answers, and a
// score is derived from the key and the assessment's max score, not typed in
// by the detector.

func validGrid() OmrGrid {
	return OmrGrid{Rows: 50, Cols: 5, BubbleRadiusPx: 12,
		StartX: 200, StartY: 400, StepX: 50, StepY: 35,
		Options: []string{"A", "B", "C", "D", "E"}}
}

func TestOmrGridValidation(t *testing.T) {
	if problem := validGrid().Problem(); problem != "" {
		t.Fatalf("valid grid refused: %s", problem)
	}
	cases := map[string]func(*OmrGrid){
		"no rows":            func(g *OmrGrid) { g.Rows = 0 },
		"one option":         func(g *OmrGrid) { g.Cols = 1 },
		"radius tiny":        func(g *OmrGrid) { g.BubbleRadiusPx = 1 },
		"no step gap":        func(g *OmrGrid) { g.StepX = 2 * g.BubbleRadiusPx },
		"label count":        func(g *OmrGrid) { g.Options = []string{"A", "B"} },
		"duplicate labels":   func(g *OmrGrid) { g.Options = []string{"A", "A", "C", "D", "E"} },
		"off the right edge": func(g *OmrGrid) { g.StartX = 1600 },
		"off the bottom":     func(g *OmrGrid) { g.StartY = 2300 },
	}
	for name, mutate := range cases {
		grid := validGrid()
		mutate(&grid)
		if grid.Problem() == "" {
			t.Errorf("%s: grid was accepted", name)
		}
	}

	// Columns default to A–E only when the count fits that ladder.
	g := OmrGrid{Rows: 2, Cols: 3}
	if cols := g.Columns(); len(cols) != 3 || cols[0] != "A" || cols[2] != "C" {
		t.Fatalf("default columns = %v", cols)
	}

	box := OmrIDBox{X: 100, Y: 100, Width: 300, Height: 60}
	if problem := box.Problem(); problem != "" {
		t.Fatalf("valid id box refused: %s", problem)
	}
	box.Width = 0
	if box.Problem() == "" {
		t.Fatal("a zero-width id box was accepted")
	}
}

func TestOmrAnswerKeyValidation(t *testing.T) {
	template := OmrTemplate{Grid: validGrid()}
	key := OmrAnswerKey{Answers: map[string]string{"1": "a", "2": "C", "50": "E"}}
	if problem := key.Problem(template); problem != "" {
		t.Fatalf("valid key refused: %s", problem)
	}
	if key.Answer(1) != "A" {
		t.Fatalf("answer 1 = %q, want A (normalised)", key.Answer(1))
	}
	if questions := key.Questions(); len(questions) != 3 ||
		questions[0] != 1 || questions[2] != 50 {
		t.Fatalf("questions = %v, want numeric order", questions)
	}

	bad := map[string]OmrAnswerKey{
		"empty":        {Answers: map[string]string{}},
		"off sheet":    {Answers: map[string]string{"51": "A"}},
		"bad option":   {Answers: map[string]string{"1": "Z"}},
		"not a number": {Answers: map[string]string{"one": "A"}},
	}
	for name, k := range bad {
		if k.Problem(template) == "" {
			t.Errorf("%s: key was accepted", name)
		}
	}
}

func TestGradeOmrDerivesTheScoreFromTheKey(t *testing.T) {
	key := map[string]string{"1": "A", "2": "B", "3": "C", "4": "D"}
	answers := map[string]string{"1": "A", "2": "B", "3": "A"} // 4 blank, 3 wrong

	grade := GradeOmr(key, answers, 20)
	if grade.Total != 4 || grade.Correct != 2 || grade.Incorrect != 1 || grade.Blank != 1 {
		t.Fatalf("grade = %+v, want 2 correct / 1 wrong / 1 blank of 4", grade)
	}
	if grade.Score != 10 || grade.Percent != 50 {
		t.Fatalf("score = %d / %d%%, want 10 of 20 / 50%%", grade.Score, grade.Percent)
	}

	// A correct paper always earns the whole max score, even when the key
	// covers fewer questions than the paper is marked out of.
	full := GradeOmr(key, map[string]string{"1": "a", "2": "b", "3": "c", "4": "d"}, 20)
	if full.Score != 20 || full.Percent != 100 || full.Correct != 4 {
		t.Fatalf("full paper = %+v, want 20 / 100%%", full)
	}

	// With no max score, one mark per question.
	bare := GradeOmr(key, map[string]string{"1": "A"}, 0)
	if bare.MaxScore != 4 || bare.Score != 1 {
		t.Fatalf("bare grade = %+v, want 1 of 4", bare)
	}

	// No key means no score: a detector reading alone is not a mark.
	if empty := GradeOmr(nil, answers, 20); empty.Score != 0 || empty.Total != 0 {
		t.Fatalf("empty key = %+v, want zero", empty)
	}
}

func TestOmrJobFinalAnswersKeepsCorrectionsBesideTheReading(t *testing.T) {
	job := OmrJob{
		Reading:     OmrReading{Answers: map[string]string{"1": "A", "2": "B"}},
		Corrections: map[string]string{"2": "c", " 3 ": "D", "4": ""},
	}
	final := job.FinalAnswers()
	if final["1"] != "A" || final["2"] != "C" || final["3"] != "D" {
		t.Fatalf("final answers = %v", final)
	}
	if _, ok := final["4"]; ok {
		t.Fatal("a blank correction must not clear a decided answer")
	}
	if job.Reading.Answers["2"] != "B" {
		t.Fatal("the reading itself must survive the correction")
	}
}

func TestSummariseOmrFoldsScoresAndJobs(t *testing.T) {
	scores := []OmrScore{
		{StudentID: "S1", Score: 40, Source: OmrSourceDetected},
		{StudentID: "S2", Score: 30, Source: OmrSourceReview},
		{StudentID: "S3", Score: 8, Source: OmrSourceManual},
	}
	jobs := []OmrJob{
		{Status: OmrStatusCompleted},
		{Status: OmrStatusReview},
		{Status: OmrStatusFailed},
	}
	got := SummariseOmr(40, scores, jobs)
	if got.Summary.StudentsScored != 3 || got.Summary.Highest != 40 ||
		got.Summary.Lowest != 8 {
		t.Fatalf("summary = %+v", got.Summary)
	}
	if got.Summary.AvgPct != 65 { // (100 + 75 + 20) / 3
		t.Fatalf("avg pct = %d, want 65", got.Summary.AvgPct)
	}
	if got.Summary.Completed != 1 || got.Summary.TotalJobs != 3 {
		t.Fatalf("jobs = %d/%d, want 1/3",
			got.Summary.Completed, got.Summary.TotalJobs)
	}
	counts := map[string]int{}
	for _, b := range got.Distribution {
		counts[b.Label] = b.Count
	}
	if counts["90-100"] != 1 || counts["70-79"] != 1 || counts["20-29"] != 1 {
		t.Fatalf("distribution = %v", counts)
	}

	// No scores is an honest zero, not a NaN average.
	empty := SummariseOmr(40, nil, nil)
	if empty.Summary.StudentsScored != 0 || empty.Summary.AvgPct != 0 {
		t.Fatalf("empty summary = %+v", empty.Summary)
	}
	if len(empty.Distribution) != 10 {
		t.Fatalf("distribution buckets = %d, want 10", len(empty.Distribution))
	}
}
