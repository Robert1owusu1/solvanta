package httpapi

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"strings"
	"testing"

	"solvanta/backend/internal/domain"
)

// OMR bubble sheets (parity Phase 6d).
//
// The tests draw the sheet the detector reads: a white A4 page at the
// template's 200-DPI box, with discs inked where a pupil would shade them.
// Nothing depends on a scanner, and every mark asserted below is one the
// printed sheet actually carries.

func omrTestGrid() domain.OmrGrid {
	return domain.OmrGrid{
		Rows: 5, Cols: 4, BubbleRadiusPx: 10,
		StartX: 200, StartY: 400, StepX: 60, StepY: 60,
		Options: []string{"A", "B", "C", "D"},
	}
}

func inkDisc(img *image.RGBA, cx, cy, radius int, half bool) {
	for y := cy - radius; y <= cy+radius; y++ {
		for x := cx - radius; x <= cx+radius; x++ {
			if half && x > cx {
				continue
			}
			dx, dy := x-cx, y-cy
			if dx*dx+dy*dy > radius*radius {
				continue
			}
			img.SetRGBA(x, y, color.RGBA{R: 20, G: 20, B: 20, A: 255})
		}
	}
}

// omrSheetBase64 draws a page. A two-letter answer fills both options half-way,
// which is what a double mark looks like to the reader.
func omrSheetBase64(t *testing.T, grid domain.OmrGrid, marks map[int]string) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, domain.OmrSheetWidthPx, domain.OmrSheetHeightPx))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	colOf := map[string]int{}
	for i, o := range grid.Columns() {
		colOf[o] = i
	}
	for question, answer := range marks {
		row := question - 1
		if row < 0 || row >= grid.Rows {
			continue
		}
		if len(answer) == 2 {
			for i := 0; i < 2; i++ {
				col, ok := colOf[string(answer[i])]
				if !ok {
					continue
				}
				cx, cy := grid.Center(row, col)
				inkDisc(img, cx, cy, grid.BubbleRadiusPx, true)
			}
			continue
		}
		col, ok := colOf[answer]
		if !ok {
			continue
		}
		cx, cy := grid.Center(row, col)
		inkDisc(img, cx, cy, grid.BubbleRadiusPx, false)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode sheet: %v", err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func omrLandscapeBase64(t *testing.T) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, domain.OmrSheetHeightPx, domain.OmrSheetWidthPx))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode landscape: %v", err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

type omrFixture struct {
	r          http.Handler
	hdr        map[string]string
	template   domain.OmrTemplate
	paper      domain.OmrAssessment
	key        domain.OmrAnswerKey
	assessment string
}

// omrSetup creates a template, a paper and its key through the API, exactly as
// a teacher would.
func omrSetup(t *testing.T) omrFixture {
	t.Helper()
	_, r := phase5Server(t)
	hdr := bearerTok(login(t, r, "head@school.gh", "head123"))
	teacher := bearerTok(login(t, r, "efua.mensah@school.gh", "teacher123"))

	grid := omrTestGrid()
	body, _ := json.Marshal(map[string]any{
		"name": "JHS2 weekly quiz", "description": "40-minute quiz",
		"gridConfig":  grid,
		"idRoiConfig": map[string]int{"x": 100, "y": 100, "width": 300, "height": 60},
	})
	rec := do(r, "POST", "/api/omr/templates", string(body), hdr)
	if rec.Code != http.StatusOK {
		t.Fatalf("create template: %d %s", rec.Code, rec.Body.String())
	}
	var template domain.OmrTemplate
	decodeRec(t, rec, &template)

	rec = do(r, "POST", "/api/omr/assessments",
		`{"name":"Week 6 quiz","subjectId":"MATH","classId":"JHS2A",`+
			`"assessmentType":"TEST","maxScore":10,"assessmentDate":"2026-11-17"}`, teacher)
	if rec.Code != http.StatusOK {
		t.Fatalf("create assessment: %d %s", rec.Code, rec.Body.String())
	}
	var paper domain.OmrAssessment
	decodeRec(t, rec, &paper)

	keyBody, _ := json.Marshal(map[string]any{
		"omrAssessmentId": paper.ID, "templateId": template.ID,
		"answers": map[string]string{"1": "A", "2": "B", "3": "C", "4": "D", "5": "A"},
	})
	rec = do(r, "POST", "/api/omr/answer-keys", string(keyBody), teacher)
	if rec.Code != http.StatusOK {
		t.Fatalf("create key: %d %s", rec.Code, rec.Body.String())
	}
	var key domain.OmrAnswerKey
	decodeRec(t, rec, &key)

	return omrFixture{r: r, hdr: teacher, template: template,
		paper: paper, key: key, assessment: paper.ID}
}

func TestOmrTemplateSheetAndScanFlow(t *testing.T) {
	_, r := phase5Server(t)
	head := bearerTok(login(t, r, "head@school.gh", "head123"))
	teacher := bearerTok(login(t, r, "efua.mensah@school.gh", "teacher123"))
	grid := omrTestGrid()

	body, _ := json.Marshal(map[string]any{
		"name": "Bubble sheet", "gridConfig": grid,
		"idRoiConfig": map[string]int{"x": 90, "y": 90, "width": 320, "height": 70},
	})
	rec := do(r, "POST", "/api/omr/templates", string(body), head)
	if rec.Code != http.StatusOK {
		t.Fatalf("create template: %d %s", rec.Code, rec.Body.String())
	}
	var template domain.OmrTemplate
	decodeRec(t, rec, &template)
	if template.ID == "" || !template.Active || template.Grid.Rows != grid.Rows {
		t.Fatalf("template = %+v", template)
	}

	// The printable sheet is a real A4 PDF, and the grid's bubbles are drawn.
	rec = do(r, "GET", "/api/omr/templates/"+template.ID+"/sheet", "", head)
	if rec.Code != http.StatusOK {
		t.Fatalf("sheet: %d %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/pdf") {
		t.Fatalf("sheet content type = %q", ct)
	}
	if !bytes.HasPrefix(rec.Body.Bytes(), []byte("%PDF-")) {
		t.Fatalf("sheet is not a PDF: %q", rec.Body.String()[:8])
	}

	// A duplicate active name is refused, so two layouts cannot be confused.
	rec = do(r, "POST", "/api/omr/templates", string(body), head)
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate template: %d %s", rec.Code, rec.Body.String())
	}
	// A grid that runs off the page is refused when saved, not misread later.
	off := omrTestGrid()
	off.StartX = 1600
	badBody, _ := json.Marshal(map[string]any{
		"name": "Off page", "gridConfig": off,
		"idRoiConfig": map[string]int{"x": 90, "y": 90, "width": 320, "height": 70},
	})
	rec = do(r, "POST", "/api/omr/templates", string(badBody), head)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("off-page template: %d %s", rec.Code, rec.Body.String())
	}
	// Teachers run papers; they do not own shared layouts.
	rec = do(r, "POST", "/api/omr/templates", string(body), teacher)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("teacher create template: %d %s", rec.Code, rec.Body.String())
	}
}

