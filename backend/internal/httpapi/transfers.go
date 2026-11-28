package httpapi

import (
	"net/http"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
	"solvanta/backend/internal/store"
)

// Transfer of an independent teacher's workspace into a school (Phase 3). When
// the teacher's school joins SOLVANTA, a super admin moves the workspace's
// classes, students, assessments and scores into the school's tenant, turns the
// teacher into a normal teacher there, and archives the workspace read-only.
//
// Ids are kept where free in the destination and remapped otherwise, with the
// old→new map returned so an offline client replaying old ids still lands
// correctly. Every transfer is audited in both tenants.
//
// Scope note: the gradebook graph (classes → students → assessments →
// submissions) and the teacher account are moved. Marking drafts, marking
// schemes and scan images are reported in the preview but left in the archived
// (read-only) workspace, which is never deleted, so they stay accessible.

type transferRequest struct {
	SourceSchoolID string `json:"sourceSchoolId"`
	// ClassDecisions maps a source class id to "merge" (into an existing class
	// with the same id in the destination) or "new" (create a fresh class).
	// A clashing class with no decision defaults to "new".
	ClassDecisions map[string]string `json:"classDecisions"`
}

type transferConflict struct {
	Kind   string `json:"kind"` // classNameClash | duplicateAdmission | emailClash
	ID     string `json:"id"`
	Detail string `json:"detail"`
}

type transferCounts struct {
	Classes        int `json:"classes"`
	Students       int `json:"students"`
	Assessments    int `json:"assessments"`
	Scores         int `json:"scores"`
	Teachers       int `json:"teachers"`
	MarkingDrafts  int `json:"markingDrafts"`
	MarkingSchemes int `json:"markingSchemes"`
	ScanImages     int `json:"scanImages"`
}

