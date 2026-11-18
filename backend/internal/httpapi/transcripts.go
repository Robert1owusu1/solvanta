package httpapi

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
)

// Transcripts (parity Phase 3): generate, list, preview, revoke, batch by
// class and download as a ZIP, plus public verification.
//
// A transcript is an official document frozen at generation time. It can be
// revoked — which only changes its verification status — but never edited, so
// a transcript number a third party already checked keeps meaning one thing.
// The transcript id doubles as the public verification token, so it is minted
// from crypto/rand rather than the readable sequence ids used elsewhere.

// secureID mints an unguessable document id. A transcript number is a bearer
// token: anyone holding it can check the document, so it must not be derivable
// from another transcript's number or a clock.
func secureID(prefix string) string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand failing is not recoverable; fall back to the process
		// counter so a document is still produced, never silently blank.
		return newID(prefix)
	}
	return prefix + "-" + strings.ToUpper(hex.EncodeToString(b))
}

// transcriptScopeOK refuses a teacher a pupil outside their own class. Leaders
// and support staff see every transcript; a teacher's view stays classroom-
// shaped, matching every other per-student read.
func (s *Server) transcriptScopeOK(c *gin.Context, studentID string) bool {
	u := currentUser(c)
	if u.Role != domain.RoleTeacher {
		return true
	}
	st, ok := s.db(c).StudentByID(studentID)
	if !ok {
		fail(c, http.StatusNotFound, "Student not found")
		return false
	}
	if !s.teacherCoversClass(c, u, st.ClassID) {
		fail(c, http.StatusForbidden, "You may only view your own class's records")
		return false
	}
	return true
}

func (s *Server) listTranscripts(c *gin.Context) {
	u := currentUser(c)
	studentID := c.Query("studentId")
	status := c.Query("status")
	if studentID != "" && !s.transcriptScopeOK(c, studentID) {
		return
	}
	out := make([]domain.Transcript, 0)
	for _, t := range s.db(c).Transcripts() {
		if studentID != "" && t.StudentID != studentID {
			continue
		}
		if status != "" && t.Status != status {
			continue
		}
		if u.Role == domain.RoleTeacher {
			st, ok := s.db(c).StudentByID(t.StudentID)
			if !ok || !s.teacherCoversClass(c, u, st.ClassID) {
				continue
			}
		}
		out = append(out, t)
	}
	sendJSON(c, out)
}

type generateTranscriptBody struct {
	StudentID string `json:"studentId"`
}

func (s *Server) generateTranscript(c *gin.Context) {
	var body generateTranscriptBody
	if !bind(c, &body) {
		return
	}
	if strings.TrimSpace(body.StudentID) == "" {
		fail(c, http.StatusBadRequest, "Choose a student")
		return
	}
	st, found := s.db(c).StudentByID(body.StudentID)
	if !found {
		fail(c, http.StatusNotFound, "Student not found")
		return
	}
	u := currentUser(c)
	if !s.teacherCoversClass(c, u, st.ClassID) {
		fail(c, http.StatusForbidden, "You may only generate records for your own class")
		return
	}
	snap, ok := buildTranscriptSnapshot(s.db(c), st)
	if !ok {
		fail(c, http.StatusBadRequest, "This student has no graded work to put on a transcript")
		return
	}
	id := secureID("TRN")
	snap.TranscriptID = id
	saved, err := json.Marshal(snap)
	if err != nil {
		fail(c, http.StatusInternalServerError, "Could not prepare the transcript")
		return
	}
	t := domain.Transcript{
		ID: id, StudentID: st.ID, StudentName: st.FullName(), ClassID: st.ClassID,
		Year: snap.Year, Status: domain.TranscriptActive, Snapshot: saved,
		GeneratedBy: u.Name, GeneratedAt: now(),
	}
	if writeFailed(c, s.db(c).SaveTranscript(t)) {
		return
	}
	s.audit(c, "transcript.generate", t.ID, "Generated a transcript for "+st.FullName(), "")
	sendCreated(c, t)
}

func (s *Server) getTranscript(c *gin.Context) {
	t, ok := s.db(c).TranscriptByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Transcript not found")
		return
	}
	if !s.transcriptScopeOK(c, t.StudentID) {
		return
	}
	sendJSON(c, t)
}

