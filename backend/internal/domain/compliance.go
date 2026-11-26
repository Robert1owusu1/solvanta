package domain

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Compliance reports (parity Phase 6e).
//
// A compliance report is a stored snapshot of what the school already knows at
// the moment it is generated: enrolment, attendance, recorded outcomes, the fee
// ledger, and the national (GES EMIS) return. Nothing here is invented and
// nothing is editable afterwards — a later enrolment change does not rewrite a
// return that has already been filed, and re-generating produces a new row.
//
// There is exactly one export path. A report stores its columns and rows; the
// CSV download formats those, and the GES EMIS return is simply the report type
// whose columns are the EMIS enrolment columns. No second formatter, and no
// separate "EMIS export" endpoint, exists.
//
// Money is whole GHS integers, matching fees and the canteen.

const (
	ComplianceEnrollment = "ENROLLMENT"
	ComplianceAttendance = "ATTENDANCE"
	ComplianceOutcomes   = "ASSESSMENT_OUTCOMES"
	ComplianceFinancial  = "FINANCIAL_SUMMARY"
	ComplianceEMIS       = "GES_EMIS"

	ComplianceReady  = "READY"
	ComplianceFailed = "FAILED"
)

// ComplianceTypes are the reports a school can generate, in menu order. The
// EMIS return sits last: it is the national filing, the others are internal.
var ComplianceTypes = []string{
	ComplianceEnrollment,
	ComplianceAttendance,
	ComplianceOutcomes,
	ComplianceFinancial,
	ComplianceEMIS,
}

func ComplianceTypeLabel(reportType string) string {
	switch reportType {
	case ComplianceEnrollment:
		return "Enrolment summary"
	case ComplianceAttendance:
		return "Attendance compliance"
	case ComplianceOutcomes:
		return "Assessment outcomes"
	case ComplianceFinancial:
		return "Financial summary"
	case ComplianceEMIS:
		return "GES EMIS return"
	}
	return reportType
}

// ComplianceTypeProblem explains why a report type is unknown, or returns "".
func ComplianceTypeProblem(reportType string) string {
	for _, t := range ComplianceTypes {
		if t == strings.ToUpper(strings.TrimSpace(reportType)) {
			return ""
		}
	}
	return "reportType must be one of " + strings.Join(ComplianceTypes, ", ")
}

// ComplianceParameters scope a snapshot. All are optional: an unscoped report
// covers the whole school at the moment it is generated. Each report type uses
// the scope it can honour: the class narrows enrolment, attendance, outcomes
// and the fee ledger; the window narrows attendance and sets the EMIS age
// reference date; the academic year is printed on the EMIS return. A parameter
// a type cannot honour is stored with the snapshot as context, never applied
// to data it does not describe.
type ComplianceParameters struct {
	AcademicYearID string `json:"academicYearId,omitempty"`
	AcademicTermID string `json:"academicTermId,omitempty"`
	ClassID        string `json:"classId,omitempty"`
	From           string `json:"from,omitempty"`
	To             string `json:"to,omitempty"`
}

// Problem validates the window. Dates are yyyy-MM-dd, and an inverted window is
// refused rather than silently producing an empty report.
func (p ComplianceParameters) Problem() string {
	for _, d := range []struct{ name, value string }{
		{"from", p.From}, {"to", p.To},
	} {
		if d.value == "" {
			continue
		}
		if _, err := time.Parse("2006-01-02", d.value); err != nil {
			return d.name + " must be a yyyy-MM-dd date"
		}
	}
	if p.From != "" && p.To != "" && p.From > p.To {
		return "from cannot be after to"
	}
	return ""
}

// ComplianceReport is one stored snapshot. Rows are ordered maps of the report's
// own columns; a value the school does not hold is blank, never zeroed data.
type ComplianceReport struct {
	ID          string               `json:"id"`
	ReportType  string               `json:"reportType"`
	Status      string               `json:"status"`
	Parameters  ComplianceParameters `json:"parameters"`
	Columns     []string             `json:"columns"`
	Rows        []map[string]any     `json:"rows"`
	Summary     map[string]any       `json:"summary"`
	GeneratedBy string               `json:"generatedBy,omitempty"`
	GeneratedAt string               `json:"generatedAt"`
	Error       string               `json:"error,omitempty"`
}

func (r ComplianceReport) Key() string { return r.ID }

// RowCount is the number of data rows in the snapshot.
func (r ComplianceReport) RowCount() int { return len(r.Rows) }

// CSV renders the snapshot with its own columns. This is the only formatter in
// the codebase: the EMIS return and every internal report go through it, so the
// file a school downloads is exactly the snapshot the server stores.
func (r ComplianceReport) CSV() ([]byte, error) {
	if len(r.Columns) == 0 {
		return nil, fmt.Errorf("the report has no columns")
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if err := w.Write(r.Columns); err != nil {
		return nil, err
	}
	for _, row := range r.Rows {
		record := make([]string, len(r.Columns))
		for i, column := range r.Columns {
			record[i] = complianceCell(row[column])
		}
		if err := w.Write(record); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func complianceCell(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return complianceString(v)
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	}
	return fmt.Sprint(value)
}

// complianceString stops a name or note beginning with = + - @ from becoming a
// spreadsheet formula. The CSV writer still quotes embedded commas/quotes.
func complianceString(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return v
	}
	switch v[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + v
	}
	return v
}

// EMISColumns is the enrolment return in the order the national form reads it.
// It lives in one place so a schema change is a one-line edit rather than a
// second export path. Age bands are derived from the pupil's date of birth as
// of the report date; a missing birth date is reported as UNKNOWN, not assumed.
var EMISColumns = []string{
	"school", "schoolId", "region", "academicYear", "class", "stream",
	"teacher", "male", "female", "total",
	"ageUnder12", "age12to14", "age15Plus", "ageUnknown",
}

// EmisAgeBand returns the EMIS age band for a date of birth as of asOf, or
// "unknown" when either date is missing or unparseable.
func EmisAgeBand(dateOfBirth, asOf string) string {
	birth, err := time.Parse("2006-01-02", strings.TrimSpace(dateOfBirth))
	if err != nil {
		return "unknown"
	}
	at, err := time.Parse("2006-01-02", strings.TrimSpace(asOf))
	if err != nil {
		return "unknown"
	}
	if birth.After(at) {
		return "unknown"
	}
	age := at.Year() - birth.Year()
	if at.YearDay() < birth.YearDay() {
		age--
	}
	switch {
	case age < 12:
		return "under12"
	case age < 15:
		return "12to14"
	default:
		return "15plus"
	}
}

// ComplianceRate is a rounded percentage, or blank when there is nothing to
// divide.
func ComplianceRate(part, whole int) int {
	if whole <= 0 || part <= 0 {
		return 0
	}
	return int(float64(part)*100/float64(whole) + 0.5)
}
