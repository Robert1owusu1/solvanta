# AI accuracy and cost validation

This is the operator-side accuracy check. It calls the configured Gemini
provider against a fixture of **anonymized scripts with independently
teacher-approved reference marks** and reports agreement, mean absolute error,
false awards, missed marks, review rate, token usage and estimated cost.

The fixture is not invented by the software. It must be prepared and approved
by a teacher/examiner, with consent and data-protection clearance for the
scripts used.

## Run

```sh
cd backend
export GEMINI_API_KEY=…
export AI_MODEL_COMPLEX=…
export AI_MODEL_ECONOMY=…
export AI_PRICE_INPUT_PESEWAS_PER_MTOK=…
export AI_PRICE_OUTPUT_PESEWAS_PER_MTOK=…

go run ./cmd/markingaccuracy -fixture /path/to/reference-scripts.json
```

The command refuses to run without `GEMINI_API_KEY`. It writes a JSON report to
stdout.

## Fixture shape

```json
{
  "papers": [
    {
      "id": "P-001",
      "studentId": "ANON-001",
      "assessmentId": "ASSMT-…",
      "questions": [
        {
          "number": 1,
          "type": "shortAnswer",
          "totalMarks": 4,
          "studentAnswer": "2/4",
          "working": [],
          "criteria": [
            {"id": "step-1", "text": "Equivalent fraction", "marks": 2},
            {"id": "step-2", "text": "Simplified", "marks": 2}
          ],
          "expectedAnswers": ["2/4", "1/2"],
          "misconceptions": ["34 — divided the wrong way"],
          "referenceMarks": 4
        }
      ]
    }
  ]
}
```

`referenceMarks` is the teacher-approved mark for that answer. Include poor
handwriting, crossed-out work, alternative methods, partial answers and blank/
unreadable pages in the fixture; a clean-only fixture overstates accuracy.

## Reported measures

- exact score agreement
- within-half-mark agreement
- mean absolute error
- false awards (proposed above reference)
- missed marks (proposed below reference)
- review rate (questions flagged for a teacher)
- prompt/output tokens, estimated cost, duration and model usage

This is evidence for a review, not a claim of production accuracy by itself.
