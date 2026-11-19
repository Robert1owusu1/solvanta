package httpapi

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
)

// Structure & people (parity Phase 1): academic years, class↔subject
// allocation, departments and the explicit staff allocation register. These
// are school configuration rows — deliberately not domain.Record kinds — so
// they are written straight to the server and never enter the offline queue.
// Reads are open to every signed-in user (a teacher needs to know which
// classes they teach); writes are leadership-only.

var structureWriters = []string{
	domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher,
}

// teacherRoles are the accounts that can hold a teaching allocation.
var teacherRoles = []string{
	domain.RoleTeacher, domain.RoleStaff, domain.RoleHeadteacher,
}

// teacherClassIDs is the set of classes a teacher follows: their explicit main
// class plus every class they hold a staff allocation for (any subject). The
// owner/co-admin and other leaders are not narrowed here — callers keep their
// existing role checks. A teacher with no allocation falls back to the main
// class, which is the pre-IT-3 behaviour.
func (s *Server) teacherClassIDs(c *gin.Context, u domain.User) map[string]bool {
	ids := map[string]bool{}
	if u.ClassID != "" {
		ids[u.ClassID] = true
	}
	if u.Role != domain.RoleTeacher {
		return ids
	}
	for _, a := range s.db(c).StaffAssignments() {
		if a.UserID == u.ID && a.ClassID != "" {
			ids[a.ClassID] = true
		}
	}
	return ids
}

// teacherCoversClass applies the classroom rule to teaching writes and reads:
// a teacher works on the classes they are allocated to, leaders on any. Other
// roles are decided by the caller and the route's own gates.
func (s *Server) teacherCoversClass(c *gin.Context, u domain.User, classID string) bool {
	if u.Role != domain.RoleTeacher {
		return true
	}
	if classID == "" {
		return false
	}
	return s.teacherClassIDs(c, u)[classID]
}

func (s *Server) academicYearExists(c *gin.Context, id string) (domain.AcademicYear, bool) {
	if id == "" {
		return domain.AcademicYear{}, true
	}
	y, ok := s.db(c).AcademicYearByID(id)
	if !ok {
		fail(c, http.StatusBadRequest, "Unknown academic year "+id)
		return domain.AcademicYear{}, false
	}
	return y, true
}

// validateYear checks an academic year's own fields (not its terms).
func validateYear(y *domain.AcademicYear) string {
	y.Name = strings.TrimSpace(y.Name)
	if y.Name == "" {
		return "name is required"
	}
	if len(y.Name) > 60 {
		return "name is too long"
	}
	if y.StartDate != "" && !isISODate(y.StartDate) {
		return "startDate must be yyyy-mm-dd"
	}
	if y.EndDate != "" && !isISODate(y.EndDate) {
		return "endDate must be yyyy-mm-dd"
	}
	if y.StartDate != "" && y.EndDate != "" && y.EndDate < y.StartDate {
		return "endDate must not be before startDate"
	}
	return ""
}

// validateTerms checks each term and, when the year has dates, that the term
// sits inside them. Terms are ordered by start date.
func validateTerms(y *domain.AcademicYear) string {
	seen := map[string]bool{}
	for i := range y.Terms {
		t := &y.Terms[i]
		t.Name = strings.TrimSpace(t.Name)
		t.Year = firstNonEmpty(strings.TrimSpace(t.Year), y.Name)
		if t.Name == "" {
			return "each term needs a name"
		}
		if seen[t.Name] {
			return "duplicate term " + t.Name
		}
		seen[t.Name] = true
		if !isISODate(t.Start) || !isISODate(t.End) {
			return "term " + t.Name + " needs yyyy-mm-dd start and end dates"
		}
		if t.End < t.Start {
			return "term " + t.Name + " ends before it starts"
		}
		if y.StartDate != "" && t.Start < y.StartDate {
			return "term " + t.Name + " starts before the academic year"
		}
		if y.EndDate != "" && t.End > y.EndDate {
			return "term " + t.Name + " ends after the academic year"
		}
		if i > 0 && t.Start < y.Terms[i-1].Start {
			return "terms must be in date order"
		}
	}
	return ""
}

func (s *Server) listAcademicYears(c *gin.Context) {
	sendJSON(c, s.db(c).AcademicYears())
}