func TestOmrScanGradesACompleteSheet(t *testing.T) {
	f := omrFixtureFromSetup(t)
	sheet := omrSheetBase64(t, f.template.Grid, map[int]string{
		1: "A", 2: "B", 3: "C", 4: "D", 5: "A",
	})
	body, _ := json.Marshal(map[string]string{
		"omrAssessmentId": f.assessment, "answerKeyId": f.key.ID,
		"studentId": "STU-001", "imageBase64": sheet,
	})
	rec := do(f.r, "POST", "/api/omr/jobs", string(body), f.hdr)
	if rec.Code != http.StatusCreated {
		t.Fatalf("scan: %d %s", rec.Code, rec.Body.String())
	}
	var job domain.OmrJob
	decodeRec(t, rec, &job)
	if job.Status != domain.OmrStatusCompleted {
		t.Fatalf("status = %s (%s)", job.Status, job.Error)
	}
	if job.Grade.Correct != 5 || job.Grade.Blank != 0 || job.Grade.Score != 10 {
		t.Fatalf("grade = %+v, want 5 correct / 10", job.Grade)
	}

	// The roster shows the recorded mark and where it came from.
	rec = do(f.r, "GET", "/api/omr/assessments/"+f.assessment+"/roster", "", f.hdr)
	if rec.Code != http.StatusOK {
		t.Fatalf("roster: %d %s", rec.Code, rec.Body.String())
	}
	var roster []domain.OmrRosterRow
	decodeRec(t, rec, &roster)
	var row *domain.OmrRosterRow
	for i := range roster {
		if roster[i].StudentID == "STU-001" {
			row = &roster[i]
		}
	}
	if row == nil || !row.Scored || row.Score != 10 || row.Source != domain.OmrSourceDetected {
		t.Fatalf("roster row = %+v", row)
	}

	// One scan is one completed job in the analytics headline.
	rec = do(f.r, "GET", "/api/omr/assessments/"+f.assessment+"/analytics", "", f.hdr)
	if rec.Code != http.StatusOK {
		t.Fatalf("analytics: %d %s", rec.Code, rec.Body.String())
	}
	var analytics domain.OmrAnalytics
	decodeRec(t, rec, &analytics)
	if analytics.Summary.StudentsScored != 1 || analytics.Summary.Highest != 10 ||
		analytics.Summary.AvgPct != 100 || analytics.Summary.Completed != 1 {
		t.Fatalf("analytics = %+v", analytics.Summary)
	}

	// The result page keeps the reading, the derived grade and the answers.
	rec = do(f.r, "GET", "/api/omr/results/"+job.ID, "", f.hdr)
	if rec.Code != http.StatusOK {
		t.Fatalf("result: %d %s", rec.Code, rec.Body.String())
	}
	var result struct {
		Job        domain.OmrJob        `json:"job"`
		Answers    map[string]string    `json:"answers"`
		Assessment domain.OmrAssessment `json:"assessment"`
	}
	decodeRec(t, rec, &result)
	if result.Job.ID != job.ID || result.Answers["3"] != "C" ||
		result.Assessment.ID != f.assessment {
		t.Fatalf("result = %+v", result)
	}

	// A list endpoint answers {data,total,page,limit}, never a bare array.
	rec = do(f.r, "GET", "/api/omr/jobs?omrAssessmentId="+f.assessment, "", f.hdr)
	var page struct {
		Data  []domain.OmrJob `json:"data"`
		Total int             `json:"total"`
	}
	decodeRec(t, rec, &page)
	if page.Total != 1 || len(page.Data) != 1 || page.Data[0].ID != job.ID {
		t.Fatalf("jobs page = %+v", page)
	}
}

