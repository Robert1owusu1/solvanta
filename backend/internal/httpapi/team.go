package httpapi

import (
	"net/http"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
)

// Team management for an independent teacher's workspace (workflow IT-2).
//
// The owner — the teacher who registered the workspace — and the one co-admin
// they appoint are the only accounts that reach these routes. A teammate is a
// plain teacher: they join the tenant through an account created here, never by
// registering a workspace of their own. `POST /api/users` stays school-only, so
// parent/student provisioning does not leak into an independent workspace.

// requireIndependent keeps the team routes out of a normal school, where staff
// administration already belongs to `staff.manage`.
func (s *Server) requireIndependent() gin.HandlerFunc {
	return func(c *gin.Context) {
		if s.db(c).School().EffectiveKind() != domain.SchoolKindIndependent {
			fail(c, http.StatusForbidden,
				"This action is only available in an independent teacher workspace")
			c.Abort()
			return
		}
		c.Next()
	}
}

// seatCount is the workspace's teacher seat usage: the owner, the one co-admin
// (a schoolAdmin in this tenant) and every teacher. Decision 5 counts the owner
// as the first seat, so a 5-seat plan is the owner plus four teammates.
func (s *Server) seatCount(c *gin.Context) int {
	n := 0
	for _, u := range s.db(c).Users() {
		switch u.Role {
		case domain.RoleTeacher, domain.RoleSchoolAdmin, domain.RoleHeadteacher:
			n++
		}
	}
	return n
}

// workspaceOwnerID is the account that registered the tenant.
func (s *Server) workspaceOwnerID(c *gin.Context) string {
	return s.db(c).School().OwnerUserID
}

func (s *Server) isWorkspaceOwner(c *gin.Context) bool {
	owner := s.workspaceOwnerID(c)
	return owner != "" && owner == currentUser(c).ID
}

// teamMember loads an account this workspace may manage through /api/team. The
// owner is deliberately excluded: they manage themselves through Account, and
// no teammate can reset, suspend or demote them.
func (s *Server) teamMember(c *gin.Context, id string) (domain.User, string) {
	target, ok := s.db(c).UserByID(id)
	if !ok || target.SchoolID != s.db(c).School().ID {
		return domain.User{}, "User not found"
	}
	if target.ID == s.workspaceOwnerID(c) {
		return domain.User{}, "The workspace owner cannot be managed here"
	}
	if target.Role != domain.RoleTeacher && target.Role != domain.RoleSchoolAdmin {
		return domain.User{}, "Only teaching accounts can be managed here"
	}
	return target, ""
}

// coAdminExists reports the one co-admin, if any, other than the owner.
func (s *Server) coAdminExists(c *gin.Context) bool {
	for _, u := range s.db(c).Users() {
		if u.Role == domain.RoleSchoolAdmin && u.ID != s.workspaceOwnerID(c) {
			return true
		}
	}
	return false
}

// listTeam returns the owner and every teaching account, without password
// hashes. The client marks the owner from the school record and the co-admin by
// role.
func (s *Server) listTeam(c *gin.Context) {
	owner := s.workspaceOwnerID(c)
	out := []domain.User{}
	for _, u := range s.db(c).Users() {
		if u.Role != domain.RoleTeacher && u.Role != domain.RoleSchoolAdmin {
			continue
		}
		u.Password = ""
		u.StudentIDs = nil
		if u.ID == owner {
			// The client shows the owner card from this list too, so the seat
			// count matches what the server enforces.
			out = append(out, u)
			continue
		}
		out = append(out, u)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if (out[i].ID == owner) != (out[j].ID == owner) {
			return out[i].ID == owner
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	sendJSON(c, out)
}

type teamTeacherRequest struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Phone    string `json:"phone"`
	Password string `json:"password"`
	ClassID  string `json:"classId"`
}

// createTeamTeacher adds one teacher to the workspace. The role and tenant are
// forced, so a crafted body cannot create an owner, a super admin or an account
// in another school.
func (s *Server) createTeamTeacher(c *gin.Context) {
	actor := currentUser(c)
	var body teamTeacherRequest
	if !bind(c, &body) {
		return
	}
	body.ClassID = strings.TrimSpace(body.ClassID)
	if body.ClassID != "" {
		if _, ok := s.db(c).ClassByID(body.ClassID); !ok {
			fail(c, http.StatusBadRequest, "Class not found in this workspace")
			return
		}
	}
	nu, err := s.provisionUser(c, actor, createUserRequest{
		Name:     body.Name,
		Email:    body.Email,
		Phone:    body.Phone,
		Password: body.Password,
		Role:     domain.RoleTeacher,
		ClassID:  body.ClassID,
	})
	if err != nil {
		if pe, ok := err.(provisionError); ok {
			fail(c, pe.status, pe.msg)
		} else {
			fail(c, http.StatusInternalServerError,
				"Could not save your changes. Please try again.")
		}
		return
	}
	s.audit(c, "team.create", nu.ID, "Added teacher "+nu.Name+" to the workspace", "")
	nu.Password = ""
	nu.StudentIDs = nil
	sendCreated(c, nu)
}

type teamUpdateRequest struct {
	Name    *string `json:"name"`
	Phone   *string `json:"phone"`
	ClassID *string `json:"classId"`
}

// updateTeamTeacher edits a teacher's name, phone or main class. Role and email
// are not editable here: role changes go through the co-admin routes and email
// is the sign-in identity.
func (s *Server) updateTeamTeacher(c *gin.Context) {
	actor := currentUser(c)
	target, msg := s.teamMember(c, c.Param("id"))
	if msg != "" {
		fail(c, http.StatusNotFound, msg)
		return
	}
	if target.Role == domain.RoleSchoolAdmin && !s.isWorkspaceOwner(c) && target.ID != actor.ID {
		fail(c, http.StatusForbidden, "Only the owner can edit the co-admin")
		return
	}
	var body teamUpdateRequest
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
		target.Phone = strings.TrimSpace(*body.Phone)
	}
	if body.ClassID != nil {
		classID := strings.TrimSpace(*body.ClassID)
		if classID != "" {
			if _, ok := s.db(c).ClassByID(classID); !ok {
				fail(c, http.StatusBadRequest, "Class not found in this workspace")
				return
			}
		}
		target.ClassID = classID
	}
	if writeFailed(c, s.db(c).SaveUser(target)) {
		return
	}
	s.audit(c, "team.update", target.ID, "Updated teacher "+target.Name, "")
	target.Password = ""
	target.StudentIDs = nil
	sendJSON(c, target)
}

