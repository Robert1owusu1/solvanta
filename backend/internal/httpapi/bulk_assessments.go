package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
)

// Bulk assessment creation with marks (parity Phase 5).
//
// One request carries many assessments, each with the marks for its class.
// Every row is validated before it is written, and each row is saved as one
// unit (assessment + marks) — so a bad row is reported and skipped without
// stopping the good rows, and no row is ever half-written. The response is the
// per-row report, which is what the bulk screen shows.

// bulkAssessmentRow is one assessment and the marks recorded against it.
type bulkAssessmentRow struct {
	Assessment domain.Assessment `json:"assessment"`
	Scores     []scoreInput      `json:"scores"`
}

// bulkAssessmentResult is one row's outcome.
type bulkAssessmentResult struct {
	Index        int               `json:"index"`
	Title        string            `json:"title,omitempty"`
	AssessmentID string            `json:"assessmentId,omitempty"`
	Status       string            `json:"status"` // created | error
	Errors       []string          `json:"errors,omitempty"`
	Scores       []bulkScoreResult `json:"scores,omitempty"`
	Marks        int               `json:"marks"`
}

// maxBulkAssessmentRows bounds one upload. A term's papers are nowhere near
// this many; a larger body is a mistake, not a plan.
const maxBulkAssessmentRows = 50

// POST /api/assessments/bulk-create-with-marks
// Body: {"rows":[{"assessment":{…},"scores":[{studentId,score,…}]}]}
// A bare array of rows is accepted too.
func (s *Server) bulkCreateAssessmentsWithMarks(c *gin.Context) {
	rows, ok := bindBulkAssessments(c)
	if !ok {
		return
	}
	if len(rows) == 0 {
		fail(c, http.StatusBadRequest, "rows is required")
		return
	}
	if len(rows) > maxBulkAssessmentRows {
		fail(c, http.StatusBadRequest, "At most "+itoa(maxBulkAssessmentRows)+" rows per upload")
		return
	}

	u := currentUser(c)
	results := make([]bulkAssessmentResult, len(rows))
	created, marks := 0, 0
	for i, row := range rows {
		res := s.createOneBulkAssessment(c, u, row)
		res.Index = i
		results[i] = res
		if res.Status == "created" {
			created++
			marks += res.Marks
		}
	}

	status := http.StatusOK
	if created == 0 {
		// Nothing landed: the caller needs a failure status so an offline queue
		// keeps the request instead of dropping it as accepted.
		status = http.StatusUnprocessableEntity
	}
	s.audit(c, "assessment.bulk_create", "",
		"Bulk assessment import: "+itoa(created)+" created, "+itoa(len(rows)-created)+
			" rejected, "+itoa(marks)+" marks", "")
	c.JSON(status, gin.H{
		"results": results,
		"created": created,
		"failed":  len(rows) - created,
		"saved":   created > 0,
	})
}

