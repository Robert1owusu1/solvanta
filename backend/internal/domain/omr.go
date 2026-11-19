package domain

import (
	"math"
	"sort"
	"strconv"
	"strings"
)

// OMR bubble sheets (parity Phase 6d).
//
// A bubble sheet is not handwriting. The sheet is printed from a template that
// says exactly where every bubble sits, so reading it is a geometric question —
// which circle is filled? — and that detector lives in internal/omr, separate
// from the handwriting OCR pipeline. Nothing here guesses a mark: a detector
// reading is stored as a reading, the answer key turns it into a score, and a
// person can review either before the score is recorded.
//
// Marks are whole integers, matching the gradebook. A score is always derived
// from the key (correct answers × max score ÷ questions), never typed in by the
// detector, and a manual score is a separate, attributed row.

const (
	// Job statuses. The upper-case values match the EduMetrics contract the
	// parity build follows; the client displays them as they are.
	OmrStatusQueued     = "QUEUED"
	OmrStatusProcessing = "PROCESSING"
	OmrStatusCompleted  = "COMPLETED"
	OmrStatusReview     = "REVIEW_REQUIRED"
	OmrStatusFailed     = "FAILED"

	// Where a recorded score came from. Never blank: a mark always says how it
	// was produced.
	OmrSourceDetected = "omr"    // the detector read the sheet and the key graded it
	OmrSourceReview   = "review" // a person corrected the reading, then it graded
	OmrSourceManual   = "manual" // entered from the roster, no sheet involved

	// Assessment types in the OMR module. Kept as the contract spells them.
	OmrTypeQuiz       = "QUIZ"
	OmrTypeTest       = "TEST"
	OmrTypeExam       = "EXAM"
	OmrTypeAssignment = "ASSIGNMENT"

	// A printable sheet is A4 at 200 DPI. Templates place bubbles in this
	// coordinate box; the sheet PDF scales it to A4 and the detector scales an
	// uploaded page back into it, so one geometry serves both.
	OmrSheetWidthPx  = 1654
	OmrSheetHeightPx = 2339
)

// OmrOptionLabels are the default bubble columns when a template names none.
var OmrOptionLabels = []string{"A", "B", "C", "D", "E"}

// OmrGrid is the bubble lattice on the page: rows of questions, one circle per
// option, at a fixed step. Coordinates are pixels in the sheet box above.
type OmrGrid struct {
	Rows           int      `json:"rows"`
	Cols           int      `json:"cols"`
	BubbleRadiusPx int      `json:"bubble_radius_px"`
	StartX         int      `json:"start_x"`
	StartY         int      `json:"start_y"`
	StepX          int      `json:"step_x"`
	StepY          int      `json:"step_y"`
	Options        []string `json:"options,omitempty"`
}

// OmrIDBox is the reserved rectangle where the pupil writes their index
// number. The detector does not read it (that would be handwriting); it is
// there for the person reviewing the page to identify the pupil.
type OmrIDBox struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

// Columns returns the bubble labels, defaulting to A–E only when the template
// did not name them and the column count matches that default.
func (g OmrGrid) Columns() []string {
	if len(g.Options) > 0 {
		out := make([]string, len(g.Options))
		for i, o := range g.Options {
			out[i] = strings.ToUpper(strings.TrimSpace(o))
		}
		return out
	}
	if g.Cols > 0 && g.Cols <= len(OmrOptionLabels) {
		return append([]string(nil), OmrOptionLabels[:g.Cols]...)
	}
	out := make([]string, max(g.Cols, 0))
	for i := range out {
		if i < 26 {
			out[i] = string(rune('A' + i))
		}
	}
	return out
}

// Center returns the bubble centre for a zero-based row and column, in the
// sheet's pixel box.
func (g OmrGrid) Center(row, col int) (int, int) {
	return g.StartX + col*g.StepX, g.StartY + row*g.StepY
}

