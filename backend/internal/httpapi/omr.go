package httpapi

import (
	"encoding/base64"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
	"solvanta/backend/internal/omr"
)

// OMR bubble sheets (parity Phase 6d).
//
// The sheet is printed from a template, scanned, and read by internal/omr —
// a geometry reader for bubbles, deliberately separate from the handwriting
// OCR queue. The answer key grades the reading; the detector itself never
// records a mark. A person assigns the pupil (the index box is handwriting)
// and reviews anything the reader could not decide.
//
// A job is processed when it is uploaded, so the client receives the reading
// in the same call. Nothing is queued in a background worker the school cannot
// see, and a failed page says why in the job row.
//
// Decision recorded here for parity: the scan is uploaded as bytes
// (`imageBase64`), not fetched from an `imageUrl`. Fetching a URL supplied by a
// caller would turn the API into an outbound request proxy; a page that cannot
// be uploaded can be attached on retry.

// omrManagers own the sheet templates: leaders, like every other shared
// document layout.
var omrManagers = []string{
	domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher,
}

// omrWriters run the paper: create assessments, key them, scan sheets, assign
// pupils and enter or review marks. Teachers are included; support staff are
// not, because a mark is an academic record.
var omrWriters = append([]string{domain.RoleTeacher}, omrManagers...)

// omrReaders may look at the results. Support staff assist exams and the
// education authority observes; neither may write.
var omrReaders = append([]string{domain.RoleStaff, domain.RoleEduAuthority},
	omrWriters...)

func isOmrType(t string) bool {
	switch strings.ToUpper(strings.TrimSpace(t)) {
	case domain.OmrTypeQuiz, domain.OmrTypeTest,
		domain.OmrTypeExam, domain.OmrTypeAssignment:
		return true
	}
	return false
}

// --- templates -------------------------------------------------------------

func (s *Server) listOmrTemplates(c *gin.Context) {
	active := strings.TrimSpace(c.Query("active"))
	out := make([]domain.OmrTemplate, 0)
	for _, t := range s.db(c).OmrTemplates() {
		if active != "" {
			want := active == "true" || active == "1"
			if t.Active != want {
				continue
			}
		}
		out = append(out, t)
	}
	sendJSON(c, out)
}

func (s *Server) omrTemplateDetail(c *gin.Context) {
	t, ok := s.db(c).OmrTemplateByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Template not found")
		return
	}
	sendJSON(c, t)
}

type omrTemplateBody struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Grid        domain.OmrGrid  `json:"gridConfig"`
	IDBox       domain.OmrIDBox `json:"idRoiConfig"`
	Active      *bool           `json:"active"`
}

func (s *Server) saveOmrTemplate(c *gin.Context) {
	var body omrTemplateBody
	if !bind(c, &body) {
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" {
		fail(c, http.StatusBadRequest, "name is required")
		return
	}
	if len(body.Name) > 80 {
		fail(c, http.StatusBadRequest, "name must be at most 80 characters")
		return
	}
	if problem := body.Grid.Problem(); problem != "" {
		fail(c, http.StatusBadRequest, problem)
		return
	}
	if problem := body.IDBox.Problem(); problem != "" {
		fail(c, http.StatusBadRequest, problem)
		return
	}

	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		id = strings.TrimSpace(body.ID)
	}
	for _, existing := range s.db(c).OmrTemplates() {
		if existing.ID != id && existing.Active &&
			strings.EqualFold(existing.Name, body.Name) {
			fail(c, http.StatusConflict,
				"An active template named "+body.Name+" already exists")
			return
		}
	}

	t := domain.OmrTemplate{
		Name: body.Name, Description: strings.TrimSpace(body.Description),
		Grid: body.Grid, IDBox: body.IDBox, Active: true,
	}
	if id != "" {
		if existing, ok := s.db(c).OmrTemplateByID(id); ok {
			t = existing
			t.Name = body.Name
			t.Description = strings.TrimSpace(body.Description)
			t.Grid = body.Grid
			t.IDBox = body.IDBox
		} else {
			t.ID = id
			t.CreatedAt = now()
		}
	} else {
		t.ID = newID("OMRT")
		t.CreatedAt = now()
	}
	if body.Active != nil {
		t.Active = *body.Active
	}
	t.UpdatedAt = now()
	if writeFailed(c, s.db(c).SaveOmrTemplate(t)) {
		return
	}
	s.audit(c, "omr.template.save", t.ID,
		"Saved OMR template "+t.Name+" ("+itoa(t.Grid.Rows)+" questions × "+
			itoa(t.Grid.Cols)+" options)", "")
	sendJSON(c, t)
}

