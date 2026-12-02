package httpapi

import (
	"io"
	"math"
	"mime"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
	"solvanta/backend/internal/marking"
	"solvanta/backend/internal/ocr"
)

var validAssessmentTypes = map[string]bool{
	domain.TypeExercise: true, domain.TypeHomework: true, domain.TypeQuiz: true,
	domain.TypeClassTest: true, domain.TypeMidTerm: true, domain.TypeEndTerm: true,
	domain.TypeMock: true, domain.TypeDiagnostic: true, domain.TypeRemedial: true,
	domain.TypeVacation: true,
}

// adminOnlyAssessmentTypes are the exam-related types only school leaders may
// create (doc §16 policy): Mid-Term / End-of-Term / Mock examinations plus the
// formal Diagnostic / Remedial assessments. Teachers may still create quizzes,
// class tests, exercises, homework and vacation work.
var adminOnlyAssessmentTypes = map[string]bool{
	domain.TypeMidTerm:    true,
	domain.TypeEndTerm:    true,
	domain.TypeMock:       true,
	domain.TypeDiagnostic: true,
	domain.TypeRemedial:   true,
}

// canCreateAssessmentType reports whether the role may create an assessment of
// the given type — mirrors the client's capability check in lib/core/models/role.dart.
func canCreateAssessmentType(role string, typ string) bool {
	if adminOnlyAssessmentTypes[typ] {
		return role == domain.RoleSuperAdmin ||
			role == domain.RoleSchoolAdmin ||
			role == domain.RoleHeadteacher
	}
	return role == domain.RoleSuperAdmin ||
		role == domain.RoleSchoolAdmin ||
		role == domain.RoleHeadteacher ||
		role == domain.RoleTeacher
}

// canFinalizeDraft reports who may turn a reviewed marking draft into recorded
// marks. Finalizing writes the grade, so it follows the same split that
// decides who may create the assessment in the first place (adminOnlyAssessmentTypes):
//
//   - Classroom work — quiz, class test, exercise, homework, vacation — is the
//     owning teacher's alone. School leaders still read the draft for oversight
//     (teacherCoversClass), but may not commit marks on somebody else's class.
//   - Exam work — Mid-Term, End-of-Term, Mock, Diagnostic, Remedial — is
//     created by school leaders under that same rule, so they retain the
//     right to finalize it.
//
// superAdmin is a named case rather than an accident of the boolean: it acts
// in every school and is not a school-level role, so it may finalize anywhere
// (subject, as always, to the route's school scoping).
func canFinalizeDraft(u domain.User, classID, assessmentType string) bool {
	switch u.Role {
	case domain.RoleSuperAdmin:
		return true
	case domain.RoleTeacher:
		return classID != "" && classID == u.ClassID
	case domain.RoleSchoolAdmin, domain.RoleHeadteacher:
		return adminOnlyAssessmentTypes[assessmentType]
	default:
		return false
	}
}

// listAssessments returns assessments, scoped for students/parents to their
// own class and for teachers to their class (doc §16).
func (s *Server) listAssessments(c *gin.Context) {
	u := currentUser(c)
	all := s.db(c).Assessments()
	if u.IsSchoolStaff() {
		if subj := c.Query("subject"); subj != "" {
			var filtered []domain.Assessment
			for _, a := range all {
				if a.SubjectID == subj {
					filtered = append(filtered, a)
				}
			}
			sendJSON(c, filtered)
			return
		}
		sendJSON(c, all)
		return
	}
	subj := c.Query("subject")
	var mine []domain.Assessment
	for _, a := range all {
		if subj != "" && a.SubjectID != subj {
			continue
		}
		if s.viewsClass(c, u, a.ClassID) {
			// Learner roles get the paper without its answer key.
			mine = append(mine, assessmentFor(a, u))
		}
	}
	sendJSON(c, mine)
}

// viewsClass reports whether a non-staff viewer follows classID: a pupil
// their own class, a parent the class of any of their children.
func (s *Server) viewsClass(c *gin.Context, u domain.User, classID string) bool {
	if classID == "" {
		return false
	}
	switch u.Role {
	case domain.RoleStudent:
		if st, ok := s.db(c).StudentByID(stringToStudentID(u.ID)); ok {
			return st.ClassID == classID
		}
	case domain.RoleParent:
		for _, id := range u.StudentIDs {
			if st, ok := s.db(c).StudentByID(id); ok && st.ClassID == classID {
				return true
			}
		}
	}
	return false
}

