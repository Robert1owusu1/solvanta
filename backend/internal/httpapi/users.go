package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
	"solvanta/backend/internal/store"
)

// listUsers returns the school's accounts (password hashes are never exposed).
func (s *Server) listUsers(c *gin.Context) {
	u := currentUser(c)
	var out []domain.User
	for _, x := range s.db(c).Users() {
		if x.Role == domain.RoleSuperAdmin && !u.IsSuperAdmin() {
			continue
		}
		if u.IsSuperAdmin() || x.SchoolID == "" || x.SchoolID == u.SchoolID {
			x.Password = ""
			out = append(out, x)
		}
	}
	sendJSON(c, out)
}

type createUserRequest struct {
	Name       string   `json:"name"`
	Email      string   `json:"email"`
	Phone      string   `json:"phone"`
	Password   string   `json:"password"`
	Role       string   `json:"role"`
	ClassID    string   `json:"classId"`
	SchoolID   string   `json:"schoolId"`
	StudentIDs []string `json:"studentIds"`
}

// provisionError carries the HTTP status a rejected account should produce,
// so a single-row create and a bulk import report the same reason.
type provisionError struct {
	status int
	msg    string
}

func (e provisionError) Error() string { return e.msg }

func rejectProvision(status int, msg string) error { return provisionError{status: status, msg: msg} }

// provisionUser validates and stores one account. Callers own the response
// and the audit entry, so a bulk import can report per-row failures instead of
// failing the whole batch.
func (s *Server) provisionUser(c *gin.Context, u domain.User, body createUserRequest) (domain.User, error) {
	body.Email = strings.ToLower(strings.TrimSpace(body.Email))
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" {
		return domain.User{}, rejectProvision(http.StatusBadRequest, "name is required")
	}
	if !validEmail(body.Email) {
		return domain.User{}, rejectProvision(http.StatusBadRequest, "invalid email address")
	}
	if msg := checkPasswordPolicy(body.Password); msg != "" {
		return domain.User{}, rejectProvision(http.StatusBadRequest, "weak password: "+msg)
	}
	if !validRole(body.Role) {
		return domain.User{}, rejectProvision(http.StatusBadRequest, "unknown role")
	}
	if body.Role == domain.RoleSuperAdmin && !u.IsSuperAdmin() {
		return domain.User{}, rejectProvision(http.StatusForbidden, "only the super admin can create super admins")
	}
	if _, _, exists := s.userByEmail(body.Email); exists {
		return domain.User{}, rejectProvision(http.StatusConflict, "A user with this email already exists")
	}
	schoolID := body.SchoolID
	if !u.IsSuperAdmin() {
		if u.SchoolID == "" {
			return domain.User{}, rejectProvision(http.StatusForbidden, "no school bound to this account")
		}
		schoolID = u.SchoolID
	}
	if body.Role == domain.RoleParent || body.Role == domain.RoleStudent {
		if len(body.StudentIDs) == 0 && body.ClassID == "" {
			return domain.User{}, rejectProvision(http.StatusBadRequest,
				"link the account to a student (studentIds) or class (classId)")
		}
	}
	// The account lives in its own school's store — for the super admin
	// that is the school named in the body, which must exist.
	target, err := s.tenants.For(schoolID)
	if err != nil {
		return domain.User{}, rejectProvision(http.StatusBadRequest, "unknown school")
	}
	if len(body.StudentIDs) > 0 {
		for _, id := range body.StudentIDs {
			if _, ok := target.StudentByID(id); !ok {
				return domain.User{}, rejectProvision(http.StatusBadRequest, "Unknown student "+id)
			}
		}
	}
	nu := domain.User{
		ID:         newID("USR"),
		Name:       body.Name,
		Email:      body.Email,
		Phone:      body.Phone,
		Password:   hashPassword(body.Password),
		Role:       body.Role,
		SchoolID:   schoolID,
		ClassID:    body.ClassID,
		StudentIDs: body.StudentIDs,
	}
	if err := target.SaveUser(nu); errors.Is(err, store.ErrEmailTaken) {
		return domain.User{}, rejectProvision(http.StatusConflict, "A user with this email already exists")
	} else if err != nil {
		return domain.User{}, rejectProvision(http.StatusInternalServerError,
			"Could not save your changes. Please try again.")
	}
	return nu, nil
}

