package httpapi

import (
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/email"
)

// Self-service password reset. forgotPassword emails a short-lived reset token;
// resetPassword exchanges it (plus a new password) for a changed password. The
// token is one-time (revoked after use) and only /auth/password/reset accepts
// it. forgotPassword always answers the same way so it never reveals whether an
// email is registered — including when it refuses because no mail service is
// configured (see the guard below), which happens before any account lookup.

func (s *Server) forgotPassword(c *gin.Context) {
	var body struct {
		Email string `json:"email"`
	}
	if !bind(c, &body) {
		return
	}
	// With no mail service the only way to hand over a code is to write it to
	// the process log, which would leave a live credential in plaintext. That
	// is acceptable only when the app has explicitly said it is a development
	// environment (ENV=development) — never merely because SMTP happens to be
	// unconfigured, since an unconfigured production looks exactly the same.
	// The refusal runs before the account lookup and is identical for every
	// address, so it reveals nothing about which emails are registered.
	if s.email.Name() == "log" && !email.DevLogging() {
		fail(c, http.StatusServiceUnavailable,
			"Password reset is unavailable: this server has no email service configured. Ask your administrator to set up email before requesting a reset code.")
		return
	}
	addr := strings.ToLower(strings.TrimSpace(body.Email))
	if u, home, ok := s.userByEmail(addr); ok && addr != "" {
		token := s.signReset(u)
		msg := "Hello " + u.Name + ",\n\n" +
			"We received a request to reset your SOLVANTA password. Open the app, " +
			"go to the reset screen, and paste this code:\n\n" + token + "\n\n" +
			"It expires in 30 minutes. If you didn't ask for this, ignore this email."
		if err := s.email.Send(c.Request.Context(), u.Email, "Reset your SOLVANTA password", msg); err != nil {
			log.Printf("password reset email to %s failed: %v", u.Email, err)
		}
		// Dev only: nothing was sent, so the code is recorded where a developer
		// can still read it. DevLogging() is checked again rather than trusting
		// the guard above, so this line stays dead unless both the log provider
		// and an explicit development environment are present.
		if s.email.Name() == "log" && email.DevLogging() {
			log.Printf("[dev] password reset code for %s: %s", u.Email, token)
		}
		c.Set(ctxStoreKey, home)
		s.audit(c, "auth.password.forgot", u.ID, "Password reset requested", "")
	}
	sendJSON(c, gin.H{"status": "ok"})
}

func (s *Server) selfResetPassword(c *gin.Context) {
	var body struct {
		Token       string `json:"token"`
		NewPassword string `json:"newPassword"`
	}
	if !bind(c, &body) {
		return
	}
	tc, ok := s.parseToken(strings.TrimSpace(body.Token))
	if !ok || !tc.Reset || s.isRevoked(tc.Jti) {
		fail(c, http.StatusBadRequest, "This reset link is invalid or has expired. Request a new one.")
		return
	}
	if msg := checkPasswordPolicy(body.NewPassword); msg != "" {
		fail(c, http.StatusBadRequest, "weak password: "+msg)
		return
	}
	home, err := s.tenants.For(tc.Sch)
	if err != nil {
		fail(c, http.StatusBadRequest, "This reset link is no longer valid.")
		return
	}
	u, ok := home.UserByID(tc.Sub)
	if !ok || tc.Ver != u.TokenVersion {
		fail(c, http.StatusBadRequest, "This reset link is no longer valid.")
		return
	}
	u.Password = hashPassword(body.NewPassword)
	u.TokenVersion++
	if writeFailed(c, home.SaveUser(u)) {
		return
	}
	// One-time use: the reset token can't be replayed.
	s.revoke(tc.Jti, time.Unix(tc.Exp, 0))
	c.Set(ctxStoreKey, home)
	s.audit(c, "auth.password.reset", u.ID, "Password reset", "")
	sendJSON(c, gin.H{"status": "ok"})
}
