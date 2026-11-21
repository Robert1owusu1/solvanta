package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"solvanta/backend/internal/domain"
	"solvanta/backend/internal/store"
)

// =============================================================================
// IT-4 — assessments are visible to everyone, editable by their uploader only,
// and subject-scoped for teachers.
// =============================================================================
//
// The rules under test (docs/INDEPENDENT_TEACHER_WORKSPACES.md §IT-4):
//   - every workspace member sees every paper;
//   - only the account that uploaded a paper may edit it; in an independent
//     workspace the owner/co-admin do not get the school leader override;
//   - a teacher may only upload a paper for a subject they teach;
//   - editing keeps the id and the recorded marks, and is not audited.

// editPaperBody is a score-only paper: enough to exercise every rule without a
// question fixture. The date is inside the seeded current term so manual score
// entry is allowed (termFinished rejects a finished term).
func editPaperBody(title, subject, classID string) string {
	return `{"title":"` + title + `","type":"classTest","subjectId":"` + subject +
		`","classId":"` + classID + `","date":"2026-10-01","maxScore":20}`
}

func decodeAssessment(t *testing.T, rec *httptest.ResponseRecorder) domain.Assessment {
	t.Helper()
	var a domain.Assessment
	if err := json.Unmarshal(rec.Body.Bytes(), &a); err != nil {
		t.Fatalf("decode assessment: %v (%s)", err, rec.Body.String())
	}
	return a
}

func assessmentListContains(t *testing.T, r http.Handler, tok map[string]string, id string) bool {
	t.Helper()
	rec := do(r, "GET", "/api/assessments", "", tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("list assessments: %d %s", rec.Code, rec.Body.String())
	}
	var list []domain.Assessment
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	for _, a := range list {
		if a.ID == id {
			return true
		}
	}
	return false
}

func hasAssessmentUpdateAudit(st store.Store) bool {
	for _, e := range st.AuditLogs() {
		if e.Action == "assessment.update" {
			return true
		}
	}
	return false
}

