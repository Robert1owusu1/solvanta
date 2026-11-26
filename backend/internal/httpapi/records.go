package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
)

// Collections the server stores for the client without modelling them (see
// domain.Record): GET lists the kind as the caller may see it, PUT writes one
// row, DELETE removes one. Each kind declares who may write and how reads are
// scoped, using the studentId/classId fields of the client's own JSON.

type recordScope int

const (
	scopeSchool  recordScope = iota // everyone signed in
	scopeClass                      // staff, plus users who view the row's class
	scopeStudent                    // users who may see the row's student
	scopeOwner                      // only the user who wrote it
)

type recordKind struct {
	scope recordScope
	// roles that may write; empty means any signed-in user (still bound by
	// scope: a pupil can only write rows about themselves)
	writers []string
	// readable, when set, further limits which in-scope rows a user sees.
	readable func(u domain.User, r domain.Record) bool
	// check, when set, applies the kind's own write rules after the scope
	// checks. It may rewrite the stored JSON (server stamps) and returns
	// false after failing the request.
	check func(s *Server, c *gin.Context, u domain.User, prev *domain.Record, next *domain.Record) bool
}

var staffRoles = []string{domain.RoleSuperAdmin, domain.RoleSchoolAdmin,
	domain.RoleHeadteacher, domain.RoleTeacher, domain.RoleStaff}

var recordKinds = map[string]recordKind{
	domain.RecordLessons:               {scope: scopeSchool, writers: staffRoles},
	domain.RecordResources:             {scope: scopeClass, writers: append(slices.Clone(staffRoles), domain.RoleContentEditor)},
	domain.RecordSafetyCompletions:     {scope: scopeStudent},
	domain.RecordCorrections:           {scope: scopeStudent},
	domain.RecordTargets:               {scope: scopeOwner},
	domain.RecordScans:                 {scope: scopeStudent, writers: staffRoles},
	domain.RecordAssignmentSubmissions: {scope: scopeStudent, writers: staffRoles},
	// Owner-scoped: the reading and the teacher's confirmation of it belong to
	// the person who made them, on every device they sign in from, and to
	// nobody else. OwnerID is stamped here from the session (never taken from
	// the body) and checked again against the stored row before an overwrite,
	// so one teacher cannot read or amend another's confirmation.
	domain.RecordOcrJobs: {scope: scopeOwner, writers: staffRoles},
	// The same leaders who may promote a student one at a time.
	domain.RecordPromotions: {scope: scopeStudent, writers: []string{
		domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher}},
	// Teachers write their own class's; leaders approve. Families see a
	// report only once it is approved.
	domain.RecordTermReports: {scope: scopeStudent, writers: []string{
		domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher},
		readable: termReportReadable, check: checkTermReport},
	domain.RecordParentMeetings: {scope: scopeStudent, writers: staffRoles, check: checkParentMeeting},
	// Cover/substitution: school-scoped reads (the substitute, the class and
	// leadership all need it), and only leaders assign it.
	domain.RecordCoverAssignments: {scope: scopeSchool, writers: []string{
		domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher}},
	// Any signed-in user registers their own device push tokens.
	domain.RecordPushTokens: {scope: scopeOwner},
	// Rooms, bookings and exam seating. The registry is leadership-owned;
	// staff may reserve a room and build a seating plan. A seating plan names
	// pupils, so its reads are staff-only even though the record is
	// school-scoped (a parent must never receive the whole roster).
	domain.RecordRooms:        {scope: scopeSchool, writers: roomWriters, readable: staffOnly, check: checkRoom},
	domain.RecordRoomBookings: {scope: scopeSchool, writers: staffRoles, readable: staffOnly, check: checkRoomBooking},
	domain.RecordSeatingPlans: {scope: scopeSchool, writers: staffRoles, readable: staffOnly, check: checkSeatingPlan},
	// Events are a class (or school-wide, classId empty) collection; RSVPs are
	// pupil-scoped so a family sees only its own reply while staff see the
	// roll-up.
	domain.RecordEvents: {scope: scopeClass, writers: staffRoles, check: checkEvent},
	domain.RecordRsvps:  {scope: scopeStudent, check: checkRsvp},
}