// Problem explains why a grid cannot be printed or read, or returns "" when it
// is valid. The same rules protect both the PDF and the detector: a template
// whose bubbles run off the page is refused when it is saved, not silently
// misread later.
func (g OmrGrid) Problem() string {
	if g.Rows < 1 || g.Rows > 200 {
		return "rows must be between 1 and 200"
	}
	if g.Cols < 2 || g.Cols > 6 {
		return "cols must be between 2 and 6"
	}
	if g.BubbleRadiusPx < 3 || g.BubbleRadiusPx > 40 {
		return "bubble radius must be between 3 and 40 px"
	}
	if g.StartX < 0 || g.StartY < 0 {
		return "start position cannot be negative"
	}
	if g.StepX <= 2*g.BubbleRadiusPx || g.StepY <= 2*g.BubbleRadiusPx {
		return "steps must leave a gap between bubbles"
	}
	options := g.Columns()
	if len(options) != g.Cols {
		return "options must name one label per column"
	}
	seen := map[string]bool{}
	for _, o := range options {
		if o == "" {
			return "option labels cannot be blank"
		}
		if seen[o] {
			return "option labels must be unique"
		}
		seen[o] = true
	}
	right := g.StartX + (g.Cols-1)*g.StepX + g.BubbleRadiusPx
	bottom := g.StartY + (g.Rows-1)*g.StepY + g.BubbleRadiusPx
	if right > OmrSheetWidthPx || bottom > OmrSheetHeightPx {
		return "the grid runs off the sheet"
	}
	return ""
}

// OmrIDBoxProblem validates the index box against the sheet.
func (b OmrIDBox) Problem() string {
	if b.X < 0 || b.Y < 0 || b.Width <= 0 || b.Height <= 0 {
		return "the index box needs a position and a size"
	}
	if b.X+b.Width > OmrSheetWidthPx || b.Y+b.Height > OmrSheetHeightPx {
		return "the index box runs off the sheet"
	}
	return ""
}

// OmrTemplate is a reusable sheet layout. Retiring one archives it rather than
// deleting it, so answer keys and scanned jobs from earlier terms still say
// which layout read them.
type OmrTemplate struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Grid        OmrGrid  `json:"gridConfig"`
	IDBox       OmrIDBox `json:"idRoiConfig"`
	Active      bool     `json:"active"`
	CreatedAt   string   `json:"createdAt,omitempty"`
	UpdatedAt   string   `json:"updatedAt,omitempty"`
}

func (t OmrTemplate) Key() string { return t.ID }