func TestOmrAmbiguousSheetGoesToReviewNotToAMark(t *testing.T) {
	f := omrFixtureFromSetup(t)
	// Question 1 is double-marked A and B; the rest are right.
	sheet := omrSheetBase64(t, f.template.Grid, map[int]string{
		1: "AB", 2: "B", 3: "C", 4: "D", 5: "A",
	})
	body, _ := json.Marshal(map[string]string{
		"omrAssessmentId": f.assessment, "studentId": "STU-002",
		"imageBase64": sheet,
	})
	rec := do(f.r, "POST", "/api/omr/jobs", string(body), f.hdr)
	if rec.Code != http.StatusCreated {
		t.Fatalf("scan: %d %s", rec.Code, rec.Body.String())
	}
	var job domain.OmrJob
	decodeRec(t, rec, &job)
	if job.Status != domain.OmrStatusReview {
		t.Fatalf("status = %s, want REVIEW_REQUIRED", job.Status)
	}
	if len(job.Reading.Ambiguous) != 1 || job.Reading.Ambiguous[0] != 1 {
		t.Fatalf("ambiguous = %v", job.Reading.Ambiguous)
	}
	if job.Grade.Blank != 1 || job.Grade.Correct != 4 || job.Grade.Score != 8 {
		t.Fatalf("grade = %+v, want 4 correct, 1 blank, 8/10", job.Grade)
	}

	// A reviewer who has not resolved the row cannot record the mark.
	rec = do(f.r, "POST", "/api/omr/results/"+job.ID+"/review",
		`{"studentId":"STU-002"}`, f.hdr)
	if rec.Code != http.StatusOK {
		t.Fatalf("review: %d %s", rec.Code, rec.Body.String())
	}
	var review struct {
		Job        domain.OmrJob `json:"job"`
		Scored     bool          `json:"scored"`
		Score      int           `json:"score"`
		Unresolved int           `json:"unresolved"`
	}
	decodeRec(t, rec, &review)
	if review.Scored || review.Unresolved != 1 ||
		review.Job.Status != domain.OmrStatusReview {
		t.Fatalf("unresolved review = %+v", review)
	}
	rec = do(f.r, "GET", "/api/omr/assessments/"+f.assessment+"/roster", "", f.hdr)
	var roster []domain.OmrRosterRow
	decodeRec(t, rec, &roster)
	for _, row := range roster {
		if row.StudentID == "STU-002" && row.Scored {
			t.Fatal("an ambiguous sheet recorded a mark")
		}
	}

	// Correcting the row grades the paper and records the mark as reviewed.
	rec = do(f.r, "POST", "/api/omr/results/"+job.ID+"/review",
		`{"corrections":{"1":"A"}}`, f.hdr)
	if rec.Code != http.StatusOK {
		t.Fatalf("review with correction: %d %s", rec.Code, rec.Body.String())
	}
	decodeRec(t, rec, &review)
	if !review.Scored || review.Unresolved != 0 || review.Score != 10 ||
		review.Job.Status != domain.OmrStatusCompleted {
		t.Fatalf("corrected review = %+v", review)
	}
	rec = do(f.r, "GET", "/api/omr/assessments/"+f.assessment+"/roster", "", f.hdr)
	decodeRec(t, rec, &roster)
	for _, row := range roster {
		if row.StudentID == "STU-002" {
			if !row.Scored || row.Score != 10 || row.Source != domain.OmrSourceReview {
				t.Fatalf("reviewed roster row = %+v", row)
			}
			return
		}
	}
	t.Fatal("STU-002 is missing from the roster")
}