// recordFields are the fields lifted out of a record's JSON.
type recordFields struct {
	ID        string `json:"id"`
	StudentID string `json:"studentId"`
	ClassID   string `json:"classId"`
}

func (s *Server) recordKindParam(c *gin.Context) (string, recordKind, bool) {
	kind := c.Param("kind")
	k, ok := recordKinds[kind]
	if !ok {
		fail(c, http.StatusNotFound, "Unknown collection")
		return "", k, false
	}
	return kind, k, true
}

// recordVisible applies the kind's read scope to one row.
func (s *Server) recordVisible(c *gin.Context, u domain.User, k recordKind, visible map[string]bool, r domain.Record) bool {
	switch k.scope {
	case scopeClass:
		return u.IsSchoolStaff() || u.Role == domain.RoleContentEditor ||
			r.ClassID == "" || s.viewsClass(c, u, r.ClassID)
	case scopeStudent:
		return visible == nil || visible[r.StudentID]
	case scopeOwner:
		return r.OwnerID == u.ID
	}
	return true
}

func (s *Server) listRecords(c *gin.Context) {
	kind, k, ok := s.recordKindParam(c)
	if !ok {
		return
	}
	u := currentUser(c)
	visible := s.visibleStudents(c, u)
	out := []json.RawMessage{}
	for _, r := range s.db(c).Records(kind) {
		if s.recordVisible(c, u, k, visible, r) && (k.readable == nil || k.readable(u, r)) {
			out = append(out, r.Data)
		}
	}
	sendJSON(c, out)
}

func roleIn(role string, roles []string) bool {
	for _, r := range roles {
		if r == role {
			return true
		}
	}
	return false
}

// canWriteRecord checks the writer roles and that the row stays inside what
// the caller may see, both as sent and as it was before.
func (s *Server) canWriteRecord(c *gin.Context, u domain.User, kind string, k recordKind, r domain.Record) bool {
	if len(k.writers) > 0 && !roleIn(u.Role, k.writers) {
		fail(c, http.StatusForbidden, "Your role cannot change this")
		return false
	}
	visible := s.visibleStudents(c, u)
	check := func(r domain.Record) bool {
		switch k.scope {
		case scopeStudent:
			if r.StudentID == "" || (visible != nil && !visible[r.StudentID]) {
				fail(c, http.StatusForbidden, "Not your student")
				return false
			}
		case scopeOwner:
			if r.OwnerID != u.ID {
				fail(c, http.StatusForbidden, "Not your record")
				return false
			}
		case scopeClass:
			if u.Role == domain.RoleTeacher && r.ClassID != "" && r.ClassID != u.ClassID {
				fail(c, http.StatusForbidden, "Not your class")
				return false
			}
		}
		return true
	}
	if !check(r) {
		return false
	}
	if prev, ok := s.db(c).RecordByID(kind, r.ID); ok && !check(prev) {
		return false
	}
	return true
}