// deactivateOmrTemplate retires a layout instead of deleting it: sheets already
// printed from it remain readable, and its name is freed for a replacement.
func (s *Server) deactivateOmrTemplate(c *gin.Context) {
	t, ok := s.db(c).OmrTemplateByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Template not found")
		return
	}
	if !t.Active {
		fail(c, http.StatusConflict, "That template is already retired")
		return
	}
	t.Active = false
	t.UpdatedAt = now()
	if writeFailed(c, s.db(c).SaveOmrTemplate(t)) {
		return
	}
	s.audit(c, "omr.template.deactivate", t.ID,
		"Retired OMR template "+t.Name, "")
	sendJSON(c, gin.H{"status": "deactivated", "template": t})
}

// --- printable sheet -------------------------------------------------------

// omrSheetPDF draws the blank sheet the detector expects: the template's grid,
// its index box, the option letters and the question numbers. The page is A4
// and the grid is scaled from the template's 200-DPI box, so a printed sheet
// and a 200-DPI scan share one coordinate system.
func omrSheetPDF(t domain.OmrTemplate, schoolName, assessmentName string,
	indexDigits int) []byte {
	doc := newPDF()
	if strings.TrimSpace(schoolName) == "" {
		schoolName = t.Name
	}
	doc.heading(schoolName)
	doc.subheading("OMR answer sheet")
	if strings.TrimSpace(assessmentName) != "" {
		doc.line("Assessment: %s", assessmentName)
	}
	doc.line("Shade one bubble per question with a dark pencil. Do not tick or cross.")
	doc.line("Questions: %d · options: %s", t.Grid.Rows,
		strings.Join(t.Grid.Columns(), " "))

	sx := pdfPageWidth / float64(domain.OmrSheetWidthPx)
	sy := pdfPageHeight / float64(domain.OmrSheetHeightPx)
	scale := (sx + sy) / 2
	px := func(x int) float64 { return float64(x) * sx }
	py := func(y int) float64 { return pdfPageHeight - float64(y)*sy }
	feet := func(y int) float64 { return py(y) - 9 }

	// The index box.
	doc.strokeRect(px(t.IDBox.X), py(t.IDBox.Y+t.IDBox.Height),
		float64(t.IDBox.Width)*sx, float64(t.IDBox.Height)*sy)
	doc.labelAt(px(t.IDBox.X)+8, py(t.IDBox.Y+t.IDBox.Height)+14,
		"Index number ("+itoa(indexDigits)+" digits)", 8, true)

	options := t.Grid.Columns()
	for row := 0; row < t.Grid.Rows; row++ {
		for col := 0; col < t.Grid.Cols; col++ {
			cx, cy := t.Grid.Center(row, col)
			doc.strokeCircle(px(cx), py(cy),
				float64(t.Grid.BubbleRadiusPx)*scale)
			if row == 0 {
				doc.labelAt(px(cx)-4, feet(cy-t.Grid.BubbleRadiusPx-8),
					options[col], 8, true)
			}
		}
		qx, qy := t.Grid.Center(row, 0)
		doc.labelAt(px(qx-t.Grid.BubbleRadiusPx-20), py(qy)-3,
			itoa(row+1), 7, false)
	}
	doc.line("")
	doc.line("Sheet layout: %s · %s", t.Name, t.ID)
	return doc.bytes()
}

func (s *Server) omrTemplateSheet(c *gin.Context) {
	t, ok := s.db(c).OmrTemplateByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Template not found")
		return
	}
	indexDigits, _ := strconv.Atoi(strings.TrimSpace(c.Query("indexDigits")))
	if indexDigits < 4 || indexDigits > 20 {
		indexDigits = 10
	}
	schoolName := strings.TrimSpace(c.Query("schoolName"))
	if schoolName == "" {
		schoolName = s.db(c).School().Name
	}
	pdf := omrSheetPDF(t, schoolName,
		strings.TrimSpace(c.Query("assessmentName")), indexDigits)
	c.Header("Content-Type", "application/pdf")
	c.Header("Content-Disposition",
		`attachment; filename="omr-sheet-`+t.ID+`.pdf"`)
	c.Data(http.StatusOK, "application/pdf", pdf)
}

// --- assessments -----------------------------------------------------------

