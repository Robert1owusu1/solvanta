package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"solvanta/backend/internal/domain"
)

// Compliance reports (parity Phase 6e).
//
// The contract under test is that a report is a snapshot: it is built once,
// stored unchanged, and its CSV download is formatted from that stored snapshot
// — the EMIS return and every internal report go through the same path.

// num reads a JSON number from a snapshot: ints from the memory store and
// floats from a JSON round-trip must compare the same.
func num(value any) float64 {
	switch v := value.(type) {
	case int:
		return float64(v)
	case int64:
		return float64(v)
	case float64:
		return v
	}
	return 0
}

func generateReport(t *testing.T, r http.Handler, hdr map[string]string,
	body string) domain.ComplianceReport {
	t.Helper()
	rec := do(r, "POST", "/api/compliance/reports", body, hdr)
	if rec.Code != http.StatusCreated {
		t.Fatalf("generate report: %d %s", rec.Code, rec.Body.String())
	}
	var report domain.ComplianceReport
	decodeRec(t, rec, &report)
	return report
}

func TestEmisReturnIsASnapshotWithOneExportPath(t *testing.T) {
	s, r := phase5Server(t)
	hdr := bearerTok(login(t, r, "head@school.gh", "head123"))

	report := generateReport(t, r, hdr,
		`{"reportType":"GES_EMIS","parameters":{"academicYearId":"2025/2026","to":"2026-11-17"}}`)
	if report.ID == "" || report.Status != domain.ComplianceReady {
		t.Fatalf("report = %+v", report)
	}
	if len(report.Columns) != len(domain.EMISColumns) ||
		strings.Join(report.Columns, ",") != strings.Join(domain.EMISColumns, ",") {
		t.Fatalf("columns = %v, want the EMIS form", report.Columns)
	}
	// Two classes have pupils: JHS 2 A (6) and JHS 1 A (2).
	if len(report.Rows) != 2 {
		t.Fatalf("rows = %d, want 2 class rows: %v", len(report.Rows), report.Rows)
	}
	if got := num(report.Summary["students"]); got != 8 {
		t.Fatalf("students = %v, want 8", got)
	}
	if got := num(report.Summary["male"]); got != 4 {
		t.Fatalf("male = %v, want 4", got)
	}
	if got := num(report.Summary["female"]); got != 4 {
		t.Fatalf("female = %v, want 4", got)
	}
	if got := num(report.Summary["ageUnknown"]); got != 0 {
		t.Fatalf("ageUnknown = %v, want 0 (every seed pupil has a birth date)", got)
	}
	// JHS 2 A is all 15+ on the report date; JHS 1 A is 12–14.
	var jhs2, jhs1 map[string]any
	for _, row := range report.Rows {
		switch row["class"] {
		case "JHS 2":
			jhs2 = row
		case "JHS 1":
			jhs1 = row
		}
	}
	if jhs2 == nil || jhs1 == nil {
		t.Fatalf("class rows = %v", report.Rows)
	}
	if num(jhs2["total"]) != 6 || num(jhs2["age15Plus"]) != 6 {
		t.Fatalf("JHS 2 row = %v, want 6 pupils all 15+", jhs2)
	}
	if num(jhs1["total"]) != 2 || num(jhs1["age12to14"]) != 2 {
		t.Fatalf("JHS 1 row = %v, want 2 pupils aged 12–14", jhs1)
	}
	if jhs2["stream"] != "A" || jhs1["stream"] != "A" {
		t.Fatalf("stream column = %v / %v", jhs2["stream"], jhs1["stream"])
	}
	if jhs2["teacher"] != "Ms. Efua Mensah" {
		t.Fatalf("class teacher = %v", jhs2["teacher"])
	}
	if jhs2["school"] != "Accra Junior High School" ||
		jhs2["region"] != "Greater Accra" {
		t.Fatalf("school identity = %v / %v", jhs2["school"], jhs2["region"])
	}

	// The list endpoint is paginated, like the contract's.
	rec := do(r, "GET", "/api/compliance/reports", "", hdr)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	var page struct {
		Data  []domain.ComplianceReport `json:"data"`
		Total int                       `json:"total"`
	}
	decodeRec(t, rec, &page)
	if page.Total != 1 || len(page.Data) != 1 || page.Data[0].ID != report.ID {
		t.Fatalf("list = %+v", page)
	}

	// The download is the stored snapshot, byte for byte: one formatter.
	want, err := report.CSV()
	if err != nil {
		t.Fatalf("csv: %v", err)
	}
	rec = do(r, "GET", "/api/compliance/reports/"+report.ID+"/download", "", hdr)
	if rec.Code != http.StatusOK {
		t.Fatalf("download: %d %s", rec.Code, rec.Body.String())
	}
	if got := rec.Body.String(); got != string(want) {
		t.Fatalf("download differs from the stored snapshot:\n%s\n---\n%s",
			got, string(want))
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/csv") {
		t.Fatalf("content type = %q", ct)
	}
	lines := strings.Split(strings.TrimSpace(rec.Body.String()), "\n")
	if len(lines) != len(report.Rows)+1 {
		t.Fatalf("csv has %d lines, want a header + %d rows",
			len(lines), len(report.Rows))
	}
	if !strings.HasPrefix(lines[0], "school,schoolId,region,academicYear") {
		t.Fatalf("csv header = %q", lines[0])
	}

	// A snapshot does not move when the roll does: a new pupil next term must
	// not rewrite a return already filed.
	st, err := s.tenants.For("SCH-001")
	if err != nil {
		t.Fatalf("tenant store: %v", err)
	}
	if err := st.SaveStudent(domain.Student{
		ID: "STU-LATE", FirstName: "Late", LastName: "Arrival",
		Gender: "M", ClassID: "JHS2A", DateOfBirth: "2010-01-01",
	}); err != nil {
		t.Fatalf("save pupil: %v", err)
	}
	rec = do(r, "GET", "/api/compliance/reports/"+report.ID, "", hdr)
	var reread domain.ComplianceReport
	decodeRec(t, rec, &reread)
	if len(reread.Rows) != len(report.Rows) ||
		num(reread.Summary["students"]) != num(report.Summary["students"]) {
		t.Fatalf("filed return changed: %+v", reread.Summary)
	}

	// A second generation is a new row, not an edit of the first.
	second := generateReport(t, r, hdr,
		`{"reportType":"GES_EMIS","parameters":{"to":"2026-11-17"}}`)
	if second.ID == report.ID {
		t.Fatal("re-generating reused the filed report id")
	}
	if got := num(second.Summary["students"]); got != 9 {
		t.Fatalf("new return students = %v, want 9 after the new pupil", got)
	}
}

