package httpapi

import (
	"encoding/csv"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
)

// Independent report card generator (parity Phase 3): CSV in, PDF out, with no
// enrolled students and no writes to the ledger. This is the onboarding and
// exam-only path — a school that has a spreadsheet of marks should be able to
// produce a report card before it has imported a single pupil.
//
// Accepted shapes (header row required, case- and space-insensitive):
//
//	student,class,subject,score,total[,term,year]   one row per subject
//	student,class,mathematics,english,...[,total]   one column per subject
//
// In the wide shape a cell is a mark out of `total` (default 100). Numbers are
// never invented: a blank cell is no result, not a zero.

type independentReportBody struct {
	CSV        string `json:"csv"`
	TemplateID string `json:"templateId"`
}

type independentStudent struct {
	snapshot domain.ReportCardSnapshot
	sum      map[string]float64
	count    map[string]int
}

func normHeader(s string) string {
	s = strings.TrimPrefix(s, "\ufeff")
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.NewReplacer(" ", "", "_", "", "-", "", "\t", "").Replace(s)
	return s
}

func headerIndex(headers []string, names ...string) int {
	for i, h := range headers {
		nh := normHeader(h)
		for _, name := range names {
			if nh == name {
				return i
			}
		}
	}
	return -1
}

func parseFloatCell(s string) (float64, bool) {
	s = strings.TrimSpace(strings.TrimSuffix(s, "%"))
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

// parseIndependentCSV turns a sheet into cards. It returns a message for the
// caller when the sheet cannot be understood, rather than a partial document.
func parseIndependentCSV(text string, schoolName string, termName, year string, tmpl domain.ReportCardTemplate) ([]domain.ReportCardSnapshot, error) {
	reader := csv.NewReader(strings.NewReader(text))
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true
	records, err := reader.ReadAll()
	if err != nil && err != io.EOF {
		return nil, fmt.Errorf("read CSV: %w", err)
	}
	if len(records) == 0 {
		return nil, fmt.Errorf("the CSV is empty")
	}
	headers := records[0]
	studentCol := headerIndex(headers, "student", "name", "pupil", "learner")
	classCol := headerIndex(headers, "class", "classid", "grade")
	subjectCol := headerIndex(headers, "subject")
	scoreCol := headerIndex(headers, "score", "mark", "marks", "average", "avg", "percent", "percentage")
	totalCol := headerIndex(headers, "total", "outof", "max", "maximum")
	termCol := headerIndex(headers, "term")
	yearCol := headerIndex(headers, "year", "academicyear")
	if studentCol < 0 {
		return nil, fmt.Errorf("the CSV needs a student (or name) column")
	}
	if subjectCol >= 0 && scoreCol < 0 {
		return nil, fmt.Errorf("the CSV needs a score column next to subject")
	}

	// Wide shape: every non-reserved column is a subject.
	reserved := map[int]bool{
		studentCol: true, classCol: true, subjectCol: true, scoreCol: true,
		totalCol: true, termCol: true, yearCol: true,
	}
	wideSubjects := map[int]string{}
	if subjectCol < 0 {
		for i, h := range headers {
			if reserved[i] || strings.TrimSpace(h) == "" {
				continue
			}
			wideSubjects[i] = strings.TrimSpace(h)
		}
		if len(wideSubjects) == 0 {
			return nil, fmt.Errorf("the CSV needs subject columns or a subject column")
		}
	}

	byStudent := map[string]*independentStudent{}
	order := []string{}
	for line, row := range records[1:] {
		if len(row) == 0 || strings.TrimSpace(strings.Join(row, "")) == "" {
			continue
		}
		cell := func(i int) string {
			if i < 0 || i >= len(row) {
				return ""
			}
			return strings.TrimSpace(row[i])
		}
		name := cell(studentCol)
		if name == "" {
			return nil, fmt.Errorf("row %d has no student name", line+2)
		}
		class := ""
		if classCol >= 0 {
			class = cell(classCol)
		}
		rowTerm, rowYear := termName, year
		if termCol >= 0 && cell(termCol) != "" {
			rowTerm = cell(termCol)
		}
		if yearCol >= 0 && cell(yearCol) != "" {
			rowYear = cell(yearCol)
		}
		key := strings.ToLower(name) + "\x00" + strings.ToLower(class)
		entry := byStudent[key]
		if entry == nil {
			entry = &independentStudent{
				sum:   map[string]float64{},
				count: map[string]int{},
				snapshot: domain.ReportCardSnapshot{
					SchoolName: schoolName, StudentName: name, ClassID: class,
					Term: rowTerm, Year: rowYear,
					StudentID:    fmt.Sprintf("CSV-%d", len(order)+1),
					TemplateID:   tmpl.ID,
					TemplateName: tmpl.Name,
					Layout:       tmpl.Layout,
				},
			}
			byStudent[key] = entry
			order = append(order, key)
		}

		add := func(subject string, score, total float64) error {
			subject = strings.TrimSpace(subject)
			if subject == "" {
				return fmt.Errorf("row %d has a mark but no subject", line+2)
			}
			if total <= 0 {
				total = 100
			}
			if score < 0 || score > total {
				return fmt.Errorf("row %d: %s's %s mark %.2f is outside 0-%.2f",
					line+2, name, subject, score, total)
			}
			id := strings.ToUpper(strings.ReplaceAll(subject, " ", ""))
			entry.sum[id] += 100 * score / total
			entry.count[id]++
			return nil
		}

		if subjectCol >= 0 {
			subject := cell(subjectCol)
			score, ok := parseFloatCell(cell(scoreCol))
			if !ok {
				continue // a blank mark is no result, not a zero
			}
			total := 100.0
			if totalCol >= 0 {
				if v, ok := parseFloatCell(cell(totalCol)); ok && v > 0 {
					total = v
				}
			}
			if err := add(subject, score, total); err != nil {
				return nil, err
			}
			continue
		}

		total := 100.0
		if totalCol >= 0 {
			if v, ok := parseFloatCell(cell(totalCol)); ok && v > 0 {
				total = v
			}
		}
		for i, subject := range wideSubjects {
			score, ok := parseFloatCell(cell(i))
			if !ok {
				continue
			}
			if err := add(subject, score, total); err != nil {
				return nil, err
			}
		}
	}
	if len(order) == 0 {
		return nil, fmt.Errorf("the CSV has no student rows")
	}

	out := make([]domain.ReportCardSnapshot, 0, len(order))
	for _, key := range order {
		e := byStudent[key]
		subjects := buildSubjectRows(e.sum, e.count)
		if len(subjects) == 0 {
			continue
		}
		e.snapshot.Subjects = subjects
		scheme := domain.DefaultGradingConfig("").SchemeFor(e.snapshot.ClassID, nil)
		e.snapshot.Overall, e.snapshot.OverallGrade = overallOf(subjects, scheme)
		out = append(out, e.snapshot)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("the CSV has no readable marks")
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].ClassID != out[j].ClassID {
			return out[i].ClassID < out[j].ClassID
		}
		return out[i].StudentName < out[j].StudentName
	})
	return out, nil
}