func (s *Server) transcriptPDF(c *gin.Context) {
	t, ok := s.db(c).TranscriptByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Transcript not found")
		return
	}
	if !s.transcriptScopeOK(c, t.StudentID) {
		return
	}
	var snap domain.TranscriptSnapshot
	if err := json.Unmarshal(t.Snapshot, &snap); err != nil {
		fail(c, http.StatusInternalServerError, "This transcript's snapshot is unreadable")
		return
	}
	if snap.TranscriptID == "" {
		snap.TranscriptID = t.ID
	}
	pdf := renderTranscriptPDF(snap)
	c.Header("Content-Disposition",
		`attachment; filename="`+sanitizeFile(t.StudentName+" transcript")+`"`)
	c.Data(http.StatusOK, "application/pdf", pdf)
}

// transcriptPreview renders what a transcript would contain without saving one.
func (s *Server) transcriptPreview(c *gin.Context) {
	studentID := c.Query("studentId")
	if studentID == "" {
		fail(c, http.StatusBadRequest, "studentId is required")
		return
	}
	st, found := s.db(c).StudentByID(studentID)
	if !found {
		fail(c, http.StatusNotFound, "Student not found")
		return
	}
	if !s.teacherCoversClass(c, currentUser(c), st.ClassID) {
		fail(c, http.StatusForbidden, "You may only preview records for your own class")
		return
	}
	snap, ok := buildTranscriptSnapshot(s.db(c), st)
	if !ok {
		fail(c, http.StatusBadRequest, "This student has no graded work to put on a transcript")
		return
	}
	sendJSON(c, snap)
}

type revokeTranscriptBody struct {
	Reason string `json:"reason"`
}

func (s *Server) revokeTranscript(c *gin.Context) {
	var body revokeTranscriptBody
	if !bind(c, &body) {
		return
	}
	t, ok := s.db(c).TranscriptByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Transcript not found")
		return
	}
	if t.Status == domain.TranscriptRevoked {
		fail(c, http.StatusConflict, "This transcript is already revoked")
		return
	}
	t.Status = domain.TranscriptRevoked
	t.RevokedBy = currentUser(c).Name
	t.RevokedAt = now()
	t.Reason = strings.TrimSpace(body.Reason)
	if writeFailed(c, s.db(c).SaveTranscript(t)) {
		return
	}
	s.audit(c, "transcript.revoke", t.ID, "Revoked a transcript for "+t.StudentName, t.Reason)
	sendJSON(c, t)
}

type transcriptBatchBody struct {
	ClassID string `json:"classId"`
	Term    string `json:"term"`
}

// generateTranscriptBatch creates one transcript per pupil in a class and
// records the run so its ZIP can be downloaded later without re-deriving it.
func (s *Server) generateTranscriptBatch(c *gin.Context) {
	var body transcriptBatchBody
	if !bind(c, &body) {
		return
	}
	if strings.TrimSpace(body.ClassID) == "" {
		fail(c, http.StatusBadRequest, "Choose a class")
		return
	}
	var students []domain.Student
	for _, st := range s.db(c).Students() {
		if st.ClassID == body.ClassID {
			students = append(students, st)
		}
	}
	if len(students) == 0 {
		fail(c, http.StatusBadRequest, "That class has no students")
		return
	}
	ids := make([]string, 0, len(students))
	var skipped []string
	for _, st := range students {
		snap, ok := buildTranscriptSnapshot(s.db(c), st)
		if !ok {
			skipped = append(skipped, st.FullName())
			continue
		}
		id := secureID("TRN")
		snap.TranscriptID = id
		saved, err := json.Marshal(snap)
		if err != nil {
			skipped = append(skipped, st.FullName())
			continue
		}
		t := domain.Transcript{
			ID: id, StudentID: st.ID, StudentName: st.FullName(), ClassID: st.ClassID,
			Year: snap.Year, Status: domain.TranscriptActive, Snapshot: saved,
			GeneratedBy: currentUser(c).Name, GeneratedAt: now(),
		}
		if err := s.db(c).SaveTranscript(t); err != nil {
			skipped = append(skipped, st.FullName())
			continue
		}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		fail(c, http.StatusBadRequest, "No pupil in that class has graded work yet")
		return
	}
	b := domain.TranscriptBatch{
		ID: secureID("BATCH"), ClassID: body.ClassID, Term: body.Term,
		TranscriptIDs: ids, Count: len(ids), CreatedBy: currentUser(c).Name,
		CreatedAt: now(),
	}
	if writeFailed(c, s.db(c).SaveTranscriptBatch(b)) {
		return
	}
	s.audit(c, "transcript.batch", b.ID,
		"Generated "+itoa(len(ids))+" transcripts for "+body.ClassID, "")
	sendCreated(c, gin.H{"batch": b, "skipped": skipped})
}