// createAssessment adds a complete assessment (doc §16).
func (s *Server) createAssessment(c *gin.Context) {
	u := currentUser(c)
	var body domain.Assessment
	if !bind(c, &body) {
		return
	}
	if !validAssessmentTypes[body.Type] {
		fail(c, http.StatusBadRequest, "Unknown assessment type")
		return
	}
	if !canCreateAssessmentType(u.Role, body.Type) {
		fail(c, http.StatusForbidden,
			"Only school admins and headteachers can create "+body.Type+" assessments")
		return
	}
	if body.Title == "" {
		fail(c, http.StatusBadRequest, "title is required")
		return
	}
	if !validSubject(body.SubjectID) {
		fail(c, http.StatusBadRequest, "Unknown subjectId")
		return
	}
	if body.ClassID == "" {
		fail(c, http.StatusBadRequest, "classId is required")
		return
	}
	if _, ok := s.db(c).ClassByID(body.ClassID); !ok {
		fail(c, http.StatusBadRequest, "classId does not exist")
		return
	}
	if !s.teacherCoversClass(c, u, body.ClassID) {
		fail(c, http.StatusForbidden, "You may only create papers for your classes")
		return
	}
	if !s.teacherTeachesSubject(c, u, body.SubjectID, body.ClassID) {
		fail(c, http.StatusForbidden,
			"You may only create papers for the subjects you teach")
		return
	}
	// A "score-only" assessment carries an explicit max score and no questions
	// (a school marks it on paper and records only the final mark). Otherwise at
	// least one question is required, as before.
	if body.MaxScore != nil && *body.MaxScore <= 0 {
		fail(c, http.StatusBadRequest, "maxScore must be greater than 0")
		return
	}
	if len(body.Questions) == 0 && body.MaxScore == nil {
		fail(c, http.StatusBadRequest, "an assessment needs at least one question or a max score")
		return
	}
	// An offline client names its own assessment so screens can refer to it
	// before it syncs; never let that id overwrite an existing one.
	if body.ID != "" {
		if _, exists := s.db(c).AssessmentByID(body.ID); exists {
			fail(c, http.StatusConflict, "An assessment with this id already exists")
			return
		}
	}
	a := domain.Assessment{
		ID:          firstNonEmpty(body.ID, newID("ASSMT")),
		Title:       body.Title,
		Type:        body.Type,
		SubjectID:   body.SubjectID,
		ClassID:     body.ClassID,
		Date:        firstNonEmpty(body.Date, today()),
		CreatedBy:   u.Name,
		CreatedByID: u.ID,
		Questions:   body.Questions,
		MaxScore:    body.MaxScore,
	}
	if writeFailed(c, s.db(c).SaveAssessment(a)) {
		return
	}
	s.audit(c, "assessment.create", a.ID, "Created "+a.Type+" assessment "+a.Title, "")
	sendCreated(c, a)
}

// learnerQuestion strips the marking key from a question. Learners need the
// stem and options to sit a paper, but correctAnswer/explanation/markingScheme
// ARE the answer key and must not leave the API on a student- or parent-role
// token (the assessment used to be serialised verbatim).
func learnerQuestion(q domain.Question) domain.Question {
	q.CorrectAnswer = ""
	q.Explanation = ""
	q.MarkingScheme = ""
	return q
}

// assessmentFor returns a as it may be serialised for u: staff see the answer
// key, everyone else sees the paper without it.
func assessmentFor(a domain.Assessment, u domain.User) domain.Assessment {
	if u.IsSchoolStaff() {
		return a
	}
	out := a
	if len(a.Questions) > 0 {
		out.Questions = make([]domain.Question, len(a.Questions))
		for i, q := range a.Questions {
			out.Questions[i] = learnerQuestion(q)
		}
	}
	return out
}