// teachingAccounts lists every account a workspace transfer must move: the
// owner, the one co-admin and the teachers, owner first then by name.
func teachingAccounts(src store.Store) []domain.User {
	owner := src.School().OwnerUserID
	var out []domain.User
	for _, u := range src.Users() {
		switch u.Role {
		case domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher:
			out = append(out, u)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if (out[i].ID == owner) != (out[j].ID == owner) {
			return out[i].ID == owner
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

// emailTaken reports whether email already belongs to another tenant or to an
// account in the destination. The source workspace's own directory entry is
// not a clash: it is the one being moved.
func emailTaken(s *Server, dst store.Store, email, srcID, dstID string) bool {
	if email == "" {
		return false
	}
	if _, found := dst.UserByEmail(email); found {
		return true
	}
	home, found := s.tenants.SchoolForEmail(email)
	return found && home != srcID && home != dstID
}

// transferSource validates the request and returns the source (independent) and
// destination (school) stores. It writes the error and returns ok=false.
func (s *Server) transferSource(c *gin.Context) (src store.Store, dst store.Store, srcID, dstID string, ok bool) {
	dstID, dst, found := s.schoolInPath(c)
	if !found {
		return nil, nil, "", "", false
	}
	var body transferRequest
	if !bind(c, &body) {
		return nil, nil, "", "", false
	}
	c.Set(ctxTransferBodyKey, body)
	if body.SourceSchoolID == "" || body.SourceSchoolID == dstID {
		fail(c, http.StatusBadRequest, "a different source workspace is required")
		return nil, nil, "", "", false
	}
	src, err := s.tenants.For(body.SourceSchoolID)
	if err != nil {
		fail(c, http.StatusNotFound, "Source workspace not found")
		return nil, nil, "", "", false
	}
	if !src.School().IsIndependent() {
		fail(c, http.StatusBadRequest, "only an independent workspace can be transferred")
		return nil, nil, "", "", false
	}
	if dst.School().IsIndependent() {
		fail(c, http.StatusBadRequest, "the destination must be a school, not a workspace")
		return nil, nil, "", "", false
	}
	return src, dst, body.SourceSchoolID, dstID, true
}

const ctxTransferBodyKey = "solvanta.transferBody"

func transferBody(c *gin.Context) transferRequest {
	v, _ := c.Get(ctxTransferBodyKey)
	b, _ := v.(transferRequest)
	return b
}

// countsAndConflicts tallies what would move and the conflicts the super admin
// must resolve. Shared by preview and execute (execute re-checks).
func (s *Server) countsAndConflicts(src, dst store.Store, srcID, dstID string) (transferCounts, []transferConflict) {
	var counts transferCounts
	var conflicts []transferConflict

	targetClasses := map[string]bool{}
	for _, c := range dst.Classes() {
		targetClasses[c.ID] = true
	}
	sourceClasses := map[string]bool{}
	for _, sc := range src.Classes() {
		sourceClasses[sc.ID] = true
		counts.Classes++
		if targetClasses[sc.ID] {
			conflicts = append(conflicts, transferConflict{
				Kind: "classNameClash", ID: sc.ID,
				Detail: "a class " + sc.ID + " already exists in the school"})
		}
	}

	targetAdmissions := map[string]string{}
	for _, st := range dst.Students() {
		if st.AdmissionNo != "" {
			targetAdmissions[st.AdmissionNo] = st.ID
		}
	}
	for _, st := range src.Students() {
		counts.Students++
		if st.AdmissionNo != "" {
			if other, dup := targetAdmissions[st.AdmissionNo]; dup {
				conflicts = append(conflicts, transferConflict{
					Kind: "duplicateAdmission", ID: st.AdmissionNo,
					Detail: st.FullName() + " shares admission no. " + st.AdmissionNo + " with " + other})
			}
		}
	}

	// Each teacher either moves (keeping their class) or is skipped on an email
	// clash. A dangling class reference cannot be carried over, so it is
	// reported instead of silently dropped.
	seenUnassignable := map[string]bool{}
	for _, t := range teachingAccounts(src) {
		counts.Teachers++
		if emailTaken(s, dst, t.Email, srcID, dstID) {
			conflicts = append(conflicts, transferConflict{
				Kind: "emailClash", ID: t.Email,
				Detail: t.Name + " (" + t.Email + ") already has an account; this teacher will be skipped"})
		}
		addUnassignable := func(classID string) {
			if classID == "" || sourceClasses[classID] || seenUnassignable[t.ID+"/"+classID] {
				return
			}
			seenUnassignable[t.ID+"/"+classID] = true
			conflicts = append(conflicts, transferConflict{
				Kind: "unassignableClass", ID: classID,
				Detail: t.Name + " is assigned to class " + classID + ", which does not exist in the workspace"})
		}
		addUnassignable(t.ClassID)
		for _, a := range src.StaffAssignments() {
			if a.UserID == t.ID {
				addUnassignable(a.ClassID)
			}
		}
	}

	counts.Assessments = len(src.Assessments())
	subs := src.Submissions()
	counts.Scores = len(subs)
	counts.MarkingSchemes = len(src.MarkingSchemes())
	for _, sub := range subs {
		counts.MarkingDrafts += len(src.MarkingDraftsForSubmission(sub.ID))
		counts.ScanImages += len(src.ScanPages(sub.ID))
	}
	return counts, conflicts
}

// transferPreview is the dry-run: what would move and any conflicts, writing
// nothing. POST /api/schools/:id/transfers/preview (super admin).
func (s *Server) transferPreview(c *gin.Context) {
	src, dst, srcID, dstID, ok := s.transferSource(c)
	if !ok {
		return
	}
	owner := src.School().OwnerUserID
	ownerUser, _ := src.UserByID(owner)
	counts, conflicts := s.countsAndConflicts(src, dst, srcID, dstID)
	teachers := []gin.H{}
	for _, u := range teachingAccounts(src) {
		teachers = append(teachers, gin.H{
			"id": u.ID, "name": u.Name, "email": u.Email,
			"classId": u.ClassID, "role": u.Role,
		})
	}
	sendJSON(c, gin.H{
		"sourceSchoolId": srcID,
		"targetSchoolId": dstID,
		"teacher": gin.H{
			"id": ownerUser.ID, "name": ownerUser.Name, "email": ownerUser.Email,
		},
		"teachers":  teachers,
		"counts":    counts,
		"conflicts": conflicts,
	})
}

// transferExecute moves the workspace into the school and archives it.
// POST /api/schools/:id/transfers (super admin).
func (s *Server) transferExecute(c *gin.Context) {
	src, dst, srcID, dstID, ok := s.transferSource(c)
	if !ok {
		return
	}
	body := transferBody(c)
	srcSchool := src.School()
	if srcSchool.Archived {
		fail(c, http.StatusConflict, "This workspace has already been transferred")
		return
	}
	owner, _ := src.UserByID(srcSchool.OwnerUserID)

	idMap := map[string]string{} // old id → new id, every entity
	remapped := func(prefix, id string, taken func(string) bool) string {
		if !taken(id) {
			idMap[id] = id
			return id
		}
		n := newID(prefix)
		idMap[id] = n
		return n
	}

	// 1. Classes (honouring merge/new decisions).
	classMap := map[string]string{}
	for _, sc := range src.Classes() {
		_, clash := dst.ClassByID(sc.ID)
		decision := body.ClassDecisions[sc.ID]
		if clash && decision == "merge" {
			classMap[sc.ID] = sc.ID // fold into the existing class
			idMap[sc.ID] = sc.ID
			continue
		}
		newCID := remapped("CLS", sc.ID, func(id string) bool { _, ex := dst.ClassByID(id); return ex })
		classMap[sc.ID] = newCID
		nc := sc
		nc.ID = newCID
		if writeFailed(c, dst.SaveClass(nc)) {
			return
		}
	}

	// 2. Teaching accounts: the owner, the co-admin and every teacher. Each
	// becomes a normal teacher in the school, keeps their main class, and gets
	// an id remap when the destination already uses theirs. A destination email
	// clash marks only that account as skipped — it never fails the whole move.
	userMap := map[string]string{}
	movedTeachers := []gin.H{}
	skipped := []gin.H{}
	for _, t := range teachingAccounts(src) {
		if emailTaken(s, dst, t.Email, srcID, dstID) {
			skipped = append(skipped, gin.H{
				"id": t.ID, "name": t.Name, "email": t.Email,
				"reason": "an account with this email already exists in the school",
			})
			continue
		}
		newUID := t.ID
		if _, ex := dst.UserByID(newUID); ex {
			newUID = newID("USR")
		}
		moved := t
		moved.ID = newUID
		moved.Role = domain.RoleTeacher
		moved.SchoolID = dstID
		moved.ClassID = ""
		if mapped, okc := classMap[t.ClassID]; okc {
			moved.ClassID = mapped
		}
		if moved.Email != "" {
			if err := s.tenants.ReassignEmail(moved.Email, srcID, dstID, newUID); err != nil {
				skipped = append(skipped, gin.H{
					"id": t.ID, "name": t.Name, "email": t.Email,
					"reason": "the email directory could not be moved",
				})
				continue
			}
		}
		if writeFailed(c, dst.SaveUser(moved)) {
			return
		}
		userMap[t.ID] = newUID
		idMap[t.ID] = newUID
		movedTeachers = append(movedTeachers, gin.H{
			"id": newUID, "name": moved.Name, "email": moved.Email,
			"classId": moved.ClassID,
		})
	}

	// 3. Staff allocations follow their teacher and class, so a moved teacher
	// keeps the classes and subjects they taught. An academic year that does
	// not exist in the destination is cleared rather than left dangling.
	for _, a := range src.StaffAssignments() {
		newUID, moved := userMap[a.UserID]
		if !moved {
			continue
		}
		newCID, okc := classMap[a.ClassID]
		if !okc {
			continue
		}
		newAID := a.ID
		if _, ex := dst.StaffAssignmentByID(newAID); ex {
			newAID = newID("SAS")
		}
		na := a
		na.ID = newAID
		na.UserID = newUID
		na.ClassID = newCID
		if na.AcademicYearID != "" {
			if _, ok := dst.AcademicYearByID(na.AcademicYearID); !ok {
				na.AcademicYearID = ""
			}
		}
		if writeFailed(c, dst.SaveStaffAssignment(na)) {
			return
		}
		idMap[a.ID] = newAID
	}

	// 4. Students.
	studentMap := map[string]string{}
	for _, ss := range src.Students() {
		newSID := remapped("STU", ss.ID, func(id string) bool { _, ex := dst.StudentByID(id); return ex })
		studentMap[ss.ID] = newSID
		ns := ss
		ns.ID = newSID
		ns.SchoolID = dstID
		if mapped, okc := classMap[ss.ClassID]; okc {
			ns.ClassID = mapped
		}
		// Independent workspaces have no parent accounts to carry over.
		ns.ParentUserID = ""
		if writeFailed(c, dst.SaveStudent(ns)) {
			return
		}
	}

	// 5. Assessments.
	assessmentMap := map[string]string{}
	for _, sa := range src.Assessments() {
		newAID := remapped("ASSMT", sa.ID, func(id string) bool { _, ex := dst.AssessmentByID(id); return ex })
		assessmentMap[sa.ID] = newAID
		na := sa
		na.ID = newAID
		if mapped, okc := classMap[sa.ClassID]; okc {
			na.ClassID = mapped
		}
		// Point the author at the moved account. When the author was skipped (or
		// cannot be found), clear the id rather than risk matching a different
		// destination user with the same id; the name fallback still applies.
		if na.CreatedByID != "" {
			if mapped, okc := idMap[na.CreatedByID]; okc {
				na.CreatedByID = mapped
			} else if _, inSource := src.UserByID(na.CreatedByID); inSource {
				na.CreatedByID = ""
			}
		}
		if writeFailed(c, dst.SaveAssessment(na)) {
			return
		}
	}

	// 6. Submissions (scores).
	for _, sub := range src.Submissions() {
		ns := sub
		ns.ID = idMap[sub.ID] // usually fresh; keep map complete
		if ns.ID == "" {
			ns.ID = newID("SUB")
			idMap[sub.ID] = ns.ID
		}
		if mapped, oka := assessmentMap[sub.AssessmentID]; oka {
			ns.AssessmentID = mapped
		}
		if mapped, oks := studentMap[sub.StudentID]; oks {
			ns.StudentID = mapped
		}
		if mapped, okc := classMap[sub.ClassID]; okc {
			ns.ClassID = mapped
		}
		if writeFailed(c, dst.SaveSubmission(ns)) {
			return
		}
	}

	// 7. Archive the workspace read-only and stop its personal subscription.
	// The teacher now uses the school's plan and the school's credit wallet.
	srcSchool.Archived = true
	if writeFailed(c, src.SaveSchool(srcSchool)) {
		return
	}
	_ = s.tenants.SetSuspended(srcID, true)
	if err := s.billing.CancelSubscription(srcID, currentUser(c).ID,
		"Your workspace was transferred into a school, so the school's plan now covers your marking."); err != nil {
		// The transfer itself has succeeded; a billing failure is recorded but
		// must not roll back the move. The operator can cancel it manually.
		src.AddAudit(domain.AuditEntry{ID: newID("AUD"), Action: "workspace.transfer.billing",
			Actor: currentUser(c).Name, Target: srcID,
			Detail: "Could not cancel the personal subscription: " + err.Error(), Timestamp: now()})
	}

	// 8. Audit in both tenants.
	detail := "Transferred workspace " + srcID + " into school " + dstID +
		" (" + itoa(len(src.Students())) + " students, " +
		itoa(len(movedTeachers)) + " teachers, " + itoa(len(skipped)) + " skipped)"
	src.AddAudit(domain.AuditEntry{ID: newID("AUD"), Action: "workspace.transfer.out",
		Actor: currentUser(c).Name, Target: srcID, Detail: detail, Timestamp: now()})
	dst.AddAudit(domain.AuditEntry{ID: newID("AUD"), Action: "workspace.transfer.in",
		Actor: currentUser(c).Name, Target: dstID, Detail: detail, Timestamp: now()})

	sendJSON(c, gin.H{
		"sourceSchoolId": srcID,
		"targetSchoolId": dstID,
		"teacherUserId":  userMap[owner.ID],
		"teacherUserIds": userMap,
		"teachers":       movedTeachers,
		"skipped":        skipped,
		"idMap":          idMap,
		"archived":       true,
	})
}