func (s *Server) listOmrAssessments(c *gin.Context) {
	classID := strings.TrimSpace(c.Query("classId"))
	subjectID := strings.TrimSpace(c.Query("subjectId"))
	termID := strings.TrimSpace(c.Query("termId"))
	out := make([]domain.OmrAssessment, 0)
	for _, a := range s.db(c).OmrAssessments() {
		if classID != "" && a.ClassID != classID {
			continue
		}
		if subjectID != "" && a.SubjectID != subjectID {
			continue
		}
		if termID != "" && a.TermID != termID {
			continue
		}
		out = append(out, a)
	}
	sendJSON(c, out)
}

func (s *Server) omrAssessmentDetail(c *gin.Context) {
	a, ok := s.db(c).OmrAssessmentByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "OMR assessment not found")
		return
	}
	sendJSON(c, a)
}

type omrAssessmentBody struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	SubjectID string `json:"subjectId"`
	ClassID   string `json:"classId"`
	YearID    string `json:"academicYearId"`
	TermID    string `json:"academicTermId"`
	Type      string `json:"assessmentType"`
	MaxScore  int    `json:"maxScore"`
	Date      string `json:"assessmentDate"`
	DraftID   string `json:"assessmentDraftId"`
}

// classExists reports whether the class belongs to this school's store. A
// paper's roster, its grades and a class-scoped compliance window all come from
// the class, so an unknown id is refused rather than stored and left to fail
// later.
func (s *Server) classExists(c *gin.Context, classID string) bool {
	for _, class := range s.db(c).Classes() {
		if class.ID == classID {
			return true
		}
	}
	return false
}

func (s *Server) saveOmrAssessment(c *gin.Context) {
	var body omrAssessmentBody
	if !bind(c, &body) {
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" {
		fail(c, http.StatusBadRequest, "name is required")
		return
	}
	body.SubjectID = strings.TrimSpace(body.SubjectID)
	body.ClassID = strings.TrimSpace(body.ClassID)
	if body.SubjectID == "" {
		fail(c, http.StatusBadRequest, "subjectId is required")
		return
	}
	if body.ClassID == "" {
		fail(c, http.StatusBadRequest, "classId is required: the roster and the "+
			"class marks come from the assessment's class")
		return
	}
	if !s.classExists(c, body.ClassID) {
		fail(c, http.StatusBadRequest, "Unknown class "+body.ClassID)
		return
	}
	body.Type = strings.ToUpper(strings.TrimSpace(body.Type))
	if body.Type == "" {
		body.Type = domain.OmrTypeExam
	}
	if !isOmrType(body.Type) {
		fail(c, http.StatusBadRequest,
			"assessmentType must be QUIZ, TEST, EXAM or ASSIGNMENT")
		return
	}
	body.Date = strings.TrimSpace(body.Date)
	if body.Date != "" && !isISODate(body.Date) {
		fail(c, http.StatusBadRequest, "assessmentDate must be a yyyy-MM-dd date")
		return
	}
	if body.MaxScore < 0 || body.MaxScore > 1000 {
		fail(c, http.StatusBadRequest, "maxScore must be between 1 and 1000")
		return
	}

	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		id = strings.TrimSpace(body.ID)
	}
	a := domain.OmrAssessment{
		Name: body.Name, SubjectID: body.SubjectID, ClassID: body.ClassID,
		YearID: strings.TrimSpace(body.YearID),
		TermID: strings.TrimSpace(body.TermID), Type: body.Type,
		MaxScore: body.MaxScore, Date: body.Date,
		DraftID: strings.TrimSpace(body.DraftID),
	}
	if id != "" {
		if existing, ok := s.db(c).OmrAssessmentByID(id); ok {
			a = existing
			a.Name = body.Name
			a.SubjectID = body.SubjectID
			a.ClassID = body.ClassID
			a.YearID = strings.TrimSpace(body.YearID)
			a.TermID = strings.TrimSpace(body.TermID)
			a.Type = body.Type
			a.Date = body.Date
			a.DraftID = strings.TrimSpace(body.DraftID)
			if body.MaxScore > 0 {
				a.MaxScore = body.MaxScore
			}
		} else {
			a.ID = id
			a.CreatedBy = currentUser(c).Name
			a.CreatedAt = now()
		}
	} else {
		a.ID = newID("OMRA")
		a.CreatedBy = currentUser(c).Name
		a.CreatedAt = now()
	}
	if a.MaxScore <= 0 {
		fail(c, http.StatusBadRequest, "maxScore must be between 1 and 1000")
		return
	}
	a.UpdatedAt = now()
	if writeFailed(c, s.db(c).SaveOmrAssessment(a)) {
		return
	}
	s.audit(c, "omr.assessment.save", a.ID,
		"Saved OMR assessment "+a.Name+" (max "+itoa(a.MaxScore)+")", "")
	sendJSON(c, a)
}