func (s *Server) independentCards(c *gin.Context, body independentReportBody) ([]domain.ReportCardSnapshot, bool) {
	if strings.TrimSpace(body.CSV) == "" {
		fail(c, http.StatusBadRequest, "Paste a CSV with a header row and at least one student")
		return nil, false
	}
	tmpl, ok := s.resolveTemplate(c, body.TemplateID)
	if !ok {
		return nil, false
	}
	term := s.db(c).Term()
	school := s.db(c).School()
	cards, err := parseIndependentCSV(body.CSV, school.Name, term.Name, term.Year, tmpl)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return nil, false
	}
	return cards, true
}

func (s *Server) independentReportPreview(c *gin.Context) {
	var body independentReportBody
	if !bind(c, &body) {
		return
	}
	cards, ok := s.independentCards(c, body)
	if !ok {
		return
	}
	sendJSON(c, gin.H{"count": len(cards), "students": cards})
}

func (s *Server) independentReportPDF(c *gin.Context) {
	var body independentReportBody
	if !bind(c, &body) {
		return
	}
	cards, ok := s.independentCards(c, body)
	if !ok {
		return
	}
	pdf := renderReportCardsPDF(cards)
	c.Header("X-Report-Cards", itoa(len(cards)))
	c.Header("Content-Disposition", `attachment; filename="independent-report-cards.pdf"`)
	c.Data(http.StatusOK, "application/pdf", pdf)
}
