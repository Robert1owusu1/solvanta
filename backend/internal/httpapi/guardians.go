package httpapi

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
)

// Guardians (parity Phase 1): the parent-facing link-request workflow and the
// school's guardian registry. A parent asks to be linked to a child; a leader
// approves or rejects. The parent's view never says whether a student id
// exists — `studentFound` is only serialised to leaders — so the endpoint
// cannot be used to enumerate the roster.

// guardianFor builds the registry view of one parent account. Links are the
// union of the account's StudentIDs and any pupil pointing back at it, so a
// half-migrated link still shows in one place.
func (s *Server) guardianFor(c *gin.Context, u domain.User) domain.Guardian {
	g := domain.Guardian{
		UserID: u.ID, Name: u.Name, Email: u.Email, Phone: u.Phone,
		StudentIDs: []string{}, Students: []domain.Student{},
	}
	seen := map[string]bool{}
	for _, id := range u.StudentIDs {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		g.StudentIDs = append(g.StudentIDs, id)
		if st, ok := s.db(c).StudentByID(id); ok {
			g.Students = append(g.Students, st)
		}
	}
	for _, st := range s.db(c).Students() {
		if st.ParentUserID != u.ID || seen[st.ID] {
			continue
		}
		seen[st.ID] = true
		g.StudentIDs = append(g.StudentIDs, st.ID)
		g.Students = append(g.Students, st)
	}
	return g
}

// listGuardians is the school's guardian registry (leaders only).
func (s *Server) listGuardians(c *gin.Context) {
	out := []domain.Guardian{}
	for _, u := range s.db(c).Users() {
		if u.Role != domain.RoleParent {
			continue
		}
		out = append(out, s.guardianFor(c, u))
	}
	sendJSON(c, out)
}

// myGuardian returns the signed-in parent's own links.
func (s *Server) myGuardian(c *gin.Context) {
	sendJSON(c, s.guardianFor(c, currentUser(c)))
}

type guardianBulkRow struct {
	Name       string   `json:"name"`
	Email      string   `json:"email"`
	Phone      string   `json:"phone"`
	Password   string   `json:"password"`
	StudentIDs []string `json:"studentIds"`
}

type guardianBulkRequest struct {
	Guardians []guardianBulkRow `json:"guardians"`
}

// linkStudent adds a child to a parent account and points the pupil back at
// the account when it has no parent yet.
func (s *Server) linkStudent(c *gin.Context, parent *domain.User, studentID string) error {
	for _, id := range parent.StudentIDs {
		if id == studentID {
			return nil
		}
	}
	parent.StudentIDs = append(parent.StudentIDs, studentID)
	if err := s.db(c).SaveUser(*parent); err != nil {
		return err
	}
	if st, ok := s.db(c).StudentByID(studentID); ok && st.ParentUserID == "" {
		st.ParentUserID = parent.ID
		if err := s.db(c).SaveStudent(st); err != nil {
			return err
		}
	}
	return nil
}

