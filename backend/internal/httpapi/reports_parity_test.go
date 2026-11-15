package httpapi

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"solvanta/backend/internal/domain"
)

// Records, report cards & transcripts (Phase 3) parity tests. Every test runs
// against the seeded in-memory store; the store interface is shared, so the
// Postgres implementation answers the same shapes.

func pdfBytes(t *testing.T, body []byte) {
	t.Helper()
	if !bytes.HasPrefix(body, []byte("%PDF-1.4")) {
		t.Fatalf("response is not a PDF: %q", firstN(body, 24))
	}
	if !bytes.Contains(body, []byte("%%EOF")) {
		t.Fatal("PDF has no EOF marker")
	}
}

func firstN(b []byte, n int) string {
	if len(b) > n {
		return string(b[:n])
	}
	return string(b)
}

func zipNamesAndPDFs(t *testing.T, body []byte) []string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatalf("response is not a ZIP: %v", err)
	}
	var names []string
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open %s: %v", f.Name, err)
		}
		var b bytes.Buffer
		if _, err := b.ReadFrom(rc); err != nil {
			t.Fatalf("read %s: %v", f.Name, err)
		}
		rc.Close()
		pdfBytes(t, b.Bytes())
		names = append(names, f.Name)
	}
	if len(names) == 0 {
		t.Fatal("ZIP is empty")
	}
	return names
}

func TestTranscriptLifecycleAndPublicVerification(t *testing.T) {
	r, st := newFeesServer(t)
	admin := financeHdr(t, r, "admin@solvanta.app", "admin123")

	rec := do(r, http.MethodPost, "/api/transcripts", `{"studentId":"STU-001"}`, admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("generate transcript: %d %s", rec.Code, rec.Body.String())
	}
	var tr domain.Transcript
	if err := json.Unmarshal(rec.Body.Bytes(), &tr); err != nil {
		t.Fatalf("decode transcript: %v", err)
	}
	if tr.ID == "" || !strings.HasPrefix(tr.ID, "TRN-") || tr.Status != domain.TranscriptActive {
		t.Fatalf("generated transcript is wrong: %+v", tr)
	}
	var snap domain.TranscriptSnapshot
	if err := json.Unmarshal(tr.Snapshot, &snap); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	if len(snap.Terms) == 0 || snap.StudentID != "STU-001" {
		t.Fatalf("snapshot has no terms for the student: %+v", snap)
	}

	// The PDF is a real document.
	rec = do(r, http.MethodGet, "/api/transcripts/"+tr.ID+"/pdf", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("transcript PDF: %d %s", rec.Code, rec.Body.String())
	}
	pdfBytes(t, rec.Body.Bytes())

	// A stranger can verify the number without signing in.
	rec = do(r, http.MethodGet, "/api/public/transcripts/verify/"+tr.ID, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("public verify: %d %s", rec.Code, rec.Body.String())
	}
	var verify map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &verify); err != nil {
		t.Fatalf("decode verify: %v", err)
	}
	if verify["valid"] != true || verify["id"] != tr.ID || verify["schoolName"] == "" {
		t.Fatalf("public verification body is wrong: %+v", verify)
	}

	// A later mark correction must not rewrite a transcript already issued.
	sub, ok := st.SubmissionFor("ASSMT-MAT-HALF", "STU-001")
	if !ok {
		t.Fatal("seed submission missing")
	}
	sub.Earned = 1
	if err := st.SaveSubmission(sub); err != nil {
		t.Fatalf("change mark: %v", err)
	}
	rec = do(r, http.MethodGet, "/api/transcripts/"+tr.ID, "", admin)
	var after domain.Transcript
	if err := json.Unmarshal(rec.Body.Bytes(), &after); err != nil {
		t.Fatalf("decode transcript after mark change: %v", err)
	}
	if !bytes.Equal(after.Snapshot, tr.Snapshot) {
		t.Fatal("an issued transcript changed when a mark changed")
	}

	// A newly generated transcript does see the corrected mark.
	rec = do(r, http.MethodPost, "/api/transcripts", `{"studentId":"STU-001"}`, admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("regenerate transcript: %d %s", rec.Code, rec.Body.String())
	}
	var fresh domain.Transcript
	if err := json.Unmarshal(rec.Body.Bytes(), &fresh); err != nil {
		t.Fatalf("decode fresh transcript: %v", err)
	}
	if bytes.Equal(fresh.Snapshot, tr.Snapshot) {
		t.Fatal("a transcript generated after a mark correction kept the old snapshot")
	}

	// Revocation is a status, not a deletion.
	rec = do(r, http.MethodPost, "/api/transcripts/"+tr.ID+"/revoke",
		`{"reason":"Issued in error"}`, admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke: %d %s", rec.Code, rec.Body.String())
	}
	var revoked domain.Transcript
	if err := json.Unmarshal(rec.Body.Bytes(), &revoked); err != nil {
		t.Fatalf("decode revoked: %v", err)
	}
	if revoked.Status != domain.TranscriptRevoked || revoked.RevokedBy == "" || revoked.RevokedAt == "" {
		t.Fatalf("revoke did not stamp the document: %+v", revoked)
	}
	rec = do(r, http.MethodGet, "/api/public/transcripts/verify/"+tr.ID, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("verify revoked: %d %s", rec.Code, rec.Body.String())
	}
	verify = nil
	_ = json.Unmarshal(rec.Body.Bytes(), &verify)
	if verify["valid"] != false || verify["status"] != domain.TranscriptRevoked {
		t.Fatalf("revoked transcript still verifies as valid: %+v", verify)
	}
	if !strings.Contains(verify["message"].(string), "revoked") {
		t.Fatalf("revoked verification message is not clear: %+v", verify)
	}

	// An unknown number is a 404, not a silent empty success.
	rec = do(r, http.MethodGet, "/api/public/transcripts/verify/TRN-NOT-A-DOCUMENT", "", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown transcript: got %d, want 404", rec.Code)
	}

	// A teacher may generate for their own class but not for another.
	teacher := financeHdr(t, r, "efua.mensah@school.gh", "teacher123")
	rec = do(r, http.MethodPost, "/api/transcripts", `{"studentId":"STU-007"}`, teacher)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("teacher generated a transcript outside their class: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(r, http.MethodGet, "/api/transcripts?studentId=STU-007", "", teacher)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("teacher listed transcripts outside their class: %d %s", rec.Code, rec.Body.String())
	}
}