func (s *Server) listTranscriptBatches(c *gin.Context) {
	sendJSON(c, s.db(c).TranscriptBatches())
}

// transcriptBatchZIP streams the PDFs of a batch's still-active transcripts.
// A revoked transcript is deliberately left out: revocation means stop
// distributing it, so a fresh archive must not silently re-issue it.
func (s *Server) transcriptBatchZIP(c *gin.Context) {
	b, ok := s.db(c).TranscriptBatchByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Batch not found")
		return
	}
	var entries []zipEntry
	for _, id := range b.TranscriptIDs {
		t, ok := s.db(c).TranscriptByID(id)
		if !ok || t.Status != domain.TranscriptActive {
			continue
		}
		var snap domain.TranscriptSnapshot
		if json.Unmarshal(t.Snapshot, &snap) != nil {
			continue
		}
		if snap.TranscriptID == "" {
			snap.TranscriptID = t.ID
		}
		entries = append(entries, zipEntry{
			name: t.StudentName + " transcript.pdf",
			data: renderTranscriptPDF(snap),
		})
	}
	if len(entries) == 0 {
		fail(c, http.StatusNotFound, "This batch has no active transcripts to download")
		return
	}
	zip := zipFiles(entries)
	c.Header("Content-Disposition",
		`attachment; filename="`+sanitizeFile("transcripts "+b.ClassID)+`"`)
	c.Data(http.StatusOK, "application/zip", zip)
}

// publicVerifyTranscript lets a third party check a transcript number without
// an account. It exposes only what a verification needs — the school, pupil,
// year and status — never the marks. Revoked transcripts answer 200 with
// valid:false so a verifier learns the document was withdrawn rather than
// mistaking a 404 for a typo.
func (s *Server) publicVerifyTranscript(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		fail(c, http.StatusBadRequest, "Transcript number is required")
		return
	}
	for _, schoolID := range s.tenants.Schools() {
		st, err := s.tenants.For(schoolID)
		if err != nil {
			continue
		}
		t, ok := st.TranscriptByID(id)
		if !ok {
			continue
		}
		var snap domain.TranscriptSnapshot
		_ = json.Unmarshal(t.Snapshot, &snap)
		body := gin.H{
			"valid":       t.Status == domain.TranscriptActive,
			"id":          t.ID,
			"status":      t.Status,
			"studentName": t.StudentName,
			"classId":     t.ClassID,
			"schoolName":  snap.SchoolName,
			"year":        t.Year,
			"generatedAt": t.GeneratedAt,
		}
		if t.Status == domain.TranscriptRevoked {
			body["revokedAt"] = t.RevokedAt
			body["message"] = "This transcript has been revoked by the school."
		} else {
			body["message"] = "This transcript is an active school record."
		}
		sendJSON(c, body)
		return
	}
	fail(c, http.StatusNotFound, "No transcript matches that number")
}

// publicVerifyRateLimit throttles verification by client address. The endpoint
// is unauthenticated, so it is the one door a stranger can knock on repeatedly.
func (s *Server) publicVerifyRateLimit() gin.HandlerFunc {
	rl := newRateLimiter(60, time.Minute)
	return func(c *gin.Context) {
		if !rl.allow(c.ClientIP()) {
			fail(c, http.StatusTooManyRequests, "Too many verification attempts. Try again in a minute.")
			c.Abort()
			return
		}
		c.Next()
	}
}
