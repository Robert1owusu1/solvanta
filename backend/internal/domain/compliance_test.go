package domain

import (
	"strings"
	"testing"
)

// Compliance reports (parity Phase 6e), domain rules. These pin the two things
// the export depends on: the EMIS age band is derived from the birth date (and
// says unknown rather than guessing), and the CSV is formatted from the stored
// snapshot's own columns.

func TestComplianceTypesAndParameters(t *testing.T) {
	for _, reportType := range ComplianceTypes {
		if problem := ComplianceTypeProblem(reportType); problem != "" {
			t.Errorf("%s: %s", reportType, problem)
		}
		if ComplianceTypeLabel(reportType) == reportType {
			t.Errorf("%s has no human label", reportType)
		}
	}
	if problem := ComplianceTypeProblem("enrollment"); problem != "" {
		t.Fatalf("lower-case type refused: %s", problem)
	}
	if ComplianceTypeProblem("MADE_UP") == "" {
		t.Fatal("an unknown type was accepted")
	}

	if problem := (ComplianceParameters{From: "2026-01-01", To: "2026-03-31"}).Problem(); problem != "" {
		t.Fatalf("valid window refused: %s", problem)
	}
	bad := map[string]ComplianceParameters{
		"bad from": {From: "01-01-2026"},
		"bad to":   {To: "2026-13-01"},
		"inverted": {From: "2026-03-31", To: "2026-01-01"},
	}
	for name, p := range bad {
		if p.Problem() == "" {
			t.Errorf("%s: parameters accepted", name)
		}
	}
	// An empty window is the whole current scope, not an error.
	if problem := (ComplianceParameters{}).Problem(); problem != "" {
		t.Fatalf("empty parameters refused: %s", problem)
	}
}

func TestEmisAgeBand(t *testing.T) {
	cases := []struct {
		birth, asOf, want string
	}{
		{"2010-04-12", "2026-04-11", "15plus"},  // day before the 16th birthday
		{"2012-05-01", "2026-05-01", "12to14"},  // 14 on the day
		{"2014-09-01", "2026-08-31", "under12"}, // 11 until the next day
		{"2012-01-11", "2026-11-17", "12to14"},
		{"", "2026-11-17", "unknown"},
		{"2010-04-12", "", "unknown"},
		{"not-a-date", "2026-11-17", "unknown"},
		{"2030-01-01", "2026-11-17", "unknown"}, // a future birth is not a band
	}
	for _, c := range cases {
		if got := EmisAgeBand(c.birth, c.asOf); got != c.want {
			t.Errorf("EmisAgeBand(%q, %q) = %q, want %q",
				c.birth, c.asOf, got, c.want)
		}
	}
}

func TestComplianceCSVUsesTheStoredColumns(t *testing.T) {
	report := ComplianceReport{
		Columns: []string{"class", "male", "rate", "note"},
		Rows: []map[string]any{
			{"class": "JHS 2 A", "male": 3, "rate": 87.5, "note": "a, b"},
			{"class": "JHS 1 A", "male": 1, "note": `quote "here"`},
		},
	}
	data, err := report.CSV()
	if err != nil {
		t.Fatalf("csv: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 3 {
		t.Fatalf("csv = %q", string(data))
	}
	if lines[0] != "class,male,rate,note" {
		t.Fatalf("header = %q", lines[0])
	}
	if lines[1] != `JHS 2 A,3,87.5,"a, b"` {
		t.Fatalf("row = %q", lines[1])
	}
	// A missing value is blank, never zero.
	if lines[2] != `JHS 1 A,1,,"quote ""here"""` {
		t.Fatalf("row = %q", lines[2])
	}

	if _, err := (ComplianceReport{}).CSV(); err == nil {
		t.Fatal("a report with no columns produced a file")
	}
}

func TestComplianceRateRoundsAndGuardsZero(t *testing.T) {
	cases := []struct{ part, whole, want int }{
		{1, 3, 33}, {2, 3, 67}, {0, 0, 0}, {5, 0, 0}, {3, 3, 100},
	}
	for _, c := range cases {
		if got := ComplianceRate(c.part, c.whole); got != c.want {
			t.Errorf("ComplianceRate(%d, %d) = %d, want %d",
				c.part, c.whole, got, c.want)
		}
	}
}

func TestComplianceCSVNeutralisesFormulas(t *testing.T) {
	report := ComplianceReport{
		Columns: []string{"note"},
		Rows:    []map[string]any{{"note": `=HYPERLINK("http://x")`}},
	}
	data, err := report.CSV()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `'=HYPERLINK`) {
		t.Fatalf("formula was not neutralised: %q", string(data))
	}
}
