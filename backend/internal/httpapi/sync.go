package httpapi

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
)

// Endpoints the client's server sync needs on top of the feature routes:
// full (scoped) collection reads it can mirror into its offline store, and
// the update/delete writes its screens already perform locally.

// visibleStudents is the set of student ids u may see, mirroring
// listStudents' scoping. nil means every student.
func (s *Server) visibleStudents(c *gin.Context, u domain.User) map[string]bool {
	switch u.Role {
	case domain.RoleTeacher:
		classes := s.teacherClassIDs(c, u)
		ids := map[string]bool{}
		for _, st := range s.db(c).Students() {
			if classes[st.ClassID] {
				ids[st.ID] = true
			}
		}
		return ids
	case domain.RoleParent:
		ids := map[string]bool{}
		for _, id := range u.StudentIDs {
			ids[id] = true
		}
		return ids
	case domain.RoleStudent:
		return map[string]bool{stringToStudentID(u.ID): true}
	case domain.RoleContentEditor:
		// Content editors write curriculum material only. An explicit empty
		// map keeps the nil-returning default ("see every student") from
		// leaking the roster to a role that must never touch pupil data.
		return map[string]bool{}
	case domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleStaff:
		// Leaders and support staff may read the whole school roster.
		return nil
	default:
		// Accountants and any future role default to no pupil data.
		return map[string]bool{}
	}
}

// listNotifications returns every notification visible to the user, read or
// not (unreadNotifications only serves the unread ones).
func (s *Server) listNotifications(c *gin.Context) {
	sendJSON(c, s.notificationsFor(c, currentUser(c)))
}

// listAttendance returns the attendance records of every student the user
// may see.
func (s *Server) listAttendance(c *gin.Context) {
	visible := s.visibleStudents(c, currentUser(c))
	out := []domain.AttendanceRecord{}
	for _, r := range s.db(c).Attendance() {
		if visible == nil || visible[r.StudentID] {
			out = append(out, r)
		}
	}
	sendJSON(c, out)
}

// listSubmissions returns the assessment submissions of every student the
// user may see.
func (s *Server) listSubmissions(c *gin.Context) {
	visible := s.visibleStudents(c, currentUser(c))
	out := []domain.Submission{}
	for _, sub := range s.db(c).Submissions() {
		if visible == nil || visible[sub.StudentID] {
			out = append(out, sub)
		}
	}
	sendJSON(c, out)
}

type updateUserRequest struct {
	Name       *string   `json:"name"`
	Phone      *string   `json:"phone"`
	Role       *string   `json:"role"`
	ClassID    *string   `json:"classId"`
	StudentIDs *[]string `json:"studentIds"`
}

// updateUser edits an account's profile, role, class and linked children.
// Fields left out of the body are unchanged; the password has its own route.
func (s *Server) updateUser(c *gin.Context) {
	u := currentUser(c)
	target, ok := s.db(c).UserByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "User not found")
		return
	}
	if !u.IsSuperAdmin() && (target.Role == domain.RoleSuperAdmin || target.SchoolID != u.SchoolID) {
		fail(c, http.StatusForbidden, "You may only edit accounts in your school")
		return
	}
	var body updateUserRequest
	if !bind(c, &body) {
		return
	}
	if body.Name != nil {
		name := strings.TrimSpace(*body.Name)
		if name == "" {
			fail(c, http.StatusBadRequest, "name is required")
			return
		}
		target.Name = name
	}
	if body.Phone != nil {
		target.Phone = *body.Phone
	}
	if body.Role != nil {
		if !validRole(*body.Role) {
			fail(c, http.StatusBadRequest, "unknown role")
			return
		}
		if *body.Role == domain.RoleSuperAdmin && !u.IsSuperAdmin() {
			fail(c, http.StatusForbidden, "only the super admin can grant super admin")
			return
		}
		target.Role = *body.Role
	}
	if body.ClassID != nil {
		target.ClassID = *body.ClassID
	}
	if body.StudentIDs != nil {
		for _, id := range *body.StudentIDs {
			if _, ok := s.db(c).StudentByID(id); !ok {
				fail(c, http.StatusBadRequest, "Unknown student "+id)
				return
			}
		}
		target.StudentIDs = *body.StudentIDs
	}
	if writeFailed(c, s.db(c).SaveUser(target)) {
		return
	}
	s.audit(c, "user.update", target.ID, "Updated "+target.Role+" account "+target.Name, "")
	target.Password = ""
	sendJSON(c, target)
}