// OmrAssessment is one exam scanned on bubble sheets. It is an academic record,
// not a gradebook assessment: its scores are recorded explicitly from a sheet
// or the roster and never finalise a report card by themselves.
type OmrAssessment struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	SubjectID string `json:"subjectId"`
	ClassID   string `json:"classId"`
	YearID    string `json:"academicYearId,omitempty"`
	TermID    string `json:"academicTermId,omitempty"`
	Type      string `json:"assessmentType,omitempty"`
	MaxScore  int    `json:"maxScore"`
	Date      string `json:"assessmentDate,omitempty"`
	DraftID   string `json:"assessmentDraftId,omitempty"`
	CreatedBy string `json:"createdBy,omitempty"`
	CreatedAt string `json:"createdAt,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

func (a OmrAssessment) Key() string { return a.ID }

// OmrAnswerKey is one key per assessment: question number → correct option.
type OmrAnswerKey struct {
	ID           string            `json:"id"`
	AssessmentID string            `json:"omrAssessmentId"`
	TemplateID   string            `json:"templateId"`
	Answers      map[string]string `json:"answers"`
	CreatedBy    string            `json:"createdBy,omitempty"`
	CreatedAt    string            `json:"createdAt,omitempty"`
	UpdatedAt    string            `json:"updatedAt,omitempty"`
}

func (k OmrAnswerKey) Key() string { return k.ID }

// Questions returns the key's question numbers in numeric order, so the sheet,
// the review form and the grade all walk the paper in the same order.
func (k OmrAnswerKey) Questions() []int {
	out := make([]int, 0, len(k.Answers))
	for q := range k.Answers {
		n, err := strconv.Atoi(strings.TrimSpace(q))
		if err != nil || n <= 0 {
			continue
		}
		out = append(out, n)
	}
	sort.Ints(out)
	return out
}

// Answer returns the keyed option for a question, normalised to upper case.
func (k OmrAnswerKey) Answer(question int) string {
	for q, a := range k.Answers {
		if n, err := strconv.Atoi(strings.TrimSpace(q)); err == nil && n == question {
			return normalizeOption(a)
		}
	}
	return ""
}

// Problem validates the key against its template: every question must be on
// the sheet and every answer must be one of the sheet's options.
func (k OmrAnswerKey) Problem(template OmrTemplate) string {
	if len(k.Answers) == 0 {
		return "an answer key needs at least one answer"
	}
	options := map[string]bool{}
	for _, o := range template.Grid.Columns() {
		options[o] = true
	}
	seen := map[int]bool{}
	for q, a := range k.Answers {
		n, err := strconv.Atoi(strings.TrimSpace(q))
		if err != nil || n < 1 {
			return "question numbers must be positive integers"
		}
		if n > template.Grid.Rows {
			return "question " + strconv.Itoa(n) + " is not on the template"
		}
		if seen[n] {
			return "question " + strconv.Itoa(n) + " appears twice"
		}
		seen[n] = true
		option := normalizeOption(a)
		if option == "" || !options[option] {
			return "question " + strconv.Itoa(n) + " must be one of the template's options"
		}
	}
	return ""
}

func normalizeOption(s string) string {
	return strings.ToUpper(strings.TrimSpace(s))
}

// OmrReading is what the detector saw: the option it chose for each question
// (keyed by question number), and the questions it refused to decide. A blank
// or ambiguous question is kept out of Answers on purpose — a guess is not a
// reading.
type OmrReading struct {
	Answers    map[string]string `json:"answers"`
	Blanks     []int             `json:"blanks,omitempty"`
	Ambiguous  []int             `json:"ambiguous,omitempty"`
	Read       int               `json:"read"`
	Confidence int               `json:"confidence"`
}

// OmrGrade is the key applied to a set of answers. Every number is derived;
// none is supplied by a client.
type OmrGrade struct {
	Correct   int `json:"correct"`
	Incorrect int `json:"incorrect"`
	Blank     int `json:"blank"`
	Total     int `json:"total"`
	Score     int `json:"score"`
	MaxScore  int `json:"maxScore"`
	Percent   int `json:"percent"`
}

// GradeOmr applies a key to answers. Questions with no answer count blank, not
// wrong, so an unanswered paper is visible as such rather than as a failure;
// score and percent round to whole numbers, and a correct paper always earns
// the full max score.
func GradeOmr(key, answers map[string]string, maxScore int) OmrGrade {
	grade := OmrGrade{Total: len(key), MaxScore: maxScore}
	for q, want := range key {
		got := ""
		for k, v := range answers {
			if strings.TrimSpace(k) == strings.TrimSpace(q) {
				got = normalizeOption(v)
				break
			}
		}
		switch {
		case got == "":
			grade.Blank++
		case got == normalizeOption(want):
			grade.Correct++
		default:
			grade.Incorrect++
		}
	}
	if grade.Total == 0 {
		return grade
	}
	scale := maxScore
	if scale <= 0 {
		scale = grade.Total
		grade.MaxScore = grade.Total
	}
	grade.Score = int(math.Round(float64(grade.Correct) * float64(scale) / float64(grade.Total)))
	grade.Percent = int(math.Round(float64(grade.Correct) * 100 / float64(grade.Total)))
	if grade.Correct == grade.Total {
		grade.Score = scale
		grade.Percent = 100
	}
	return grade
}

// OmrJob is one scanned sheet moving through the detector. The image itself is
// not kept after a reading is produced: the reading and the page's job row are
// what a review needs, and storing every photographed sheet would turn the
// school's database into a photo archive.
type OmrJob struct {
	ID           string            `json:"id"`
	AssessmentID string            `json:"omrAssessmentId"`
	AnswerKeyID  string            `json:"answerKeyId"`
	Status       string            `json:"status"`
	Error        string            `json:"error,omitempty"`
	Reading      OmrReading        `json:"extractedData"`
	Corrections  map[string]string `json:"corrections,omitempty"`
	Grade        OmrGrade          `json:"grade"`
	StudentID    string            `json:"studentId,omitempty"`
	StudentIndex string            `json:"studentIndex,omitempty"`
	Attempts     int               `json:"attempts"`
	ReviewedBy   string            `json:"reviewedBy,omitempty"`
	ReviewedAt   string            `json:"reviewedAt,omitempty"`
	CreatedBy    string            `json:"createdBy,omitempty"`
	At           string            `json:"at"`
	UpdatedAt    string            `json:"updatedAt,omitempty"`
}

func (j OmrJob) Key() string { return j.ID }

// FinalAnswers is the reading with a reviewer's corrections laid over it. A
// correction to a question the detector left blank is how a person resolves an
// ambiguous bubble; a correction to a decided question is an override and is
// kept beside the reading, never inside it. A blank correction is ignored: it
// resolves nothing and must not erase a decided answer.
func (j OmrJob) FinalAnswers() map[string]string {
	out := map[string]string{}
	for q, a := range j.Reading.Answers {
		out[q] = a
	}
	for q, a := range j.Corrections {
		q = strings.TrimSpace(q)
		option := normalizeOption(a)
		if q == "" || option == "" {
			continue
		}
		out[q] = option
	}
	return out
}

// OmrScore is the mark recorded for one pupil in one OMR assessment. There is
// one current row per pupil; a re-mark replaces it and the audit chain keeps
// what changed, rather than the marks table growing a second, contradictory
// "latest" row.
type OmrScore struct {
	ID           string `json:"id"`
	AssessmentID string `json:"omrAssessmentId"`
	StudentID    string `json:"studentId"`
	Score        int    `json:"score"`
	Source       string `json:"source"`
	JobID        string `json:"jobId,omitempty"`
	RecordedBy   string `json:"recordedBy,omitempty"`
	At           string `json:"at"`
}

// OmrRosterRow is one pupil on an assessment's roster, with their current
// score when one has been recorded.
type OmrRosterRow struct {
	StudentID   string `json:"studentId"`
	StudentName string `json:"studentName"`
	IndexNumber string `json:"indexNumber,omitempty"`
	ClassID     string `json:"classId,omitempty"`
	Score       int    `json:"score"`
	Scored      bool   `json:"scored"`
	Source      string `json:"source,omitempty"`
	JobID       string `json:"jobId,omitempty"`
}

// OmrBucket is one percentage band in the score distribution.
type OmrBucket struct {
	Label string `json:"label"`
	From  int    `json:"from"`
	To    int    `json:"to"`
	Count int    `json:"count"`
}

// OmrSummary is the headline of an assessment's results.
type OmrSummary struct {
	StudentsScored int `json:"studentsScored"`
	AvgPct         int `json:"avgPct"`
	Highest        int `json:"highest"`
	Lowest         int `json:"lowest"`
	Completed      int `json:"completed"`
	TotalJobs      int `json:"totalJobs"`
}

// OmrAnalytics is the read-only results projection: recorded marks and the
// scanned jobs that produced them. It computes nothing from thin air; an
// assessment with no scores reports zeros.
type OmrAnalytics struct {
	Summary      OmrSummary  `json:"summary"`
	Distribution []OmrBucket `json:"distribution"`
}

// SummariseOmr folds recorded scores into the results headline. Highest and
// lowest are score points (out of MaxScore); AvgPct is the mean percentage,
// because an assessment whose key covers fewer questions than MaxScore would
// otherwise flatter a class.
func SummariseOmr(maxScore int, scores []OmrScore, jobs []OmrJob) OmrAnalytics {
	out := OmrAnalytics{
		Distribution: []OmrBucket{
			{Label: "0-9", From: 0, To: 9},
			{Label: "10-19", From: 10, To: 19},
			{Label: "20-29", From: 20, To: 29},
			{Label: "30-39", From: 30, To: 39},
			{Label: "40-49", From: 40, To: 49},
			{Label: "50-59", From: 50, To: 59},
			{Label: "60-69", From: 60, To: 69},
			{Label: "70-79", From: 70, To: 79},
			{Label: "80-89", From: 80, To: 89},
			{Label: "90-100", From: 90, To: 100},
		},
	}
	out.Summary.TotalJobs = len(jobs)
	for _, j := range jobs {
		if j.Status == OmrStatusCompleted {
			out.Summary.Completed++
		}
	}
	if len(scores) == 0 {
		return out
	}
	percentTotal := 0
	highest, lowest := scores[0].Score, scores[0].Score
	for _, s := range scores {
		percent := 0
		if maxScore > 0 {
			percent = int(math.Round(float64(s.Score) * 100 / float64(maxScore)))
		}
		if percent < 0 {
			percent = 0
		}
		if percent > 100 {
			percent = 100
		}
		percentTotal += percent
		if s.Score > highest {
			highest = s.Score
		}
		if s.Score < lowest {
			lowest = s.Score
		}
		for i := range out.Distribution {
			if percent >= out.Distribution[i].From && percent <= out.Distribution[i].To {
				out.Distribution[i].Count++
				break
			}
		}
	}
	out.Summary.StudentsScored = len(scores)
	out.Summary.AvgPct = int(math.Round(float64(percentTotal) / float64(len(scores))))
	out.Summary.Highest = highest
	out.Summary.Lowest = lowest
	return out
}