// createUser provisions an account (doc §9) with a hashed password and
// validated inputs. Only superAdmins and schoolAdmins may create users.
func (s *Server) createUser(c *gin.Context) {
	u := currentUser(c)
	var body createUserRequest
	if !bind(c, &body) {
		return
	}
	nu, err := s.provisionUser(c, u, body)
	if err != nil {
		if pe, ok := err.(provisionError); ok {
			fail(c, pe.status, pe.msg)
		} else {
			fail(c, http.StatusInternalServerError, "Could not save your changes. Please try again.")
		}
		return
	}
	s.audit(c, "user.create", nu.ID, "Created "+nu.Role+" account "+nu.Name, "")
	nu.Password = ""
	sendCreated(c, nu)
}

type passwordChangeRequest struct {
	Current string `json:"current"`
	New     string `json:"new"`
}

// changePassword lets any authenticated user rotate their own password after
// verifying the current one (doc §9 security).
func (s *Server) changePassword(c *gin.Context) {
	var body passwordChangeRequest
	if !bind(c, &body) {
		return
	}
	targetID := c.Param("id")
	u := currentUser(c)
	if targetID != u.ID {
		fail(c, http.StatusForbidden, "You may only change your own password")
		return
	}
	if !verifyPassword(u.Password, body.Current) {
		fail(c, http.StatusUnauthorized, "Current password is incorrect")
		return
	}
	if msg := checkPasswordPolicy(body.New); msg != "" {
		fail(c, http.StatusBadRequest, "weak password: "+msg)
		return
	}
	if body.New == body.Current {
		fail(c, http.StatusBadRequest, "new password must differ from the current one")
		return
	}
	u.Password = hashPassword(body.New)
	u.TokenVersion++
	if writeFailed(c, s.db(c).SaveUser(u)) {
		return
	}
	s.audit(c, "user.password", u.ID, "Password changed", "")
	// revoke all outstanding sessions for this account
	if tc, ok := s.claimsFromRequest(c); ok {
		s.revoke(tc.Jti, tcExpiry(tc))
	}
	sendJSON(c, gin.H{"status": "password_changed"})
}

type passwordResetRequest struct {
	New string `json:"new"`
}

// resetPassword lets an administrator set a new password for an account in
// their school, for a user who has forgotten theirs. Every session the
// account holds is signed out.
func (s *Server) resetPassword(c *gin.Context) {
	u := currentUser(c)
	target, ok := s.db(c).UserByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "User not found")
		return
	}
	if !u.IsSuperAdmin() && (target.Role == domain.RoleSuperAdmin || target.SchoolID != u.SchoolID) {
		fail(c, http.StatusForbidden, "You may only reset passwords in your school")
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
	s.audit(c, "user.password_reset", target.ID, "Reset the password of "+target.Name, "")
	sendJSON(c, gin.H{"status": "password_reset"})
}

// maxBulkUsers caps one import so a malformed client cannot turn a single
// request into thousands of bcrypt hashes.
const maxBulkUsers = 200

type bulkUsersRequest struct {
	Users []createUserRequest `json:"users"`
}

type bulkRowError struct {
	Index int    `json:"index"`
	Email string `json:"email,omitempty"`
	Error string `json:"error"`
}