func TestComplianceReportTypesCoverExistingData(t *testing.T) {
	_, r := phase5Server(t)
	hdr := bearerTok(login(t, r, "head@school.gh", "head123"))

	enrolment := generateReport(t, r, hdr, `{"reportType":"ENROLLMENT"}`)
	if enrolment.RowCount() != 2 || num(enrolment.Summary["students"]) != 8 {
		t.Fatalf("enrolment = %+v", enrolment.Summary)
	}
	if enrolment.Columns[0] != "class" || enrolment.Rows[0]["total"] == nil {
		t.Fatalf("enrolment shape = %v / %v", enrolment.Columns, enrolment.Rows[0])
	}

	// No window: the report defaults to the last 90 days (a term), which is
	// the register the demo data holds.
	attendance := generateReport(t, r, hdr, `{"reportType":"ATTENDANCE"}`)
	if num(attendance.Summary["records"]) == 0 {
		t.Fatalf("attendance summary = %+v", attendance.Summary)
	}
	rate := num(attendance.Summary["attendanceRatePct"])
	if rate < 0 || rate > 100 {
		t.Fatalf("attendance rate = %v", attendance.Summary["attendanceRatePct"])
	}

	outcomes := generateReport(t, r, hdr, `{"reportType":"ASSESSMENT_OUTCOMES"}`)
	if num(outcomes.Summary["assessments"]) == 0 || num(outcomes.Summary["marked"]) == 0 {
		t.Fatalf("outcomes summary = %+v", outcomes.Summary)
	}
	for _, row := range outcomes.Rows {
		if row["subject"] == "" || row["assessment"] == "" {
			t.Fatalf("outcome row lost its paper identity: %v", row)
		}
	}

	financial := generateReport(t, r, hdr, `{"reportType":"FINANCIAL_SUMMARY"}`)
	invoiced := num(financial.Summary["invoiced"])
	collected := num(financial.Summary["collected"])
	outstanding := num(financial.Summary["outstanding"])
	if invoiced <= 0 || collected < 0 || outstanding < 0 {
		t.Fatalf("financial summary = %+v", financial.Summary)
	}
	if outstanding != invoiced-collected {
		t.Fatalf("outstanding %v != invoiced %v - collected %v",
			outstanding, invoiced, collected)
	}
	// Rows are per term and must add up to the summary.
	sum := 0.0
	for _, row := range financial.Rows {
		sum += num(row["invoiced"])
	}
	if sum != invoiced {
		t.Fatalf("term rows invoiced %v != summary %v", sum, invoiced)
	}
	// A class scope narrows the ledger to that class's pupils; it is not
	// stored and ignored.
	scoped := generateReport(t, r, hdr,
		`{"reportType":"FINANCIAL_SUMMARY","parameters":{"classId":"JHS1A"}}`)
	if num(scoped.Summary["invoices"]) == 0 ||
		num(scoped.Summary["invoices"]) >= num(financial.Summary["invoices"]) {
		t.Fatalf("class-scoped invoices = %v of %v",
			scoped.Summary["invoices"], financial.Summary["invoices"])
	}
}