// assessmentDetail returns the assessment and the current user's submission if
// one exists.
func (s *Server) assessmentDetail(c *gin.Context) {
	a, ok := s.db(c).AssessmentByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Assessment not found")
		return
	}
	u := currentUser(c)
	if u.Role == domain.RoleTeacher && !s.teacherCoversClass(c, u, a.ClassID) {
		fail(c, http.StatusForbidden, "You may only view your own class assessments")
		return
	}
	if !u.IsSchoolStaff() && !s.viewsClass(c, u, a.ClassID) {
		fail(c, http.StatusForbidden, "You may only view your own class assessments")
		return
	}
	view := gin.H{"assessment": assessmentFor(a, u)}
	if u.Role == domain.RoleStudent || u.Role == domain.RoleParent {
		sid := ""
		switch u.Role {
		case domain.RoleStudent:
			sid = stringToStudentID(u.ID)
		case domain.RoleParent:
			for _, id := range u.StudentIDs {
				if st, ok := s.db(c).StudentByID(id); ok && st.ClassID == a.ClassID {
					sid = st.ID
					break
				}
			}
		}
		if sid != "" {
			if sub, found := s.db(c).SubmissionFor(a.ID, sid); found {
				view["submission"] = sub
			}
		}
	}
	sendJSON(c, view)
}

type blueprintRequest struct {
	Topic      string `json:"topic"`
	SubjectID  string `json:"subjectId"`
	Count      int    `json:"count"`
	ClassID    string `json:"classId"`
	Difficulty string `json:"difficulty"`
}

// blueprintGenerate picks questions from the bank using the same rules as the
// app's blueprintPick and returns a draft assessment with rounded marks
// (doc §18).
func (s *Server) blueprintGenerate(c *gin.Context) {
	id := c.Param("id")
	a, ok := s.db(c).AssessmentByID(id)
	if !ok {
		fail(c, http.StatusNotFound, "Assessment not found")
		return
	}
	if !s.teacherCoversClass(c, currentUser(c), a.ClassID) {
		fail(c, http.StatusForbidden, "You may only build papers for your own class")
		return
	}
	var req blueprintRequest
	if !bind(c, &req) {
		return
	}
	from := s.db(c).Questions()
	req.Topic = firstNonEmpty(req.Topic, a.SubjectID)
	if req.SubjectID == "" {
		req.SubjectID = a.SubjectID
	}
	if req.Count <= 0 {
		req.Count = 10
	}
	picked := marking.BlueprintPick(from, req.Topic, req.SubjectID, req.Count)
	a.Questions = picked
	draft := a
	draft.ID = newID("ASSMT")
	draft.Title = a.Title + " — Blueprint Draft"
	s.audit(c, "assessment.blueprint", a.ID, "Generated blueprint picking "+itoa(len(picked))+" questions", "")
	sendJSON(c, draft)
}

type submitRequest struct {
	StudentID    string            `json:"studentId"`
	Answers      map[string]string `json:"answers"`
	ClassID      string            `json:"classId"`
	Date         string            `json:"date"`
	DraftPaperID string            `json:"draftPaperId,omitempty"`
}