func (s *Server) saveRecord(c *gin.Context) {
	kind, k, ok := s.recordKindParam(c)
	if !ok {
		return
	}
	// The report-card approval workflow is a school-only feature: an
	// independent workspace cannot write term reports or parent meetings.
	if kind == domain.RecordTermReports || kind == domain.RecordParentMeetings {
		if !domain.SchoolAllows(s.db(c).School().EffectiveKind(), domain.FeatReportApproval) {
			fail(c, http.StatusForbidden, "This workspace does not include this feature")
			return
		}
	}
	// Rooms and exam seating are school operations: an independent workspace
	// has no site registry, no invigilation and no examinations officer.
	if kind == domain.RecordRooms || kind == domain.RecordRoomBookings ||
		kind == domain.RecordSeatingPlans {
		if !domain.SchoolAllows(s.db(c).School().EffectiveKind(), domain.FeatRooms) {
			fail(c, http.StatusForbidden, "This workspace does not include rooms and seating")
			return
		}
	}
	if kind == domain.RecordEvents || kind == domain.RecordRsvps {
		if !domain.SchoolAllows(s.db(c).School().EffectiveKind(), domain.FeatEvents) {
			fail(c, http.StatusForbidden, "This workspace does not include events and RSVPs")
			return
		}
	}
	u := currentUser(c)
	raw, err := io.ReadAll(c.Request.Body)
	if err != nil {
		if isBodyTooLarge(err) {
			fail(c, http.StatusRequestEntityTooLarge, "Request body too large")
			return
		}
		fail(c, http.StatusBadRequest, "Could not read the request body")
		return
	}
	raw = bytes.TrimSpace(raw)
	var f recordFields
	if len(raw) == 0 || raw[0] != '{' || json.Unmarshal(raw, &f) != nil {
		fail(c, http.StatusBadRequest, "Body must be a JSON object")
		return
	}
	id := c.Param("id")
	// '#' is the page separator in submissionPageKey. A record whose own id
	// contained one ("ASUB-1#2") would share a photo key with page 2 of
	// another submission, letting its /image route read or replace that page.
	if strings.Contains(id, "#") {
		fail(c, http.StatusBadRequest, "id may not contain '#'")
		return
	}
	if f.ID != "" && f.ID != id {
		fail(c, http.StatusBadRequest, "id in the body does not match the URL")
		return
	}
	r := domain.Record{
		Kind: kind, ID: id, StudentID: f.StudentID, ClassID: f.ClassID,
		UpdatedAt: now(), Data: json.RawMessage(raw),
	}
	if k.scope == scopeOwner {
		r.OwnerID = u.ID
	}
	if !s.canWriteRecord(c, u, kind, k, r) {
		return
	}
	var prev *domain.Record
	if k.check != nil || kind == domain.RecordEvents {
		if p, ok := s.db(c).RecordByID(kind, id); ok {
			prev = &p
		}
	}
	if k.check != nil {
		if !k.check(s, c, u, prev, &r) {
			return
		}
	}
	if writeFailed(c, s.db(c).SaveRecord(r)) {
		return
	}
	// A new event that asks for replies reaches the families it is for; an
	// edit does not buzz every guardian again.
	if kind == domain.RecordEvents && prev == nil {
		s.notifyNewEvent(c, r)
	}
	s.audit(c, "record.save", kind+"/"+id, "Saved "+strings.ReplaceAll(kind, "_", " ")+" "+id, "")
	c.Data(http.StatusOK, "application/json", r.Data)
}

func (s *Server) deleteRecord(c *gin.Context) {
	kind, k, ok := s.recordKindParam(c)
	if !ok {
		return
	}
	u := currentUser(c)
	r, found := s.db(c).RecordByID(kind, c.Param("id"))
	if !found {
		// already gone: deleting is idempotent so a replayed outbox item
		// does not surface as an error
		sendJSON(c, gin.H{"deleted": c.Param("id")})
		return
	}
	if !s.canWriteRecord(c, u, kind, k, r) {
		return
	}
	if k.readable != nil && kind == domain.RecordTermReports && isApprovedReport(r) {
		fail(c, http.StatusConflict, "An approved report can't be deleted; reopen it first")
		return
	}
	// A room booking belongs to the member of staff who made it; only
	// leadership may cancel somebody else's.
	if kind == domain.RecordRoomBookings && !roleIn(u.Role, roomWriters) {
		if b, ok := decodeRecordBody[roomBookingBody](r.Data); ok &&
			b.BookedByID != "" && b.BookedByID != u.ID {
			fail(c, http.StatusForbidden, "This booking belongs to another member of staff")
			return
		}
	}
	if writeFailed(c, s.db(c).DeleteRecord(kind, r.ID)) {
		return
	}
	// Removing an event removes the replies that only made sense against it.
	if kind == domain.RecordEvents {
		for _, rsvpRec := range s.db(c).Records(domain.RecordRsvps) {
			if body, ok := decodeRecordBody[rsvpBody](rsvpRec.Data); ok &&
				body.EventID == r.ID {
				_ = s.db(c).DeleteRecord(domain.RecordRsvps, rsvpRec.ID)
			}
		}
	}
	s.audit(c, "record.delete", kind+"/"+r.ID, "Removed "+strings.ReplaceAll(kind, "_", " ")+" "+r.ID, "")
	sendJSON(c, gin.H{"deleted": r.ID})
}

