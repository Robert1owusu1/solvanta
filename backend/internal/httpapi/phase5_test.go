package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
	"solvanta/backend/internal/store"
	"solvanta/backend/internal/webpush"
)

// phase5Server returns both the server (so a test can reach its store and
// web-push client) and its router.
func phase5Server(t *testing.T) (*Server, http.Handler) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	s, err := NewServer(store.New(), Config{Secret: "phase5-test-secret"})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	return s, s.Router()
}

func bearerTok(tok string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + tok}
}

func decodeRec(t *testing.T, rec *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
}

func userIDByEmail(st store.Store, email string) string {
	for _, u := range st.Users() {
		if strings.EqualFold(u.Email, email) {
			return u.ID
		}
	}
	return ""
}

// --- Notification preferences ---

func TestNotificationPreferencesDefaultOnAndPersist(t *testing.T) {
	s, r := phase5Server(t)
	parent := login(t, r, "ama.owusu@school.gh", "parent123")

	rec := do(r, "GET", "/api/notifications/preferences", "", bearerTok(parent))
	if rec.Code != http.StatusOK {
		t.Fatalf("defaults: %d %s", rec.Code, rec.Body.String())
	}
	var got struct {
		Preferences domain.NotificationPreferences `json:"preferences"`
	}
	decodeRec(t, rec, &got)
	for name, on := range map[string]bool{
		"inApp": got.Preferences.InApp, "push": got.Preferences.Push,
		"email": got.Preferences.Email, "sms": got.Preferences.SMS,
	} {
		if !on {
			t.Fatalf("default %s = false, want true", name)
		}
	}

	// A partial update changes one channel and leaves the rest alone.
	rec = do(r, "PUT", "/api/notifications/preferences",
		`{"sms":false,"kinds":{"feeReminder":false}}`, bearerTok(parent))
	if rec.Code != http.StatusOK {
		t.Fatalf("update: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(r, "GET", "/api/notifications/preferences", "", bearerTok(parent))
	decodeRec(t, rec, &got)
	if got.Preferences.SMS {
		t.Fatal("sms stayed on after being turned off")
	}
	if !got.Preferences.InApp || !got.Preferences.Push || !got.Preferences.Email {
		t.Fatalf("unrelated channels changed: %+v", got.Preferences)
	}
	if got.Preferences.Allows("feeReminder", domain.ChannelSMS) {
		t.Fatal("per-kind override did not suppress the fee reminder")
	}
	if !got.Preferences.Allows("reportCard", domain.ChannelInApp) {
		t.Fatal("report card notification should still be allowed in-app")
	}

	// The setting is stored per account, so a second login sees it too.
	rec = do(r, "GET", "/api/notifications/preferences", "",
		bearerTok(login(t, r, "ama.owusu@school.gh", "parent123")))
	decodeRec(t, rec, &got)
	if got.Preferences.SMS {
		t.Fatal("preferences did not survive a fresh sign-in")
	}

	_ = s
}

func TestNotifyHonoursInAppPreference(t *testing.T) {
	s, r := phase5Server(t)
	parentTok := login(t, r, "ama.owusu@school.gh", "parent123")
	home, err := s.tenants.For(domain.DefaultSchoolID())
	if err != nil {
		t.Fatal(err)
	}
	parentID := userIDByEmail(home, "ama.owusu@school.gh")
	if parentID == "" {
		t.Fatal("parent not found")
	}
	if rec := do(r, "PUT", "/api/notifications/preferences", `{"inApp":false,"push":false}`,
		bearerTok(parentTok)); rec.Code != http.StatusOK {
		t.Fatalf("update: %d %s", rec.Code, rec.Body.String())
	}

	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("GET", "/api/x", nil)
	c.Set(ctxStoreKey, home)
	before := len(home.Notifications())
	s.notify(c, parentID, domain.NotifSystem, "Silent", "nothing to see", "")
	after := home.Notifications()
	if len(after) != before {
		t.Fatalf("in-app notification was written despite the preference (%d → %d)", before, len(after))
	}
}

// --- Web push subscriptions ---

func TestWebPushSubscribeStatusAndOwnerIsolation(t *testing.T) {
	s, r := phase5Server(t)
	if status := do(r, "GET", "/api/notifications/push/status", "",
		bearerTok(login(t, r, "ama.owusu@school.gh", "parent123"))); status.Code != http.StatusOK {
		t.Fatalf("status: %d", status.Code)
	} else {
		var body struct {
			Enabled bool `json:"enabled"`
		}
		decodeRec(t, status, &body)
		if body.Enabled {
			t.Fatal("web push reported enabled without VAPID keys")
		}
	}

	// Turn web push on for this server instance (the key itself is never used
	// here; subscribe only stores the endpoint).
	s.webPush = &webpush.Client{PublicKey: "Bpub", Subject: "mailto:test@example.com"}
	parent := login(t, r, "ama.owusu@school.gh", "parent123")
	student := login(t, r, "kojo.owusu@school.gh", "student123")

	sub := `{"endpoint":"https://push.example.net/abc","keys":{"p256dh":"Bkey","auth":"Bauth"},` +
		`"userAgent":"TestBrowser","platform":"web"}`
	rec := do(r, "POST", "/api/notifications/push/subscribe", sub, bearerTok(parent))
	if rec.Code != http.StatusOK {
		t.Fatalf("subscribe: %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		ID string `json:"id"`
	}
	decodeRec(t, rec, &created)
	if created.ID == "" {
		t.Fatal("subscribe returned no id")
	}

	rec = do(r, "GET", "/api/notifications/push/status", "", bearerTok(parent))
	var status struct {
		Enabled       bool `json:"enabled"`
		Subscribed    bool `json:"subscribed"`
		Count         int  `json:"count"`
		Subscriptions []struct {
			ID string `json:"id"`
		} `json:"subscriptions"`
	}
	decodeRec(t, rec, &status)
	if !status.Enabled || !status.Subscribed || status.Count != 1 {
		t.Fatalf("status after subscribe = %+v", status)
	}
	if strings.Contains(rec.Body.String(), "push.example.net") {
		t.Fatal("the endpoint (a capability URL) was echoed back to the client")
	}

	// The student cannot delete the parent's endpoint.
	if rec := do(r, "POST", "/api/notifications/push/unsubscribe",
		`{"id":"`+created.ID+`"}`, bearerTok(student)); rec.Code != http.StatusNotFound {
		t.Fatalf("cross-owner unsubscribe: got %d, want 404", rec.Code)
	}
	if rec := do(r, "POST", "/api/notifications/push/unsubscribe",
		`{"id":"`+created.ID+`"}`, bearerTok(parent)); rec.Code != http.StatusOK {
		t.Fatalf("unsubscribe: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(r, "GET", "/api/notifications/push/status", "", bearerTok(parent))
	decodeRec(t, rec, &status)
	if status.Count != 0 {
		t.Fatalf("subscription survived unsubscribe: %+v", status)
	}

	// A non-https endpoint is refused rather than stored.
	if rec := do(r, "POST", "/api/notifications/push/subscribe",
		`{"endpoint":"http://insecure.example/x","keys":{"p256dh":"k","auth":"a"}}`,
		bearerTok(parent)); rec.Code != http.StatusBadRequest {
		t.Fatalf("insecure endpoint: got %d, want 400", rec.Code)
	}
}

// --- Bulk assessment creation with marks ---

func TestBulkCreateAssessmentsWithMarksPerRowReport(t *testing.T) {
	s, r := phase5Server(t)
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")
	body := `{"rows":[` +
		`{"assessment":{"title":"Bulk Quiz A","type":"quiz","subjectId":"MATH","classId":"JHS2A","maxScore":10},` +
		`"scores":[{"studentId":"STU-001","score":7},{"studentId":"STU-002","score":8.5}]},` +
		`{"assessment":{"title":"Bulk Quiz B","type":"quiz","subjectId":"MATH","classId":"JHS2A","maxScore":10},` +
		`"scores":[{"studentId":"STU-NOT-REAL","score":5}]}` +
		`]}`
	rec := do(r, "POST", "/api/assessments/bulk-create-with-marks", body, bearerTok(teacher))
	if rec.Code != http.StatusOK {
		t.Fatalf("bulk create: %d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Created int `json:"created"`
		Failed  int `json:"failed"`
		Results []struct {
			Index        int      `json:"index"`
			Status       string   `json:"status"`
			AssessmentID string   `json:"assessmentId"`
			Errors       []string `json:"errors"`
			Marks        int      `json:"marks"`
		} `json:"results"`
	}
	decodeRec(t, rec, &resp)
	if resp.Created != 1 || resp.Failed != 1 {
		t.Fatalf("report = %+v, want 1 created / 1 failed", resp)
	}
	if resp.Results[0].Status != "created" || resp.Results[0].Marks != 2 {
		t.Fatalf("row 0 = %+v", resp.Results[0])
	}
	if resp.Results[1].Status != "error" || len(resp.Results[1].Errors) == 0 {
		t.Fatalf("row 1 = %+v", resp.Results[1])
	}

	home, _ := s.tenants.For(domain.DefaultSchoolID())
	a, ok := home.AssessmentByID(resp.Results[0].AssessmentID)
	if !ok {
		t.Fatal("created assessment missing from the store")
	}
	if a.Title != "Bulk Quiz A" || a.Type != "quiz" {
		t.Fatalf("stored assessment = %+v", a)
	}
	sub, ok := home.SubmissionFor(a.ID, "STU-001")
	if !ok || sub.Earned != 7 || sub.Source != domain.SourceManual {
		t.Fatalf("mark row = %+v (found=%v)", sub, ok)
	}
	if _, ok := home.SubmissionFor(a.ID, "STU-002"); !ok {
		t.Fatal("second pupil's mark was not saved")
	}

	// The rejected row left nothing behind.
	assessments, _ := json.Marshal(home.Assessments())
	if strings.Contains(string(assessments), "Bulk Quiz B") {
		t.Fatal("a rejected row created an assessment")
	}

	audit, _ := json.Marshal(home.AuditLogs())
	if !strings.Contains(string(audit), "assessment.bulk_create") ||
		!strings.Contains(string(audit), "score.manual") {
		t.Fatal("bulk create did not audit the assessment and its marks")
	}

	// When every row fails the response is a failure, so the offline queue
	// does not drop the upload as accepted.
	allBad := `{"rows":[{"assessment":{"title":"Bulk Bad","type":"quiz",` +
		`"subjectId":"MATH","classId":"JHS2A","maxScore":10},"scores":[{"studentId":"STU-NOT-REAL","score":1}]}]}`
	if rec := do(r, "POST", "/api/assessments/bulk-create-with-marks", allBad,
		bearerTok(teacher)); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("all-bad upload: got %d, want 422", rec.Code)
	}
}

// --- Public draft preview ---

func TestDraftPreviewIsSignedExpiringAndRedacted(t *testing.T) {
	s, r := phase5Server(t)
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")
	rec := do(r, "POST", "/api/assessments/ASSMT-MAT-HALF/draft-link", `{"expiresInHours":2}`,
		bearerTok(teacher))
	if rec.Code != http.StatusOK {
		t.Fatalf("mint: %d %s", rec.Code, rec.Body.String())
	}
	var link struct {
		Token string `json:"token"`
		Path  string `json:"path"`
	}
	decodeRec(t, rec, &link)
	if link.Token == "" {
		t.Fatal("no token")
	}

	// No Authorization header: the link itself is the credential.
	rec = do(r, "GET", link.Path, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body.String())
	}
	var preview struct {
		Preview    bool `json:"preview"`
		SchoolName string
		Assessment struct {
			Title     string `json:"title"`
			Questions []struct {
				Prompt        string `json:"prompt"`
				CorrectAnswer string `json:"correctAnswer"`
				MarkingScheme string `json:"markingScheme"`
			} `json:"questions"`
		} `json:"assessment"`
	}
	decodeRec(t, rec, &preview)
	if !preview.Preview || preview.Assessment.Title == "" {
		t.Fatalf("preview body = %+v", preview)
	}
	for _, q := range preview.Assessment.Questions {
		if q.CorrectAnswer != "" || q.MarkingScheme != "" {
			t.Fatalf("answer key leaked in a public preview: %+v", q)
		}
	}
	if strings.Contains(rec.Body.String(), "STU-") || strings.Contains(rec.Body.String(), "earned") {
		t.Fatal("public preview leaked pupil data")
	}

	// A tampered signature is rejected.
	tampered := link.Token[:len(link.Token)-1] + flipLast(link.Token)
	if rec := do(r, "GET", "/api/public/assessments/drafts/preview?token="+tampered, "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("tampered token: got %d, want 404", rec.Code)
	}

	// An expired token is rejected even though its signature is valid.
	expired := s.signDraft(draftClaims{
		School: domain.DefaultSchoolID(), Assessment: "ASSMT-MAT-HALF",
		Exp: time.Now().Add(-time.Minute).Unix(), Iat: time.Now().Add(-time.Hour).Unix(),
		Jti: "expired-test",
	})
	if rec := do(r, "GET", "/api/public/assessments/drafts/preview?token="+expired, "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("expired token: got %d, want 404", rec.Code)
	}
}

func flipLast(s string) string {
	if strings.HasSuffix(s, "A") {
		return "B"
	}
	return "A"
}

// --- SMS credits ---

func TestSMSCreditLedgerMetersEachSendOnce(t *testing.T) {
	s, r := phase5Server(t)
	super := login(t, r, "super@solvanta.app", "super123")

	var acct struct {
		Account domain.SMSCreditAccount `json:"account"`
	}
	rec := do(r, "GET", "/api/platform/sms/credits", "", bearerTok(super))
	decodeRec(t, rec, &acct)
	start := acct.Account.Balance

	rec = do(r, "PUT", "/api/platform/sms/credits", `{"topUp":10}`, bearerTok(super))
	if rec.Code != http.StatusOK {
		t.Fatalf("top up: %d %s", rec.Code, rec.Body.String())
	}
	decodeRec(t, rec, &acct)
	if acct.Account.Balance != start+10 {
		t.Fatalf("balance after top up = %d, want %d (body %s)", acct.Account.Balance, start+10, rec.Body.String())
	}

	// An absolute correction records the difference, not a second purchase.
	rec = do(r, "PUT", "/api/platform/sms/credits", `{"balance":4}`, bearerTok(super))
	if rec.Code != http.StatusOK {
		t.Fatalf("set balance: %d %s", rec.Code, rec.Body.String())
	}
	decodeRec(t, rec, &acct)
	if acct.Account.Balance != 4 {
		t.Fatalf("balance after correction = %d, want 4", acct.Account.Balance)
	}

	// Both fields, or neither, is ambiguous.
	for _, body := range []string{`{"topUp":1,"balance":2}`, `{}`, `{"topUp":0}`, `{"balance":-1}`} {
		if rec := do(r, "PUT", "/api/platform/sms/credits", body, bearerTok(super)); rec.Code != http.StatusBadRequest {
			t.Fatalf("body %s: got %d, want 400", body, rec.Code)
		}
	}

	// One accepted send costs exactly one credit...
	home, _ := s.tenants.For(domain.DefaultSchoolID())
	before := smsCreditAccountOf(home, 0).Balance
	s.record(smsJob{st: home, to: "0244000000", purpose: smsAbsence, text: "test"}, "sent", "")
	afterOne := smsCreditAccountOf(home, 0).Balance
	if afterOne != before-1 {
		t.Fatalf("balance after one send = %d, want %d", afterOne, before-1)
	}

	// ...and replaying that send's debit cannot charge twice.
	logs := home.Records(recordSMSLog)
	if len(logs) == 0 {
		t.Fatal("send was not logged")
	}
	logID := logs[len(logs)-1].ID
	s.chargeSMSCredit(home, logID, "2026-01-01 10:00")
	if got := smsCreditAccountOf(home, 0).Balance; got != afterOne {
		t.Fatalf("replayed debit changed the balance: %d → %d", afterOne, got)
	}

	// A send with no provider ("logged") costs nothing.
	s.record(smsJob{st: home, to: "0244000001", purpose: smsAbsence, text: "test"}, "logged", "")
	if got := smsCreditAccountOf(home, 0).Balance; got != afterOne {
		t.Fatalf("a logged text was charged: %d → %d", afterOne, got)
	}

	// Every send debit names a real SMS-log row, so activity reconciles.
	acct = struct {
		Account domain.SMSCreditAccount `json:"account"`
	}{}
	rec = do(r, "GET", "/api/platform/sms/credits", "", bearerTok(super))
	decodeRec(t, rec, &acct)
	sends := 0
	for _, e := range acct.Account.Activity {
		if e.Reason != smsCreditSend {
			continue
		}
		sends++
		if _, ok := home.RecordByID(recordSMSLog, e.Ref); !ok {
			t.Fatalf("credit debit %s references no SMS log row (%s)", e.ID, e.Ref)
		}
	}
	if sends == 0 {
		t.Fatal("the send did not appear in the activity feed")
	}

	// The activity endpoint reports the same balance.
	var activity struct {
		Balance int                  `json:"balance"`
		Rows    []domain.SMSActivity `json:"activity"`
	}
	rec = do(r, "GET", "/api/platform/sms/activity?limit=5", "", bearerTok(super))
	if rec.Code != http.StatusOK {
		t.Fatalf("activity: %d", rec.Code)
	}
	decodeRec(t, rec, &activity)
	if activity.Balance != acct.Account.Balance {
		t.Fatalf("activity balance %d != credits balance %d", activity.Balance, acct.Account.Balance)
	}
	if len(activity.Rows) > 5 {
		t.Fatalf("limit ignored: %d rows", len(activity.Rows))
	}
}