// submitAssessment marks objective answers instantly (computeEarned) and
// stores the submission pending manual verdicts for subjective questions
// (doc §26, §54).
func (s *Server) submitAssessment(c *gin.Context) {
	id := c.Param("id")
	a, ok := s.db(c).AssessmentByID(id)
	if !ok {
		fail(c, http.StatusNotFound, "Assessment not found")
		return
	}
	var body submitRequest
	if !bind(c, &body) {
		return
	}
	u := currentUser(c)
	studentID := body.StudentID
	switch {
	case u.Role == domain.RoleStudent:
		// A pupil submits strictly for themselves — a body-supplied studentId
		// for a classmate must never be honoured.
		if studentID != "" && studentID != stringToStudentID(u.ID) {
			fail(c, http.StatusForbidden, "You may only submit your own assessment")
			return
		}
		studentID = stringToStudentID(u.ID)
	case u.IsSchoolStaff():
		if studentID == "" {
			fail(c, http.StatusBadRequest, "studentId is required")
			return
		}
	default:
		// parents and other non-staff audiences have no submit path
		fail(c, http.StatusForbidden, "You may not submit assessments")
		return
	}
	st, ok := s.db(c).StudentByID(studentID)
	if !ok {
		fail(c, http.StatusNotFound, "Student not found")
		return
	}
	if !u.IsSchoolStaff() && a.ClassID != st.ClassID {
		fail(c, http.StatusForbidden, "You may only submit your own class assessments")
		return
	}
	if !s.teacherCoversClass(c, u, st.ClassID) {
		fail(c, http.StatusForbidden, "You may only capture work for your own class")
		return
	}
	// A resubmission replaces the whole row, teacher marks included. Staff
	// re-capturing a paper do that on purpose (the app sends the marks again
	// straight after); a pupil re-sending — or their outbox replaying an old
	// submit — must not wipe a result that has already been marked.
	if u.Role == domain.RoleStudent {
		if _, exists := s.db(c).SubmissionFor(a.ID, st.ID); exists {
			fail(c, http.StatusConflict, "You have already submitted this assessment")
			return
		}
	}
	earned := marking.ComputeEarned(a.Questions, body.Answers, nil)
	sub := domain.Submission{
		ID:           newID("SUB"),
		AssessmentID: a.ID,
		StudentID:    st.ID,
		// Always the pupil's own class: class analytics group on this, so a
		// body naming another class would file the result in the wrong one.
		ClassID:      st.ClassID,
		Date:         firstNonEmpty(body.Date, today()),
		Answers:      body.Answers,
		TeacherMarks: map[string]float64{},
		Earned:       earned,
	}
	if writeFailed(c, s.db(c).SaveSubmission(sub)) {
		return
	}

	hasSubjective := hasSubjectiveQuestions(a.Questions)
	if hasSubjective {
		s.notifySubjective(c, a, st, sub)
	} else {
		s.notifyAssessmentComplete(c, a, st, sub)
	}
	s.audit(c, "submission.submit", sub.ID, "Submitted "+a.Title+" by "+st.FullName(), "")

	resp := gin.H{"submission": sub, "autoMarked": earned}
	if hasSubjective {
		resp["pendingVerdicts"] = subjectiveNeedingVerdict(a.Questions, sub)
	}
	sendCreated(c, resp)
}

// markVerdicts records teacher marks per question and recomputes earned
// (doc §26 "mark paper", §54 verdicts).
func (s *Server) markVerdicts(c *gin.Context) {
	id := c.Param("id")
	a, ok := s.db(c).AssessmentByID(id)
	if !ok {
		fail(c, http.StatusNotFound, "Assessment not found")
		return
	}
	var body struct {
		StudentID    string             `json:"studentId"`
		TeacherMarks map[string]float64 `json:"teacherMarks"`
	}
	if !bind(c, &body) {
		return
	}
	if body.TeacherMarks == nil {
		body.TeacherMarks = map[string]float64{}
	}
	sub, ok := s.db(c).SubmissionFor(a.ID, body.StudentID)
	if !ok {
		fail(c, http.StatusNotFound, "No submission for this assessment/student")
		return
	}
	if !s.teacherCoversClass(c, currentUser(c), sub.ClassID) {
		fail(c, http.StatusForbidden, "You may only mark work for your own class")
		return
	}
	sub.TeacherMarks = clampMarks(a.Questions, body.TeacherMarks)
	remaining := subjectiveNeedingVerdict(a.Questions, sub)
	if len(remaining) > 0 {
		sub.Earned = marking.ComputeEarned(a.Questions, sub.Answers, sub.TeacherMarks)
		if writeFailed(c, s.db(c).SaveSubmission(sub)) {
			return
		}
		fail(c, http.StatusUnprocessableEntity, "Still "+itoa(len(remaining))+" questions lacking verdicts")
		return
	}
	sub.Earned = marking.ComputeEarned(a.Questions, sub.Answers, sub.TeacherMarks)
	if writeFailed(c, s.db(c).SaveSubmission(sub)) {
		return
	}

	st, _ := s.db(c).StudentByID(sub.StudentID)
	var pct float64
	if tm := a.EffectiveTotal(); tm > 0 {
		pct = 100 * sub.Earned / tm
	}
	if st.ParentUserID != "" {
		body := ""
		if s.db(c).School().ParentsWaitForPublication() {
			body = "Marks for " + st.FullName() + " have been recorded. They will appear after the school releases the report card."
		} else {
			scheme := gradingSchemeFor(s.db(c), st.ID, a.ClassID,
				termForDate(s.db(c), s.db(c).School().ID, a.Date))
			body = st.FullName() + " scored " + formatMarks(sub.Earned) + "/" + formatMarks(a.EffectiveTotal()) +
				" (" + scheme.BandFor(pct).Grade + ")."
		}
		s.notify(c, st.ParentUserID, domain.NotifMarking, a.Title+" marked", body, st.ID)
	}
	s.notifyReportCardStale(c, st, termForDate(s.db(c), st.SchoolID, a.Date), currentUser(c).ID)
	s.audit(c, "marking.verdicts", sub.ID, "Marked "+a.Title+" for "+st.FullName(), "")
	sendJSON(c, sub)
}