func (s *Server) createAcademicYear(c *gin.Context) {
	var body domain.AcademicYear
	if !bind(c, &body) {
		return
	}
	if msg := validateYear(&body); msg != "" {
		fail(c, http.StatusBadRequest, msg)
		return
	}
	if msg := validateTerms(&body); msg != "" {
		fail(c, http.StatusBadRequest, msg)
		return
	}
	for _, y := range s.db(c).AcademicYears() {
		if strings.EqualFold(y.Name, body.Name) {
			fail(c, http.StatusConflict, "An academic year called "+body.Name+" already exists")
			return
		}
	}
	body.ID = newID("AY")
	body.CreatedAt = now()
	if writeFailed(c, s.db(c).SaveAcademicYear(body)) {
		return
	}
	if body.Current {
		if writeFailed(c, s.db(c).SetCurrentAcademicYear(body.ID)) {
			return
		}
	}
	s.audit(c, "academic_year.create", body.ID, "Created academic year "+body.Name, "")
	sendCreated(c, body)
}

type academicYearPatch struct {
	Name      *string              `json:"name"`
	StartDate *string              `json:"startDate"`
	EndDate   *string              `json:"endDate"`
	Terms     *[]domain.SchoolTerm `json:"terms"`
	Current   *bool                `json:"current"`
}

func (s *Server) updateAcademicYear(c *gin.Context) {
	y, ok := s.db(c).AcademicYearByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Academic year not found")
		return
	}
	var body academicYearPatch
	if !bind(c, &body) {
		return
	}
	if body.Name != nil {
		y.Name = *body.Name
	}
	if body.StartDate != nil {
		y.StartDate = *body.StartDate
	}
	if body.EndDate != nil {
		y.EndDate = *body.EndDate
	}
	if body.Terms != nil {
		y.Terms = *body.Terms
	}
	if msg := validateYear(&y); msg != "" {
		fail(c, http.StatusBadRequest, msg)
		return
	}
	if msg := validateTerms(&y); msg != "" {
		fail(c, http.StatusBadRequest, msg)
		return
	}
	for _, other := range s.db(c).AcademicYears() {
		if other.ID != y.ID && strings.EqualFold(other.Name, y.Name) {
			fail(c, http.StatusConflict, "An academic year called "+y.Name+" already exists")
			return
		}
	}
	if writeFailed(c, s.db(c).SaveAcademicYear(y)) {
		return
	}
	if body.Current != nil {
		if *body.Current {
			if writeFailed(c, s.db(c).SetCurrentAcademicYear(y.ID)) {
				return
			}
			y.Current = true
		} else {
			y.Current = false
			if writeFailed(c, s.db(c).SaveAcademicYear(y)) {
				return
			}
		}
	}
	s.audit(c, "academic_year.update", y.ID, "Updated academic year "+y.Name, "")
	sendJSON(c, y)
}

func (s *Server) deleteAcademicYear(c *gin.Context) {
	y, ok := s.db(c).AcademicYearByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Academic year not found")
		return
	}
	if y.Current {
		fail(c, http.StatusConflict, "Make another year current before deleting this one")
		return
	}
	for _, a := range s.db(c).StaffAssignments() {
		if a.AcademicYearID == y.ID {
			fail(c, http.StatusConflict, "Remove this year's staff allocations first")
			return
		}
	}
	if writeFailed(c, s.db(c).DeleteAcademicYear(y.ID)) {
		return
	}
	s.audit(c, "academic_year.delete", y.ID, "Deleted academic year "+y.Name, "")
	sendJSON(c, gin.H{"status": "deleted"})
}

func (s *Server) activateAcademicYear(c *gin.Context) {
	y, ok := s.db(c).AcademicYearByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Academic year not found")
		return
	}
	if writeFailed(c, s.db(c).SetCurrentAcademicYear(y.ID)) {
		return
	}
	s.audit(c, "academic_year.activate", y.ID, "Made "+y.Name+" the current academic year", "")
	sendJSON(c, gin.H{"status": "activated", "id": y.ID})
}

// academicYearCurrent answers "which year is the school in?" for a year the
// client already knows about: whether that year is the current one.
func (s *Server) academicYearCurrent(c *gin.Context) {
	y, ok := s.db(c).AcademicYearByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Academic year not found")
		return
	}
	sendJSON(c, gin.H{"id": y.ID, "name": y.Name, "current": y.Current})
}