func TestIndependentAssessmentEditableOnlyByUploader(t *testing.T) {
	r, st := newTestServerWithStore(t, Config{})
	owner, reg := registerIndependent(t, r, "papers@teach.gh")
	do(r, "PUT", "/api/school/classes/JHS1A", `{"name":"JHS1","stream":"A"}`, owner)
	first := createTeamTeacher(t, r, owner, "First Teacher", "first@teach.gh", "JHS1A")
	second := createTeamTeacher(t, r, owner, "Second Teacher", "second@teach.gh", "JHS1A")

	rec := do(r, "POST", "/api/assessments",
		editPaperBody("Owner paper", "MATH", "JHS1A"), owner)
	if rec.Code != http.StatusCreated {
		t.Fatalf("owner create: %d %s", rec.Code, rec.Body.String())
	}
	ownerPaper := decodeAssessment(t, rec)
	if ownerPaper.CreatedByID != reg.User.ID {
		t.Errorf("createdById = %q, want the owner %q", ownerPaper.CreatedByID, reg.User.ID)
	}

	firstTok := bearer(login(t, r, "first@teach.gh", "Teacher#12345"))

	// Every member sees the owner's paper.
	if !assessmentListContains(t, r, firstTok, ownerPaper.ID) {
		t.Errorf("teacher does not see the owner's paper in the list")
	}

	// ... and cannot rewrite it.
	rec = do(r, "PUT", "/api/assessments/"+ownerPaper.ID,
		editPaperBody("Hijacked", "MATH", "JHS1A"), firstTok)
	if rec.Code != http.StatusForbidden {
		t.Errorf("teacher edits owner paper: got %d want 403 (%s)", rec.Code, rec.Body.String())
	}

	// A teacher can create and edit their own paper.
	rec = do(r, "POST", "/api/assessments",
		editPaperBody("Teacher paper", "MATH", "JHS1A"), firstTok)
	if rec.Code != http.StatusCreated {
		t.Fatalf("teacher create: %d %s", rec.Code, rec.Body.String())
	}
	teacherPaper := decodeAssessment(t, rec)
	if teacherPaper.CreatedByID != first.ID {
		t.Errorf("teacher paper createdById = %q, want %q", teacherPaper.CreatedByID, first.ID)
	}
	rec = do(r, "PUT", "/api/assessments/"+teacherPaper.ID,
		editPaperBody("Teacher paper v2", "MATH", "JHS1A"), firstTok)
	if rec.Code != http.StatusOK {
		t.Errorf("uploader edits own paper: got %d want 200 (%s)", rec.Code, rec.Body.String())
	}

	// The independent owner does not get the normal-school leader override:
	// editing a teammate's paper is refused even for the payer.
	rec = do(r, "PUT", "/api/assessments/"+teacherPaper.ID,
		editPaperBody("Owner rewrite", "MATH", "JHS1A"), owner)
	if rec.Code != http.StatusForbidden {
		t.Errorf("owner edits teammate paper: got %d want 403 (%s)", rec.Code, rec.Body.String())
	}

	// The co-admin has the same rule.
	if rec := do(r, "POST", "/api/team/"+second.ID+"/co-admin", `{}`, owner); rec.Code != http.StatusOK {
		t.Fatalf("appoint co-admin: %d %s", rec.Code, rec.Body.String())
	}
	coTok := bearer(login(t, r, "second@teach.gh", "Teacher#12345"))
	rec = do(r, "PUT", "/api/assessments/"+teacherPaper.ID,
		editPaperBody("Co-admin rewrite", "MATH", "JHS1A"), coTok)
	if rec.Code != http.StatusForbidden {
		t.Errorf("co-admin edits teammate paper: got %d want 403 (%s)", rec.Code, rec.Body.String())
	}

	// The owner's own edit keeps the id and the stable author id.
	rec = do(r, "PUT", "/api/assessments/"+ownerPaper.ID,
		editPaperBody("Owner paper v2", "MATH", "JHS1A"), owner)
	if rec.Code != http.StatusOK {
		t.Fatalf("owner edits own paper: %d %s", rec.Code, rec.Body.String())
	}
	updated := decodeAssessment(t, rec)
	if updated.ID != ownerPaper.ID {
		t.Errorf("edit changed the id: %q → %q", ownerPaper.ID, updated.ID)
	}
	if updated.CreatedByID != reg.User.ID || updated.CreatedBy != reg.User.Name {
		t.Errorf("edit changed the author: %+v", updated)
	}

	// Editing a paper is deliberately not audited (decision 9).
	if hasAssessmentUpdateAudit(st) {
		t.Error("assessment.update audit row was written; edits must not be audited")
	}
}

func TestNormalSchoolLeaderKeepsEditOverride(t *testing.T) {
	r, _ := newTestServerWithStore(t, Config{})
	teacher := bearer(login(t, r, "efua.mensah@school.gh", "teacher123"))
	head := bearer(login(t, r, "head@school.gh", "head123"))

	rec := do(r, "POST", "/api/assessments",
		editPaperBody("Teacher paper", "MATH", "JHS2A"), teacher)
	if rec.Code != http.StatusCreated {
		t.Fatalf("teacher create: %d %s", rec.Code, rec.Body.String())
	}
	paper := decodeAssessment(t, rec)

	// A leader in a normal school keeps the exam-integrity override.
	rec = do(r, "PUT", "/api/assessments/"+paper.ID,
		editPaperBody("Leader corrected", "MATH", "JHS2A"), head)
	if rec.Code != http.StatusOK {
		t.Fatalf("head edits teacher paper: %d %s", rec.Code, rec.Body.String())
	}

	// A second teacher still cannot rewrite it.
	rec = do(r, "POST", "/api/assessments",
		editPaperBody("Head paper", "MATH", "JHS2A"), head)
	if rec.Code != http.StatusCreated {
		t.Fatalf("head create: %d %s", rec.Code, rec.Body.String())
	}
	headPaper := decodeAssessment(t, rec)
	rec = do(r, "PUT", "/api/assessments/"+headPaper.ID,
		editPaperBody("Teacher rewrite", "MATH", "JHS2A"), teacher)
	if rec.Code != http.StatusForbidden {
		t.Errorf("teacher edits head paper: got %d want 403 (%s)", rec.Code, rec.Body.String())
	}
}