func (s *Server) deleteOmrAssessment(c *gin.Context) {
	a, ok := s.db(c).OmrAssessmentByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "OMR assessment not found")
		return
	}
	if writeFailed(c, s.db(c).DeleteOmrAssessment(a.ID)) {
		return
	}
	s.audit(c, "omr.assessment.delete", a.ID,
		"Deleted OMR assessment "+a.Name+" with its key, jobs and scores", "")
	sendJSON(c, gin.H{"status": "deleted"})
}

// --- answer keys -----------------------------------------------------------

func (s *Server) listOmrAnswerKeys(c *gin.Context) {
	assessmentID := strings.TrimSpace(c.Query("omrAssessmentId"))
	out := make([]domain.OmrAnswerKey, 0)
	for _, k := range s.db(c).OmrAnswerKeys() {
		if assessmentID != "" && k.AssessmentID != assessmentID {
			continue
		}
		out = append(out, k)
	}
	sendJSON(c, out)
}

type omrAnswerKeyBody struct {
	ID           string            `json:"id"`
	AssessmentID string            `json:"omrAssessmentId"`
	TemplateID   string            `json:"templateId"`
	Answers      map[string]string `json:"answers"`
}

func (s *Server) saveOmrAnswerKey(c *gin.Context) {
	var body omrAnswerKeyBody
	if !bind(c, &body) {
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		id = strings.TrimSpace(body.ID)
	}
	assessmentID := strings.TrimSpace(body.AssessmentID)
	templateID := strings.TrimSpace(body.TemplateID)
	var existing domain.OmrAnswerKey
	hasExisting := false
	if id != "" {
		existing, hasExisting = s.db(c).OmrAnswerKeyByID(id)
		if hasExisting {
			if assessmentID == "" {
				assessmentID = existing.AssessmentID
			}
			if templateID == "" {
				templateID = existing.TemplateID
			}
		}
	}
	a, ok := s.db(c).OmrAssessmentByID(assessmentID)
	if !ok {
		fail(c, http.StatusBadRequest, "Unknown OMR assessment "+assessmentID)
		return
	}
	t, ok := s.db(c).OmrTemplateByID(templateID)
	if !ok {
		fail(c, http.StatusBadRequest, "Unknown template "+templateID)
		return
	}
	if other, taken := s.db(c).OmrAnswerKeyForAssessment(a.ID); taken &&
		other.ID != id {
		fail(c, http.StatusConflict,
			"This assessment already has an answer key; update it instead")
		return
	}
	key := domain.OmrAnswerKey{
		ID: id, AssessmentID: a.ID, TemplateID: t.ID,
		Answers: body.Answers, CreatedBy: currentUser(c).Name,
		CreatedAt: now(), UpdatedAt: now(),
	}
	if hasExisting {
		key = existing
		key.TemplateID = t.ID
		key.Answers = body.Answers
	}
	if key.Answers == nil {
		key.Answers = map[string]string{}
	}
	if problem := key.Problem(t); problem != "" {
		fail(c, http.StatusBadRequest, problem)
		return
	}
	if key.ID == "" {
		key.ID = newID("OMRK")
		key.CreatedAt = now()
		key.CreatedBy = currentUser(c).Name
	}
	key.UpdatedAt = now()
	if writeFailed(c, s.db(c).SaveOmrAnswerKey(key)) {
		return
	}
	s.audit(c, "omr.answerKey.save", key.ID,
		"Keyed "+itoa(len(key.Answers))+" questions for "+a.Name, "")
	sendJSON(c, key)
}

func (s *Server) deleteOmrAnswerKey(c *gin.Context) {
	key, ok := s.db(c).OmrAnswerKeyByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Answer key not found")
		return
	}
	if writeFailed(c, s.db(c).DeleteOmrAnswerKey(key.ID)) {
		return
	}
	s.audit(c, "omr.answerKey.delete", key.ID,
		"Deleted the answer key for assessment "+key.AssessmentID, "")
	sendJSON(c, gin.H{"status": "deleted"})
}

// --- jobs ------------------------------------------------------------------

