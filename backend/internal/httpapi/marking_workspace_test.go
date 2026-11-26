package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/ai"
	"solvanta/backend/internal/domain"
	"solvanta/backend/internal/ocr"
	"solvanta/backend/internal/store"
)

type fixedOCR struct {
	text string
	conf float64
}

func (f fixedOCR) Kind() ocr.Kind { return ocr.KindVision }

func (f fixedOCR) Recognize(_ context.Context, in ocr.Input) (*ocr.Result, error) {
	return &ocr.Result{
		Text:       f.text,
		Confidence: f.conf,
		Provider:   ocr.KindMock,
		Lines:      strings.Count(f.text, "\n") + 1,
	}, nil
}

func newWorkspaceServer(t *testing.T, cfg Config, reader ocr.Provider) (*gin.Engine, *Server, *store.Memory) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	st := store.New()
	s, err := NewServer(st, cfg)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	s.ocrs = ocr.NewRouterWith(reader, reader)
	return s.Router(), s, st
}

func saveScan(t *testing.T, r http.Handler, token, id, assessmentID, studentID string, page int) {
	t.Helper()
	body := fmt.Sprintf(`{"id":%q,"assessmentId":%q,"studentId":%q,"classId":"JHS2A","pageNumber":%d,
		"capturedAt":"2026-11-23 09:00","recorder":"Teacher","status":"queued"}`, id, assessmentID, studentID, page)
	if rec := do(r, "PUT", "/api/records/scans/"+id, body, bearer(token)); rec.Code != http.StatusOK {
		t.Fatalf("save scan %s: %d %s", id, rec.Code, rec.Body.String())
	}
}

func uploadScanImage(t *testing.T, r http.Handler, token, id string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPut, "/api/scans/"+id+"/image", bytes.NewReader([]byte{0xFF, 0xD8, 0xFF, 0xD9}))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "image/jpeg")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("upload scan image %s: %d %s", id, rec.Code, rec.Body.String())
	}
}