// resetTeamTeacherPassword sets a new temporary password and signs the teacher
// out everywhere. The owner is never a target.
func (s *Server) resetTeamTeacherPassword(c *gin.Context) {
	target, msg := s.teamMember(c, c.Param("id"))
	if msg != "" {
		fail(c, http.StatusNotFound, msg)
		return
	}
	if target.Role == domain.RoleSchoolAdmin && !s.isWorkspaceOwner(c) {
		fail(c, http.StatusForbidden, "Only the owner can reset the co-admin's password")
		return
	}
	var body passwordResetRequest
	if !bind(c, &body) {
		return
	}
	if msg := checkPasswordPolicy(body.New); msg != "" {
		fail(c, http.StatusBadRequest, "weak password: "+msg)
		return
	}
	target.Password = hashPassword(body.New)
	target.TokenVersion++
	if writeFailed(c, s.db(c).SaveUser(target)) {
		return
	}
	if writeFailed(c, s.db(c).DeleteRefreshTokensForUser(target.ID)) {
		return
	}
	s.audit(c, "team.password_reset", target.ID, "Reset the password of "+target.Name, "")
	sendJSON(c, gin.H{"status": "password_reset"})
}

// banTeamTeacher suspends a teacher. Only the owner may suspend the co-admin;
// the co-admin may suspend teachers, and nobody suspends themselves.
func (s *Server) banTeamTeacher(c *gin.Context) {
	actor := currentUser(c)
	target, msg := s.teamMember(c, c.Param("id"))
	if msg != "" {
		fail(c, http.StatusNotFound, msg)
		return
	}
	if target.ID == actor.ID {
		fail(c, http.StatusForbidden, "You cannot suspend your own account")
		return
	}
	if target.Role == domain.RoleSchoolAdmin && !s.isWorkspaceOwner(c) {
		fail(c, http.StatusForbidden, "Only the owner can suspend the co-admin")
		return
	}
	var body banRequest
	if !bind(c, &body) {
		return
	}
	body.Reason = strings.TrimSpace(body.Reason)
	if body.Reason == "" {
		fail(c, http.StatusBadRequest, "A reason is required to suspend an account")
		return
	}
	if len(body.Reason) > 300 {
		fail(c, http.StatusBadRequest, "reason is too long")
		return
	}
	body.Expires = strings.TrimSpace(body.Expires)
	if body.Expires != "" {
		if !isISODate(body.Expires) {
			fail(c, http.StatusBadRequest, "expires must be yyyy-mm-dd")
			return
		}
		if body.Expires < today() {
			fail(c, http.StatusBadRequest, "expires cannot be in the past")
			return
		}
	}
	target.Banned = true
	target.BanReason = body.Reason
	target.BanExpires = body.Expires
	target.BannedAt = now()
	target.TokenVersion++
	if writeFailed(c, s.db(c).SaveUser(target)) {
		return
	}
	if writeFailed(c, s.db(c).DeleteRefreshTokensForUser(target.ID)) {
		return
	}
	s.audit(c, "team.ban", target.ID,
		"Suspended "+target.Name+" ("+target.Role+"): "+body.Reason, body.Reason)
	target.Password = ""
	target.StudentIDs = nil
	sendJSON(c, target)
}