func (s *Server) listOmrJobs(c *gin.Context) {
	assessmentID := strings.TrimSpace(c.Query("omrAssessmentId"))
	status := strings.ToUpper(strings.TrimSpace(c.Query("status")))
	page, _ := strconv.Atoi(strings.TrimSpace(c.Query("page")))
	limit, _ := strconv.Atoi(strings.TrimSpace(c.Query("limit")))
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 200 {
		limit = 50
	}
	all := make([]domain.OmrJob, 0)
	if assessmentID != "" {
		all = s.db(c).OmrJobsForAssessment(assessmentID)
	} else {
		all = s.db(c).OmrJobs()
	}
	filtered := make([]domain.OmrJob, 0, len(all))
	for _, j := range all {
		if status != "" && j.Status != status {
			continue
		}
		filtered = append(filtered, j)
	}
	start := (page - 1) * limit
	if start > len(filtered) {
		start = len(filtered)
	}
	end := start + limit
	if end > len(filtered) {
		end = len(filtered)
	}
	sendJSON(c, gin.H{
		"data": filtered[start:end], "total": len(filtered),
		"page": page, "limit": limit,
	})
}

func (s *Server) omrJobDetail(c *gin.Context) {
	j, ok := s.db(c).OmrJobByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "OMR job not found")
		return
	}
	sendJSON(c, j)
}

type omrJobBody struct {
	AssessmentID string `json:"omrAssessmentId"`
	AnswerKeyID  string `json:"answerKeyId"`
	ImageBase64  string `json:"imageBase64"`
	ImageURL     string `json:"imageUrl"`
	StudentID    string `json:"studentId"`
}

// omrImageBytes accepts a base64 page, with or without a data-URI prefix.
func omrImageBytes(encoded string) ([]byte, error) {
	s := strings.TrimSpace(encoded)
	if s == "" {
		return nil, errors.New("imageBase64 is required: upload the scanned page")
	}
	if strings.HasPrefix(s, "data:") {
		if i := strings.Index(s, ","); i > 0 {
			s = s[i+1:]
		}
	}
	if len(s) > 12<<20 {
		return nil, errors.New("the page is too large (max 8 MB)")
	}
	data, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		data, err = base64.RawStdEncoding.DecodeString(s)
	}
	if err != nil {
		return nil, errors.New("imageBase64 is not valid base64")
	}
	if len(data) > 8<<20 {
		return nil, errors.New("the page is too large (max 8 MB)")
	}
	return data, nil
}

func (s *Server) omrJobContext(c *gin.Context, assessmentID, keyID string) (domain.OmrAssessment, domain.OmrAnswerKey, domain.OmrTemplate, bool) {
	a, ok := s.db(c).OmrAssessmentByID(assessmentID)
	if !ok {
		fail(c, http.StatusBadRequest, "Unknown OMR assessment "+assessmentID)
		return a, domain.OmrAnswerKey{}, domain.OmrTemplate{}, false
	}
	var key domain.OmrAnswerKey
	if strings.TrimSpace(keyID) != "" {
		key, ok = s.db(c).OmrAnswerKeyByID(keyID)
	} else {
		key, ok = s.db(c).OmrAnswerKeyForAssessment(a.ID)
	}
	if !ok || key.AssessmentID != a.ID {
		fail(c, http.StatusBadRequest,
			"Record the answer key for this assessment before scanning sheets")
		return a, key, domain.OmrTemplate{}, false
	}
	t, ok := s.db(c).OmrTemplateByID(key.TemplateID)
	if !ok {
		fail(c, http.StatusBadRequest,
			"The answer key's template no longer exists")
		return a, key, t, false
	}
	return a, key, t, true
}

func (s *Server) createOmrJob(c *gin.Context) {
	var body omrJobBody
	if !bind(c, &body) {
		return
	}
	if strings.TrimSpace(body.ImageURL) != "" &&
		strings.TrimSpace(body.ImageBase64) == "" {
		fail(c, http.StatusBadRequest,
			"Upload the page as imageBase64; the server does not fetch remote images")
		return
	}
	a, key, t, ok := s.omrJobContext(c, strings.TrimSpace(body.AssessmentID),
		strings.TrimSpace(body.AnswerKeyID))
	if !ok {
		return
	}
	data, err := omrImageBytes(body.ImageBase64)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	studentID := strings.TrimSpace(body.StudentID)
	var student domain.Student
	if studentID != "" {
		var problem string
		student, problem = s.omrStudent(c, a, studentID)
		if problem != "" {
			fail(c, http.StatusBadRequest, problem)
			return
		}
	}

	u := currentUser(c)
	job := domain.OmrJob{
		ID: newID("OMRJ"), AssessmentID: a.ID, AnswerKeyID: key.ID,
		Status: domain.OmrStatusProcessing, StudentID: studentID,
		Attempts: 1, CreatedBy: u.Name, At: now(), UpdatedAt: now(),
	}
	// The row exists before detection, so a page that cannot be read leaves a
	// visible failed job rather than nothing at all.
	if writeFailed(c, s.db(c).SaveOmrJob(job)) {
		return
	}
	s.readOmrSheet(c, &job, a, key, t, data)
	if job.Status == domain.OmrStatusCompleted && studentID != "" {
		s.recordOmrScore(c, a, student, job.Grade.Score,
			domain.OmrSourceDetected, job.ID)
	}
	s.audit(c, "omr.job.create", job.ID,
		"Read a sheet for "+a.Name+": "+job.Status+" ("+
			itoa(job.Reading.Read)+" bubbles)", "")
	sendCreated(c, job)
}