func (s *Server) academicYearTerms(c *gin.Context) {
	y, ok := s.db(c).AcademicYearByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Academic year not found")
		return
	}
	terms := y.Terms
	if terms == nil {
		terms = []domain.SchoolTerm{}
	}
	sendJSON(c, terms)
}

type rolloverRequest struct {
	Name       string              `json:"name"`
	StartDate  string              `json:"startDate"`
	EndDate    string              `json:"endDate"`
	Terms      []domain.SchoolTerm `json:"terms"`
	Activate   bool                `json:"activate"`
	CopyConfig *bool               `json:"copyConfig"`
}

// rolloverAcademicYear creates the next year from an existing one. It copies
// configuration only — class↔subject rows and staff allocations — and never
// moves a pupil: promotion is a separate, explicit action per student.
func (s *Server) rolloverAcademicYear(c *gin.Context) {
	from, ok := s.db(c).AcademicYearByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Academic year not found")
		return
	}
	var body rolloverRequest
	if !bind(c, &body) {
		return
	}
	next := domain.AcademicYear{
		ID:        newID("AY"),
		Name:      body.Name,
		StartDate: body.StartDate,
		EndDate:   body.EndDate,
		Terms:     body.Terms,
	}
	if msg := validateYear(&next); msg != "" {
		fail(c, http.StatusBadRequest, msg)
		return
	}
	if len(from.Terms) > 0 && len(next.Terms) == 0 {
		fail(c, http.StatusBadRequest,
			"terms are required: set the new year's dates rather than reusing last year's")
		return
	}
	if msg := validateTerms(&next); msg != "" {
		fail(c, http.StatusBadRequest, msg)
		return
	}
	for _, y := range s.db(c).AcademicYears() {
		if strings.EqualFold(y.Name, next.Name) {
			fail(c, http.StatusConflict, "An academic year called "+next.Name+" already exists")
			return
		}
	}
	next.CreatedAt = now()
	if writeFailed(c, s.db(c).SaveAcademicYear(next)) {
		return
	}
	copyConfig := body.CopyConfig == nil || *body.CopyConfig
	if copyConfig {
		for _, cs := range s.db(c).ClassSubjects() {
			if cs.AcademicYearID != from.ID {
				continue
			}
			if writeFailed(c, s.db(c).SaveClassSubject(domain.ClassSubject{
				ClassID: cs.ClassID, SubjectID: cs.SubjectID, AcademicYearID: next.ID,
			})) {
				return
			}
		}
		for _, a := range s.db(c).StaffAssignments() {
			if a.AcademicYearID != from.ID {
				continue
			}
			if writeFailed(c, s.db(c).SaveStaffAssignment(domain.StaffAssignment{
				ID: newID("SAS"), UserID: a.UserID, ClassID: a.ClassID, SubjectID: a.SubjectID,
				AcademicYearID: next.ID, Term: a.Term, IsMainTeacher: a.IsMainTeacher,
			})) {
				return
			}
		}
	}
	if body.Activate {
		if writeFailed(c, s.db(c).SetCurrentAcademicYear(next.ID)) {
			return
		}
		next.Current = true
	}
	s.audit(c, "academic_year.rollover", next.ID,
		"Rolled "+from.Name+" over to "+next.Name+" (configuration only; no pupils promoted)", "")
	sendCreated(c, next)
}

// --- Class ↔ subject ---

func (s *Server) listClassSubjects(c *gin.Context) {
	classID := strings.TrimSpace(c.Query("classId"))
	out := []domain.ClassSubject{}
	for _, cs := range s.db(c).ClassSubjects() {
		if classID == "" || cs.ClassID == classID {
			out = append(out, cs)
		}
	}
	sendJSON(c, out)
}

// classSubjectKey reads the class/subject pair from the contract's
// `/structure/classes/:id/subjects/:subjectId` path.
func (s *Server) classSubjectKey(c *gin.Context) (string, string, bool) {
	classID := strings.TrimSpace(c.Param("id"))
	subjectID := strings.TrimSpace(c.Param("subjectId"))
	if _, ok := s.db(c).ClassByID(classID); !ok {
		fail(c, http.StatusNotFound, "Class not found")
		return "", "", false
	}
	if !domain.HasSubject(subjectID) {
		fail(c, http.StatusBadRequest, "Unknown subject "+subjectID)
		return "", "", false
	}
	return classID, subjectID, true
}