func (s *Server) unbanTeamTeacher(c *gin.Context) {
	target, msg := s.teamMember(c, c.Param("id"))
	if msg != "" {
		fail(c, http.StatusNotFound, msg)
		return
	}
	if target.Role == domain.RoleSchoolAdmin && !s.isWorkspaceOwner(c) {
		fail(c, http.StatusForbidden, "Only the owner can lift the co-admin's suspension")
		return
	}
	target.Banned = false
	target.BanReason = ""
	target.BanExpires = ""
	target.BannedAt = ""
	if writeFailed(c, s.db(c).SaveUser(target)) {
		return
	}
	s.audit(c, "team.unban", target.ID, "Lifted the suspension on "+target.Name, "")
	target.Password = ""
	target.StudentIDs = nil
	sendJSON(c, target)
}

// appointCoAdmin promotes one teacher to the single co-admin seat. Only the
// owner may do this, and only when no co-admin exists.
func (s *Server) appointCoAdmin(c *gin.Context) {
	if !s.isWorkspaceOwner(c) {
		fail(c, http.StatusForbidden, "Only the workspace owner can appoint a co-admin")
		return
	}
	target, msg := s.teamMember(c, c.Param("id"))
	if msg != "" {
		fail(c, http.StatusNotFound, msg)
		return
	}
	if target.Role != domain.RoleTeacher {
		fail(c, http.StatusConflict, "This account is already a co-admin")
		return
	}
	if s.coAdminExists(c) {
		fail(c, http.StatusConflict,
			"This workspace already has a co-admin. Remove them first.")
		return
	}
	target.Role = domain.RoleSchoolAdmin
	if writeFailed(c, s.db(c).SaveUser(target)) {
		return
	}
	s.audit(c, "team.co_admin", target.ID, "Appointed "+target.Name+" as co-admin", "")
	target.Password = ""
	target.StudentIDs = nil
	sendJSON(c, target)
}

// removeCoAdmin demotes the co-admin back to teacher. The owner may do this;
// the co-admin may also step down. The owner can never be demoted.
func (s *Server) removeCoAdmin(c *gin.Context) {
	target, msg := s.teamMember(c, c.Param("id"))
	if msg != "" {
		fail(c, http.StatusNotFound, msg)
		return
	}
	if target.Role != domain.RoleSchoolAdmin {
		fail(c, http.StatusBadRequest, "That account is not the co-admin")
		return
	}
	if !s.isWorkspaceOwner(c) && target.ID != currentUser(c).ID {
		fail(c, http.StatusForbidden, "Only the owner can remove the co-admin")
		return
	}
	target.Role = domain.RoleTeacher
	if writeFailed(c, s.db(c).SaveUser(target)) {
		return
	}
	s.audit(c, "team.co_admin_removed", target.ID,
		"Removed "+target.Name+" as co-admin", "")
	target.Password = ""
	target.StudentIDs = nil
	sendJSON(c, target)
}

// transferTeamOwnership hands the workspace to one teammate. Only the current
// owner may do it; the new owner becomes a schoolAdmin and the old owner drops
// back to teacher, so the workspace keeps exactly one owner. If a co-admin
// exists they stay the co-admin (they are not the owner).
func (s *Server) transferTeamOwnership(c *gin.Context) {
	if !s.isWorkspaceOwner(c) {
		fail(c, http.StatusForbidden, "Only the workspace owner can hand it over")
		return
	}
	target, msg := s.teamMember(c, c.Param("id"))
	if msg != "" {
		fail(c, http.StatusNotFound, msg)
		return
	}
	if target.BanActive(today()) {
		fail(c, http.StatusConflict,
			"Lift that teacher's suspension before handing over the workspace")
		return
	}
	actor := currentUser(c)
	school := s.db(c).School()

	moved := target
	moved.Role = domain.RoleSchoolAdmin
	if writeFailed(c, s.db(c).SaveUser(moved)) {
		return
	}
	former := actor
	former.Role = domain.RoleTeacher
	if writeFailed(c, s.db(c).SaveUser(former)) {
		return
	}
	school.OwnerUserID = moved.ID
	if writeFailed(c, s.db(c).SaveSchool(school)) {
		return
	}
	s.audit(c, "team.owner", moved.ID,
		"Handed the workspace from "+former.Name+" to "+moved.Name, "")
	moved.Password = ""
	moved.StudentIDs = nil
	sendJSON(c, moved)
}