// readOmrSheet runs the detector and grades the reading. A geometry failure
// fails the job with a message a person can act on; an ambiguous row sends the
// job to review instead of recording a guess.
func (s *Server) readOmrSheet(c *gin.Context, job *domain.OmrJob,
	a domain.OmrAssessment, key domain.OmrAnswerKey, t domain.OmrTemplate,
	data []byte) {
	img, err := omr.Decode(data)
	if err != nil {
		job.Status = domain.OmrStatusFailed
		job.Error = err.Error()
		job.UpdatedAt = now()
		_ = s.db(c).SaveOmrJob(*job)
		return
	}
	reading, err := omr.Read(img, t.Grid)
	job.Reading = reading
	if err != nil {
		job.Status = domain.OmrStatusFailed
		job.Error = err.Error()
		job.Grade = domain.OmrGrade{MaxScore: a.MaxScore}
		job.UpdatedAt = now()
		_ = s.db(c).SaveOmrJob(*job)
		return
	}
	job.Grade = domain.GradeOmr(key.Answers, job.FinalAnswers(), a.MaxScore)
	if len(reading.Ambiguous) > 0 {
		job.Status = domain.OmrStatusReview
		job.Error = itoa(len(reading.Ambiguous)) +
			" question(s) had more than one mark and need a reviewer"
	} else {
		job.Status = domain.OmrStatusCompleted
		job.Error = ""
	}
	job.UpdatedAt = now()
	_ = s.db(c).SaveOmrJob(*job)
}

func (s *Server) retryOmrJob(c *gin.Context) {
	job, ok := s.db(c).OmrJobByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "OMR job not found")
		return
	}
	var body omrJobBody
	if !bind(c, &body) {
		return
	}
	a, key, t, ok := s.omrJobContext(c, job.AssessmentID, job.AnswerKeyID)
	if !ok {
		return
	}
	data, err := omrImageBytes(body.ImageBase64)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	// A fresh reading invalidates an earlier reviewer's corrections, so they
	// are cleared rather than silently applied to bubbles nobody saw.
	job.Corrections = map[string]string{}
	job.Attempts++
	job.Status = domain.OmrStatusProcessing
	job.Error = ""
	job.ReviewedBy = ""
	job.ReviewedAt = ""
	job.UpdatedAt = now()
	s.readOmrSheet(c, &job, a, key, t, data)
	if job.Status == domain.OmrStatusCompleted && job.StudentID != "" {
		if student, problem := s.omrStudent(c, a, job.StudentID); problem == "" {
			s.recordOmrScore(c, a, student, job.Grade.Score,
				domain.OmrSourceDetected, job.ID)
		}
	}
	s.audit(c, "omr.job.retry", job.ID,
		"Retried the sheet for "+a.Name+": "+job.Status, "")
	sendJSON(c, job)
}

type omrReviewBody struct {
	StudentID    string            `json:"studentId"`
	StudentIndex string            `json:"studentIndex"`
	Corrections  map[string]string `json:"corrections"`
}