// saveClass creates or updates a class (the id is the class code, e.g. JHS2A).
func (s *Server) saveClass(c *gin.Context) {
	var body domain.ClassRoom
	if !bind(c, &body) {
		return
	}
	body.ID = c.Param("id")
	body.Name = strings.TrimSpace(body.Name)
	body.Stream = strings.TrimSpace(body.Stream)
	if body.Name == "" {
		fail(c, http.StatusBadRequest, "name is required")
		return
	}
	// A new class may exceed the plan's seat, an update may not: editing a
	// class in a workspace that is already at its class limit stays possible.
	if _, exists := s.db(c).ClassByID(body.ID); !exists {
		if !s.planAllowsMore(c, domain.LimitMaxClasses, len(s.db(c).Classes())) {
			refusePlanLimit(c, domain.LimitMaxClasses)
			return
		}
		// The id is the class code (NAME+STREAM), so a second class with the
		// same name and stream under a different id would show the same class
		// twice. The client checks too; this is the authority.
		for _, existing := range s.db(c).Classes() {
			if strings.EqualFold(existing.Name, body.Name) &&
				strings.EqualFold(existing.Stream, body.Stream) {
				fail(c, http.StatusConflict, "A class with that name and stream already exists")
				return
			}
		}
	}
	if body.TeacherID != "" {
		if t, ok := s.db(c).UserByID(body.TeacherID); !ok || t.Role != domain.RoleTeacher {
			fail(c, http.StatusBadRequest, "teacherId must be a teacher account")
			return
		}
	}
	if writeFailed(c, s.db(c).SaveClass(body)) {
		return
	}
	s.audit(c, "class.save", body.ID, "Saved class "+body.Name+" "+body.Stream, "")
	sendJSON(c, body)
}

// deleteClass removes a class nothing refers to any more: no students,
// assessments, assignments or attendance.
func (s *Server) deleteClass(c *gin.Context) {
	id := c.Param("id")
	cls, ok := s.db(c).ClassByID(id)
	if !ok {
		fail(c, http.StatusNotFound, "Class not found")
		return
	}
	inUse := ""
	for _, st := range s.db(c).Students() {
		if st.ClassID == id {
			inUse = "students"
			break
		}
	}
	if inUse == "" {
		for _, a := range s.db(c).Assessments() {
			if a.ClassID == id {
				inUse = "assessments"
				break
			}
		}
	}
	if inUse == "" {
		for _, a := range s.db(c).Assignments() {
			if a.ClassID == id {
				inUse = "assignments"
				break
			}
		}
	}
	if inUse == "" {
		for _, r := range s.db(c).Attendance() {
			if r.ClassID == id {
				inUse = "attendance records"
				break
			}
		}
	}
	if inUse != "" {
		fail(c, http.StatusConflict, "This class still has "+inUse+" and cannot be removed")
		return
	}
	if writeFailed(c, s.db(c).DeleteClass(id)) {
		return
	}
	s.audit(c, "class.delete", id, "Removed class "+cls.Name+" "+cls.Stream, "")
	sendJSON(c, gin.H{"deleted": id})
}

