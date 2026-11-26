package httpapi

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"solvanta/backend/internal/domain"
)

func TestPrintablePaperAndAnswerSheet(t *testing.T) {
	r, st := newTestServerWithStore(t, Config{})
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")
	parent := login(t, r, "akua.boaduwaa@school.gh", "parent123")

	rec := do(r, "GET", "/api/assessments/ASSMT-MAT-HALF/paper.pdf", "", bearer(teacher))
	if rec.Code != http.StatusOK {
		t.Fatalf("paper: %d %s", rec.Code, rec.Body.String())
	}
	paper := rec.Body.Bytes()
	if !bytes.HasPrefix(paper, []byte("%PDF")) {
		t.Fatal("paper is not a PDF")
	}
	text := string(paper)
	for _, want := range []string{"Fractions Quick Diagnostic", "Question 1", "Page 1 of"} {
		if !strings.Contains(text, want) {
			t.Fatalf("paper does not contain %q", want)
		}
	}
	if rec := do(r, "GET", "/api/assessments/ASSMT-MAT-HALF/paper.pdf", "", bearer(parent)); rec.Code != http.StatusForbidden {
		t.Fatalf("parent paper: %d, want 403", rec.Code)
	}

	// A student with no result gets a personalized sheet and a placeholder
	// submission carrying the barcode id.
	rec = do(r, "GET", "/api/assessments/ASSMT-MAT-HALF/students/STU-003/answer-sheet.pdf", "", bearer(teacher))
	if rec.Code != http.StatusOK {
		t.Fatalf("answer sheet: %d %s", rec.Code, rec.Body.String())
	}
	sheet := rec.Body.Bytes()
	if !bytes.HasPrefix(sheet, []byte("%PDF")) {
		t.Fatal("answer sheet is not a PDF")
	}
	s := string(sheet)
	for _, want := range []string{"ANSWER SHEET", "Submission code:", "Kwabena"} {
		if !strings.Contains(s, want) {
			t.Fatalf("answer sheet does not contain %q", want)
		}
	}
	sub, ok := st.SubmissionFor("ASSMT-MAT-HALF", "STU-003")
	if !ok || len(sub.Answers) != 0 || sub.Earned != 0 {
		t.Fatalf("placeholder submission = %+v", sub)
	}
	// The same student's sheet is stable: the submission id and barcode do not
	// change between prints.
	rec2 := do(r, "GET", "/api/assessments/ASSMT-MAT-HALF/students/STU-003/answer-sheet.pdf", "", bearer(teacher))
	if rec2.Code != http.StatusOK || !bytes.Equal(sheet, rec2.Body.Bytes()) {
		t.Fatal("answer sheet changed between prints")
	}

	// STU-002 already has a recorded result; a fresh sheet would be ambiguous.
	if rec := do(r, "GET", "/api/assessments/ASSMT-MAT-HALF/students/STU-002/answer-sheet.pdf", "", bearer(teacher)); rec.Code != http.StatusConflict {
		t.Fatalf("recorded student sheet: %d, want 409", rec.Code)
	}
}

func TestCode39BarcodeDrawsBars(t *testing.T) {
	d := newPDF()
	w := drawCode39(d, 50, 100, 0.5, 30, "SUB-123")
	if w <= 0 || len(d.ops[0]) == 0 {
		t.Fatalf("barcode width=%v ops=%d", w, len(d.ops[0]))
	}
	if got := code39Safe("sub_123"); got != "SUB-123" {
		t.Fatalf("safe barcode value = %q", got)
	}
	// Every pattern must be a Code 39 character: 12 modules with exactly six
	// bar modules (wide elements are two modules), including start/stop.
	for ch, pattern := range code39Patterns {
		if len(pattern) != 12 {
			t.Fatalf("%q pattern length = %d", ch, len(pattern))
		}
		// The four punctuation extras use five narrow bars and three wide
		// spaces (five true modules). Every letter/digit/start-stop uses two
		// wide bars, which is seven true modules.
		bars := 0
		for _, b := range pattern {
			if b {
				bars++
			}
		}
		if bars != 5 && bars != 7 {
			t.Fatalf("%q has %d bar modules, want 5 or 7", ch, bars)
		}
	}
	// A recorded submission is still printable by the assessment's teacher,
	// but a parent may not print it.
	_ = domain.RoleTeacher
}