// reviewOmrJob lays a person's corrections over the detector's reading, regrades
// and — when the pupil is known — records the mark as a reviewed score. It
// never clears a decided answer, and it refuses to score while two bubbles are
// still competing on a row.
func (s *Server) reviewOmrJob(c *gin.Context) {
	job, ok := s.db(c).OmrJobByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "OMR job not found")
		return
	}
	a, key, t, ok := s.omrJobContext(c, job.AssessmentID, job.AnswerKeyID)
	if !ok {
		return
	}
	var body omrReviewBody
	if !bind(c, &body) {
		return
	}
	options := map[string]bool{}
	for _, o := range t.Grid.Columns() {
		options[o] = true
	}
	for q, v := range body.Corrections {
		n, err := strconv.Atoi(strings.TrimSpace(q))
		if err != nil || n < 1 || n > t.Grid.Rows {
			fail(c, http.StatusBadRequest,
				"corrections may only name questions on this template")
			return
		}
		option := strings.ToUpper(strings.TrimSpace(v))
		if option != "" && !options[option] {
			fail(c, http.StatusBadRequest,
				"question "+itoa(n)+" must be one of the template's options")
			return
		}
	}
	if job.Corrections == nil {
		job.Corrections = map[string]string{}
	}
	for q, v := range body.Corrections {
		option := strings.ToUpper(strings.TrimSpace(v))
		if option == "" {
			continue
		}
		job.Corrections[strings.TrimSpace(q)] = option
	}

	studentID := strings.TrimSpace(body.StudentID)
	if studentID == "" {
		studentID = job.StudentID
	}
	var student domain.Student
	if studentID != "" {
		var problem string
		student, problem = s.omrStudent(c, a, studentID)
		if problem != "" {
			fail(c, http.StatusBadRequest, problem)
			return
		}
		job.StudentID = studentID
	}
	if idx := strings.TrimSpace(body.StudentIndex); idx != "" {
		job.StudentIndex = idx
	}

	final := job.FinalAnswers()
	unresolved := 0
	for _, q := range job.Reading.Ambiguous {
		if _, ok := final[itoa(q)]; !ok {
			unresolved++
		}
	}
	job.Grade = domain.GradeOmr(key.Answers, final, a.MaxScore)
	job.ReviewedBy = currentUser(c).Name
	job.ReviewedAt = now()
	job.UpdatedAt = now()
	scored := false
	if unresolved > 0 {
		job.Status = domain.OmrStatusReview
		job.Error = itoa(unresolved) +
			" ambiguous question(s) still need a correction"
	} else {
		job.Status = domain.OmrStatusCompleted
		job.Error = ""
		if job.StudentID != "" {
			s.recordOmrScore(c, a, student, job.Grade.Score,
				domain.OmrSourceReview, job.ID)
			scored = true
		}
	}
	if writeFailed(c, s.db(c).SaveOmrJob(job)) {
		return
	}
	s.audit(c, "omr.result.review", job.ID,
		"Reviewed a sheet for "+a.Name+": "+job.Status+
			", score "+itoa(job.Grade.Score)+"/"+itoa(a.MaxScore), "")
	sendJSON(c, gin.H{"job": job, "scored": scored,
		"score": job.Grade.Score, "unresolved": unresolved})
}

// --- roster, scores & results ----------------------------------------------

func (s *Server) omrStudent(c *gin.Context, a domain.OmrAssessment,
	studentID string) (domain.Student, string) {
	student, ok := s.db(c).StudentByID(studentID)
	if !ok {
		return student, "Unknown student " + studentID
	}
	if a.ClassID != "" && student.ClassID != a.ClassID {
		return student, "That pupil is not in the assessment's class"
	}
	return student, ""
}

// recordOmrScore stores the current mark for a pupil, replacing an earlier one
// and keeping the same row id. The previous mark is named in the audit detail
// so a re-mark is visible even though only one current row is kept.
func (s *Server) recordOmrScore(c *gin.Context, a domain.OmrAssessment,
	student domain.Student, score int, source, jobID string) {
	if score < 0 {
		score = 0
	}
	if score > a.MaxScore {
		score = a.MaxScore
	}
	previous := ""
	record := domain.OmrScore{
		ID: newID("OMRS"), AssessmentID: a.ID, StudentID: student.ID,
		Score: score, Source: source, JobID: jobID,
		RecordedBy: currentUser(c).Name, At: now(),
	}
	for _, existing := range s.db(c).OmrScoresForAssessment(a.ID) {
		if existing.StudentID == student.ID {
			previous = " (was " + itoa(existing.Score) + ")"
			record.ID = existing.ID
			break
		}
	}
	if writeFailed(c, s.db(c).SaveOmrScore(record)) {
		return
	}
	s.audit(c, "omr.score.record", student.ID,
		"Recorded "+itoa(score)+"/"+itoa(a.MaxScore)+" for "+
			student.FullName()+" in "+a.Name+previous, source)
}

