// Package httpapi exposes the SOLVANTA REST API (Gin). Endpoint groups mirror
// the doc's feature sections; every response uses the same camelCase JSON
// contracts as the Flutter client.
package httpapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/ai"
	"solvanta/backend/internal/billing"
	"solvanta/backend/internal/domain"
	"solvanta/backend/internal/email"
	"solvanta/backend/internal/metrics"
	"solvanta/backend/internal/objects"
	"solvanta/backend/internal/ocr"
	"solvanta/backend/internal/payments"
	"solvanta/backend/internal/push"
	"solvanta/backend/internal/sms"
	"solvanta/backend/internal/store"
	"solvanta/backend/internal/webpush"
)

// tokenTTL is how long a bearer token stays valid.
const tokenTTL = 24 * time.Hour

// Server bundles the schools' stores, signer, and session blacklist.
type Server struct {
	// tenants holds one store per school. Handlers never see it: they get
	// the request's own school store from db(c).
	tenants store.Tenants
	cfg     Config
	secret  []byte

	// sms texts parents; smsJobs feeds the background sender.
	sms     sms.Sender
	smsJobs chan smsJob

	// email sends transactional mail (password resets).
	email email.Sender

	// push delivers remote notifications to registered devices.
	push push.Sender

	// webPush delivers VAPID notifications to browser endpoints. Nil when no
	// VAPID key is configured: the in-app feed still works.
	webPush *webpush.Client

	// ocrs routes a page to Mathpix, Cloud Vision, or the mock. It is built
	// once at startup from the environment: absent credentials are the normal
	// state today and must leave the server answering, not failing to boot.
	ocrs *ocr.Router

	// ai evaluates an answer against a marking scheme (Gemini first). It is
	// built from the environment once; without a key it reports not-ready and
	// AI marking is refused while the deterministic draft remains available.
	ai *ai.Engine

	// objects stores scan/page images outside the relational tables when a
	// directory is configured.
	objects objects.Store

	// platform holds the platform-wide billing data (mode switch, plans,
	// subscriptions, usage) that lives in `public`, shared by every tenant.
	platform store.Platform

	// payments collects plan upgrades. The mock provider is the default until
	// a real mobile-money gateway is wired in; the seam is already here.
	payments payments.Provider

	// billing is the Paystack-backed billing service: checkouts, wallets,
	// expert reviews, renewals and reconciliation.
	billing *billing.Service

	// metrics collects request counts/latency for the /metrics endpoint.
	metrics *metrics.Registry

	// webhookClient delivers outbound webhooks. Production uses a client that
	// refuses private/loopback destinations (SSRF); development keeps the
	// plain client so a local receiver still works.
	webhookClient *http.Client

	sessionsMu sync.Mutex
	// revoked maps a token's jti to the time it expires (when it can be
	// dropped from the blacklist).
	revoked map[string]time.Time
}

// NewServer builds the API server. When cfg.Secret is empty the server uses a
// fresh random key (invalidating old tokens on restart); in Production that is
// a boot error instead.
func NewServer(s store.Store, cfg Config) (*Server, error) {
	return NewTenantServer(store.SingleSchool(s), cfg)
}

// NewTenantServer builds the API server over every school's store.
func NewTenantServer(t store.Tenants, cfg Config) (*Server, error) {
	for _, p := range cfg.TrustedProxies {
		if net.ParseIP(p) == nil {
			if _, _, err := net.ParseCIDR(p); err != nil {
				return nil, fmt.Errorf("TRUSTED_PROXIES: %q is not an IP address or CIDR range", p)
			}
		}
	}
	if cfg.Production {
		for _, origin := range cfg.AllowedOrigins {
			if !strings.HasPrefix(strings.TrimSpace(origin), "https://") {
				return nil, fmt.Errorf("ALLOWED_ORIGINS: %q must be an https origin in production", origin)
			}
		}
	}
	if cfg.Secret == "" {
		if cfg.Production {
			return nil, errors.New("SECRET must be set in production (set SECRET env)")
		}
		// per-process random key: safer than a hardcoded default
		cfg.Secret = randomSecret()
	}
	if cfg.Production && len(cfg.Secret) < 32 {
		return nil, errors.New("SECRET must be at least 32 characters in production")
	}
	sender := cfg.SMS
	if sender == nil {
		sender = sms.FromEnv()
	}
	mailer := cfg.Email
	if mailer == nil {
		mailer = email.FromEnv()
	}
	pusher := cfg.Push
	if pusher == nil {
		pusher = push.FromEnv()
	}
	platform := cfg.Platform
	if platform == nil {
		platform = store.NewMemoryPlatform(time.Now().Format("2006-01-02 15:04"))
	}
	payer := cfg.Payments
	if payer == nil {
		payer = payments.NewMock()
	}
	paystackClient := cfg.Paystack
	if paystackClient == nil {
		paystackClient = payments.PaystackFromEnv()
	}
	billingStore := cfg.BillingStore
	if billingStore == nil {
		billingStore = billing.NewMemoryStore()
	}
	bill := billing.NewService(billingStore, platform, paystackClient)
	// Billing notifications are written to the tenant's in-app feed. A
	// missing tenant (for example a deleted workspace) is ignored: the
	// ledger and audit trail remain the source of truth.
	bill.SetNotifier(func(tenantID, userID, title, body string) {
		st, err := t.For(tenantID)
		if err != nil {
			return
		}
		st.AddNotification(domain.Notification{
			ID: newID("NOTIF"), Kind: domain.NotifSystem, Title: title, Body: body,
			Timestamp: now(), UserID: userID,
		})
	})
	bill.SetBillableStudents(func(tenantID string) int {
		st, err := t.For(tenantID)
		if err != nil {
			return 0
		}
		return len(st.Students())
	})
	aiEngine := cfg.AI
	if aiEngine == nil {
		aiEngine = ai.FromEnv()
	}
	objStore := cfg.Objects
	if objStore == nil {
		objStore = objects.NewMemory()
	}
	webPush := webpush.FromEnv()
	if webPush != nil {
		if cfg.Production {
			webPush.HTTP = newSafeWebhookClient()
		} else {
			webPush.HTTP = &http.Client{Timeout: 15 * time.Second}
		}
	}
	srv := &Server{
		tenants:  t,
		sms:      sender,
		email:    mailer,
		push:     pusher,
		webPush:  webPush,
		cfg:      cfg,
		secret:   []byte(cfg.Secret),
		ocrs:     ocr.NewRouter(ocr.FromEnv()),
		ai:       aiEngine,
		objects:  objStore,
		platform: platform,
		payments: payer,
		billing:  bill,
		metrics:  metrics.New(),
		revoked:  map[string]time.Time{},
	}
	srv.webhookClient = webhookHTTP
	if cfg.Production {
		srv.webhookClient = newSafeWebhookClient()
	}
	if !cfg.SMSInline {
		srv.smsJobs = make(chan smsJob, 1000)
		go srv.smsWorker()
	}
	if aiEngine.Ready() && !cfg.AIInline {
		workers := cfg.AIWorkers
		if workers <= 0 {
			workers = 2
		}
		for i := 0; i < workers; i++ {
			go srv.aiWorker()
		}
		// A paper left processing by a previous process is safe to resume:
		// the provider call is not transactional, but the draft is still a
		// proposal and the teacher has not approved anything.
		srv.recoverAllAIJobs()
	}
	return srv, nil
}

// Billing exposes the billing service to the process entry point (scheduler
// and one-off reconcile command).
func (s *Server) Billing() *billing.Service { return s.billing }

// OCRStatus is the startup summary of which engine serves which route and
// why. Printed once at boot so nobody has to guess whether a key took effect,
// and so a deployment on the mock says so out loud instead of quietly
// pretending to be a paid engine.
// SMSStatus says which gateway texts parents, printed once at boot.
func (s *Server) SMSStatus() string {
	if s.sms.Name() == "log" {
		return "SMS: log only — no texts are sent (set SMS_PROVIDER and its keys to send)"
	}
	return "SMS: sending through " + s.sms.Name()
}

func (s *Server) OCRStatus() string {
	return s.ocrs.Status()
}

// AIStatus is the startup summary of the AI evaluation provider. It never
// prints the API key.
func (s *Server) AIStatus() string {
	if s.ai == nil || !s.ai.Ready() {
		return "AI marking: not configured — set GEMINI_API_KEY to enable provider-backed evaluation"
	}
	st := s.ai.Status()
	return "AI marking: " + st.Provider + " — economy " + st.EconomyModel +
		", complex " + st.ComplexModel + ", routing " + st.RoutingMode
}

// sign issues a full session token for a user for the given ttl.
func (s *Server) sign(u domain.User, ttl time.Duration) string {
	return s.signClaims(u, ttl, false)
}

// signMFAChallenge issues a short-lived token that only /auth/mfa/verify
// accepts — the user must still pass their one-time code to get a real session.
func (s *Server) signMFAChallenge(u domain.User) string {
	return s.signClaims(u, 5*time.Minute, true)
}

// signReset issues a short-lived token emailed for a password reset; only
// /auth/password/reset accepts it.
func (s *Server) signReset(u domain.User) string {
	now := time.Now()
	claims, _ := json.Marshal(tokenClaims{
		Sub: u.ID, Sch: u.SchoolID, Exp: now.Add(30 * time.Minute).Unix(),
		Iat: now.Unix(), Jti: randomHex(16), Reset: true, Ver: u.TokenVersion,
	})
	return s.signBytes(claims)
}

func (s *Server) signClaims(u domain.User, ttl time.Duration, mfa bool) string {
	now := time.Now()
	claims, _ := json.Marshal(tokenClaims{
		Sub: u.ID, Sch: u.SchoolID, Exp: now.Add(ttl).Unix(), Iat: now.Unix(),
		Jti: randomHex(16), Mfa: mfa, Ver: u.TokenVersion,
	})
	return s.signBytes(claims)
}

