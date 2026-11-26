package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"solvanta/backend/internal/domain"
)

const englishSchemeFixture = `[
  {"questionNumber":1,"totalMarks":1,
   "markBreakdown":[{"id":"step-1","type":"final_answer","criteria":"Correct choice","marks":1}],
   "acceptedAnswers":[{"answerText":"True","normalizedForm":"true","marksAwarded":1,"isPrimary":true}],
   "misconceptions":[]},
  {"questionNumber":2,"totalMarks":2,
   "markBreakdown":[{"id":"step-1","type":"final_answer","criteria":"Correct verb","marks":2}],
   "acceptedAnswers":[{"answerText":"goes","normalizedForm":"goes","marksAwarded":2,"isPrimary":true}],
   "misconceptions":[]},
  {"questionNumber":3,"totalMarks":3,
   "markBreakdown":[{"id":"step-1","type":"final_answer","criteria":"Sentence with a conjunction","marks":3}],
   "acceptedAnswers":[{"answerText":"I like tea and bread.","normalizedForm":"i like tea and bread","marksAwarded":3,"isPrimary":true}],
   "misconceptions":[]}
]`

// TestLeaderCanRecoverAClassroomPaperInAFinishedTerm: a headteacher cannot
// normally finalize a teacher's classroom exercise, but an authorized reopen
// must let them correct one after the term has closed.
func TestLeaderCanRecoverAClassroomPaperInAFinishedTerm(t *testing.T) {
	r, st := newTestServerWithStore(t, Config{})
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")
	head := login(t, r, "head@school.gh", "head123")

	rec := do(r, "POST", "/api/assessments/ASSMT-ENG-T1/marking-scheme",
		`{"assessmentId":"ASSMT-ENG-T1","questions":`+englishSchemeFixture+`}`, bearer(teacher))
	if rec.Code != http.StatusCreated {
		t.Fatalf("scheme: %d %s", rec.Code, rec.Body.String())
	}
	var scheme domain.MarkingScheme
	_ = json.Unmarshal(rec.Body.Bytes(), &scheme)

	if rec := do(r, "POST", "/api/assessments/ASSMT-ENG-T1/submit",
		`{"studentId":"STU-002","answers":{"Q-ENG-001":"True","Q-ENG-002":"goes","Q-ENG-003":"I like tea and bread."}}`,
		bearer(teacher)); rec.Code != http.StatusCreated {
		t.Fatalf("submit: %d %s", rec.Code, rec.Body.String())
	}
	code, d, body := postDraft(t, r, teacher, fmt.Sprintf(
		`{"schemeId":%q,"studentId":"STU-002","answers":[
			{"questionNumber":1,"text":"True"},{"questionNumber":2,"text":"goes"},
			{"questionNumber":3,"text":"I like tea and bread."}]}`, scheme.ID))
	if code != http.StatusCreated {
		t.Fatalf("draft: %d %s", code, body)
	}
	if rec := do(r, "POST", "/api/marking-drafts/"+d.ID+"/finalize",
		finalizeBody(d, map[int]float64{1: 1, 2: 2, 3: 3}, nil), bearer(teacher)); rec.Code != http.StatusOK {
		t.Fatalf("teacher finalize: %d %s", rec.Code, rec.Body.String())
	}

	// Close the term after the paper was finalized.
	if err := st.SaveFinishedTerm("SCH-001", domain.FinishedTerm{
		SchoolTerm: st.Term(),
		Grading:    domain.DefaultGradingConfig("SCH-001"),
	}); err != nil {
		t.Fatalf("finish term: %v", err)
	}

	// A headteacher can reopen the classroom paper and finish the correction.
	rec = do(r, "POST", "/api/marking-drafts/"+d.ID+"/reopen", "", bearer(head))
	if rec.Code != http.StatusOK {
		t.Fatalf("leader reopen: %d %s", rec.Code, rec.Body.String())
	}
	var reopened draftReply
	_ = json.Unmarshal(rec.Body.Bytes(), &reopened)
	if reopened.Status != domain.DraftStatusDraft || reopened.ReopenedBy == "" {
		t.Fatalf("reopened draft = %+v", reopened)
	}
	if rec := do(r, "POST", "/api/marking-drafts/"+d.ID+"/finalize",
		finalizeBody(d, map[int]float64{1: 1, 2: 1, 3: 3}, nil), bearer(head)); rec.Code != http.StatusOK {
		t.Fatalf("leader finalize: %d %s", rec.Code, rec.Body.String())
	}
	sub, ok := st.SubmissionFor("ASSMT-ENG-T1", "STU-002")
	if !ok || sub.Earned != 5 {
		t.Fatalf("corrected submission = %+v", sub)
	}
}