// createOneBulkAssessment validates, then writes, one row. It never writes
// anything for a row that fails validation.
func (s *Server) createOneBulkAssessment(c *gin.Context, u domain.User, row bulkAssessmentRow) bulkAssessmentResult {
	a := row.Assessment
	res := bulkAssessmentResult{Title: a.Title, Status: "error"}
	fail2 := func(msg string) bulkAssessmentResult {
		res.Errors = append(res.Errors, msg)
		return res
	}

	if !validAssessmentTypes[a.Type] {
		return fail2("unknown assessment type")
	}
	if !canCreateAssessmentType(u.Role, a.Type) {
		return fail2("only school admins and headteachers can create " + a.Type + " assessments")
	}
	a.Title = strings.TrimSpace(a.Title)
	if a.Title == "" {
		return fail2("title is required")
	}
	if !validSubject(a.SubjectID) {
		return fail2("unknown subjectId")
	}
	if a.ClassID == "" {
		return fail2("classId is required")
	}
	if _, ok := s.db(c).ClassByID(a.ClassID); !ok {
		return fail2("classId does not exist")
	}
	if !s.teacherCoversClass(c, u, a.ClassID) {
		return fail2("you may only create papers for your classes")
	}
	if !s.teacherTeachesSubject(c, u, a.SubjectID, a.ClassID) {
		return fail2("you may only create papers for the subjects you teach")
	}
	if a.MaxScore != nil && *a.MaxScore <= 0 {
		return fail2("maxScore must be greater than 0")
	}
	if len(a.Questions) == 0 && a.MaxScore == nil {
		return fail2("an assessment needs at least one question or a max score")
	}
	if a.ID != "" {
		if _, exists := s.db(c).AssessmentByID(a.ID); exists {
			return fail2("an assessment with this id already exists")
		}
	} else {
		a.ID = newID("ASSMT")
	}
	a.Date = firstNonEmpty(a.Date, today())
	a.CreatedBy = u.Name
	a.CreatedByID = u.ID
	if s.termFinished(c, a.Date) {
		return fail2("the term containing this date is finished; its marks can no longer be edited")
	}

	// Validate every mark before writing anything for this row.
	subs := make([]domain.Submission, 0, len(row.Scores))
	seen := map[string]int{}
	for j, in := range row.Scores {
		st, reason, okRow := s.resolveRosterStudent(c, a.ClassID, in)
		if !okRow {
			return fail2("scores[" + itoa(j) + "]: " + reason)
		}
		if first, dup := seen[st.ID]; dup {
			return fail2("scores[" + itoa(j) + "]: duplicate row for " + st.FullName() +
				" (first seen at scores[" + itoa(first) + "])")
		}
		seen[st.ID] = j
		if msg := validateScore(a, in); msg != "" {
			return fail2("scores[" + itoa(j) + "]: " + msg)
		}
		earned := 0.0
		if !in.Absent && in.Score != nil {
			earned = *in.Score
		}
		subs = append(subs, domain.Submission{
			ID:           newID("SUB"),
			AssessmentID: a.ID,
			StudentID:    st.ID,
			ClassID:      st.ClassID,
			Date:         today(),
			Answers:      map[string]string{},
			TeacherMarks: map[string]float64{},
			Earned:       earned,
			Source:       domain.SourceManual,
			Remark:       in.Remark,
			Absent:       in.Absent,
		})
	}

	if writeFailed(c, s.db(c).SaveAssessmentWithMarks(a, subs)) {
		res.Errors = append(res.Errors, "could not save this row")
		return res
	}
	s.audit(c, "assessment.create", a.ID, "Created "+a.Type+" assessment "+a.Title+" (bulk)", "")
	for _, sub := range subs {
		st, _ := s.db(c).StudentByID(sub.StudentID)
		s.audit(c, "score.manual", sub.ID,
			"Manual score for "+st.FullName()+" on "+a.Title+": none → "+
				describeScore(a, sub, true), "")
	}
	res.Status = "created"
	res.AssessmentID = a.ID
	res.Marks = len(subs)
	return res
}

// bindBulkAssessments accepts {"rows":[…]} or a bare array.
func bindBulkAssessments(c *gin.Context) ([]bulkAssessmentRow, bool) {
	data, err := c.GetRawData()
	if err != nil {
		fail(c, http.StatusBadRequest, "Invalid request body")
		return nil, false
	}
	var wrapper struct {
		Rows []bulkAssessmentRow `json:"rows"`
	}
	if err := json.Unmarshal(data, &wrapper); err == nil && wrapper.Rows != nil {
		return wrapper.Rows, true
	}
	var rows []bulkAssessmentRow
	if err := json.Unmarshal(data, &rows); err != nil {
		fail(c, http.StatusBadRequest,
			"Invalid request body: expected {\"rows\":[…]} or an array of rows")
		return nil, false
	}
	return rows, true
}