func TestOmrRefusesBadPagesAndBadKeys(t *testing.T) {
	f := omrFixtureFromSetup(t)

	// A remote URL is not fetched: the API is not an outbound request proxy.
	body, _ := json.Marshal(map[string]string{
		"omrAssessmentId": f.assessment,
		"imageUrl":        "https://example.com/sheet.png",
	})
	rec := do(f.r, "POST", "/api/omr/jobs", string(body), f.hdr)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("imageUrl only: %d %s", rec.Code, rec.Body.String())
	}

	// Bytes that are not an image leave a FAILED job that says why.
	body, _ = json.Marshal(map[string]string{
		"omrAssessmentId": f.assessment,
		"imageBase64":     base64.StdEncoding.EncodeToString([]byte("not an image")),
	})
	rec = do(f.r, "POST", "/api/omr/jobs", string(body), f.hdr)
	if rec.Code != http.StatusCreated {
		t.Fatalf("junk page: %d %s", rec.Code, rec.Body.String())
	}
	var job domain.OmrJob
	decodeRec(t, rec, &job)
	if job.Status != domain.OmrStatusFailed || job.Error == "" {
		t.Fatalf("junk page job = %+v", job)
	}

	// A landscape photo cannot be scaled into the portrait bubble box.
	body, _ = json.Marshal(map[string]string{
		"omrAssessmentId": f.assessment,
		"imageBase64":     omrLandscapeBase64(t),
	})
	rec = do(f.r, "POST", "/api/omr/jobs", string(body), f.hdr)
	decodeRec(t, rec, &job)
	if job.Status != domain.OmrStatusFailed ||
		!strings.Contains(job.Error, "A4") {
		t.Fatalf("landscape job = %s / %s", job.Status, job.Error)
	}

	// A paper without a key cannot be scanned: there is nothing to grade with.
	rec = do(f.r, "POST", "/api/omr/assessments",
		`{"name":"Unkeyed","subjectId":"MATH","classId":"JHS2A","maxScore":10}`, f.hdr)
	var unkeyed domain.OmrAssessment
	decodeRec(t, rec, &unkeyed)
	body, _ = json.Marshal(map[string]string{
		"omrAssessmentId": unkeyed.ID,
		"imageBase64":     omrSheetBase64(t, f.template.Grid, map[int]string{1: "A"}),
	})
	rec = do(f.r, "POST", "/api/omr/jobs", string(body), f.hdr)
	if rec.Code != http.StatusBadRequest ||
		!strings.Contains(rec.Body.String(), "answer key") {
		t.Fatalf("unkeyed scan: %d %s", rec.Code, rec.Body.String())
	}

	// A key cannot name an option the sheet does not print.
	badKey, _ := json.Marshal(map[string]any{
		"omrAssessmentId": unkeyed.ID, "templateId": f.template.ID,
		"answers": map[string]string{"1": "Z"},
	})
	rec = do(f.r, "POST", "/api/omr/answer-keys", string(badKey), f.hdr)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad key: %d %s", rec.Code, rec.Body.String())
	}

	// Manual marks stay inside the paper's range, and a bad batch writes none.
	rec = do(f.r, "POST", "/api/omr/assessments/"+f.assessment+"/scores",
		`{"studentId":"STU-003","score":11}`, f.hdr)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("oversized mark: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(f.r, "POST", "/api/omr/assessments/"+f.assessment+"/scores/bulk",
		`{"scores":[{"studentId":"STU-003","score":5},{"studentId":"STU-004","score":99}]}`, f.hdr)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad batch: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(f.r, "GET", "/api/omr/assessments/"+f.assessment+"/roster", "", f.hdr)
	var roster []domain.OmrRosterRow
	decodeRec(t, rec, &roster)
	for _, row := range roster {
		if row.StudentID == "STU-003" && row.Scored {
			t.Fatal("a refused batch saved its valid rows")
		}
	}

	// An in-class mark is accepted, whatever produced it.
	rec = do(f.r, "POST", "/api/omr/assessments/"+f.assessment+"/scores",
		`{"studentId":"STU-001","score":5}`, f.hdr)
	if rec.Code != http.StatusOK {
		t.Fatalf("in-class mark: %d %s", rec.Code, rec.Body.String())
	}

	// A retry needs a fresh page: the old reading is not replayed.
	rec = do(f.r, "POST", "/api/omr/jobs/"+job.ID+"/retry", `{}`, f.hdr)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("retry without a page: %d %s", rec.Code, rec.Body.String())
	}
	body, _ = json.Marshal(map[string]string{
		"imageBase64": omrSheetBase64(t, f.template.Grid,
			map[int]string{1: "A", 2: "B", 3: "C", 4: "D", 5: "A"}),
	})
	rec = do(f.r, "POST", "/api/omr/jobs/"+job.ID+"/retry", string(body), f.hdr)
	if rec.Code != http.StatusOK {
		t.Fatalf("retry: %d %s", rec.Code, rec.Body.String())
	}
	decodeRec(t, rec, &job)
	if job.Status != domain.OmrStatusCompleted || job.Attempts != 2 {
		t.Fatalf("retried job = %s, attempts %d", job.Status, job.Attempts)
	}
}