// bulkGuardians creates parent accounts, or links more children to an existing
// parent account. Re-running an import is therefore safe: it reports the rows
// it created and the rows it linked.
func (s *Server) bulkGuardians(c *gin.Context) {
	actor := currentUser(c)
	var body guardianBulkRequest
	if !bind(c, &body) {
		return
	}
	if len(body.Guardians) == 0 {
		fail(c, http.StatusBadRequest, "guardians is required")
		return
	}
	if len(body.Guardians) > maxBulkUsers {
		fail(c, http.StatusBadRequest, "at most 200 guardians per import")
		return
	}
	created := []domain.Guardian{}
	linked := []domain.Guardian{}
	errs := []bulkRowError{}
	for i, row := range body.Guardians {
		email := strings.ToLower(strings.TrimSpace(row.Email))
		studentIDs := make([]string, 0, len(row.StudentIDs))
		seen := map[string]bool{}
		bad := ""
		for _, id := range row.StudentIDs {
			id = strings.TrimSpace(id)
			if id == "" || seen[id] {
				continue
			}
			if _, ok := s.db(c).StudentByID(id); !ok {
				bad = "Unknown student " + id
				break
			}
			seen[id] = true
			studentIDs = append(studentIDs, id)
		}
		if bad != "" {
			errs = append(errs, bulkRowError{Index: i, Email: email, Error: bad})
			continue
		}
		if len(studentIDs) == 0 {
			errs = append(errs, bulkRowError{Index: i, Email: email, Error: "at least one student is required"})
			continue
		}

		// An existing parent keeps the account and gains the extra children.
		if existing, _, ok := s.userByEmail(email); ok {
			if existing.Role != domain.RoleParent {
				errs = append(errs, bulkRowError{Index: i, Email: email,
					Error: "That email already belongs to a non-parent account"})
				continue
			}
			if !actor.IsSuperAdmin() && existing.SchoolID != actor.SchoolID {
				errs = append(errs, bulkRowError{Index: i, Email: email, Error: "That account is in another school"})
				continue
			}
			for _, id := range studentIDs {
				if err := s.linkStudent(c, &existing, id); err != nil {
					errs = append(errs, bulkRowError{Index: i, Email: email,
						Error: "Could not save your changes. Please try again."})
					break
				}
			}
			s.audit(c, "guardian.link", existing.ID, "Linked children to "+existing.Name+" (bulk)", "")
			linked = append(linked, s.guardianFor(c, existing))
			continue
		}

		nu, err := s.provisionUser(c, actor, createUserRequest{
			Name: row.Name, Email: email, Phone: row.Phone, Password: row.Password,
			Role: domain.RoleParent, StudentIDs: studentIDs,
		})
		if err != nil {
			msg := err.Error()
			if pe, ok := err.(provisionError); ok {
				msg = pe.msg
			}
			errs = append(errs, bulkRowError{Index: i, Email: email, Error: msg})
			continue
		}
		for _, id := range studentIDs {
			if st, ok := s.db(c).StudentByID(id); ok && st.ParentUserID == "" {
				st.ParentUserID = nu.ID
				if err := s.db(c).SaveStudent(st); err != nil {
					errs = append(errs, bulkRowError{Index: i, Email: email,
						Error: "Could not save your changes. Please try again."})
					break
				}
			}
		}
		s.audit(c, "user.create", nu.ID, "Created parent account "+nu.Name+" (bulk)", "")
		created = append(created, s.guardianFor(c, nu))
	}
	sendJSON(c, gin.H{"created": created, "linked": linked, "errors": errs})
}

type guardianRequestInput struct {
	StudentID string `json:"studentId"`
	Relation  string `json:"relation"`
	Note      string `json:"note"`
}

// createGuardianLinkRequest records a parent's request. An unknown student id
// is accepted — rejecting it would tell the parent which ids exist — but is
// flagged so it cannot be approved.
func (s *Server) createGuardianLinkRequest(c *gin.Context) {
	u := currentUser(c)
	var body guardianRequestInput
	if !bind(c, &body) {
		return
	}
	body.StudentID = strings.TrimSpace(body.StudentID)
	body.Relation = strings.TrimSpace(body.Relation)
	body.Note = strings.TrimSpace(body.Note)
	if body.StudentID == "" {
		fail(c, http.StatusBadRequest, "studentId is required")
		return
	}
	if len(body.StudentID) > 100 {
		fail(c, http.StatusBadRequest, "studentId is too long")
		return
	}
	if len(body.Relation) > 60 {
		fail(c, http.StatusBadRequest, "relation is too long")
		return
	}
	if len(body.Note) > 500 {
		fail(c, http.StatusBadRequest, "note is too long")
		return
	}
	for _, r := range s.db(c).GuardianLinkRequests() {
		if r.ParentUserID == u.ID && r.StudentID == body.StudentID && r.Status == domain.GuardianRequestPending {
			fail(c, http.StatusConflict, "You already have a pending request for this student")
			return
		}
	}
	_, found := s.db(c).StudentByID(body.StudentID)
	req := domain.GuardianLinkRequest{
		ID:           newID("GLR"),
		ParentUserID: u.ID,
		StudentID:    body.StudentID,
		Relation:     body.Relation,
		Note:         body.Note,
		Status:       domain.GuardianRequestPending,
		StudentFound: found,
		CreatedAt:    now(),
	}
	if writeFailed(c, s.db(c).SaveGuardianLinkRequest(req)) {
		return
	}
	s.audit(c, "guardian.request", req.ID, "Requested a link to student "+req.StudentID, "")
	sendCreated(c, guardianRequestForParent(req))
}