// bulkCreateUsers provisions staff in one request. Rows are independent:
// one bad address does not discard the accounts that were already valid, and
// every created account is audited individually. The response is always 200
// for a well-formed body, with per-row errors the client can show.
func (s *Server) bulkCreateUsers(c *gin.Context) {
	actor := currentUser(c)
	var body bulkUsersRequest
	if !bind(c, &body) {
		return
	}
	if len(body.Users) == 0 {
		fail(c, http.StatusBadRequest, "users is required")
		return
	}
	if len(body.Users) > maxBulkUsers {
		fail(c, http.StatusBadRequest, "at most 200 accounts per import")
		return
	}
	created := []domain.User{}
	errs := []bulkRowError{}
	for i, row := range body.Users {
		nu, err := s.provisionUser(c, actor, row)
		if err != nil {
			msg := err.Error()
			if pe, ok := err.(provisionError); ok {
				msg = pe.msg
			}
			errs = append(errs, bulkRowError{Index: i, Email: row.Email, Error: msg})
			continue
		}
		s.audit(c, "user.create", nu.ID, "Created "+nu.Role+" account "+nu.Name+" (bulk)", "")
		nu.Password = ""
		created = append(created, nu)
	}
	sendJSON(c, gin.H{"created": created, "errors": errs})
}

type banRequest struct {
	Reason  string `json:"reason"`
	Expires string `json:"expires"`
}

// banTarget reports whether the actor may act on this account at all. Nobody
// may ban a super admin or themselves; a headteacher may not ban a school
// administrator (that would be a privilege inversion).
func banTarget(actor, target domain.User) string {
	if target.ID == actor.ID {
		return "You cannot ban your own account"
	}
	if target.Role == domain.RoleSuperAdmin {
		return "A super admin account cannot be banned"
	}
	if actor.Role == domain.RoleHeadteacher && target.Role == domain.RoleSchoolAdmin {
		return "A headteacher cannot ban a school administrator"
	}
	if !actor.IsSuperAdmin() && (target.SchoolID == "" || target.SchoolID != actor.SchoolID) {
		return "You may only manage accounts in your school"
	}
	return ""
}

// banUser suspends an account. The ban is enforced at sign-in and on every
// authenticated request, so outstanding sessions stop working immediately.
func (s *Server) banUser(c *gin.Context) {
	actor := currentUser(c)
	target, ok := s.db(c).UserByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "User not found")
		return
	}
	if msg := banTarget(actor, target); msg != "" {
		fail(c, http.StatusForbidden, msg)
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
	s.audit(c, "user.ban", target.ID, "Suspended "+target.Name+" ("+target.Role+"): "+body.Reason, body.Reason)
	target.Password = ""
	target.StudentIDs = nil
	sendJSON(c, target)
}

func (s *Server) unbanUser(c *gin.Context) {
	actor := currentUser(c)
	target, ok := s.db(c).UserByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "User not found")
		return
	}
	if !actor.IsSuperAdmin() && (target.Role == domain.RoleSuperAdmin || target.SchoolID != actor.SchoolID) {
		fail(c, http.StatusForbidden, "You may only manage accounts in your school")
		return
	}
	if actor.Role == domain.RoleHeadteacher && target.Role == domain.RoleSchoolAdmin {
		fail(c, http.StatusForbidden, "A headteacher cannot manage a school administrator")
		return
	}
	target.Banned = false
	target.BanReason = ""
	target.BanExpires = ""
	target.BannedAt = ""
	if writeFailed(c, s.db(c).SaveUser(target)) {
		return
	}
	s.audit(c, "user.unban", target.ID, "Lifted the suspension on "+target.Name, "")
	target.Password = ""
	target.StudentIDs = nil
	sendJSON(c, target)
}

// listBannedUsers returns suspended accounts, including expired bans a leader
// may still want to clear from the register.
func (s *Server) listBannedUsers(c *gin.Context) {
	actor := currentUser(c)
	out := []domain.User{}
	for _, x := range s.db(c).Users() {
		if !x.Banned {
			continue
		}
		if x.Role == domain.RoleSuperAdmin && !actor.IsSuperAdmin() {
			continue
		}
		if !actor.IsSuperAdmin() && x.SchoolID != actor.SchoolID {
			continue
		}
		x.Password = ""
		x.StudentIDs = nil
		out = append(out, x)
	}
	sendJSON(c, out)
}