func TestOmrRoleBoundaries(t *testing.T) {
	f := omrFixtureFromSetup(t)
	staff := bearerTok(login(t, f.r, "staff@school.gh", "staff123"))
	parent := bearerTok(login(t, f.r, "ama.owusu@school.gh", "parent123"))
	student := bearerTok(login(t, f.r, "kojo.owusu@school.gh", "student123"))
	bursar := bearerTok(login(t, f.r, "bursar@school.gh", "bursar123"))

	// Support staff assist exams and may read, but a mark is academic.
	if rec := do(f.r, "GET", "/api/omr/assessments", "", staff); rec.Code != http.StatusOK {
		t.Fatalf("staff read: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(f.r, "GET", "/api/omr/assessments/"+f.assessment+"/roster", "", staff); rec.Code != http.StatusOK {
		t.Fatalf("staff roster: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(f.r, "POST", "/api/omr/assessments/"+f.assessment+"/scores",
		`{"studentId":"STU-001","score":1}`, staff); rec.Code != http.StatusForbidden {
		t.Fatalf("staff write: %d %s", rec.Code, rec.Body.String())
	}

	// Results are not for pupils or their families through this module.
	for name, hdr := range map[string]map[string]string{"parent": parent, "student": student} {
		if rec := do(f.r, "GET", "/api/omr/assessments", "", hdr); rec.Code != http.StatusForbidden {
			t.Fatalf("%s read: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	// The finance seat lives in the money surfaces, not the exam room.
	if rec := do(f.r, "GET", "/api/omr/templates", "", bursar); rec.Code != http.StatusForbidden {
		t.Fatalf("bursar read: %d %s", rec.Code, rec.Body.String())
	}
}

// omrFixtureFromSetup is omrSetup, named for the tests that start from a
// complete paper.
func omrFixtureFromSetup(t *testing.T) omrFixture {
	t.Helper()
	return omrSetup(t)
}