func (s *Server) omrRoster(c *gin.Context) {
	a, ok := s.db(c).OmrAssessmentByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "OMR assessment not found")
		return
	}
	byStudent := map[string]domain.OmrScore{}
	for _, score := range s.db(c).OmrScoresForAssessment(a.ID) {
		byStudent[score.StudentID] = score
	}
	rows := make([]domain.OmrRosterRow, 0)
	for _, student := range s.db(c).Students() {
		if a.ClassID != "" && student.ClassID != a.ClassID {
			continue
		}
		if student.Status != "" && student.Status != "active" {
			continue
		}
		row := domain.OmrRosterRow{
			StudentID: student.ID, StudentName: student.FullName(),
			IndexNumber: student.AdmissionNo, ClassID: student.ClassID,
		}
		if score, ok := byStudent[student.ID]; ok {
			row.Score = score.Score
			row.Scored = true
			row.Source = score.Source
			row.JobID = score.JobID
		}
		rows = append(rows, row)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		return rows[i].StudentName < rows[j].StudentName
	})
	sendJSON(c, rows)
}

type omrScoreBody struct {
	StudentID string `json:"studentId"`
	Score     *int   `json:"score"`
}

func (s *Server) saveOmrScore(c *gin.Context) {
	a, ok := s.db(c).OmrAssessmentByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "OMR assessment not found")
		return
	}
	var body omrScoreBody
	if !bind(c, &body) {
		return
	}
	if body.Score == nil {
		fail(c, http.StatusBadRequest, "score is required")
		return
	}
	student, problem := s.omrStudent(c, a, strings.TrimSpace(body.StudentID))
	if problem != "" {
		fail(c, http.StatusBadRequest, problem)
		return
	}
	if *body.Score < 0 || *body.Score > a.MaxScore {
		fail(c, http.StatusBadRequest,
			"score must be between 0 and "+itoa(a.MaxScore))
		return
	}
	s.recordOmrScore(c, a, student, *body.Score, domain.OmrSourceManual, "")
	sendJSON(c, gin.H{"studentId": student.ID, "score": *body.Score,
		"source": domain.OmrSourceManual})
}

type omrScoresBulkBody struct {
	Scores []omrScoreBody `json:"scores"`
}

func (s *Server) saveOmrScoresBulk(c *gin.Context) {
	a, ok := s.db(c).OmrAssessmentByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "OMR assessment not found")
		return
	}
	var body omrScoresBulkBody
	if !bind(c, &body) {
		return
	}
	if len(body.Scores) == 0 {
		fail(c, http.StatusBadRequest, "scores is required")
		return
	}
	if len(body.Scores) > 500 {
		fail(c, http.StatusBadRequest, "at most 500 scores per request")
		return
	}
	// Validate the whole batch before writing any of it: a half-saved roster is
	// worse than a refused one.
	type row struct {
		student domain.Student
		score   int
	}
	rows := make([]row, 0, len(body.Scores))
	seen := map[string]bool{}
	for _, in := range body.Scores {
		if in.Score == nil {
			fail(c, http.StatusBadRequest, "every score needs a score value")
			return
		}
		student, problem := s.omrStudent(c, a, strings.TrimSpace(in.StudentID))
		if problem != "" {
			fail(c, http.StatusBadRequest, problem)
			return
		}
		if seen[student.ID] {
			fail(c, http.StatusBadRequest,
				student.FullName()+" appears more than once")
			return
		}
		seen[student.ID] = true
		if *in.Score < 0 || *in.Score > a.MaxScore {
			fail(c, http.StatusBadRequest,
				"score for "+student.FullName()+" must be between 0 and "+
					itoa(a.MaxScore))
			return
		}
		rows = append(rows, row{student: student, score: *in.Score})
	}
	for _, r := range rows {
		s.recordOmrScore(c, a, r.student, r.score, domain.OmrSourceManual, "")
	}
	sendJSON(c, gin.H{"saved": len(rows)})
}

func (s *Server) omrAnalytics(c *gin.Context) {
	a, ok := s.db(c).OmrAssessmentByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "OMR assessment not found")
		return
	}
	sendJSON(c, domain.SummariseOmr(a.MaxScore,
		s.db(c).OmrScoresForAssessment(a.ID),
		s.db(c).OmrJobsForAssessment(a.ID)))
}

// omrResultDetail returns one scanned sheet: the detector's reading, the
// reviewer's corrections (kept apart from it) and the grade derived from the
// key. This is the page a reviewer opens before correcting anything.
func (s *Server) omrResultDetail(c *gin.Context) {
	j, ok := s.db(c).OmrJobByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "OMR result not found")
		return
	}
	a, _ := s.db(c).OmrAssessmentByID(j.AssessmentID)
	sendJSON(c, gin.H{
		"job": j, "assessment": a,
		"answers": j.FinalAnswers(), "grade": j.Grade,
	})
}
