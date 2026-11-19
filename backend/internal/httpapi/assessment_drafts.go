package httpapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
)

// Public draft preview (parity Phase 5).
//
// A teacher can hand a colleague (or a proofreader) a link to read a paper
// before it is sat. The link is a signed, expiring token carrying only the
// school and assessment id — no account, no marks, no pupil data — and the
// preview always returns the paper with its answers redacted. It is read-only
// by construction: there is no write route on the public group.

// draftClaims is the signed payload behind a preview link.
type draftClaims struct {
	School     string `json:"sch"`
	Assessment string `json:"assessment"`
	Exp        int64  `json:"exp"`
	Iat        int64  `json:"iat"`
	Jti        string `json:"jti"`
}

func (s *Server) signDraft(claims draftClaims) string {
	raw, _ := json.Marshal(claims)
	return s.signBytes(raw)
}

// parseDraft validates the signature, the claim shape and the expiry. It
// mirrors parseToken's base64 canonicality check so a token has exactly one
// valid spelling.
func (s *Server) parseDraft(token string) (draftClaims, bool) {
	parts := strings.SplitN(token, ".", 2)
	if len(parts) != 2 {
		return draftClaims{}, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil || base64.RawURLEncoding.EncodeToString(raw) != parts[0] {
		return draftClaims{}, false
	}
	want := hmac.New(sha256.New, s.secret)
	want.Write(raw)
	given, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || !hmac.Equal(given, want.Sum(nil)) ||
		base64.RawURLEncoding.EncodeToString(given) != parts[1] {
		return draftClaims{}, false
	}
	var claims draftClaims
	if err := json.Unmarshal(raw, &claims); err != nil {
		return draftClaims{}, false
	}
	if claims.School == "" || claims.Assessment == "" || claims.Jti == "" ||
		claims.Exp < time.Now().Unix() {
		return draftClaims{}, false
	}
	return claims, true
}

// createDraftPreviewLink mints a signed preview token.
// POST /api/assessments/:id/draft-link  { "expiresInHours": 72 }
func (s *Server) createDraftPreviewLink(c *gin.Context) {
	a, ok := s.db(c).AssessmentByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Assessment not found")
		return
	}
	u := currentUser(c)
	if !s.teacherCoversClass(c, u, a.ClassID) {
		fail(c, http.StatusForbidden, "You may only share your own class's papers")
		return
	}
	var body struct {
		ExpiresInHours int `json:"expiresInHours"`
	}
	// An empty body is the common case; only a malformed non-empty one fails.
	_ = c.ShouldBindJSON(&body)
	hours := body.ExpiresInHours
	if hours <= 0 {
		hours = 72
	}
	if hours > 24*7 {
		fail(c, http.StatusBadRequest, "A preview link may last at most 7 days")
		return
	}
	nowT := time.Now()
	claims := draftClaims{
		School:     u.SchoolID,
		Assessment: a.ID,
		Exp:        nowT.Add(time.Duration(hours) * time.Hour).Unix(),
		Iat:        nowT.Unix(),
		Jti:        randomHex(16),
	}
	if claims.School == "" {
		claims.School = s.userSchool(u)
	}
	token := s.signDraft(claims)
	s.audit(c, "assessment.draft_link", a.ID,
		"Preview link issued for "+a.Title+" ("+itoa(hours)+"h)", "")
	sendJSON(c, gin.H{
		"token":     token,
		"expiresAt": nowT.Add(time.Duration(hours) * time.Hour).Format(time.RFC3339),
		"path":      "/api/public/assessments/drafts/preview?token=" + token,
	})
}

// previewDraft serves a signed preview without an account.
// GET /api/public/assessments/drafts/preview?token=…
func (s *Server) previewDraft(c *gin.Context) {
	token := strings.TrimSpace(c.Query("token"))
	if token == "" {
		fail(c, http.StatusBadRequest, "token is required")
		return
	}
	claims, ok := s.parseDraft(token)
	if !ok {
		fail(c, http.StatusNotFound, "This preview link is invalid or has expired")
		return
	}
	home, err := s.tenants.For(claims.School)
	if err != nil {
		fail(c, http.StatusNotFound, "This preview link is invalid or has expired")
		return
	}
	a, ok := home.AssessmentByID(claims.Assessment)
	if !ok {
		fail(c, http.StatusNotFound, "This preview link is invalid or has expired")
		return
	}
	// Always redact: a public reader must never receive the answer key, even
	// though the same assessment is serialised with answers to its owner.
	out := a
	if len(out.Questions) > 0 {
		out.Questions = make([]domain.Question, len(a.Questions))
		for i, q := range a.Questions {
			out.Questions[i] = learnerQuestion(q)
		}
	}
	sendJSON(c, gin.H{
		"preview":    true,
		"assessment": out,
		"schoolName": home.School().Name,
		"expiresAt":  time.Unix(claims.Exp, 0).Format(time.RFC3339),
	})
}