// signBytes HMACs a claims payload into the "<b64claims>.<b64mac>" token form.
func (s *Server) signBytes(claims []byte) string {
	mac := hmac.New(sha256.New, s.secret)
	mac.Write(claims)
	return base64.RawURLEncoding.EncodeToString(claims) + "." +
		base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// parseToken validates a token and returns its claims, or zero values.
func (s *Server) parseToken(token string) (tokenClaims, bool) {
	parts := strings.SplitN(token, ".", 2)
	if len(parts) != 2 {
		return tokenClaims{}, false
	}
	claims, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil || base64.RawURLEncoding.EncodeToString(claims) != parts[0] {
		return tokenClaims{}, false
	}
	want := hmac.New(sha256.New, s.secret)
	want.Write(claims)
	given, err := base64.RawURLEncoding.DecodeString(parts[1])
	// Go's raw base64 decoder ignores the trailing bits a 32-byte HMAC does
	// not use, so several distinct strings decode to the same signature: the
	// final character of the signature may be any of four characters sharing
	// one top nibble ("w", "x", "y", "z" all decode alike). Re-encoding and
	// comparing rejects those twins. Without it a single session would
	// authenticate under many different bearer strings, so any code that
	// compares a token as text — denylists, audit records, caches — would see
	// strings it never issued.
	if err != nil || !hmac.Equal(given, want.Sum(nil)) ||
		base64.RawURLEncoding.EncodeToString(given) != parts[1] {
		return tokenClaims{}, false
	}
	var tc tokenClaims
	if err := json.Unmarshal(claims, &tc); err != nil {
		return tokenClaims{}, false
	}
	if tc.Sub == "" || tc.Jti == "" || tc.Exp < time.Now().Unix() {
		return tokenClaims{}, false
	}
	return tc, true
}

// claimsFromRequest returns the claims of the bearer token on a request.
func (s *Server) claimsFromRequest(c *gin.Context) (tokenClaims, bool) {
	h := c.GetHeader("Authorization")
	token := strings.TrimPrefix(h, "Bearer ")
	return s.parseToken(token)
}

// revoke marks a jti invalid until its expiry.
func (s *Server) revoke(jti string, exp time.Time) {
	s.sessionsMu.Lock()
	defer s.sessionsMu.Unlock()
	if exp.IsZero() || exp.After(s.revoked[jti]) {
		s.revoked[jti] = exp
	}
}

func (s *Server) isRevoked(jti string) bool {
	s.sessionsMu.Lock()
	defer s.sessionsMu.Unlock()
	exp, ok := s.revoked[jti]
	if !ok {
		return false
	}
	if exp.Before(time.Now()) {
		delete(s.revoked, jti)
		return false
	}
	return true
}

const ctxUserKey = "solvanta.user"

// currentUser returns the authenticated user from the context.
func currentUser(c *gin.Context) domain.User {
	v, _ := c.Get(ctxUserKey)
	u, _ := v.(domain.User)
	return u
}

const ctxStoreKey = "solvanta.store"

// db is the store of the school this request acts on — the caller's own, or
// for the super admin the school ?schoolId= names (else the default one).
// requireAuth sets it; every handler reads and writes through it, so one
// school's request cannot reach another school's data.
func (s *Server) db(c *gin.Context) store.Store {
	return c.MustGet(ctxStoreKey).(store.Store)
}

// requireAuth binds the bearer token to the request context and rejects
// revoked or malformed tokens.
func (s *Server) requireAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.GetHeader("Authorization")
		token := strings.TrimPrefix(h, "Bearer ")
		if token == h {
			token = ""
		}
		if token == "" {
			fail(c, http.StatusUnauthorized, "Authorization required")
			c.Abort()
			return
		}
		tc, ok := s.parseToken(token)
		if !ok || s.isRevoked(tc.Jti) {
			fail(c, http.StatusUnauthorized, "Invalid or expired token")
			c.Abort()
			return
		}
		// Challenge/reset tokens unlock only their one endpoint, never the API.
		if tc.Mfa {
			fail(c, http.StatusUnauthorized, "Complete two-factor sign-in first")
			c.Abort()
			return
		}
		if tc.Reset {
			fail(c, http.StatusUnauthorized, "This link is for resetting your password only")
			c.Abort()
			return
		}
		home, err := s.tenants.For(tc.Sch)
		if err != nil {
			fail(c, http.StatusUnauthorized, "Unknown school")
			c.Abort()
			return
		}
		u, ok := home.UserByID(tc.Sub)
		if !ok || u.SchoolID != tc.Sch {
			fail(c, http.StatusUnauthorized, "Unknown user")
			c.Abort()
			return
		}
		// A ban takes effect on the next request, not at token expiry. Check it
		// before the token version so a suspended account gets the specific
		// message rather than a generic expired-session one.
		if u.BanActive(today()) {
			fail(c, http.StatusForbidden, "This account has been suspended. Contact your school administrator.")
			c.Abort()
			return
		}
		// A password change/reset or a staff ban bumps TokenVersion, so a
		// session issued before it stops working even on another process or
		// after a restart (unlike the in-memory jti denylist).
		if tc.Ver != u.TokenVersion {
			fail(c, http.StatusUnauthorized, "This session is no longer valid. Sign in again.")
			c.Abort()
			return
		}
		// A suspended school's staff and families are signed out everywhere
		// at once; the platform's super admin can still reach it.
		if !u.IsSuperAdmin() && s.tenants.Suspended(tc.Sch) {
			fail(c, http.StatusForbidden, suspendedMessage)
			c.Abort()
			return
		}
		st := home
		if id := c.Query("schoolId"); id != "" && u.IsSuperAdmin() {
			if st, err = s.tenants.For(id); err != nil {
				fail(c, http.StatusNotFound, "School not found")
				c.Abort()
				return
			}
		}
		c.Set(ctxUserKey, u)
		c.Set(ctxStoreKey, st)
		c.Next()
	}
}

// requireRole allows only users with one of the given roles. Every school
// *management* gate lists domain.RoleSuperAdmin explicitly: the platform
// operator may act anywhere (mirroring schoolScope), while purely student-self
// gates (assignment completion, assessment submission) stay student-only so
// an operator can never pollute a learner's records.
func requireRole(roles ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		u := currentUser(c)
		for _, r := range roles {
			if u.Role == r {
				c.Next()
				return
			}
		}
		fail(c, http.StatusForbidden, "You do not have permission for this action")
		c.Abort()
	}
}

// requireAIMarkingAllowed refuses the AI capture/marking routes for a school
// whose markingMode is `manual`. The school marks on paper, so the AI entry
// points are closed on the API as well as in the UI — existing data is left
// untouched, only new AI actions are blocked. Runs after requireAuth, so the
// request's own school store is already bound.
func (s *Server) requireAIMarkingAllowed() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !s.db(c).School().AllowsAIMarking() {
			fail(c, http.StatusForbidden,
				"This school records scores manually; AI marking is turned off")
			c.Abort()
			return
		}
		c.Next()
	}
}

// requireManualScoresAllowed refuses manual score entry for a school whose
// markingMode is `ai`. Mirror of requireAIMarkingAllowed for the other path.
func (s *Server) requireManualScoresAllowed() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !s.db(c).School().AllowsManualScores() {
			fail(c, http.StatusForbidden,
				"This school records scores through AI marking; manual entry is turned off")
			c.Abort()
			return
		}
		c.Next()
	}
}

// requireFeature refuses a request whose school's kind does not include the
// given feature (domain.SchoolAllows). This is how an independent teacher's
// workspace is kept out of the school-only modules — fees, gate, SMS, staff
// management, announcements, audit — on the API, matching the hidden module
// grid on the client. Runs after requireAuth so the school store is bound.
func (s *Server) requireFeature(feature string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !domain.SchoolAllows(s.db(c).School().EffectiveKind(), feature) {
			fail(c, http.StatusForbidden, "This workspace does not include this feature")
			c.Abort()
			return
		}
		c.Next()
	}
}

// afterSuccess runs fn after the handler, only when it answered 2xx — used to
// record usage counters after a successful write without editing handlers.
func (s *Server) afterSuccess(fn func(*gin.Context)) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()
		if c.Writer.Status() < 300 {
			fn(c)
		}
	}
}

// contentEditorScope keeps the curriculum-only role out of pupil, money,
// marking and audit surfaces. Some of those routes are open to every signed-in
// user (the roster, assessments and attendance are read-scoped inside their
// handlers), so the role is refused here rather than relying on an empty
// result. Question-bank, resources and school-configuration routes stay open.
func (s *Server) contentEditorScope() gin.HandlerFunc {
	denied := []string{
		"/api/students", "/api/attendance", "/api/gate", "/api/assessments",
		"/api/invoices", "/api/payments", "/api/fees", "/api/fees-analytics",
		"/api/canteen", "/api/canteen-analytics",
		"/api/inventory", "/api/inventory-analytics", "/api/retail",
		"/api/omr", "/api/compliance",
		"/api/audit", "/api/interventions", "/api/reports", "/api/sync",
	}
	return func(c *gin.Context) {
		if currentUser(c).Role != domain.RoleContentEditor {
			c.Next()
			return
		}
		path := c.Request.URL.Path
		for _, prefix := range denied {
			if path == prefix || strings.HasPrefix(path, prefix+"/") {
				fail(c, http.StatusForbidden, "This account may only manage curriculum content")
				c.Abort()
				return
			}
		}
		c.Next()
	}
}