func TestMarkingWorkspaceShowsStudentStatusAndProgress(t *testing.T) {
	r, _, _ := newWorkspaceServer(t, Config{}, fixedOCR{text: "1. 2/4\n2. 3/8 m\n3. 11/12", conf: 0.91})
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")
	saveScan(t, r, teacher, "SCAN-W1", "ASSMT-MAT-HALF", "STU-003", 1)

	rec := do(r, "GET", "/api/assessments/ASSMT-MAT-HALF/marking-workspace", "", bearer(teacher))
	if rec.Code != http.StatusOK {
		t.Fatalf("workspace: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Students []workspaceStudent `json:"students"`
		Progress workspaceProgress  `json:"progress"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.Progress.Total == 0 || out.Progress.Uploaded != 1 {
		t.Fatalf("progress = %+v", out.Progress)
	}
	var stu *workspaceStudent
	for i := range out.Students {
		if out.Students[i].Student.ID == "STU-003" {
			stu = &out.Students[i]
		}
	}
	if stu == nil || stu.Status != "uploaded" || stu.ScanCount != 1 {
		t.Fatalf("student row = %+v", stu)
	}
}

func TestProcessWholePaperCreatesAReviewableDraft(t *testing.T) {
	r, _, _ := newWorkspaceServer(t, Config{}, fixedOCR{text: "1. 2/4\n2. 3/8 m\n3. 11/12", conf: 0.91})
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")
	head := login(t, r, "head@school.gh", "head123")
	if rec := do(r, "POST", "/api/assessments/ASSMT-MAT-HALF/marking-scheme",
		`{"assessmentId":"ASSMT-MAT-HALF","questions":`+matchingSchemeFixture+`}`, bearer(head)); rec.Code != http.StatusCreated {
		t.Fatalf("scheme: %d %s", rec.Code, rec.Body.String())
	}
	saveScan(t, r, teacher, "SCAN-P1", "ASSMT-MAT-HALF", "STU-003", 1)
	uploadScanImage(t, r, teacher, "SCAN-P1")

	rec := do(r, "POST", "/api/assessments/ASSMT-MAT-HALF/students/STU-003/process", "", bearer(teacher))
	if rec.Code != http.StatusCreated {
		t.Fatalf("process: %d %s", rec.Code, rec.Body.String())
	}
	var d draftReply
	_ = json.Unmarshal(rec.Body.Bytes(), &d)
	if d.Status != domain.DraftStatusDraft || d.Evaluator != domain.DraftEvaluatorMatching {
		t.Fatalf("draft = %+v", d)
	}
	if len(d.Answers) != 3 || d.DraftTotal != 9 || d.Final {
		t.Fatalf("draft answers = %+v (total %v)", d.Answers, d.DraftTotal)
	}
	if d.Answers[0].StudentAnswer != "2/4" || d.Answers[2].StudentAnswer != "11/12" {
		t.Fatalf("answers were not associated: %+v", d.Answers)
	}

	// The workspace now puts the student in the review queue.
	rec = do(r, "GET", "/api/assessments/ASSMT-MAT-HALF/marking-workspace", "", bearer(teacher))
	var out struct {
		Students []workspaceStudent `json:"students"`
		Progress workspaceProgress  `json:"progress"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	for _, stu := range out.Students {
		if stu.Student.ID == "STU-003" {
			if stu.Status != "awaitingReview" || stu.DraftID != d.ID {
				t.Fatalf("student status after process = %+v", stu)
			}
		}
	}
	if out.Progress.AwaitingReview != 1 {
		t.Fatalf("progress = %+v", out.Progress)
	}
}

func TestProcessWholePaperUsesAIWhenConfigured(t *testing.T) {
	r, _, st := newWorkspaceServer(t, Config{
		AI:       ai.NewWithProvider(aiTestConfig(), fakeAIProvider{}),
		AIInline: true,
	}, fixedOCR{text: "1. 2/4\n2. 3/8 m\n3. 11/12", conf: 0.93})
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")
	head := login(t, r, "head@school.gh", "head123")
	do(r, "POST", "/api/assessments/ASSMT-MAT-HALF/marking-scheme",
		`{"assessmentId":"ASSMT-MAT-HALF","questions":`+matchingSchemeFixture+`}`, bearer(head))
	saveScan(t, r, teacher, "SCAN-AI1", "ASSMT-MAT-HALF", "STU-003", 1)
	uploadScanImage(t, r, teacher, "SCAN-AI1")

	rec := do(r, "POST", "/api/assessments/ASSMT-MAT-HALF/students/STU-003/process", "", bearer(teacher))
	if rec.Code != http.StatusOK {
		t.Fatalf("AI process: %d %s", rec.Code, rec.Body.String())
	}
	var d draftReply
	_ = json.Unmarshal(rec.Body.Bytes(), &d)
	if d.Status != domain.DraftStatusDraft || d.Evaluator != domain.DraftEvaluatorAI {
		t.Fatalf("AI draft = %+v", d)
	}
	if len(d.Answers) != 3 || d.DraftTotal != 9 {
		t.Fatalf("AI answers = %+v (total %v)", d.Answers, d.DraftTotal)
	}
	if len(st.AIUsage()) != 3 {
		t.Fatalf("usage rows = %d", len(st.AIUsage()))
	}
}

func TestProcessWholePaperRefusesMockOCR(t *testing.T) {
	r, _, _ := newWorkspaceServer(t, Config{}, ocr.NewMock())
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")
	head := login(t, r, "head@school.gh", "head123")
	do(r, "POST", "/api/assessments/ASSMT-MAT-HALF/marking-scheme",
		`{"assessmentId":"ASSMT-MAT-HALF","questions":`+matchingSchemeFixture+`}`, bearer(head))
	saveScan(t, r, teacher, "SCAN-MOCK", "ASSMT-MAT-HALF", "STU-003", 1)
	uploadScanImage(t, r, teacher, "SCAN-MOCK")
	rec := do(r, "POST", "/api/assessments/ASSMT-MAT-HALF/students/STU-003/process", "", bearer(teacher))
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "OCR is not configured") {
		t.Fatalf("mock OCR: %d %s", rec.Code, rec.Body.String())
	}
}

func TestProcessWholePaperRefusesMissingPagesAndSchemes(t *testing.T) {
	r, _, _ := newWorkspaceServer(t, Config{}, fixedOCR{text: "1. 2/4", conf: 0.9})
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")

	// No scheme.
	rec := do(r, "POST", "/api/assessments/ASSMT-MAT-HALF/students/STU-003/process", "", bearer(teacher))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "marking scheme") {
		t.Fatalf("no scheme: %d %s", rec.Code, rec.Body.String())
	}
	head := login(t, r, "head@school.gh", "head123")
	do(r, "POST", "/api/assessments/ASSMT-MAT-HALF/marking-scheme",
		`{"assessmentId":"ASSMT-MAT-HALF","questions":`+matchingSchemeFixture+`}`, bearer(head))
	// No pages.
	rec = do(r, "POST", "/api/assessments/ASSMT-MAT-HALF/students/STU-003/process", "", bearer(teacher))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Capture") {
		t.Fatalf("no pages: %d %s", rec.Code, rec.Body.String())
	}
	// A page record whose photo has not reached the server.
	saveScan(t, r, teacher, "SCAN-NOIMG", "ASSMT-MAT-HALF", "STU-003", 1)
	rec = do(r, "POST", "/api/assessments/ASSMT-MAT-HALF/students/STU-003/process", "", bearer(teacher))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "not reached") {
		t.Fatalf("no image: %d %s", rec.Code, rec.Body.String())
	}
}

func putScanVariant(t *testing.T, r http.Handler, token, id, variant string, body []byte) {
	t.Helper()
	path := "/api/scans/" + id + "/image"
	if variant != "" {
		path += "?variant=" + variant
	}
	req := httptest.NewRequest(http.MethodPut, path, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "image/jpeg")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("put scan %s variant %q: %d %s", id, variant, rec.Code, rec.Body.String())
	}
}

func getScanVariant(t *testing.T, r http.Handler, token, id, variant string) []byte {
	t.Helper()
	path := "/api/scans/" + id + "/image"
	if variant != "" {
		path += "?variant=" + variant
	}
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("get scan %s variant %q: %d %s", id, variant, rec.Code, rec.Body.String())
	}
	return rec.Body.Bytes()
}

func TestScanKeepsTheOriginalCaptureBesideTheProcessedPage(t *testing.T) {
	r, _, _ := newWorkspaceServer(t, Config{}, fixedOCR{text: "1. 2/4", conf: 0.9})
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")
	saveScan(t, r, teacher, "SCAN-ORIG", "ASSMT-MAT-HALF", "STU-003", 1)
	processed := []byte{0xFF, 0xD8, 0x01, 0xD9}
	original := []byte{0xFF, 0xD8, 0x02, 0x03, 0xD9}
	putScanVariant(t, r, teacher, "SCAN-ORIG", "", processed)
	putScanVariant(t, r, teacher, "SCAN-ORIG", "original", original)
	if got := getScanVariant(t, r, teacher, "SCAN-ORIG", ""); !bytes.Equal(got, processed) {
		t.Fatalf("processed image = %v", got)
	}
	if got := getScanVariant(t, r, teacher, "SCAN-ORIG", "original"); !bytes.Equal(got, original) {
		t.Fatalf("original image = %v", got)
	}
}