// updateAssessment replaces an existing assessment's paper and details,
// with the same checks as createAssessment.
func (s *Server) updateAssessment(c *gin.Context) {
	u := currentUser(c)
	existing, ok := s.db(c).AssessmentByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Assessment not found")
		return
	}
	// Only the uploader may change a paper. In an independent workspace that
	// applies to the owner and co-admin too (decision 1); a normal school's
	// leaders keep their exam-integrity override. The platform operator is not
	// a workspace member and is exempt.
	if !u.IsSuperAdmin() &&
		(u.Role == domain.RoleTeacher ||
			s.db(c).School().EffectiveKind() == domain.SchoolKindIndependent) &&
		!assessmentAuthoredBy(existing, u) {
		fail(c, http.StatusForbidden,
			"Only the teacher who uploaded this assessment can edit it")
		return
	}
	var body domain.Assessment
	if !bind(c, &body) {
		return
	}
	if !validAssessmentTypes[body.Type] {
		fail(c, http.StatusBadRequest, "Unknown assessment type")
		return
	}
	if !canCreateAssessmentType(u.Role, body.Type) || !canCreateAssessmentType(u.Role, existing.Type) {
		fail(c, http.StatusForbidden,
			"Only school admins and headteachers can edit "+existing.Type+" assessments")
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
	if _, ok := s.db(c).ClassByID(body.ClassID); !ok {
		fail(c, http.StatusBadRequest, "classId does not exist")
		return
	}
	if !s.teacherCoversClass(c, u, body.ClassID) {
		fail(c, http.StatusForbidden, "You may only edit papers for your classes")
		return
	}
	// A teacher may keep their own paper on the subject it already has, even
	// if the subject was never explicitly allocated to them (decision 8), but
	// they cannot move it to another subject they do not teach.
	if !s.teacherTeachesSubject(c, u, body.SubjectID, body.ClassID) &&
		!(body.SubjectID == existing.SubjectID && assessmentAuthoredBy(existing, u)) {
		fail(c, http.StatusForbidden,
			"You may only edit papers for the subjects you teach")
		return
	}
	if body.MaxScore != nil && *body.MaxScore <= 0 {
		fail(c, http.StatusBadRequest, "maxScore must be greater than 0")
		return
	}
	if len(body.Questions) == 0 && body.MaxScore == nil {
		fail(c, http.StatusBadRequest, "an assessment needs at least one question or a max score")
		return
	}
	// The id is what keeps submissions and scores attached; the author fields
	// are carried over so an edit can never re-attribute the paper. A legacy
	// row edited through the name fallback gets its id backfilled, so later
	// edits do not depend on a display name.
	createdByID := existing.CreatedByID
	if createdByID == "" && assessmentAuthoredBy(existing, u) {
		createdByID = u.ID
	}
	a := domain.Assessment{
		ID:          existing.ID,
		Title:       body.Title,
		Type:        body.Type,
		SubjectID:   body.SubjectID,
		ClassID:     body.ClassID,
		Date:        firstNonEmpty(body.Date, existing.Date),
		CreatedBy:   existing.CreatedBy,
		CreatedByID: createdByID,
		Questions:   body.Questions,
		MaxScore:    body.MaxScore,
	}
	if writeFailed(c, s.db(c).SaveAssessment(a)) {
		return
	}
	// Editing a paper is deliberately not audited (decision 9). Creation and
	// marking still are.
	sendJSON(c, a)
}

// deleteAnnouncement removes an announcement. School admins and headteachers
// may remove any; other staff only their own.
func (s *Server) deleteAnnouncement(c *gin.Context) {
	u := currentUser(c)
	id := c.Param("id")
	var found *domain.Announcement
	for _, a := range s.db(c).Announcements() {
		if a.ID == id {
			a := a
			found = &a
			break
		}
	}
	if found == nil {
		fail(c, http.StatusNotFound, "Announcement not found")
		return
	}
	admin := u.IsSuperAdmin() || u.Role == domain.RoleSchoolAdmin || u.Role == domain.RoleHeadteacher
	if !admin && found.AuthorID != u.ID {
		fail(c, http.StatusForbidden, "You may only remove your own announcements")
		return
	}
	if writeFailed(c, s.db(c).DeleteAnnouncement(id)) {
		return
	}
	s.audit(c, "announcement.delete", id, "Removed announcement "+found.Title, "")
	sendJSON(c, gin.H{"deleted": id})
}

// deleteAssignment removes an assignment and its completions.
func (s *Server) deleteAssignment(c *gin.Context) {
	a, ok := s.db(c).AssignmentByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Assignment not found")
		return
	}
	if writeFailed(c, s.db(c).DeleteAssignment(a.ID)) {
		return
	}
	s.audit(c, "assignment.delete", a.ID, "Removed assignment "+a.Title, "")
	sendJSON(c, gin.H{"deleted": a.ID})
}