func TestComplianceRefusesEmptyOrInvalidReports(t *testing.T) {
	_, r := phase5Server(t)
	hdr := bearerTok(login(t, r, "head@school.gh", "head123"))

	cases := map[string]string{
		"unknown type":     `{"reportType":"MADE_UP"}`,
		"missing type":     `{"reportType":""}`,
		"inverted dates":   `{"reportType":"ATTENDANCE","parameters":{"from":"2026-11-17","to":"2026-01-01"}}`,
		"bad date":         `{"reportType":"ATTENDANCE","parameters":{"from":"17-11-2026"}}`,
		"unknown class":    `{"reportType":"ENROLLMENT","parameters":{"classId":"JHS9Z"}}`,
		"empty window":     `{"reportType":"ATTENDANCE","parameters":{"from":"1999-01-01","to":"1999-01-31"}}`,
		"empty class EMIS": `{"reportType":"GES_EMIS","parameters":{"classId":"JHS1B"}}`,
	}
	for name, body := range cases {
		rec := do(r, "POST", "/api/compliance/reports", body, hdr)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}

	// Nothing was stored, so the list stays empty.
	rec := do(r, "GET", "/api/compliance/reports", "", hdr)
	var page struct {
		Total int `json:"total"`
	}
	decodeRec(t, rec, &page)
	if page.Total != 0 {
		t.Fatalf("refused reports were stored: %d", page.Total)
	}

	// A missing report is a 404 on both read paths.
	for _, path := range []string{
		"/api/compliance/reports/CMP-NOPE",
		"/api/compliance/reports/CMP-NOPE/download",
	} {
		if rec := do(r, "GET", path, "", hdr); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
	}
}

func TestComplianceRoleBoundaries(t *testing.T) {
	_, r := phase5Server(t)
	head := bearerTok(login(t, r, "head@school.gh", "head123"))
	teacher := bearerTok(login(t, r, "efua.mensah@school.gh", "teacher123"))
	staff := bearerTok(login(t, r, "staff@school.gh", "staff123"))
	parent := bearerTok(login(t, r, "ama.owusu@school.gh", "parent123"))
	bursar := bearerTok(login(t, r, "bursar@school.gh", "bursar123"))

	report := generateReport(t, r, head, `{"reportType":"ENROLLMENT"}`)

	// Support staff prepare the census: read yes, file no.
	if rec := do(r, "GET", "/api/compliance/reports", "", staff); rec.Code != http.StatusOK {
		t.Fatalf("staff read: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(r, "GET", "/api/compliance/reports/"+report.ID+"/download", "", staff); rec.Code != http.StatusOK {
		t.Fatalf("staff download: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(r, "POST", "/api/compliance/reports", `{"reportType":"ENROLLMENT"}`, staff); rec.Code != http.StatusForbidden {
		t.Fatalf("staff generate: %d %s", rec.Code, rec.Body.String())
	}

	// A return is a filing on the school's behalf, not a classroom action.
	for name, hdr := range map[string]map[string]string{
		"teacher": teacher, "parent": parent, "bursar": bursar,
	} {
		if rec := do(r, "GET", "/api/compliance/reports", "", hdr); rec.Code != http.StatusForbidden {
			t.Errorf("%s read: %d %s", name, rec.Code, rec.Body.String())
		}
	}
}