// maxScanImage caps one scan photo. The app resizes captures to at most
// 2400×3200 at quality 90, which lands well under this.
const maxScanImage = 8 << 20

// scanImageTypes is the raster whitelist. SVG is deliberately absent: it can
// carry script, and the same bytes are served back to a browser from the
// school's origin. HEIC is accepted by its declared type because Go's sniffer
// does not recognise it, but it is never rendered as HTML.
var scanImageTypes = map[string]bool{
	"image/jpeg": true,
	"image/png":  true,
	"image/webp": true,
	"image/gif":  true,
	"image/heic": true,
	"image/heif": true,
}

// scanImageContentType validates an upload. The sniffed type wins when it is a
// raster image; otherwise a declared raster type is kept (HEIC), and markup
// such as SVG or HTML is refused even when the client labels it image/*.
func scanImageContentType(data []byte, declared string) (string, bool) {
	declared = strings.ToLower(strings.TrimSpace(strings.Split(declared, ";")[0]))
	if !scanImageTypes[declared] {
		return "", false
	}
	detected := strings.ToLower(strings.TrimSpace(strings.Split(http.DetectContentType(data), ";")[0]))
	if scanImageTypes[detected] {
		return detected, true
	}
	return declared, true
}

// scanImageKey namespaces the stored image. The processed page is the base
// image; the untouched capture is kept beside it under "#original" so a
// teacher can always compare the reading with what the camera actually saw.
func scanImageKey(id, variant string) string {
	if strings.EqualFold(strings.TrimSpace(variant), "original") {
		return id + "#original"
	}
	return id
}

// putScanImage stores the photo for a scan page that already has a record.
func (s *Server) putScanImage(c *gin.Context) {
	u := currentUser(c)
	k := recordKinds[domain.RecordScans]
	r, ok := s.db(c).RecordByID(domain.RecordScans, c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Scan not found")
		return
	}
	if !s.canWriteRecord(c, u, domain.RecordScans, k, r) {
		return
	}
	if !strings.HasPrefix(strings.ToLower(c.ContentType()), "image/") {
		fail(c, http.StatusUnsupportedMediaType, "Send the scan as an image")
		return
	}
	data, err := io.ReadAll(c.Request.Body)
	if err != nil {
		if isBodyTooLarge(err) {
			fail(c, http.StatusRequestEntityTooLarge, "Image too large")
			return
		}
		fail(c, http.StatusBadRequest, "Could not read the image")
		return
	}
	if len(data) == 0 {
		fail(c, http.StatusBadRequest, "Empty image")
		return
	}
	ct, ok := scanImageContentType(data, c.ContentType())
	if !ok {
		fail(c, http.StatusUnsupportedMediaType, "Only JPEG, PNG, WebP, GIF or HEIC images are accepted")
		return
	}
	key := scanImageKey(r.ID, c.Query("variant"))
	if writeFailed(c, s.objects.Put(c.Request.Context(), s.db(c).School().ID, key, ct, data)) {
		return
	}
	sendJSON(c, gin.H{"stored": key, "bytes": len(data)})
}

func (s *Server) getScanImage(c *gin.Context) {
	u := currentUser(c)
	r, ok := s.db(c).RecordByID(domain.RecordScans, c.Param("id"))
	if !ok || !s.recordVisible(c, u, recordKinds[domain.RecordScans], s.visibleStudents(c, u), r) {
		fail(c, http.StatusNotFound, "Scan not found")
		return
	}
	key := scanImageKey(r.ID, c.Query("variant"))
	ct, data, found, err := s.objects.Get(c.Request.Context(), s.db(c).School().ID, key)
	if err != nil {
		fail(c, http.StatusInternalServerError, "Could not read the image")
		return
	}
	if !found {
		fail(c, http.StatusNotFound, "No image uploaded for this scan")
		return
	}
	c.Header("Cache-Control", "private, max-age=86400")
	c.Data(http.StatusOK, ct, data)
}