// getClassSubject says whether a class studies a subject in a year, so the
// client can render the toggle without loading the whole register.
func (s *Server) getClassSubject(c *gin.Context) {
	classID, subjectID, ok := s.classSubjectKey(c)
	if !ok {
		return
	}
	yearID := strings.TrimSpace(c.Query("year"))
	if _, ok := s.academicYearExists(c, yearID); !ok {
		return
	}
	allocated := false
	for _, cs := range s.db(c).ClassSubjects() {
		if cs.ClassID == classID && cs.SubjectID == subjectID && cs.AcademicYearID == yearID {
			allocated = true
			break
		}
	}
	sendJSON(c, gin.H{
		"classId": classID, "subjectId": subjectID,
		"academicYearId": yearID, "allocated": allocated,
	})
}

// putClassSubject is the contract's add-a-class-subject write; the body may
// name the academic year (an empty year means "not tied to a year").
func (s *Server) putClassSubject(c *gin.Context) {
	classID, subjectID, ok := s.classSubjectKey(c)
	if !ok {
		return
	}
	var body struct {
		AcademicYearID string `json:"academicYearId"`
	}
	// An empty body means "no academic year" rather than a malformed request.
	if c.Request.ContentLength != 0 {
		if !bind(c, &body) {
			return
		}
	}
	yearID := firstNonEmpty(strings.TrimSpace(body.AcademicYearID),
		strings.TrimSpace(c.Query("year")))
	if _, ok := s.academicYearExists(c, yearID); !ok {
		return
	}
	cs := domain.ClassSubject{ClassID: classID, SubjectID: subjectID, AcademicYearID: yearID}
	if writeFailed(c, s.db(c).SaveClassSubject(cs)) {
		return
	}
	s.audit(c, "class_subject.add", classID+"/"+subjectID,
		"Allocated "+domain.SubjectName(subjectID)+" to "+classID, "")
	sendJSON(c, cs)
}

func (s *Server) deleteClassSubject(c *gin.Context) {
	classID, subjectID, ok := s.classSubjectKey(c)
	if !ok {
		return
	}
	yearID := strings.TrimSpace(c.Query("year"))
	if _, ok := s.academicYearExists(c, yearID); !ok {
		return
	}
	if writeFailed(c, s.db(c).DeleteClassSubject(classID, subjectID, yearID)) {
		return
	}
	s.audit(c, "class_subject.remove", classID+"/"+subjectID,
		"Removed "+domain.SubjectName(subjectID)+" from "+classID, "")
	sendJSON(c, gin.H{"status": "deleted"})
}

// --- Departments ---

func (s *Server) listDepartments(c *gin.Context) {
	sendJSON(c, s.db(c).Departments())
}

func validDepartmentHead(s *Server, c *gin.Context, id string) bool {
	if id == "" {
		return true
	}
	u, ok := s.db(c).UserByID(id)
	if !ok {
		fail(c, http.StatusBadRequest, "Unknown head of department "+id)
		return false
	}
	switch u.Role {
	case domain.RoleTeacher, domain.RoleStaff, domain.RoleHeadteacher, domain.RoleSchoolAdmin:
		return true
	}
	fail(c, http.StatusBadRequest, "The head of department must be a staff account")
	return false
}

func cleanDepartment(d *domain.Department) string {
	d.Name = strings.TrimSpace(d.Name)
	if d.Name == "" {
		return "name is required"
	}
	if len(d.Name) > 80 {
		return "name is too long"
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(d.SubjectIDs))
	for _, id := range d.SubjectIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		if !domain.HasSubject(id) {
			return "unknown subject " + id
		}
		seen[id] = true
		out = append(out, id)
	}
	d.SubjectIDs = out
	return ""
}