// accountantScope keeps the finance-only seat inside the money surfaces. The
// role is the inverse of contentEditorScope: an allow-list, because "finance
// only" is easier to guarantee by naming what is permitted than by trying to
// enumerate every academic route that will ever exist. Reads and writes inside
// the allowed prefixes are still gated by their own requireRole, so the
// accountant cannot configure the school or edit a pupil.
func (s *Server) accountantScope() gin.HandlerFunc {
	allowed := []string{
		"/api/fees", "/api/fees-analytics", "/api/invoices", "/api/payments",
		"/api/canteen", "/api/canteen-analytics",
		"/api/inventory", "/api/inventory-analytics", "/api/retail",
		"/api/subjects", "/api/school", "/api/notifications",
		"/api/push/register", "/api/billing", "/api/me", "/api/me/export",
	}
	return func(c *gin.Context) {
		if currentUser(c).Role != domain.RoleAccountant {
			c.Next()
			return
		}
		path := c.Request.URL.Path
		for _, prefix := range allowed {
			if path == prefix || strings.HasPrefix(path, prefix+"/") {
				c.Next()
				return
			}
		}
		fail(c, http.StatusForbidden, "This account may only manage school finances")
		c.Abort()
	}
}

// blockArchivedWrites makes a transferred (archived) workspace read-only: every
// write is refused, reads still work. Applied once on the /api group.
func (s *Server) blockArchivedWrites() gin.HandlerFunc {
	return func(c *gin.Context) {
		switch c.Request.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			c.Next()
			return
		}
		if s.db(c).School().Archived {
			fail(c, http.StatusForbidden, "This workspace has been transferred to a school and is read-only")
			c.Abort()
			return
		}
		c.Next()
	}
}

// schoolScope ensures the user belongs to the school being addressed, or is a
// super admin (which may address any school).
func (s *Server) schoolScope() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := currentUser(c)
		schoolID := c.DefaultQuery("schoolId", c.Param("schoolId"))
		if u.IsSuperAdmin() {
			c.Next()
			return
		}
		if u.SchoolID != "" && (schoolID == "" || schoolID == u.SchoolID) {
			c.Next()
			return
		}
		fail(c, http.StatusForbidden, "School outside your scope")
		c.Abort()
	}
}

func (s *Server) userSchool(u domain.User) string {
	if u.SchoolID != "" {
		return u.SchoolID
	}
	if u.IsSuperAdmin() {
		return domain.DefaultSchoolID()
	}
	return u.SchoolID
}

// observeMetrics records every request's status and latency for /metrics.
func (s *Server) observeMetrics() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		s.metrics.Observe(c.Writer.Status(), time.Since(start))
	}
}

// structuredLogger emits one structured line per request (method, path,
// status, latency, client) — greppable and ready for log shipping, instead of
// Gin's default coloured line.
func structuredLogger() gin.HandlerFunc {
	return gin.LoggerWithFormatter(func(p gin.LogFormatterParams) string {
		return fmt.Sprintf(
			"level=info ts=%s method=%s path=%q status=%d latency=%s ip=%s\n",
			p.TimeStamp.UTC().Format(time.RFC3339), p.Method, p.Path,
			p.StatusCode, p.Latency, p.ClientIP)
	})
}

// sendJSON writes a JSON body. Nil slices are emitted as [] so clients can
// always decode list endpoints as arrays, never null.
func sendJSON(c *gin.Context, v any) {
	v = nonNilLists(v)
	c.JSON(http.StatusOK, v)
}

// sendCreated writes 201.
func sendCreated(c *gin.Context, v any) {
	c.JSON(http.StatusCreated, nonNilLists(v))
}

// nonNilLists converts top-level nil slices to empty ones so JSON output is
// always an array for list endpoints.
func nonNilLists(v any) any {
	rv := reflect.ValueOf(v)
	if rv.Kind() == reflect.Slice && rv.IsNil() {
		return reflect.MakeSlice(rv.Type(), 0, 0).Interface()
	}
	return v
}

// fail writes an error body: {"error": "<message>"}.
func fail(c *gin.Context, status int, msg string) {
	c.JSON(status, gin.H{"error": msg})
}

// bind decodes the JSON body, distinguishing oversize bodies (413) from other
// invalid input (400).
func bind(c *gin.Context, v any) bool {
	if err := c.ShouldBindJSON(v); err != nil {
		if isBodyTooLarge(err) {
			fail(c, http.StatusRequestEntityTooLarge, "Request body too large")
		} else {
			fail(c, http.StatusBadRequest, "Invalid request body: "+err.Error())
		}
		return false
	}
	return true
}