// assessmentResults groups per-student results with distribution (doc §26).
func (s *Server) assessmentResults(c *gin.Context) {
	a, ok := s.db(c).AssessmentByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Assessment not found")
		return
	}
	if !s.teacherCoversClass(c, currentUser(c), a.ClassID) {
		fail(c, http.StatusForbidden, "You may only view results for your own class")
		return
	}
	type row struct {
		Student domain.Student `json:"student"`
		Earned  float64        `json:"earned"`
		Total   float64        `json:"total"`
		Percent float64        `json:"percent"`
		Grade   string         `json:"grade"`
		Absent  bool           `json:"absent"`
		Source  string         `json:"source,omitempty"`
		Remark  string         `json:"remark,omitempty"`
	}
	total := a.EffectiveTotal()
	term := termForDate(s.db(c), s.db(c).School().ID, a.Date)
	scheme := gradingSchemeFor(s.db(c), "", a.ClassID, term)
	var rows []row
	dist := map[string]int{}
	// Absent pupils still appear in the roster, but they are not graded and are
	// excluded from the distribution and the class average.
	var avgSum float64
	var graded int
	for _, st := range s.db(c).Students() {
		sub, found := s.db(c).SubmissionFor(a.ID, st.ID)
		if !found {
			continue
		}
		if sub.Absent {
			rows = append(rows, row{Student: st, Total: total, Absent: true,
				Source: sub.EffectiveSource(), Remark: sub.Remark})
			continue
		}
		pct := 0.0
		if total > 0 {
			pct = 100 * sub.Earned / total
		}
		g := scheme.BandFor(pct).Grade
		dist[g]++
		avgSum += pct
		graded++
		rows = append(rows, row{Student: st, Earned: sub.Earned, Total: total, Percent: pct,
			Grade: g, Source: sub.EffectiveSource(), Remark: sub.Remark})
	}
	// Absent rows sort to the bottom (negative percent sentinel on the sort key).
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Absent != rows[j].Absent {
			return !rows[i].Absent
		}
		return rows[i].Percent > rows[j].Percent
	})
	avg := 0.0
	if graded > 0 {
		avg = avgSum / float64(graded)
	}
	sendJSON(c, gin.H{
		"assessment":   a,
		"rows":         rows,
		"distribution": dist,
		"average":      avg,
		"submitted":    len(rows),
		"graded":       graded,
		"totalMarks":   total,
	})
}

// questionTemplateCsv returns a blank question-import template: one header row
// plus one example row showing every column a teacher may fill in. Columns are
// the Question fields, so a teacher can fill the template in Excel/Sheets and
// upload it back (or type it straight into the question editor).
func questionTemplateCsv() string {
	const cols = "id,type,subjectId,classId,topic,difficulty,cognitiveLevel,marks,stem,options,correctAnswer,explanation,markingScheme"
	const example = "Q-1,mcq,MATH,JHS1A,Algebra,2,application,4,What is 2+2?,\"3;4;5;6\",\"4\",Basic arithmetic,Arithmetic basics"
	return "SOLVANTA — Question Import Template\n" +
		"Fill one row per question. The id column is optional: leave it blank and the server mints one.\n" +
		"type: mcq | true_false | short_answer | essay | structured\n" +
		"options: semicolon-separated choices (mcq only). Leave blank for other types.\n" +
		cols + "\n" + example + "\n"
}

// downloadQuestionTemplate returns the blank question-import template as CSV.
// GET /api/assessments/template/questions
func (s *Server) downloadQuestionTemplate(c *gin.Context) {
	body := questionTemplateCsv()
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", `attachment; filename="question-template.csv"`)
	c.String(http.StatusOK, body)
}