func (s *Server) saveDepartment(c *gin.Context) {
	var body domain.Department
	if !bind(c, &body) {
		return
	}
	isNew := c.Param("id") == ""
	if !isNew {
		body.ID = c.Param("id")
	}
	if msg := cleanDepartment(&body); msg != "" {
		fail(c, http.StatusBadRequest, msg)
		return
	}
	if !validDepartmentHead(s, c, body.HeadUserID) {
		return
	}
	if isNew {
		body.ID = newID("DEP")
		body.CreatedAt = now()
	}
	if writeFailed(c, s.db(c).SaveDepartment(body)) {
		return
	}
	action := "department.update"
	if isNew {
		action = "department.create"
	}
	s.audit(c, action, body.ID, "Saved department "+body.Name, "")
	if isNew {
		sendCreated(c, body)
		return
	}
	sendJSON(c, body)
}

func (s *Server) deleteDepartment(c *gin.Context) {
	d, ok := s.db(c).DepartmentByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Department not found")
		return
	}
	if writeFailed(c, s.db(c).DeleteDepartment(d.ID)) {
		return
	}
	s.audit(c, "department.delete", d.ID, "Deleted department "+d.Name, "")
	sendJSON(c, gin.H{"status": "deleted"})
}

// --- Staff allocations ---

func (s *Server) listStaffAssignments(c *gin.Context) {
	userID := strings.TrimSpace(c.Query("userId"))
	classID := strings.TrimSpace(c.Query("classId"))
	out := []domain.StaffAssignment{}
	var rows []domain.StaffAssignment
	if userID != "" {
		rows = s.db(c).StaffAssignmentsForUser(userID)
	} else {
		rows = s.db(c).StaffAssignments()
	}
	for _, a := range rows {
		if classID == "" || a.ClassID == classID {
			out = append(out, a)
		}
	}
	sendJSON(c, out)
}

func (s *Server) validateAssignment(c *gin.Context, a *domain.StaffAssignment) string {
	a.UserID = strings.TrimSpace(a.UserID)
	a.ClassID = strings.TrimSpace(a.ClassID)
	a.SubjectID = strings.TrimSpace(a.SubjectID)
	a.AcademicYearID = strings.TrimSpace(a.AcademicYearID)
	a.Term = strings.TrimSpace(a.Term)
	u, ok := s.db(c).UserByID(a.UserID)
	if !ok {
		return "Unknown staff account " + a.UserID
	}
	if !roleIn(u.Role, teacherRoles) {
		return "Only teaching staff can hold an allocation"
	}
	if _, ok := s.db(c).ClassByID(a.ClassID); !ok {
		return "Unknown class " + a.ClassID
	}
	if !domain.HasSubject(a.SubjectID) {
		return "Unknown subject " + a.SubjectID
	}
	if a.AcademicYearID != "" {
		if _, ok := s.db(c).AcademicYearByID(a.AcademicYearID); !ok {
			return "Unknown academic year " + a.AcademicYearID
		}
	}
	return ""
}

// assignmentConflict reports a duplicate allocation, or a second class teacher
// for the same class/year/term.
func (s *Server) assignmentConflict(c *gin.Context, id string, a domain.StaffAssignment) string {
	for _, other := range s.db(c).StaffAssignments() {
		if other.ID == id {
			continue
		}
		if other.UserID == a.UserID && other.ClassID == a.ClassID && other.SubjectID == a.SubjectID &&
			other.AcademicYearID == a.AcademicYearID && other.Term == a.Term {
			return "That teacher is already allocated to this class and subject"
		}
		if a.IsMainTeacher && other.IsMainTeacher && other.ClassID == a.ClassID &&
			other.AcademicYearID == a.AcademicYearID && other.Term == a.Term {
			return "This class already has a class teacher for that year and term"
		}
	}
	return ""
}

func (s *Server) createStaffAssignment(c *gin.Context) {
	var body domain.StaffAssignment
	if !bind(c, &body) {
		return
	}
	if msg := s.validateAssignment(c, &body); msg != "" {
		fail(c, http.StatusBadRequest, msg)
		return
	}
	if msg := s.assignmentConflict(c, "", body); msg != "" {
		fail(c, http.StatusConflict, msg)
		return
	}
	body.ID = newID("SAS")
	body.CreatedAt = now()
	body.UpdatedAt = now()
	if writeFailed(c, s.db(c).SaveStaffAssignment(body)) {
		return
	}
	s.audit(c, "staff_assignment.create", body.ID,
		"Allocated "+body.UserID+" to "+body.ClassID+"/"+body.SubjectID, "")
	sendCreated(c, body)
}