func TestTranscriptBatchZIPOmitsRevokedDocuments(t *testing.T) {
	r, _ := newFeesServer(t)
	admin := financeHdr(t, r, "admin@solvanta.app", "admin123")

	rec := do(r, http.MethodPost, "/api/transcripts/batches",
		`{"classId":"JHS2A","term":"Term 1"}`, admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("generate batch: %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Batch   domain.TranscriptBatch `json:"batch"`
		Skipped []string               `json:"skipped"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode batch: %v", err)
	}
	if body.Batch.ID == "" || body.Batch.Count != len(body.Batch.TranscriptIDs) || body.Batch.Count == 0 {
		t.Fatalf("batch is wrong: %+v", body.Batch)
	}
	// Only the two seeded pupils in JHS2A have marked work; the other four are
	// skipped, not given an empty official record.
	if body.Batch.Count != 2 || len(body.Skipped) != 4 {
		t.Fatalf("batch covered %d pupils and skipped %d, want 2 and 4", body.Batch.Count, len(body.Skipped))
	}

	rec = do(r, http.MethodGet, "/api/transcripts/batches/"+body.Batch.ID+"/zip", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("batch ZIP: %d %s", rec.Code, rec.Body.String())
	}
	names := zipNamesAndPDFs(t, rec.Body.Bytes())
	if len(names) != 2 {
		t.Fatalf("ZIP has %d files, want 2: %v", len(names), names)
	}

	// Revoking one transcript removes it from a fresh archive: revocation means
	// stop distributing the document.
	rec = do(r, http.MethodPost, "/api/transcripts/"+body.Batch.TranscriptIDs[0]+"/revoke",
		`{"reason":"Superseded"}`, admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke in batch: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(r, http.MethodGet, "/api/transcripts/batches/"+body.Batch.ID+"/zip", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("batch ZIP after revoke: %d %s", rec.Code, rec.Body.String())
	}
	if got := zipNamesAndPDFs(t, rec.Body.Bytes()); len(got) != 1 {
		t.Fatalf("ZIP after revocation has %d files, want 1: %v", len(got), got)
	}
}

func TestPublishReportCardVersioningAndBatchPDF(t *testing.T) {
	r, st := newFeesServer(t)
	admin := financeHdr(t, r, "admin@solvanta.app", "admin123")

	rec := do(r, http.MethodPost, "/api/report-cards/publish", `{"studentId":"STU-001"}`, admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body.String())
	}
	var v1 domain.PublishedReportCard
	if err := json.Unmarshal(rec.Body.Bytes(), &v1); err != nil {
		t.Fatalf("decode published: %v", err)
	}
	if v1.Version != 1 || v1.ID == "" || v1.PublishedBy == "" {
		t.Fatalf("first publication is wrong: %+v", v1)
	}
	var snap domain.ReportCardSnapshot
	if err := json.Unmarshal(v1.Snapshot, &snap); err != nil {
		t.Fatalf("decode card snapshot: %v", err)
	}
	if len(snap.Subjects) == 0 || snap.OverallGrade == "" {
		t.Fatalf("snapshot has no subjects: %+v", snap)
	}

	// Downloading the same published card twice yields identical bytes.
	rec = do(r, http.MethodGet, "/api/report-cards/"+v1.ID+"/pdf", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("card PDF: %d %s", rec.Code, rec.Body.String())
	}
	first := append([]byte(nil), rec.Body.Bytes()...)
	pdfBytes(t, first)
	rec = do(r, http.MethodGet, "/api/report-cards/"+v1.ID+"/pdf", "", admin)
	if !bytes.Equal(first, rec.Body.Bytes()) {
		t.Fatal("re-downloading a published report card changed the PDF bytes")
	}

	// Re-publishing creates version 2 and leaves version 1 intact.
	rec = do(r, http.MethodPost, "/api/report-cards/publish", `{"studentId":"STU-001"}`, admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("re-publish: %d %s", rec.Code, rec.Body.String())
	}
	var v2 domain.PublishedReportCard
	if err := json.Unmarshal(rec.Body.Bytes(), &v2); err != nil {
		t.Fatalf("decode v2: %v", err)
	}
	if v2.Version != 2 || v2.ID == v1.ID {
		t.Fatalf("second publication is wrong: %+v", v2)
	}
	rec = do(r, http.MethodGet, "/api/report-cards/"+v1.ID+"/pdf", "", admin)
	if !bytes.Equal(first, rec.Body.Bytes()) {
		t.Fatal("version 1 changed after version 2 was published")
	}

	// A preview writes nothing.
	before := len(st.PublishedReportCards())
	rec = do(r, http.MethodGet, "/api/report-cards/preview/pdf?studentId=STU-002", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("preview PDF: %d %s", rec.Code, rec.Body.String())
	}
	pdfBytes(t, rec.Body.Bytes())
	if got := len(st.PublishedReportCards()); got != before {
		t.Fatalf("preview wrote %d cards", got-before)
	}

	// Batch export needs published cards.
	rec = do(r, http.MethodPost, "/api/report-cards/batch-pdf", `{"classId":"JHS1A"}`, admin)
	if rec.Code != http.StatusConflict {
		t.Fatalf("batch before publish: got %d, want 409", rec.Code)
	}
	rec = do(r, http.MethodPost, "/api/report-cards/publish", `{"studentId":"STU-002"}`, admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("publish STU-002: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(r, http.MethodPost, "/api/report-cards/batch-pdf", `{"classId":"JHS2A"}`, admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("batch PDF: %d %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("X-Report-Cards"); got != "2" {
		t.Fatalf("batch header says %q cards, want 2", got)
	}
	if names := zipNamesAndPDFs(t, rec.Body.Bytes()); len(names) != 2 {
		t.Fatalf("batch has %d cards, want 2: %v", len(names), names)
	}
}

func TestReportCardTemplatesAndRemarks(t *testing.T) {
	r, _ := newFeesServer(t)
	admin := financeHdr(t, r, "admin@solvanta.app", "admin123")
	teacher := financeHdr(t, r, "efua.mensah@school.gh", "teacher123")

	var templates []domain.ReportCardTemplate
	rec := do(r, http.MethodGet, "/api/report-card-templates", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("list templates: %d %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &templates); err != nil {
		t.Fatalf("decode templates: %v", err)
	}
	if len(templates) != 3 {
		t.Fatalf("seed has %d templates, want 3: %+v", len(templates), templates)
	}

	rec = do(r, http.MethodPost, "/api/report-card-templates",
		`{"name":"Parents evening","layout":"modern","config":{"showAttendance":false}}`, admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create template: %d %s", rec.Code, rec.Body.String())
	}
	var created domain.ReportCardTemplate
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode template: %v", err)
	}
	if created.ID == "" || created.Name != "Parents evening" || created.Layout != domain.LayoutModern || !created.Active {
		t.Fatalf("created template is wrong: %+v", created)
	}
	rec = do(r, http.MethodPut, "/api/report-card-templates/"+created.ID,
		`{"name":"Parent meeting","layout":"modern","active":false}`, admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("update template: %d %s", rec.Code, rec.Body.String())
	}
	if got, ok := rptTemplateByID(r, admin, created.ID); ok && (got.Name != "Parent meeting" || got.Active) {
		t.Fatalf("template update did not persist: %+v", got)
	}
	rec = do(r, http.MethodDelete, "/api/report-card-templates/"+created.ID, "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete template: %d %s", rec.Code, rec.Body.String())
	}

	// Remarks: a teacher can add one, cannot edit someone else's, and can
	// delete their own.
	rec = do(r, http.MethodPost, "/api/report-card-remarks",
		`{"text":"Steady progress in fractions.","subjectId":"MATH","level":"JHS","tags":["fractions"]}`, teacher)
	if rec.Code != http.StatusCreated {
		t.Fatalf("teacher create remark: %d %s", rec.Code, rec.Body.String())
	}
	var mine domain.ReportCardRemark
	if err := json.Unmarshal(rec.Body.Bytes(), &mine); err != nil {
		t.Fatalf("decode remark: %v", err)
	}
	if mine.AuthorID == "" || mine.AuthorName == "" {
		t.Fatalf("remark lost its author: %+v", mine)
	}
	var remarks []domain.ReportCardRemark
	rec = do(r, http.MethodGet, "/api/report-card-remarks?subjectId=MATH", "", teacher)
	if rec.Code != http.StatusOK {
		t.Fatalf("list remarks: %d %s", rec.Code, rec.Body.String())
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &remarks)
	if len(remarks) < 2 {
		t.Fatalf("MATH remark filter returned %d remarks, want the seed and the new one", len(remarks))
	}

	// A remark created by a leader cannot be edited by a teacher.
	rec = do(r, http.MethodPost, "/api/report-card-remarks",
		`{"text":"Headteacher's remark in the bank."}`, admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("admin create remark: %d %s", rec.Code, rec.Body.String())
	}
	var adminRemark domain.ReportCardRemark
	_ = json.Unmarshal(rec.Body.Bytes(), &adminRemark)
	rec = do(r, http.MethodPut, "/api/report-card-remarks/"+adminRemark.ID,
		`{"text":"changed by a teacher"}`, teacher)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("teacher edited another author's remark: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(r, http.MethodDelete, "/api/report-card-remarks/"+mine.ID, "", teacher)
	if rec.Code != http.StatusOK {
		t.Fatalf("teacher delete own remark: %d %s", rec.Code, rec.Body.String())
	}
}

func rptTemplateByID(r http.Handler, hdr map[string]string, id string) (domain.ReportCardTemplate, bool) {
	rec := do(r, http.MethodGet, "/api/report-card-templates", "", hdr)
	var list []domain.ReportCardTemplate
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	for _, t := range list {
		if t.ID == id {
			return t, true
		}
	}
	return domain.ReportCardTemplate{}, false
}

func TestIndependentCSVReportCardGenerator(t *testing.T) {
	r, st := newFeesServer(t)
	admin := financeHdr(t, r, "admin@solvanta.app", "admin123")
	beforeStudents := len(st.Students())
	beforeCards := len(st.PublishedReportCards())

	const longCSV = "student,class,subject,score,total\n" +
		"Ama Mensah,JHS1A,Mathematics,82,100\n" +
		"Ama Mensah,JHS1A,English,74,100\n" +
		"Kofi Boateng,JHS1A,Mathematics,65,100\n"
	body, _ := json.Marshal(map[string]string{"csv": longCSV})
	rec := do(r, http.MethodPost, "/api/report-cards/independent/preview", string(body), admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("independent preview: %d %s", rec.Code, rec.Body.String())
	}
	var preview struct {
		Count    int                         `json:"count"`
		Students []domain.ReportCardSnapshot `json:"students"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &preview); err != nil {
		t.Fatalf("decode preview: %v", err)
	}
	if preview.Count != 2 || len(preview.Students) != 2 {
		t.Fatalf("preview covered %d students, want 2: %+v", preview.Count, preview.Students)
	}
	if got := len(preview.Students[0].Subjects); got != 2 {
		t.Fatalf("Ama has %d subjects, want 2", got)
	}

	rec = do(r, http.MethodPost, "/api/report-cards/independent/pdf", string(body), admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("independent PDF: %d %s", rec.Code, rec.Body.String())
	}
	pdfBytes(t, rec.Body.Bytes())
	if got := rec.Header().Get("X-Report-Cards"); got != "2" {
		t.Fatalf("independent header says %q cards, want 2", got)
	}

	// Wide shape: one column per subject, no subject column.
	const wideCSV = "name,class,mathematics,english\nAma Mensah,JHS1A,82,74\n"
	body, _ = json.Marshal(map[string]string{"csv": wideCSV})
	rec = do(r, http.MethodPost, "/api/report-cards/independent/pdf", string(body), admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("wide CSV PDF: %d %s", rec.Code, rec.Body.String())
	}
	pdfBytes(t, rec.Body.Bytes())

	// Bad input is refused with a readable message.
	bad, _ := json.Marshal(map[string]string{"csv": "class,score\nJHS1A,50\n"})
	rec = do(r, http.MethodPost, "/api/report-cards/independent/preview", string(bad), admin)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("CSV without a student column: got %d, want 400", rec.Code)
	}

	// Nothing was enrolled, published or otherwise written.
	if got := len(st.Students()); got != beforeStudents {
		t.Fatalf("independent generator created %d students", got-beforeStudents)
	}
	if got := len(st.PublishedReportCards()); got != beforeCards {
		t.Fatalf("independent generator created %d published cards", got-beforeCards)
	}
}
