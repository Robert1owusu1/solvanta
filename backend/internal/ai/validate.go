package ai

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
)

// parseEvaluation accepts the model's raw text, strips an accidental markdown
// fence, and decodes the required object. Malformed output is an error, never
// a zero mark.
func parseEvaluation(raw string, q Question) (Evaluation, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Evaluation{}, errors.New("the model returned an empty response")
	}
	// Gemini is asked for application/json, but a model may still wrap the
	// object in a fence. Strip only a complete outer fence; do not try to
	// repair arbitrary prose.
	if strings.HasPrefix(raw, "```") {
		raw = strings.TrimPrefix(raw, "```json")
		raw = strings.TrimPrefix(raw, "```")
		raw = strings.TrimSuffix(raw, "```")
		raw = strings.TrimSpace(raw)
	}
	var ev Evaluation
	if err := json.Unmarshal([]byte(raw), &ev); err != nil {
		// Some providers add wrapper text. Try a conservative single-object
		// extraction before failing.
		if inner := firstJSONObject(raw); inner != "" && inner != raw {
			if err2 := json.Unmarshal([]byte(inner), &ev); err2 == nil {
				return normalizeEvaluation(ev, q), nil
			}
		}
		return Evaluation{}, fmt.Errorf("the model did not return valid evaluation JSON: %w", err)
	}
	return normalizeEvaluation(ev, q), nil
}

func normalizeEvaluation(ev Evaluation, q Question) Evaluation {
	if ev.QuestionNumber == 0 {
		ev.QuestionNumber = q.Number
	}
	ev.ProposedMarks = round2(ev.ProposedMarks)
	ev.Confidence = math.Max(0, math.Min(1, ev.Confidence))
	if ev.Mistakes == nil {
		ev.Mistakes = []string{}
	}
	if ev.AlternativeInterpretations == nil {
		ev.AlternativeInterpretations = []string{}
	}
	if ev.Warnings == nil {
		ev.Warnings = []string{}
	}
	if ev.Criteria == nil {
		ev.Criteria = []CriterionDecision{}
	}
	for i := range ev.Criteria {
		ev.Criteria[i].Awarded = round2(ev.Criteria[i].Awarded)
	}
	return ev
}

// firstJSONObject returns the first balanced {...} block, used only to recover
// from harmless wrapper text. It is deliberately conservative and returns ""
// when the braces do not balance.
func firstJSONObject(s string) string {
	start := strings.IndexByte(s, '{')
	if start < 0 {
		return ""
	}
	depth := 0
	inString := false
	escaped := false
	for i := start; i < len(s); i++ {
		c := s[i]
		if inString {
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return s[start : i+1]
			}
		}
	}
	return ""
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