func (s *Server) updateStaffAssignment(c *gin.Context) {
	existing, ok := s.db(c).StaffAssignmentByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Allocation not found")
		return
	}
	var body domain.StaffAssignment
	if !bind(c, &body) {
		return
	}
	body.ID = existing.ID
	body.CreatedAt = existing.CreatedAt
	if msg := s.validateAssignment(c, &body); msg != "" {
		fail(c, http.StatusBadRequest, msg)
		return
	}
	if msg := s.assignmentConflict(c, body.ID, body); msg != "" {
		fail(c, http.StatusConflict, msg)
		return
	}
	body.UpdatedAt = now()
	if writeFailed(c, s.db(c).SaveStaffAssignment(body)) {
		return
	}
	s.audit(c, "staff_assignment.update", body.ID,
		"Updated allocation "+body.UserID+" → "+body.ClassID+"/"+body.SubjectID, "")
	sendJSON(c, body)
}

func (s *Server) deleteStaffAssignment(c *gin.Context) {
	a, ok := s.db(c).StaffAssignmentByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Allocation not found")
		return
	}
	if writeFailed(c, s.db(c).DeleteStaffAssignment(a.ID)) {
		return
	}
	s.audit(c, "staff_assignment.delete", a.ID,
		"Removed allocation "+a.UserID+" from "+a.ClassID+"/"+a.SubjectID, "")
	sendJSON(c, gin.H{"status": "deleted"})
}

type bulkAssignmentsRequest struct {
	Assignments []domain.StaffAssignment `json:"assignments"`
}

// bulkStaffAssignments creates many allocations in one request, reporting a
// per-row error instead of discarding the rows that are valid.
func (s *Server) bulkStaffAssignments(c *gin.Context) {
	var body bulkAssignmentsRequest
	if !bind(c, &body) {
		return
	}
	if len(body.Assignments) == 0 {
		fail(c, http.StatusBadRequest, "assignments is required")
		return
	}
	if len(body.Assignments) > maxBulkUsers {
		fail(c, http.StatusBadRequest, "at most 200 allocations per import")
		return
	}
	created := []domain.StaffAssignment{}
	errs := []bulkRowError{}
	for i, row := range body.Assignments {
		a := row
		msg := s.validateAssignment(c, &a)
		if msg == "" {
			msg = s.assignmentConflict(c, "", a)
		}
		if msg != "" {
			errs = append(errs, bulkRowError{Index: i, Email: a.UserID, Error: msg})
			continue
		}
		a.ID = newID("SAS")
		a.CreatedAt = now()
		a.UpdatedAt = now()
		if writeFailed(c, s.db(c).SaveStaffAssignment(a)) {
			return
		}
		s.audit(c, "staff_assignment.create", a.ID,
			"Allocated "+a.UserID+" to "+a.ClassID+"/"+a.SubjectID+" (bulk)", "")
		created = append(created, a)
	}
	sendJSON(c, gin.H{"created": created, "errors": errs})
}

type bulkDeleteAssignmentsRequest struct {
	IDs []string `json:"ids"`
}

// bulkDeleteStaffAssignments removes many allocations, reporting ids that no
// longer exist rather than failing the whole batch.
func (s *Server) bulkDeleteStaffAssignments(c *gin.Context) {
	var body bulkDeleteAssignmentsRequest
	if !bind(c, &body) {
		return
	}
	if len(body.IDs) == 0 {
		fail(c, http.StatusBadRequest, "ids is required")
		return
	}
	if len(body.IDs) > maxBulkUsers {
		fail(c, http.StatusBadRequest, "at most 200 allocations per request")
		return
	}
	deleted := []string{}
	errs := []bulkRowError{}
	for i, id := range body.IDs {
		id = strings.TrimSpace(id)
		a, ok := s.db(c).StaffAssignmentByID(id)
		if !ok {
			errs = append(errs, bulkRowError{Index: i, Error: "Allocation not found"})
			continue
		}
		if writeFailed(c, s.db(c).DeleteStaffAssignment(a.ID)) {
			return
		}
		s.audit(c, "staff_assignment.delete", a.ID,
			"Removed allocation "+a.UserID+" from "+a.ClassID+"/"+a.SubjectID+" (bulk)", "")
		deleted = append(deleted, a.ID)
	}
	sendJSON(c, gin.H{"deleted": deleted, "errors": errs})
}