// uploadQuestions reads an uploaded question paper (PDF or image), runs OCR,
// and returns the extracted text split into candidate questions. The teacher
// reviews and confirms them before they are saved to the assessment.
// POST /api/assessments/:id/questions/upload
// Body: the raw file bytes. Content-Type must be image/jpeg, image/png,
// image/webp or application/pdf.
func (s *Server) uploadQuestions(c *gin.Context) {
	a, ok := s.db(c).AssessmentByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Assessment not found")
		return
	}
	u := currentUser(c)
	if !s.teacherCoversClass(c, u, a.ClassID) {
		fail(c, http.StatusForbidden, "You may only add questions to your own class assessments")
		return
	}
	// school leaders/teachers only
	if u.Role != domain.RoleSuperAdmin && u.Role != domain.RoleSchoolAdmin &&
		u.Role != domain.RoleHeadteacher && u.Role != domain.RoleTeacher {
		fail(c, http.StatusForbidden, "Only teachers and school staff may upload questions")
		return
	}

	ct := c.GetHeader("Content-Type")
	if ct == "" {
		fail(c, http.StatusBadRequest, "Set Content-Type to image/jpeg, image/png, image/webp or application/pdf")
		return
	}
	mediaType, _, err := mime.ParseMediaType(ct)
	if err != nil {
		fail(c, http.StatusBadRequest, "Invalid Content-Type: " + err.Error())
		return
	}
	isImage := mediaType == "image/jpeg" || mediaType == "image/png" ||
		mediaType == "image/webp"
	isPDF := mediaType == "application/pdf"
	if !isImage && !isPDF {
		fail(c, http.StatusBadRequest,
			"Unsupported Content-Type "+ct+". Use image/jpeg, image/png, image/webp or application/pdf.")
		return
	}

	data, err := io.ReadAll(c.Request.Body)
	if err != nil || len(data) == 0 {
		fail(c, http.StatusBadRequest, "No file bytes in the request body")
		return
	}
	if len(data) > 20<<20 {
		fail(c, http.StatusBadRequest, "File is too large (max 20 MB)")
		return
	}

	// Stash the file so OCR can read it back (the OCR providers take raw bytes).
	key := "q-upload-" + a.ID + "-" + strconv.FormatInt(nowUnix(), 10)
	if writeFailed(c, s.objects.Put(c.Request.Context(), s.db(c).School().ID, key, mediaType, data)) {
		return
	}

	provider := s.ocrs.Provider(a.SubjectID, "")
	if provider.Kind() == ocr.KindMock {
		// No real OCR key: tell the teacher what to configure rather than
		// fabricating questions from nothing.
		fail(c, http.StatusServiceUnavailable,
			"OCR is not configured on this server. Set MATHPIX_APP_ID/MATHPIX_APP_KEY or GOOGLE_VISION_API_KEY to extract questions from uploads.")
		return
	}

	res, err := provider.Recognize(c.Request.Context(), ocr.Input{
		PageID:       key,
		Image:        data,
		ContentType:  mediaType,
		SubjectID:    a.SubjectID,
	})
	if err != nil {
		fail(c, http.StatusBadGateway, "OCR could not read the uploaded file: "+err.Error())
		return
	}
	text := strings.TrimSpace(res.Text)
	if text == "" {
		fail(c, http.StatusUnprocessableEntity, "No readable text was found on the uploaded pages")
		return
	}

	// Split into candidate questions. Each non-blank line becomes one candidate
	// question stem; the teacher edits and confirms before saving.
	var candidates []domain.Question
	n := 0
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		n++
		candidates = append(candidates, domain.Question{
			ID:            "",
			Type:          domain.QTypeShortAnswer,
			SubjectID:     a.SubjectID,
			ClassID:       a.ClassID,
			Topic:         "",
			Difficulty:    0,
			Marks:         1,
			Stem:          line,
		})
	}

	c.Header("Content-Type", "application/json")
	c.JSON(http.StatusOK, gin.H{
		"assessmentId": a.ID,
		"provider":     string(provider.Kind()),
		"questions":    candidates,
		"unassigned":   []string{},
		"warnings":     res.Warnings,
	})
}

// nowUnix returns the current time as a Unix second integer, for unique upload keys.
func nowUnix() int64 {
	return time.Now().Unix()
}