// Router registers every route against the store.
func (s *Server) Router() *gin.Engine {
	r := gin.New()
	// Trust only the configured proxies (none by default). Gin otherwise
	// honours X-Forwarded-For from anyone, and ClientIP() feeds the rate
	// limiter below — a spoofable IP would let an attacker reset their own
	// login throttle (and forge audit addresses). The list was validated in
	// NewServer, so this cannot fail.
	_ = r.SetTrustedProxies(s.cfg.TrustedProxies)
	r.Use(structuredLogger(), gin.Recovery(), s.securityHeaders(), s.cors(), s.observeMetrics())

	// Prometheus metrics. Gated behind METRICS_TOKEN when set, open otherwise
	// (dev / a private network where the scrape port is firewalled).
	r.GET("/metrics", func(c *gin.Context) {
		if s.cfg.MetricsToken != "" &&
			!hmac.Equal([]byte(c.GetHeader("Authorization")),
				[]byte("Bearer "+s.cfg.MetricsToken)) {
			fail(c, http.StatusUnauthorized, "metrics token required")
			return
		}
		c.Header("Content-Type", "text/plain; version=0.0.4")
		c.String(http.StatusOK, s.metrics.Render())
	})

	// Liveness stays "ok" while the process is up: the client reads this to
	// decide whether the server is reachable, and treating storage trouble as
	// "down" would push it to offline-only mode right when it should be
	// syncing. Failures are therefore reported alongside, not instead.
	r.GET("/health", func(c *gin.Context) {
		body := gin.H{"status": "ok"}
		for _, id := range s.tenants.Schools() {
			st, _ := s.tenants.For(id)
			if pg, ok := store.Unwrap(st).(*store.Postgres); ok {
				if n, last, at := pg.StoreErrors(); n > 0 {
					body["storageErrors"] = n
					// A production health endpoint is public: the count is
					// useful to a monitor, but the raw driver error can name
					// tables or connection details.
					if !s.cfg.Production {
						body["lastStorageError"] = last.Error()
						body["lastStorageErrorAt"] = at.UTC().Format(time.RFC3339)
					}
				}
			}
		}
		sendJSON(c, body)
	})

	// Public API reference: GET /openapi.json (the spec) and GET /docs (a Redoc
	// viewer over it).
	s.registerDocs(r)

	// Public transcript verification (parity Phase 3): a third party checks a
	// transcript number without an account. The id is an unguessable token;
	// the endpoint is rate-limited per client address.
	public := r.Group("/api/public", limitRequestBody())
	public.GET("/transcripts/verify/:id", s.publicVerifyRateLimit(), s.publicVerifyTranscript)
	// Signed, expiring, read-only assessment draft preview (parity Phase 5).
	public.GET("/assessments/drafts/preview", s.publicVerifyRateLimit(), s.previewDraft)

	// Paystack webhook. Public by necessity; the HMAC-SHA512 signature over
	// the raw body is the authentication. Registered outside /api so the
	// bearer-token middleware never touches it.
	r.POST("/api/webhooks/paystack", limitRequestBody(), s.paystackWebhook)

	auth := r.Group("/auth", limitRequestBody())
	{
		auth.POST("/login", s.loginRateLimit(), s.login)
		auth.POST("/register", s.loginRateLimit(), s.register)
		// Two-factor: setup/enable/disable need a session; verify is the public
		// second step of sign-in (it carries the challenge token in the body).
		auth.POST("/mfa/setup", s.requireAuth(), s.mfaSetup)
		auth.POST("/mfa/enable", s.requireAuth(), s.mfaEnable)
		auth.POST("/mfa/disable", s.requireAuth(), s.mfaDisable)
		auth.POST("/mfa/verify", s.loginRateLimit(), s.mfaVerify)
		// Self-service password reset (public; the token arrives by email).
		auth.POST("/password/forgot", s.loginRateLimit(), s.forgotPassword)
		auth.POST("/password/reset", s.loginRateLimit(), s.selfResetPassword)
		auth.POST("/logout", s.requireAuth(), s.logout)
		auth.GET("/me", s.requireAuth(), func(c *gin.Context) {
			sendJSON(c, gin.H{"user": currentUser(c), "mfaEnabled": currentUser(c).MFAEnabled})
		})
	}

	api := r.Group("/api", limitRequestBody())
	api.Use(s.requireAuth(), s.apiRateLimit(), s.blockArchivedWrites(),
		s.contentEditorScope(), s.accountantScope())

	api.GET("/subjects", func(c *gin.Context) { sendJSON(c, domain.Subjects) })

	// The platform's schools: each has a store of its own (store.Tenants).
	api.GET("/schools", requireRole(domain.RoleSuperAdmin), s.listSchools)
	api.POST("/schools", requireRole(domain.RoleSuperAdmin), s.createSchool)
	api.PUT("/schools/:id", requireRole(domain.RoleSuperAdmin), s.updateSchoolProfile)
	api.POST("/schools/:id/suspend", requireRole(domain.RoleSuperAdmin), s.suspendSchool(true))
	api.POST("/schools/:id/activate", requireRole(domain.RoleSuperAdmin), s.suspendSchool(false))
	api.GET("/schools/:id/export", requireRole(domain.RoleSuperAdmin), s.exportSchool)
	api.DELETE("/schools/:id", requireRole(domain.RoleSuperAdmin), s.deleteSchool)

	// Transfer an independent teacher's workspace into a school (super admin).
	api.POST("/schools/:id/transfers/preview", requireRole(domain.RoleSuperAdmin), s.transferPreview)
	api.POST("/schools/:id/transfers", requireRole(domain.RoleSuperAdmin), s.transferExecute)

	// Plans, pricing and the platform billing switch (super admin). The whole
	// machinery ships switched off — the platform defaults to testing mode.
	platform := api.Group("/platform", requireRole(domain.RoleSuperAdmin))
	{
		platform.GET("/billing", s.getBilling)
		platform.PUT("/billing", s.putBilling)
		platform.GET("/usage", s.platformUsage)
		// SMS credit ledger and activity (parity Phase 5): every text the
		// provider sends is metered here, exactly once.
		platform.GET("/sms/credits", s.getSMSCredits)
		platform.PUT("/sms/credits", s.putSMSCredits)
		platform.GET("/sms/activity", s.getSMSActivity)
		// Paystack catalogue, ledger and reconciliation. The catalogue is
		// data, not code: prices, packs and feature charges are all set here.
		platform.GET("/subscriptions", s.platformSubscriptions)
		platform.GET("/billing/packs", s.listTopupPacks)
		platform.POST("/billing/packs", s.saveTopupPack)
		platform.PUT("/billing/packs/:id", s.saveTopupPack)
		platform.DELETE("/billing/packs/:id", s.deleteTopupPack)
		platform.GET("/billing/feature-prices", s.listFeaturePrices)
		platform.PUT("/billing/feature-prices", s.saveFeaturePrice)
		platform.GET("/billing/transactions", s.platformBillingTransactions)
		platform.GET("/billing/invoices", s.platformBillingInvoices)
		platform.GET("/billing/wallets", s.platformBillingWallets)
		platform.GET("/billing/ledger", s.platformBillingLedger)
		platform.GET("/billing/audit", s.platformBillingAudit)
		platform.POST("/billing/credits", s.platformGrantCredits)
		platform.GET("/billing/reconciliation", s.platformReconciliation)
		platform.POST("/billing/reconciliation", s.platformReconcile)
		platform.GET("/billing/reconciliation/:id/flags", s.platformReconciliationFlags)
		platform.POST("/billing/refunds", s.platformRefund)
	}
	plans := api.Group("/plans", requireRole(domain.RoleSuperAdmin))
	{
		plans.GET("", s.listPlans)
		plans.POST("", s.createPlan)
		plans.PUT("/:id", s.updatePlan)
		// Move every tenant from one plan to another (with a dry-run count).
		plans.GET("/:id/move", s.movePlanPreview)
		plans.POST("/:id/move", s.movePlan)
	}
	api.POST("/subscriptions", requireRole(domain.RoleSuperAdmin), s.assignPlan)
	// Any signed-in user can read their own billing status (Account badge/banner).
	api.GET("/billing/me", s.myBilling)
	// The owner of an independent workspace can choose their own plan.
	api.POST("/billing/subscribe", s.subscribePlan)

	// Paystack billing: public configuration, catalogue, wallet and checkout.
	api.GET("/billing/config", s.billingConfig)
	api.GET("/billing/packs", s.billingPacks)
	api.GET("/billing/wallet", s.billingWallet)
	api.GET("/billing/ledger", s.billingLedger)
	api.GET("/billing/transactions", s.billingTransactions)
	api.GET("/billing/invoices", s.billingInvoices)
	api.POST("/billing/checkout", s.billingCheckout)
	api.GET("/billing/verify/:reference", s.billingVerify)

	// Expert reviews. A teacher asks for one; only a platform expert may
	// submit marks; the requesting teacher accepts (consume) or rejects
	// (release). Experts see only their assigned queue.
	reviewers := requireRole(domain.RoleTeacher, domain.RoleHeadteacher,
		domain.RoleSchoolAdmin, domain.RoleSuperAdmin)
	api.POST("/billing/expert-reviews", reviewers, s.requestExpertReview)
	api.GET("/billing/expert-reviews", s.listExpertReviews)
	api.GET("/billing/expert-reviews/:id", s.getExpertReview)
	api.POST("/billing/expert-reviews/:id/assign",
		requireRole(domain.RoleSuperAdmin), s.assignExpertReview)
	api.POST("/billing/expert-reviews/:id/submit",
		requireRole(domain.RoleExpert), s.submitExpertReview)
	api.POST("/billing/expert-reviews/:id/accept", s.acceptExpertReview)
	api.POST("/billing/expert-reviews/:id/reject", s.rejectExpertReview)
	api.POST("/billing/expert-reviews/:id/cancel", s.cancelExpertReview)

	// Data-subject rights: export a copy of your own data, or erase your account.
	api.GET("/me/export", s.meExport)
	api.DELETE("/me", s.meDelete)

	// Register this device for remote push notifications.
	api.POST("/push/register", s.registerPushToken)

	// Notification preferences and VAPID web push (parity Phase 5). These are
	// per-account settings, so they are open to every signed-in role — the
	// content-editor and accountant scopes already refuse unrelated routes.
	api.GET("/notifications/preferences", s.getNotificationPreferences)
	api.PUT("/notifications/preferences", s.putNotificationPreferences)
	api.GET("/notifications/push/vapid-key", s.webPushVapidKey)
	api.GET("/notifications/push/status", s.webPushStatus)
	api.POST("/notifications/push/subscribe", s.subscribeWebPush)
	api.POST("/notifications/push/unsubscribe", s.unsubscribeWebPush)

	// Outbound webhooks (school leaders): wire SOLVANTA into other systems.
	webhooks := api.Group("/webhooks", s.schoolScope(),
		requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher))
	{
		webhooks.GET("", s.listWebhooks)
		webhooks.POST("", s.createWebhook)
		webhooks.DELETE("/:id", s.deleteWebhook)
	}

	// Texts to parents (sms.go): what the school sends, and what went out.
	leaders := requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher)
	smsGroup := api.Group("/sms", s.schoolScope(), s.requireFeature(domain.FeatSMS))
	{
		smsGroup.GET("/settings", leaders, s.smsSettingsGet)
		smsGroup.PUT("/settings", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin), s.smsSettingsPut)
		smsGroup.GET("/log", leaders, s.smsLog)
		smsGroup.POST("/fee-reminders", leaders, s.smsFeeReminders)
	}

	school := api.Group("/school", s.schoolScope())
	{
		school.GET("", func(c *gin.Context) { sendJSON(c, s.db(c).School()) })
		school.PUT("", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin), s.updateSchool)
		school.GET("/grading", s.gradingConfig)
		school.GET("/terms", func(c *gin.Context) { sendJSON(c, s.db(c).FinishedTerms(s.gradingSchool(c))) })
		school.PUT("/grading", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin), s.saveGradingConfig)
		school.GET("/term", func(c *gin.Context) { sendJSON(c, s.db(c).Term()) })
		school.PUT("/term", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher), s.updateTerm)
		school.GET("/classes", func(c *gin.Context) { sendJSON(c, s.db(c).Classes()) })
		school.PUT("/classes/:id", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher),
			s.requirePlanFeature(domain.FeatClassesManage), s.saveClass)
		school.DELETE("/classes/:id", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher),
			s.requirePlanFeature(domain.FeatClassesManage), s.deleteClass)
	}

	// Structure & people (parity Phase 1). Reads are open to every signed-in
	// user; configuration writes are leadership-only and gated by
	// structure.manage (an independent workspace buys it separately from the
	// school-only staff module).
	structurePlan := s.requirePlanFeature(domain.FeatStructureManage)
	years := api.Group("/academic/years", s.schoolScope())
	{
		years.GET("", s.listAcademicYears)
		years.POST("", requireRole(structureWriters...), structurePlan, s.createAcademicYear)
		years.PUT("/:id", requireRole(structureWriters...), structurePlan, s.updateAcademicYear)
		years.DELETE("/:id", requireRole(structureWriters...), structurePlan, s.deleteAcademicYear)
		years.POST("/:id/activate", requireRole(structureWriters...), structurePlan, s.activateAcademicYear)
		years.GET("/:id/current", s.academicYearCurrent)
		years.POST("/:id/rollover", requireRole(structureWriters...), structurePlan, s.rolloverAcademicYear)
		years.GET("/:id/terms", s.academicYearTerms)
	}

	structure := api.Group("/structure", s.schoolScope())
	{
		structure.GET("/classes-subjects", s.listClassSubjects)
		structure.GET("/classes/:id/subjects/:subjectId", s.getClassSubject)
		structure.PUT("/classes/:id/subjects/:subjectId", requireRole(structureWriters...), structurePlan, s.putClassSubject)
		structure.DELETE("/classes/:id/subjects/:subjectId", requireRole(structureWriters...), structurePlan, s.deleteClassSubject)
		structure.GET("/departments", s.listDepartments)
		structure.POST("/departments", requireRole(structureWriters...), structurePlan, s.saveDepartment)
		structure.PUT("/departments/:id", requireRole(structureWriters...), structurePlan, s.saveDepartment)
		structure.DELETE("/departments/:id", requireRole(structureWriters...), structurePlan, s.deleteDepartment)
	}

	staff := api.Group("/staff", s.schoolScope())
	{
		staff.GET("/assignments", s.listStaffAssignments)
		staff.POST("/assignments", requireRole(structureWriters...), structurePlan, s.createStaffAssignment)
		staff.POST("/assignments/bulk", requireRole(structureWriters...), structurePlan, s.bulkStaffAssignments)
		staff.POST("/assignments/bulk-delete", requireRole(structureWriters...), structurePlan, s.bulkDeleteStaffAssignments)
		staff.PUT("/assignments/:id", requireRole(structureWriters...), structurePlan, s.updateStaffAssignment)
		staff.DELETE("/assignments/:id", requireRole(structureWriters...), structurePlan, s.deleteStaffAssignment)
	}

	users := api.Group("/users", s.schoolScope())
	{
		users.GET("", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher), s.listUsers)
		// Creating staff, parent and student accounts is a school-only action:
		// an independent workspace has none of these.
		users.POST("", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin), s.requireFeature(domain.FeatStaffManage), s.createUser)
		users.PATCH("/:id/password", s.changePassword)
		users.POST("/:id/reset-password", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin), s.resetPassword)
		users.PATCH("/:id", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin), s.updateUser)
	}

	// Account lifecycle keeps the singular /user paths the contract names:
	// a suspended-account register, ban/unban, and bulk provisioning (gated
	// exactly like single-account creation, not the headteacher).
	user := api.Group("/user", s.schoolScope())
	{
		user.GET("/banned", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher), s.listBannedUsers)
		user.POST("/register/bulk", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin),
			s.requireFeature(domain.FeatStaffManage), s.bulkCreateUsers)
		user.POST("/:id/ban", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher), s.banUser)
		user.POST("/:id/unban", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher), s.unbanUser)
	}

	// An independent workspace's teaching team: the owner (plus the one
	// co-admin they appoint) adds and manages teachers here. Reads stay open
	// to the leaders even when a plan omits the feature; only writes are gated.
	// Normal schools keep using /users behind staff.manage.
	team := api.Group("/team", s.schoolScope(), s.requireIndependent(),
		requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin))
	{
		team.GET("", s.listTeam)
		team.POST("", s.requirePlanFeature(domain.FeatTeamManage),
			s.requirePlanLimit(domain.LimitMaxTeachers, s.seatCount), s.createTeamTeacher)
		team.PATCH("/:id", s.requirePlanFeature(domain.FeatTeamManage), s.updateTeamTeacher)
		team.POST("/:id/reset-password", s.requirePlanFeature(domain.FeatTeamManage), s.resetTeamTeacherPassword)
		team.POST("/:id/ban", s.requirePlanFeature(domain.FeatTeamManage), s.banTeamTeacher)
		team.POST("/:id/unban", s.requirePlanFeature(domain.FeatTeamManage), s.unbanTeamTeacher)
		team.POST("/:id/co-admin", s.requirePlanFeature(domain.FeatTeamManage), s.appointCoAdmin)
		team.DELETE("/:id/co-admin", s.requirePlanFeature(domain.FeatTeamManage), s.removeCoAdmin)
		team.POST("/:id/owner", s.requirePlanFeature(domain.FeatTeamManage), s.transferTeamOwnership)
	}

	students := api.Group("/students", s.schoolScope())
	{
		students.GET("", s.listStudents)
		// The guardian registry is a static path under /students, so it is
		// registered before the :id wildcard.
		students.GET("/guardians", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher), s.listGuardians)
		students.POST("", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher),
			s.requirePlanFeature(domain.FeatStudentsRegister),
			s.requirePlanLimit(domain.LimitMaxStudents, func(c *gin.Context) int { return len(s.db(c).Students()) }),
			s.afterSuccess(s.recordTenantUsage), s.createStudent)
		students.GET("/:id", s.studentDetail)
		students.PATCH("/:id", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher), s.updateStudent)
		students.POST("/:id/promote", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher), s.promoteStudent)
		students.POST("/:id/graduate", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher), s.graduateStudent)
		students.POST("/:id/pickup/authorize", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher, domain.RoleStaff), s.authorizePickup)
		students.POST("/:id/pickup/revoke", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher, domain.RoleStaff), s.revokePickup)
	}

	guardians := api.Group("/guardians", s.schoolScope())
	{
		guardians.GET("/me", s.myGuardian)
		guardians.POST("/bulk", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin),
			s.requireFeature(domain.FeatStaffManage), s.bulkGuardians)
	}

	links := api.Group("/guardian-link-requests", s.schoolScope())
	{
		links.POST("", requireRole(domain.RoleParent), s.createGuardianLinkRequest)
		links.GET("/me", s.myGuardianLinkRequests)
		links.GET("", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher), s.listGuardianLinkRequests)
		links.POST("/:id/approve", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher),
			func(c *gin.Context) { s.decideGuardianLinkRequest(c, true) })
		links.POST("/:id/reject", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher),
			func(c *gin.Context) { s.decideGuardianLinkRequest(c, false) })
	}

	attendance := api.Group("/attendance", s.schoolScope(), s.requireFeature(domain.FeatAttendance))
	{
		attendance.GET("", s.listAttendance)
		attendance.GET("/class/:classId/date/:date", s.attendanceForClassDate)
		attendance.PUT("/class/:classId/date/:date", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher, domain.RoleStaff), s.saveAttendanceDay)
		attendance.GET("/students/:studentId/history", s.studentAttendanceHistory)
		attendance.GET("/students/:studentId/summary", s.studentAttendanceSummary)
		attendance.POST("/check-in", s.checkIn)
		attendance.POST("/correction", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher), s.attendanceCorrection)
	}

	gate := api.Group("/gate", s.schoolScope(), s.requireFeature(domain.FeatGate))
	{
		gate.GET("/events", s.gateEvents)
		gate.POST("/events", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher, domain.RoleStaff), s.createGateEvent)
		gate.GET("/students/:studentId", s.gateForStudent)
	}

	questions := api.Group("/questions", s.schoolScope())
	{
		questions.GET("", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher, domain.RoleStaff, domain.RoleContentEditor),
			func(c *gin.Context) { sendJSON(c, s.db(c).Questions()) })
		questions.POST("", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher, domain.RoleContentEditor),
			s.requirePlanFeature(domain.FeatQuestionBank), s.createQuestion)
		questions.PATCH("/:id", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher, domain.RoleContentEditor),
			s.requirePlanFeature(domain.FeatQuestionBank), s.updateQuestion)
		questions.DELETE("/:id", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher),
			s.requirePlanFeature(domain.FeatQuestionBank), s.deleteQuestion)
		// AI capture/generation: closed on the API for a school in `manual`
		// marking mode (requireAIMarkingAllowed), the same way the UI hides it.
		ai := questions.Group("/ai", s.requireAIMarkingAllowed())
		ai.GET("/requests", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher, domain.RoleStaff), s.aiRequests)
		ai.POST("/requests", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher),
			s.requirePlanFeature(domain.FeatAIQuestionGen), s.aiRequest)
		ai.POST("/requests/:id/generate", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher),
			s.requirePlanFeature(domain.FeatMarkingAI),
			s.afterSuccess(func(c *gin.Context) { s.recordAIUsage(c, 1, 0) }), s.aiGenerate)
		ai.GET("/requests/:id/ocr", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher), s.aiRequestOCR)
		ai.POST("/requests/:id/publish", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher),
			s.requirePlanFeature(domain.FeatAIQuestionGen), s.aiPublish)
		ai.POST("/requests/:id/reject", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher),
			s.requirePlanFeature(domain.FeatAIQuestionGen), s.aiReject)
	}

	assessments := api.Group("/assessments", s.schoolScope())
	{
		assessments.GET("", s.listAssessments)
		assessments.POST("", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher),
			s.requirePlanFeature(domain.FeatAssessmentsCreate), s.createAssessment)
		// Bulk create with marks (parity Phase 5): many papers, each with its
		// class's marks, one transaction per row and a per-row report.
		assessments.POST("/bulk-create-with-marks", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher), s.requireManualScoresAllowed(), s.bulkCreateAssessmentsWithMarks)
		assessments.PUT("/:id", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher), s.updateAssessment)
		assessments.GET("/:id", s.assessmentDetail)
		// Student-by-student marking: roster status, progress and the
		// whole-paper processing action.
		assessments.GET("/:id/marking-workspace", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher), s.markingWorkspace)
		assessments.POST("/:id/students/:studentId/process", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher),
			s.requirePlanFeature(domain.FeatMarkingAI), s.requireAIMarkingAllowed(), s.processStudentPaper)
		// Printable paper and personalized answer sheet.
		assessments.GET("/:id/paper.pdf", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher), s.assessmentPaperPDF)
		assessments.GET("/:id/students/:studentId/answer-sheet.pdf", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher), s.studentAnswerSheetPDF)
		// Mint a signed, expiring read-only preview link for a draft paper.
		assessments.POST("/:id/draft-link", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher), s.createDraftPreviewLink)
		assessments.POST("/:id/blueprint", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher), s.blueprintGenerate)
		assessments.POST("/:id/submit", s.submitAssessment)
		assessments.POST("/:id/verdicts", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher), s.markVerdicts)

		// Manual score entry (schools that mark on paper). Same RBAC as marking;
		// closed on the API for a school whose markingMode is `ai`.
		scoreWriters := requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher)
		assessments.PUT("/:id/scores/:studentId", scoreWriters, s.requireManualScoresAllowed(),
			s.requirePlanFeature(domain.FeatScoresManual), s.putScore)
		assessments.POST("/:id/scores/bulk", scoreWriters, s.requireManualScoresAllowed(),
			s.requirePlanFeature(domain.FeatScoresBulkUpload), s.bulkScores)
		assessments.GET("/:id/results", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher, domain.RoleStaff), s.assessmentResults)

		// Marking schemes for this assessment
		assessments.POST("/:id/marking-scheme", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher), s.createMarkingScheme)
		assessments.GET("/:id/marking-scheme", s.listMarkingSchemesForAssessment)
		// Download the blank question-import template (CSV).
		assessments.GET("/template/questions", s.downloadQuestionTemplate)
		// Upload a question paper (image/PDF): OCR extracts candidate questions
		// for the teacher to review and confirm.
		assessments.POST("/:id/questions/upload",
			requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher),
			s.uploadQuestions)
	}

	// Marking schemes for assignments (separate from assessment ones)
	assignmentsScheme := api.Group("/assignments/:id/marking-scheme", s.schoolScope())
	{
		assignmentsScheme.POST("", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher), s.createMarkingScheme)
		assignmentsScheme.GET("", s.listMarkingSchemesForAssignment)
	}

	// Global marking scheme operations (by scheme ID)
	ms := api.Group("/marking-schemes", s.schoolScope())
	{
		ms.GET("", s.listMarkingSchemes)
		ms.GET("/:id", s.getMarkingScheme)
		ms.PUT("/:id", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher), s.updateMarkingScheme)
		ms.DELETE("/:id", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher), s.deleteMarkingScheme)
	}

	// Marking drafts (Phase 5): proposals from the matching engine, never
	// marks. Grading is a teacher's action; students, parents and staff
	// have no access.
	drafts := api.Group("/marking-drafts", s.schoolScope(),
		requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher),
		s.requireAIMarkingAllowed())
	{
		// The plan gates new marking work, but never the drafts a teacher
		// already has: reads stay open so a downgrade cannot hide their data.
		drafts.POST("", s.requirePlanFeature(domain.FeatMarkingAI), s.createMarkingDraft)
		drafts.GET("", s.listMarkingDrafts)
		drafts.GET("/:id", s.getMarkingDraft)
		drafts.POST("/:id/finalize", s.requirePlanFeature(domain.FeatMarkingAI), s.finalizeMarkingDraft)
		drafts.POST("/:id/reopen", s.requirePlanFeature(domain.FeatMarkingAI), s.reopenMarkingDraft)
	}

	// AI provider status and spend. Status is safe for teachers (the UI uses
	// it to offer AI drafting); spend is for school leaders.
	api.GET("/ai/status", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin,
		domain.RoleHeadteacher, domain.RoleTeacher), s.aiStatus)
	api.GET("/ai/usage", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin,
		domain.RoleHeadteacher), s.aiUsage)

	api.GET("/submissions", s.schoolScope(), s.listSubmissions)

	analytics := api.Group("/analytics", s.schoolScope())
	{
		analytics.GET("/students/:studentId/results", s.studentResults)
		analytics.GET("/students/:studentId/weak-topics", s.studentWeakTopics)
		analytics.GET("/classes/:classId/gaps", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher, domain.RoleStaff),
			s.requirePlanFeature(domain.FeatAnalyticsClass), s.classGaps)
		analytics.GET("/at-risk", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher, domain.RoleStaff),
			s.requirePlanFeature(domain.FeatAnalyticsClass), s.atRisk)
	}

	// Analytics parity (Phase 4). Everything below is a read-only projection
	// of the gradebook, attendance ledger, staffing and audit chain, except
	// the scoring-profile catalogue (school configuration) and the guarded
	// guardian notification.
	scoring := api.Group("/scoring-profiles", s.schoolScope())
	{
		scoring.GET("", requireRole(analyticsReaders...), s.listScoringProfiles)
		scoring.POST("", requireRole(analyticsManagers...), s.saveScoringProfile)
		scoring.PUT("/:id", requireRole(analyticsManagers...), s.saveScoringProfile)
		scoring.DELETE("/:id", requireRole(analyticsManagers...), s.deleteScoringProfile)
		scoring.PUT("/:id/weights", requireRole(analyticsManagers...), s.updateScoringWeights)
		scoring.POST("/compute", requireRole(analyticsReaders...), s.computeScoringProfile)
		scoring.GET("/department-links", requireRole(analyticsReaders...), s.listScoringLinks)
		scoring.POST("/department-links", requireRole(analyticsManagers...), s.saveScoringLink)
		scoring.PUT("/department-links/:id", requireRole(analyticsManagers...), s.saveScoringLink)
		scoring.DELETE("/department-links/:id", requireRole(analyticsManagers...), s.deleteScoringLink)
	}

	mock := api.Group("/mock-analysis", s.schoolScope(), requireRole(analyticsReaders...))
	{
		mock.GET("/school", s.mockAnalysisSchool)
		mock.GET("/classes/:id", s.mockAnalysisClass)
		mock.GET("/students/:id", s.mockAnalysisStudent)
	}

	classAnalysis := api.Group("/class-analysis", s.schoolScope(), requireRole(analyticsReaders...))
	{
		classAnalysis.GET("/overview", s.classAnalysisOverview)
		classAnalysis.GET("/assessment-statistics", s.classAssessmentStatistics)
		classAnalysis.GET("/subjects", s.classSubjectPerformance)
		classAnalysis.GET("/assessment-types", s.classAssessmentTypes)
		classAnalysis.GET("/attendance-breakdown", s.requireFeature(domain.FeatAttendance), s.classAttendanceBreakdown)
		classAnalysis.GET("/attendance-trends", s.requireFeature(domain.FeatAttendance), s.classAttendanceTrends)
		classAnalysis.GET("/performance-trends", s.classPerformanceTrends)
		classAnalysis.GET("/student-rankings", s.classStudentRankings)
	}

	api.GET("/student-analysis", s.schoolScope(),
		requireRole(analyticsReaders...), s.studentAnalysis)

	teacherReport := api.Group("/teacher-report", s.schoolScope(),
		requireRole(analyticsManagers...))
	{
		teacherReport.GET("/overview", s.teacherReportOverview)
		teacherReport.GET("/teachers", s.teacherReportTeachers)
		teacherReport.GET("/by-teacher", s.teacherReportByTeacher)
		teacherReport.GET("/by-teacher/export", s.teacherReportExport)
	}

	api.GET("/activity", s.schoolScope(),
		requireRole(activityReaders...), s.activityFeed)
	api.GET("/activity/analytics", s.schoolScope(),
		requireRole(activityReaders...), s.activityAnalytics)

	// Assessment analytics live under /assessments; Gin orders the static
	// segments above the /:id parameter route.
	assessmentsAnalytics := requireRole(analyticsReaders...)
	assessments.GET("/analytics/frequency", assessmentsAnalytics, s.assessmentFrequency)
	assessments.GET("/score-progress/grouped", assessmentsAnalytics, s.assessmentScoreProgress)
	assessments.GET("/:id/term-analysis", assessmentsAnalytics, s.assessmentTermAnalysis)
	assessments.GET("/:id/student/:studentId", assessmentsAnalytics, s.assessmentStudentAnalysis)
	assessments.POST("/notify",
		requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher),
		s.notifyGuardians)

	interventions := api.Group("/interventions", s.schoolScope())
	{
		interventions.GET("", s.listInterventions)
		interventions.GET("/students/:studentId", s.interventionsForStudent)
		interventions.POST("", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher), s.createIntervention)
		interventions.POST("/:id/status", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher), s.updateInterventionStatus)
		interventions.POST("/:id/reassessment", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher), s.attachReassessment)
		interventions.GET("/:id/improvement", s.interventionImprovement)
	}

	comm := api.Group("", s.schoolScope())
	{
		comm.GET("/announcements", s.listAnnouncements)
		comm.POST("/announcements", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher, domain.RoleStaff), s.requireFeature(domain.FeatAnnouncements), s.createAnnouncement)
		comm.DELETE("/announcements/:id", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher, domain.RoleStaff), s.requireFeature(domain.FeatAnnouncements), s.deleteAnnouncement)
		comm.GET("/messages", s.listMessages)
		comm.POST("/messages", s.sendMessage)
		comm.POST("/messages/:id/receipt", s.messageReceipt)
		comm.GET("/notifications", s.listNotifications)
		comm.GET("/notifications/unread", s.unreadNotifications)
		comm.POST("/notifications/:id/read", s.markNotificationRead)
		comm.POST("/notifications/read-all", s.markAllNotificationsRead)
	}

	assignments := api.Group("/assignments", s.schoolScope())
	{
		assignments.GET("", s.listAssignments)
		assignments.POST("", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher), s.createAssignment)
		assignments.DELETE("/:id", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher), s.deleteAssignment)
		assignments.POST("/:id/complete", requireRole(domain.RoleStudent), s.completeAssignment)
		assignments.DELETE("/:id/complete", requireRole(domain.RoleStudent), s.uncompleteAssignment)
	}

	// Collections stored for the client without a modelled table (records.go).
	records := api.Group("/records", s.schoolScope())
	{
		records.GET("/:kind", s.listRecords)
		records.PUT("/:kind/:id", s.saveRecord)
		records.DELETE("/:kind/:id", s.deleteRecord)
	}
	api.PUT("/scans/:id/image", s.schoolScope(), s.putScanImage)
	api.GET("/scans/:id/image", s.schoolScope(), s.getScanImage)

	// Assignment submissions carry any number of photographed pages, so each
	// page has its own photo under a composite key (see submissionPageKey).
	// Same scope and write rules as a scan — see putScanImage.
	api.PUT("/assignment-submissions/:id/pages/:page/image", s.schoolScope(),
		s.putSubmissionPageImage)
	api.GET("/assignment-submissions/:id/pages/:page/image", s.schoolScope(),
		s.getSubmissionPageImage)

	// Fees (client: lib/features/fees). The device pushes payments from its
	// sync outbox; the reads are scoped per student inside the handlers (see
	// studentVisible) so a parent or a pupil sees only their own money. The
	// role allow-list on a write is IsSchoolStaff() — the same five roles the
	// client's fee screens gate the "Record payment" affordance on, so the API
	// never rejects an action the app just offered, nor accepts one it hides.
	payments := api.Group("/payments", s.schoolScope(), s.requireFeature(domain.FeatFees))
	{
		payments.GET("", s.listPayments)
		payments.POST("", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher, domain.RoleStaff, domain.RoleAccountant), s.createPayment)
	}

	// Invoices are the bill, payments against it are the money — the two
	// halves of one fee screen, hence the same scoping and the same write
	// allow-list as /payments above.
	invoices := api.Group("/invoices", s.schoolScope(), s.requireFeature(domain.FeatFees))
	{
		invoices.GET("", s.listInvoices)
		invoices.GET("/:id", s.invoiceDetail)
		invoices.POST("", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher, domain.RoleStaff, domain.RoleAccountant), s.createInvoice)
	}

	// Finance configuration (parity Phase 2): the fee type catalogue and the
	// published fee structures, plus bulk invoice generation/voiding. Leaders
	// and the bursar may write; teachers and support staff may read the
	// catalogue so a payment screen can name a charge.
	fees := api.Group("/fees", s.schoolScope(), s.requireFeature(domain.FeatFees))
	{
		fees.GET("/types", requireRole(financeReaders...), s.listFeeTypes)
		fees.POST("/types", requireRole(financeManagers...), s.saveFeeType)
		fees.PUT("/types/:id", requireRole(financeManagers...), s.saveFeeType)
		fees.DELETE("/types/:id", requireRole(financeManagers...), s.deleteFeeType)

		fees.GET("/structures", requireRole(financeReaders...), s.listFeeStructures)
		fees.POST("/structures", requireRole(financeManagers...), s.saveFeeStructure)
		fees.POST("/structures/bulk", requireRole(financeManagers...), s.bulkFeeStructures)
		fees.PUT("/structures/:id", requireRole(financeManagers...), s.saveFeeStructure)
		fees.DELETE("/structures/:id", requireRole(financeManagers...), s.deleteFeeStructure)

		fees.POST("/invoices/bulk-generate", requireRole(financeManagers...), s.bulkGenerateInvoices)
		fees.POST("/invoices/bulk-void", requireRole(financeManagers...), s.bulkVoidInvoices)
	}

	// Fee analytics (parity Phase 2): read-only projections of the same
	// ledger. Teachers and support staff are excluded — this is a school-wide
	// money view, not a classroom one.
	feeAnalytics := api.Group("/fees-analytics", s.schoolScope(), s.requireFeature(domain.FeatFees))
	{
		feeAnalytics.GET("/overview", requireRole(financeManagers...), s.feesOverview)
		feeAnalytics.GET("/by-class", requireRole(financeManagers...), s.feesByClass)
		feeAnalytics.GET("/by-fee-type", requireRole(financeManagers...), s.feesByType)
		feeAnalytics.GET("/outstanding-balances", requireRole(financeManagers...), s.feesOutstandingBalances)
		feeAnalytics.GET("/payment-trends", requireRole(financeManagers...), s.feesPaymentTrends)
	}

	// Canteen (parity Phase 6a). A prepaid purse per pupil per term with an
	// append-only ledger; balance is always derived. Reads follow the fees
	// per-pupil scope (staff see all, a family sees its own), while moving
	// money and the school-wide arrears view are finance actions. Static
	// routes are registered before /:id so /exports and /initialize are not
	// read as an account id.
	canteen := api.Group("/canteen", s.schoolScope(), s.requireFeature(domain.FeatFees))
	{
		canteen.GET("/accounts", s.listCanteenAccounts)
		canteen.GET("/accounts/export", requireRole(canteenManagers...), s.exportCanteenAccounts)
		canteen.POST("/accounts", requireRole(canteenWriters...), s.saveCanteenAccount)
		canteen.POST("/accounts/initialize", requireRole(canteenManagers...), s.initializeCanteenAccounts)
		canteen.GET("/accounts/:id", s.canteenAccountDetail)

		canteen.GET("/term-fees", requireRole(canteenManagers...), s.listCanteenTermFees)
		canteen.POST("/term-fees", requireRole(canteenManagers...), s.saveCanteenTermFee)
		canteen.DELETE("/term-fees/:id", requireRole(canteenManagers...), s.deleteCanteenTermFee)

		canteen.POST("/top-ups", requireRole(canteenWriters...), s.canteenTopUp)

		canteen.GET("/transactions", s.listCanteenTransactions)
		canteen.GET("/transactions/export", requireRole(canteenManagers...), s.exportCanteenTransactions)
		canteen.POST("/transactions", requireRole(canteenWriters...), s.createCanteenTransaction)
		canteen.POST("/transactions/bulk", requireRole(canteenWriters...), s.bulkCanteenTransactions)
	}

	// Canteen analytics (parity Phase 6a): thirteen read-only projections of
	// the same ledger. Leaders and the bursar only — arrears across classes
	// is a school-wide money view.
	canteenAnalytics := api.Group("/canteen-analytics", s.schoolScope(),
		s.requireFeature(domain.FeatFees), requireRole(canteenManagers...))
	{
		canteenAnalytics.GET("/overview", s.canteenOverview)
		canteenAnalytics.GET("/by-class", s.canteenByClass)
		canteenAnalytics.GET("/by-payment-method", s.canteenByPaymentMethod)
		canteenAnalytics.GET("/owing-by-group", s.canteenOwingByGroup)
		canteenAnalytics.GET("/owing-report", s.canteenOwingReport)
		canteenAnalytics.GET("/owing-students", s.canteenOwingStudents)
		canteenAnalytics.GET("/owing-summary", s.canteenOwingSummary)
		canteenAnalytics.GET("/top-funded-students", s.canteenTopFundedStudents)
		canteenAnalytics.GET("/transaction-trends", s.canteenTransactionTrends)
		canteenAnalytics.GET("/summary-by-term", s.canteenSummaryByTerm)
		canteenAnalytics.GET("/student-term-report", s.canteenStudentTermReport)
		canteenAnalytics.GET("/batch-student-report", s.canteenBatchStudentReport)
		canteenAnalytics.GET("/by-status", s.canteenByStatus)
	}

	// Inventory (parity Phase 6b). The catalogue, batches, movements,
	// discounts and sales of the school shop. Stock is only ever the fold of
	// append-only movements; a sale writes its stock-out rows in the same
	// transaction. Support staff may read the catalogue and run the counter;
	// configuring it and reading the school-wide money views stay with
	// leaders and the bursar. Static routes precede /:id so /export and
	// /reports are not read as a product id.
	inventory := api.Group("/inventory", s.schoolScope(), s.requireFeature(domain.FeatFees))
	{
		inventory.GET("/categories", requireRole(inventoryReaders...), s.listInventoryCategories)
		inventory.POST("/categories", requireRole(inventoryManagers...), s.saveInventoryCategory)
		inventory.PUT("/categories/:id", requireRole(inventoryManagers...), s.saveInventoryCategory)
		inventory.DELETE("/categories/:id", requireRole(inventoryManagers...), s.deleteInventoryCategory)

		inventory.GET("/products", requireRole(inventoryReaders...), s.listInventoryProducts)
		inventory.GET("/products/export", requireRole(inventoryManagers...), s.exportInventoryProducts)
		inventory.POST("/products", requireRole(inventoryManagers...), s.saveInventoryProduct)
		inventory.GET("/products/:id", requireRole(inventoryReaders...), s.inventoryProductDetail)
		inventory.PUT("/products/:id", requireRole(inventoryManagers...), s.saveInventoryProduct)
		inventory.DELETE("/products/:id", requireRole(inventoryManagers...), s.deleteInventoryProduct)

		inventory.GET("/batches", requireRole(inventoryReaders...), s.listInventoryBatches)
		inventory.POST("/batches", requireRole(inventoryWriters...), s.saveInventoryBatch)

		inventory.GET("/movements", requireRole(inventoryReaders...), s.listInventoryMovements)
		inventory.GET("/movements/export", requireRole(inventoryManagers...), s.exportInventoryMovements)
		inventory.POST("/movements", requireRole(inventoryWriters...), s.createInventoryMovement)

		inventory.GET("/groups", requireRole(inventoryReaders...), s.listInventoryGroups)
		inventory.POST("/groups", requireRole(inventoryManagers...), s.saveInventoryGroup)
		inventory.PUT("/groups/:id", requireRole(inventoryManagers...), s.saveInventoryGroup)
		inventory.DELETE("/groups/:id", requireRole(inventoryManagers...), s.deleteInventoryGroup)

		inventory.GET("/discounts", requireRole(inventoryReaders...), s.listInventoryDiscounts)
		inventory.POST("/discounts", requireRole(inventoryManagers...), s.saveInventoryDiscount)
		inventory.PUT("/discounts/:id", requireRole(inventoryManagers...), s.saveInventoryDiscount)
		inventory.DELETE("/discounts/:id", requireRole(inventoryManagers...), s.deleteInventoryDiscount)

		inventory.GET("/sales", requireRole(inventoryReaders...), s.listInventorySales)
		inventory.GET("/sales/export", requireRole(inventoryManagers...), s.exportInventorySales)
		inventory.POST("/sales", requireRole(inventoryWriters...), s.sellInventory)
		inventory.GET("/sales/:id", requireRole(inventoryReaders...), s.inventorySaleDetail)

		inventory.GET("/reports/stock", requireRole(inventoryManagers...), s.inventoryStockReport)
		inventory.GET("/reports/low-stock", requireRole(inventoryManagers...), s.inventoryLowStockReport)
	}

	// Inventory analytics (parity Phase 6b): four read-only projections of
	// the same catalogue, movement fold and sales. Leaders and the bursar only.
	inventoryAnalytics := api.Group("/inventory-analytics", s.schoolScope(),
		s.requireFeature(domain.FeatFees), requireRole(inventoryManagers...))
	{
		inventoryAnalytics.GET("/overview", s.inventoryOverview)
		inventoryAnalytics.GET("/by-category", s.inventoryByCategory)
		inventoryAnalytics.GET("/sales-trends", s.inventorySalesTrends)
		inventoryAnalytics.GET("/top-products", s.inventoryTopProducts)
	}

	// Retail POS (parity Phase 6c). The counter sells from the Phase 6b
	// catalogue but posts money as well as stock: a sale writes its stock-out
	// rows and its till movement in one transaction. Support staff may run the
	// counter and read the register; promotions, the drawer view and exports
	// stay with leaders and the bursar. Static routes precede /:id so /export
	// is not read as a sale id.
	retail := api.Group("/retail", s.schoolScope(), s.requireFeature(domain.FeatFees))
	{
		retail.GET("/discounts", requireRole(retailWriters...), s.listRetailDiscounts)
		retail.POST("/discounts", requireRole(retailManagers...), s.saveRetailDiscount)
		retail.PUT("/discounts/:id", requireRole(retailManagers...), s.saveRetailDiscount)
		retail.DELETE("/discounts/:id", requireRole(retailManagers...), s.deleteRetailDiscount)

		retail.GET("/sales", requireRole(retailReaders...), s.listRetailSales)
		retail.GET("/sales/export", requireRole(retailManagers...), s.exportRetailSales)
		retail.POST("/sales", requireRole(retailWriters...), s.sellRetail)
		retail.GET("/sales/:id", requireRole(retailReaders...), s.retailSaleDetail)

		retail.GET("/till", requireRole(retailManagers...), s.retailTill)
	}

	// OMR bubble sheets (parity Phase 6d). Templates are shared document
	// layouts, so leaders own them; teachers run the paper — create the
	// assessment, key it, scan sheets and review the readings; support staff
	// assist exams and the education authority observes, so both may read the
	// results but not change them. The feature gate is the academic one: a
	// school that cannot create assessments cannot scan them either.
	// `/jobs` is a list rather than an assessment sub-resource because a sheet
	// is uploaded against a key, not a paper.
	omrGroup := api.Group("/omr", s.schoolScope(),
		s.requireFeature(domain.FeatAssessmentsCreate))
	{
		omrGroup.GET("/templates", requireRole(omrReaders...), s.listOmrTemplates)
		omrGroup.POST("/templates", requireRole(omrManagers...), s.saveOmrTemplate)
		omrGroup.GET("/templates/:id", requireRole(omrReaders...), s.omrTemplateDetail)
		omrGroup.PUT("/templates/:id", requireRole(omrManagers...), s.saveOmrTemplate)
		omrGroup.DELETE("/templates/:id", requireRole(omrManagers...), s.deactivateOmrTemplate)
		omrGroup.GET("/templates/:id/sheet", requireRole(omrReaders...), s.omrTemplateSheet)

		omrGroup.GET("/assessments", requireRole(omrReaders...), s.listOmrAssessments)
		omrGroup.POST("/assessments", requireRole(omrWriters...), s.saveOmrAssessment)
		omrGroup.GET("/assessments/:id", requireRole(omrReaders...), s.omrAssessmentDetail)
		omrGroup.PUT("/assessments/:id", requireRole(omrWriters...), s.saveOmrAssessment)
		omrGroup.DELETE("/assessments/:id", requireRole(omrWriters...), s.deleteOmrAssessment)
		omrGroup.GET("/assessments/:id/roster", requireRole(omrReaders...), s.omrRoster)
		omrGroup.POST("/assessments/:id/scores", requireRole(omrWriters...), s.saveOmrScore)
		omrGroup.POST("/assessments/:id/scores/bulk", requireRole(omrWriters...), s.saveOmrScoresBulk)
		omrGroup.GET("/assessments/:id/analytics", requireRole(omrReaders...), s.omrAnalytics)

		omrGroup.GET("/answer-keys", requireRole(omrReaders...), s.listOmrAnswerKeys)
		omrGroup.POST("/answer-keys", requireRole(omrWriters...), s.saveOmrAnswerKey)
		omrGroup.PUT("/answer-keys/:id", requireRole(omrWriters...), s.saveOmrAnswerKey)
		omrGroup.DELETE("/answer-keys/:id", requireRole(omrWriters...), s.deleteOmrAnswerKey)

		omrGroup.GET("/jobs", requireRole(omrReaders...), s.listOmrJobs)
		omrGroup.POST("/jobs", requireRole(omrWriters...), s.createOmrJob)
		omrGroup.GET("/jobs/:id", requireRole(omrReaders...), s.omrJobDetail)
		omrGroup.POST("/jobs/:id/retry", requireRole(omrWriters...), s.retryOmrJob)

		omrGroup.GET("/results/:id", requireRole(omrReaders...), s.omrResultDetail)
		omrGroup.POST("/results/:id/review", requireRole(omrWriters...), s.reviewOmrJob)
	}

	// Compliance reports (parity Phase 6e). A report is a stored snapshot of
	// data the school already holds, and its CSV download is the one export
	// path — the GES EMIS return is a report type, not a second endpoint.
	// Generating a return is a leader's filing; support staff prepare the
	// census and the education authority inspects it, so both may read.
	// School-wide, so it is gated like the other school projections.
	compliance := api.Group("/compliance", s.schoolScope(),
		s.requireFeature(domain.FeatAnalyticsSchool))
	{
		compliance.GET("/reports", requireRole(complianceReaders...), s.listComplianceReports)
		compliance.POST("/reports", requireRole(complianceManagers...), s.generateComplianceReport)
		compliance.GET("/reports/:id", requireRole(complianceReaders...), s.complianceReportDetail)
		compliance.GET("/reports/:id/download", requireRole(complianceReaders...), s.downloadComplianceReport)
	}

	reports := api.Group("/reports", s.schoolScope())
	{
		reports.GET("/students/:studentId/report-card", s.studentReportCard)
		reports.GET("/assessments/:id/class-results", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher, domain.RoleStaff), s.classResultsReport)
		// Score sheet (gradebook) for a class + subject in a term; same RBAC.
		reports.GET("/score-sheet", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher, domain.RoleStaff),
			s.requirePlanFeature(domain.FeatScoreSheet), s.scoreSheetReport)
		// Feedback from finalized AI-assisted marking (marking_reports.go):
		// a student's own report follows the report card's visibility, a
		// class aggregate the class-results roles; a teacher sees only their
		// own class in both.
		reports.GET("/marking/students/:studentId", s.studentMarkingFeedback)
		reports.GET("/marking/classes/:classId", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher, domain.RoleTeacher, domain.RoleStaff), s.classMarkingFeedback)
	}

	// Records, report cards & transcripts (parity Phase 3).
	//
	// A transcript is an official document: teachers generate and read their
	// own class's, while batch generation and revocation are release decisions
	// left to leaders. Publishing a report card and a class batch export are
	// likewise leaders-only; reading a published card follows the usual staff
	// read scope. Templates are shared configuration, remarks are shared
	// content a teacher may add to.
	transcripts := api.Group("/transcripts", s.schoolScope())
	{
		transcripts.GET("", requireRole(reportReaders...), s.listTranscripts)
		transcripts.POST("", requireRole(reportWriters...), s.generateTranscript)
		transcripts.GET("/preview", requireRole(reportReaders...), s.transcriptPreview)
		transcripts.GET("/batches", requireRole(reportManagers...), s.listTranscriptBatches)
		transcripts.POST("/batches", requireRole(reportManagers...), s.generateTranscriptBatch)
		transcripts.GET("/batches/:id/zip", requireRole(reportManagers...), s.transcriptBatchZIP)
		transcripts.GET("/:id", requireRole(reportReaders...), s.getTranscript)
		transcripts.GET("/:id/pdf", requireRole(reportReaders...), s.transcriptPDF)
		transcripts.POST("/:id/revoke", requireRole(reportManagers...), s.revokeTranscript)
	}

	reportCards := api.Group("/report-cards", s.schoolScope())
	{
		reportCards.GET("", requireRole(reportReaders...), s.listPublishedReportCards)
		reportCards.GET("/stale", requireRole(reportManagers...), s.staleReportCards)
		reportCards.POST("/publish", requireRole(reportManagers...), s.publishReportCard)
		reportCards.POST("/batch-pdf", requireRole(reportManagers...), s.batchReportCardPDF)
		reportCards.GET("/preview/pdf", requireRole(reportReaders...), s.previewReportCardPDF)
		reportCards.POST("/independent/preview", requireRole(reportReaders...), s.independentReportPreview)
		reportCards.POST("/independent/pdf", requireRole(reportReaders...), s.independentReportPDF)
		reportCards.GET("/:id", requireRole(reportReaders...), s.getPublishedReportCard)
		reportCards.GET("/:id/pdf", requireRole(reportReaders...), s.publishedReportCardPDF)
	}

	cardTemplates := api.Group("/report-card-templates", s.schoolScope())
	{
		cardTemplates.GET("", requireRole(reportReaders...), s.listReportCardTemplates)
		cardTemplates.POST("", requireRole(reportManagers...), s.saveReportCardTemplate)
		cardTemplates.PUT("/:id", requireRole(reportManagers...), s.saveReportCardTemplate)
		cardTemplates.DELETE("/:id", requireRole(reportManagers...), s.deleteReportCardTemplate)
	}

	cardRemarks := api.Group("/report-card-remarks", s.schoolScope())
	{
		cardRemarks.GET("", requireRole(reportReaders...), s.listReportCardRemarks)
		cardRemarks.POST("", requireRole(reportWriters...), s.saveReportCardRemark)
		cardRemarks.PUT("/:id", requireRole(reportWriters...), s.saveReportCardRemark)
		cardRemarks.DELETE("/:id", requireRole(reportWriters...), s.deleteReportCardRemark)
	}

	audit := api.Group("/audit", s.schoolScope(), s.requireFeature(domain.FeatAudit))
	audit.GET("", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher),
		func(c *gin.Context) { sendJSON(c, s.db(c).AuditLogs()) })
	// Tamper-evidence: recompute the hash chain and report whether it is intact.
	audit.GET("/verify", requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher),
		func(c *gin.Context) {
			logs := s.db(c).AuditLogs()
			ok, brokenAt := domain.VerifyAuditChain(logs)
			sendJSON(c, gin.H{"valid": ok, "entries": len(logs), "brokenAt": brokenAt})
		})

	return r
}