func TestAssessmentEditKeepsScores(t *testing.T) {
	r, st := newTestServerWithStore(t, Config{})
	teacher := bearer(login(t, r, "efua.mensah@school.gh", "teacher123"))

	rec := do(r, "POST", "/api/assessments",
		editPaperBody("Scored paper", "MATH", "JHS2A"), teacher)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	paper := decodeAssessment(t, rec)

	if rec := do(r, "PUT", "/api/assessments/"+paper.ID+"/scores/STU-001",
		`{"score":15}`, teacher); rec.Code != http.StatusOK {
		t.Fatalf("score: %d %s", rec.Code, rec.Body.String())
	}

	// Change the paper after marks exist: still allowed, same id.
	body := `{"title":"Scored paper v2","type":"classTest","subjectId":"MATH",` +
		`"classId":"JHS2A","date":"2026-10-01","maxScore":25}`
	rec = do(r, "PUT", "/api/assessments/"+paper.ID, body, teacher)
	if rec.Code != http.StatusOK {
		t.Fatalf("edit scored paper: %d %s", rec.Code, rec.Body.String())
	}
	if updated := decodeAssessment(t, rec); updated.ID != paper.ID {
		t.Errorf("edit changed the id: %q → %q", paper.ID, updated.ID)
	}

	var results struct {
		Rows []struct {
			Earned float64 `json:"earned"`
		} `json:"rows"`
	}
	rec = do(r, "GET", "/api/assessments/"+paper.ID+"/results", "", teacher)
	if rec.Code != http.StatusOK {
		t.Fatalf("results: %d %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &results); err != nil {
		t.Fatal(err)
	}
	if len(results.Rows) != 1 || results.Rows[0].Earned != 15 {
		t.Errorf("scores after edit = %+v, want one row of 15", results.Rows)
	}
	if sub, ok := st.SubmissionFor(paper.ID, "STU-001"); !ok || sub.Earned != 15 {
		t.Errorf("stored score after edit = %+v, want earned 15", sub)
	}
}

func TestTeacherMayOnlyUploadTaughtSubjects(t *testing.T) {
	r, _ := newTestServerWithStore(t, Config{})
	owner, _ := registerIndependent(t, r, "subjects@teach.gh")
	do(r, "PUT", "/api/school/classes/JHS1A", `{"name":"JHS1","stream":"A"}`, owner)
	do(r, "PUT", "/api/school/classes/JHS1B", `{"name":"JHS1","stream":"B"}`, owner)
	maths := createTeamTeacher(t, r, owner, "Maths Teacher", "maths@teach.gh", "JHS1A")

	rec := do(r, "POST", "/api/staff/assignments",
		`{"userId":"`+maths.ID+`","classId":"JHS1A","subjectId":"MATH"}`, owner)
	if rec.Code != http.StatusCreated {
		t.Fatalf("allocate maths: %d %s", rec.Code, rec.Body.String())
	}
	mathsTok := bearer(login(t, r, "maths@teach.gh", "Teacher#12345"))

	// Science is refused; mathematics is allowed.
	rec = do(r, "POST", "/api/assessments",
		editPaperBody("Science paper", "SCI", "JHS1A"), mathsTok)
	if rec.Code != http.StatusForbidden {
		t.Errorf("maths teacher creates science paper: got %d want 403 (%s)", rec.Code, rec.Body.String())
	}
	rec = do(r, "POST", "/api/assessments",
		editPaperBody("Maths paper", "MATH", "JHS1A"), mathsTok)
	if rec.Code != http.StatusCreated {
		t.Fatalf("maths paper: %d %s", rec.Code, rec.Body.String())
	}
	mathsPaper := decodeAssessment(t, rec)

	// The paper cannot be moved to a subject the teacher does not teach.
	rec = do(r, "PUT", "/api/assessments/"+mathsPaper.ID,
		editPaperBody("Maths paper", "SCI", "JHS1A"), mathsTok)
	if rec.Code != http.StatusForbidden {
		t.Errorf("move paper to science: got %d want 403 (%s)", rec.Code, rec.Body.String())
	}

	// A bulk row for an untaught subject is reported, not written.
	bulk := `{"rows":[{"assessment":` + editPaperBody("Bulk science", "SCI", "JHS1A") +
		`,"scores":[]}]}`
	rec = do(r, "POST", "/api/assessments/bulk-create-with-marks", bulk, mathsTok)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("bulk science: got %d want 422 (%s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "subjects you teach") {
		t.Errorf("bulk refusal does not explain the subject rule: %s", rec.Body.String())
	}

	// The workspace owner is exempt.
	rec = do(r, "POST", "/api/assessments",
		editPaperBody("Owner science", "SCI", "JHS1A"), owner)
	if rec.Code != http.StatusCreated {
		t.Errorf("owner creates science paper: got %d want 201 (%s)", rec.Code, rec.Body.String())
	}
	ownerScience := decodeAssessment(t, rec)

	// Marking-scheme writes inherit the same subject rule.
	rec = do(r, "POST",
		"/api/assessments/"+ownerScience.ID+"/marking-scheme",
		schemeBody("assessmentId", ownerScience.ID), mathsTok)
	if rec.Code != http.StatusForbidden {
		t.Errorf("scheme for untaught subject: got %d want 403 (%s)", rec.Code, rec.Body.String())
	}
	rec = do(r, "POST",
		"/api/assessments/"+mathsPaper.ID+"/marking-scheme",
		schemeBody("assessmentId", mathsPaper.ID), mathsTok)
	if rec.Code != http.StatusCreated {
		t.Errorf("scheme for taught subject: got %d want 201 (%s)", rec.Code, rec.Body.String())
	}

	// Without an allocation, the class's configured subjects decide.
	createTeamTeacher(t, r, owner, "Science Teacher", "science@teach.gh", "JHS1B")
	if rec := do(r, "PUT", "/api/structure/classes/JHS1B/subjects/SCI", `{}`, owner); rec.Code != http.StatusOK {
		t.Fatalf("configure class subject: %d %s", rec.Code, rec.Body.String())
	}
	scienceTok := bearer(login(t, r, "science@teach.gh", "Teacher#12345"))
	rec = do(r, "POST", "/api/assessments",
		editPaperBody("Class science", "SCI", "JHS1B"), scienceTok)
	if rec.Code != http.StatusCreated {
		t.Errorf("science teacher creates configured science paper: got %d (%s)", rec.Code, rec.Body.String())
	}
	rec = do(r, "POST", "/api/assessments",
		editPaperBody("Class maths", "MATH", "JHS1B"), scienceTok)
	if rec.Code != http.StatusForbidden {
		t.Errorf("science teacher creates unconfigured maths paper: got %d want 403 (%s)", rec.Code, rec.Body.String())
	}
}

// TestLegacyAssessmentEditedByAuthorName covers papers uploaded before
// created_by_id existed: with no stable id, the author is matched by display
// name, and the successful edit backfills the id.
func TestLegacyAssessmentEditedByAuthorName(t *testing.T) {
	r, st := newTestServerWithStore(t, Config{})
	super := bearer(login(t, r, "super@solvanta.app", "super123"))
	teacherID := userIDByEmail(st, "efua.mensah@school.gh")
	if teacherID == "" {
		t.Fatal("seeded teacher not found")
	}
	rec := do(r, "POST", "/api/staff/assignments",
		`{"userId":"`+teacherID+`","classId":"JHS2A","subjectId":"MATH"}`, super)
	if rec.Code != http.StatusCreated {
		t.Fatalf("allocate maths: %d %s", rec.Code, rec.Body.String())
	}

	// A legacy science paper authored by the teacher by name, with no id.
	max := 20.0
	if err := st.SaveAssessment(domain.Assessment{
		ID: "ASSMT-LEGACY", Title: "Legacy science", Type: domain.TypeClassTest,
		SubjectID: "SCI", ClassID: "JHS2A", Date: "2026-10-01",
		CreatedBy: "Ms. Efua Mensah", MaxScore: &max,
	}); err != nil {
		t.Fatal(err)
	}

	teacher := bearer(login(t, r, "efua.mensah@school.gh", "teacher123"))
	rec = do(r, "PUT", "/api/assessments/ASSMT-LEGACY",
		editPaperBody("Legacy science v2", "SCI", "JHS2A"), teacher)
	if rec.Code != http.StatusOK {
		t.Fatalf("legacy author edit: %d %s", rec.Code, rec.Body.String())
	}
	if got := decodeAssessment(t, rec); got.CreatedByID != teacherID {
		t.Errorf("legacy edit createdById = %q, want backfilled %q", got.CreatedByID, teacherID)
	}
}