// --- helpers ---

// assessmentAuthoredBy reports whether u uploaded a paper. CreatedByID is the
// stable identity; legacy rows (no id) fall back to the display name, which is
// the only thing older papers stored.
func assessmentAuthoredBy(a domain.Assessment, u domain.User) bool {
	if a.CreatedByID != "" {
		return a.CreatedByID == u.ID
	}
	return strings.EqualFold(strings.TrimSpace(a.CreatedBy), strings.TrimSpace(u.Name))
}

// teacherTeachesSubject is the subject half of the assessment rule: a teacher
// may upload a paper only for a subject they are allocated to. When the
// workspace has no allocation for them, the subjects configured for the paper's
// class decide; when neither exists, the old behaviour (any subject) is kept so
// an unconfigured school does not lose the feature.
func (s *Server) teacherTeachesSubject(c *gin.Context, u domain.User, subjectID, classID string) bool {
	if u.Role != domain.RoleTeacher {
		return true
	}
	if subjectID == "" {
		return false
	}
	allocated := false
	for _, a := range s.db(c).StaffAssignments() {
		if a.UserID != u.ID {
			continue
		}
		allocated = true
		if a.SubjectID == subjectID {
			return true
		}
	}
	if allocated {
		return false
	}
	configured := false
	for _, cs := range s.db(c).ClassSubjects() {
		if cs.ClassID != classID {
			continue
		}
		configured = true
		if cs.SubjectID == subjectID {
			return true
		}
	}
	return !configured
}

// formatMarks prints a mark without dropping a half: 7.5 stays 7.5 rather
// than truncating to 7, and whole marks print without a trailing ".0".
func formatMarks(v float64) string {
	return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64)
}

func hasSubjectiveQuestions(qs []domain.Question) bool {
	for _, q := range qs {
		if !q.IsObjective() {
			return true
		}
	}
	return false
}

// subjectiveNeedingVerdict returns question ids still lacking a verdict.
func subjectiveNeedingVerdict(qs []domain.Question, sub domain.Submission) []string {
	var out []string
	for _, q := range qs {
		if !q.IsObjective() {
			if _, ok := sub.TeacherMarks[q.ID]; !ok {
				out = append(out, q.ID)
			}
		}
	}
	return out
}

// clampMarks caps teacher marks at each question's max marks.
func clampMarks(qs []domain.Question, marks map[string]float64) map[string]float64 {
	out := map[string]float64{}
	max := map[string]float64{}
	for _, q := range qs {
		max[q.ID] = q.Marks
	}
	for id, v := range marks {
		m, ok := max[id]
		if !ok {
			continue
		}
		if v > m {
			v = m
		}
		if v < 0 {
			v = 0
		}
		out[id] = v
	}
	return out
}

// notifyAssessmentComplete pushes the result notification to the student's
// parent (doc §36).
func (s *Server) notifyAssessmentComplete(c *gin.Context, a domain.Assessment, st domain.Student, sub domain.Submission) {
	pct := 0.0
	if tm := a.EffectiveTotal(); tm > 0 {
		pct = 100 * sub.Earned / tm
	}
	if st.ParentUserID != "" {
		body := ""
		if s.db(c).School().ParentsWaitForPublication() {
			body = "Marks for " + st.FullName() + " have been recorded. They will appear after the school releases the report card."
		} else {
			scheme := gradingSchemeFor(s.db(c), st.ID, a.ClassID,
				termForDate(s.db(c), s.db(c).School().ID, a.Date))
			body = st.FullName() + " scored " + formatMarks(sub.Earned) + "/" + formatMarks(a.EffectiveTotal()) +
				" (" + scheme.BandFor(pct).Grade + ")."
		}
		s.notify(c, st.ParentUserID, domain.NotifAssessment, a.Title+" — result available", body, st.ID)
	}
}

func (s *Server) notifySubjective(c *gin.Context, a domain.Assessment, st domain.Student, sub domain.Submission) {
	_ = c
	_ = sub
	if st.ParentUserID != "" {
		s.notify(c, st.ParentUserID, domain.NotifMarking, a.Title+" awaiting marking",
			st.FullName()+" has submitted "+a.Title+". Subjective answers will be reviewed shortly.", st.ID)
	}
}