// submissionPageKey namespaces one page's photo inside the shared scan_images
// store.
//
// An assignment submission carries any number of pages, so its photos cannot
// be keyed by the submission id alone — that would overwrite page 1 with page
// 2 on every upload. Both stores already key images by an arbitrary string and
// neither validates it against a record id, so "<submissionId>#<pageNumber>"
// namespaces the pages without a migration. The separator cannot collide with
// a generated id: submission ids are minted as "ASUB-<digits>" and page
// numbers are integers, so no legitimate id contains a '#'.
func submissionPageKey(id string, page int) string {
	return id + "#" + itoa(page)
}

// parseSubmissionPage reads and validates the page number from the URL.
func parseSubmissionPage(c *gin.Context) (int, bool) {
	n, err := strconv.Atoi(c.Param("page"))
	if err != nil || n < 1 || n > 999 {
		fail(c, http.StatusBadRequest, "Invalid page number")
		return 0, false
	}
	return n, true
}

// putSubmissionPageImage stores the photo for one page of a submission that
// already has a record. Mirrors putScanImage exactly — same size cap, same
// content-type rule, same write scope — so a submission's page can never be
// written by someone who could not write the submission itself.
func (s *Server) putSubmissionPageImage(c *gin.Context) {
	u := currentUser(c)
	kind := domain.RecordAssignmentSubmissions
	k := recordKinds[kind]
	r, ok := s.db(c).RecordByID(kind, c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Submission not found")
		return
	}
	page, okPage := parseSubmissionPage(c)
	if !okPage {
		return
	}
	if !s.canWriteRecord(c, u, kind, k, r) {
		return
	}
	if !strings.HasPrefix(strings.ToLower(c.ContentType()), "image/") {
		fail(c, http.StatusUnsupportedMediaType, "Send the page as an image")
		return
	}
	data, err := io.ReadAll(c.Request.Body)
	if err != nil {
		if isBodyTooLarge(err) {
			fail(c, http.StatusRequestEntityTooLarge, "Image too large")
			return
		}
		fail(c, http.StatusBadRequest, "Could not read the image")
		return
	}
	if len(data) == 0 {
		fail(c, http.StatusBadRequest, "Empty image")
		return
	}
	ct, ok := scanImageContentType(data, c.ContentType())
	if !ok {
		fail(c, http.StatusUnsupportedMediaType, "Only JPEG, PNG, WebP, GIF or HEIC images are accepted")
		return
	}
	// No explicit size check here: limitRequestBody already caps every PUT
	// ending in "/image" at maxScanImage and turns an overflow into 413.
	key := scanImageKey(submissionPageKey(r.ID, page), c.Query("variant"))
	if writeFailed(c, s.objects.Put(c.Request.Context(), s.db(c).School().ID, key, ct, data)) {
		return
	}
	sendJSON(c, gin.H{"stored": r.ID, "page": page, "bytes": len(data)})
}

func (s *Server) getSubmissionPageImage(c *gin.Context) {
	u := currentUser(c)
	kind := domain.RecordAssignmentSubmissions
	r, ok := s.db(c).RecordByID(kind, c.Param("id"))
	if !ok || !s.recordVisible(c, u, recordKinds[kind], s.visibleStudents(c, u), r) {
		fail(c, http.StatusNotFound, "Submission not found")
		return
	}
	page, okPage := parseSubmissionPage(c)
	if !okPage {
		return
	}
	ct, data, found, err := s.objects.Get(c.Request.Context(), s.db(c).School().ID,
		scanImageKey(submissionPageKey(r.ID, page), c.Query("variant")))
	if err != nil {
		fail(c, http.StatusInternalServerError, "Could not read the page image")
		return
	}
	if !found {
		fail(c, http.StatusNotFound, "No image uploaded for this page")
		return
	}
	c.Header("Cache-Control", "private, max-age=86400")
	c.Data(http.StatusOK, ct, data)
}