// guardianRequestForParent hides the roster-existence flag from a parent.
func guardianRequestForParent(r domain.GuardianLinkRequest) domain.GuardianLinkRequest {
	r.StudentFound = false
	return r
}

// refreshGuardianRequest recomputes whether the student exists now, so a
// leader's list and the approval decision cannot rely on a stale snapshot.
func (s *Server) refreshGuardianRequest(c *gin.Context, r domain.GuardianLinkRequest) domain.GuardianLinkRequest {
	_, r.StudentFound = s.db(c).StudentByID(r.StudentID)
	return r
}

func (s *Server) listGuardianLinkRequests(c *gin.Context) {
	status := strings.TrimSpace(c.Query("status"))
	switch status {
	case "", domain.GuardianRequestPending, domain.GuardianRequestApproved, domain.GuardianRequestRejected:
	default:
		fail(c, http.StatusBadRequest, "status must be pending, approved or rejected")
		return
	}
	out := []domain.GuardianLinkRequest{}
	for _, r := range s.db(c).GuardianLinkRequests() {
		if status != "" && r.Status != status {
			continue
		}
		out = append(out, s.refreshGuardianRequest(c, r))
	}
	sendJSON(c, out)
}

func (s *Server) myGuardianLinkRequests(c *gin.Context) {
	u := currentUser(c)
	out := []domain.GuardianLinkRequest{}
	for _, r := range s.db(c).GuardianLinkRequests() {
		if r.ParentUserID == u.ID {
			out = append(out, guardianRequestForParent(r))
		}
	}
	sendJSON(c, out)
}

func (s *Server) decideGuardianLinkRequest(c *gin.Context, approve bool) {
	actor := currentUser(c)
	req, ok := s.db(c).GuardianLinkRequestByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Request not found")
		return
	}
	if req.Status != domain.GuardianRequestPending {
		fail(c, http.StatusConflict, "This request has already been decided")
		return
	}
	req = s.refreshGuardianRequest(c, req)
	if approve && !req.StudentFound {
		fail(c, http.StatusBadRequest, "That student is not on this school's roster, so the request cannot be approved")
		return
	}
	if approve {
		parent, ok := s.db(c).UserByID(req.ParentUserID)
		if !ok || parent.Role != domain.RoleParent {
			fail(c, http.StatusConflict, "The parent account no longer exists")
			return
		}
		if err := s.linkStudent(c, &parent, req.StudentID); err != nil {
			fail(c, http.StatusInternalServerError, "Could not save your changes. Please try again.")
			return
		}
		req.Status = domain.GuardianRequestApproved
	} else {
		req.Status = domain.GuardianRequestRejected
	}
	req.DecidedBy = actor.ID
	req.DecidedAt = now()
	if writeFailed(c, s.db(c).SaveGuardianLinkRequest(req)) {
		return
	}
	action := "guardian.reject"
	detail := "Rejected the link request for student " + req.StudentID
	if approve {
		action = "guardian.approve"
		detail = "Approved the link to student " + req.StudentID
	}
	s.audit(c, action, req.ID, detail, "")
	sendJSON(c, req)
}
