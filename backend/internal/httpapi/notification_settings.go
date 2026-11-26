package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
	"solvanta/backend/internal/webpush"
)

// Notification preferences & web push (parity Phase 5).
//
// Preferences are stored per account, not per device, because that is the
// setting a parent expects to survive a reinstall. Push subscriptions are
// stored separately: one row per browser endpoint, owned by the signed-in
// account, so a shared browser never leaks a push meant for someone else.

// preferencesFor returns a user's saved preferences, or the defaults (every
// channel on) when nothing has been saved yet.
func (s *Server) preferencesFor(c *gin.Context, userID string) domain.NotificationPreferences {
	if p, ok := s.db(c).NotificationPreferences(userID); ok {
		if p.Kinds == nil {
			p.Kinds = map[string]bool{}
		}
		return p
	}
	return domain.DefaultNotificationPreferences(userID)
}

// notificationPrefsBody is a partial update: an omitted channel keeps its
// stored value, so one switch can be toggled without resending the rest.
type notificationPrefsBody struct {
	InApp *bool            `json:"inApp"`
	Push  *bool            `json:"push"`
	Email *bool            `json:"email"`
	SMS   *bool            `json:"sms"`
	Kinds *map[string]bool `json:"kinds"`
}

func (s *Server) getNotificationPreferences(c *gin.Context) {
	u := currentUser(c)
	sendJSON(c, gin.H{"preferences": s.preferencesFor(c, u.ID)})
}

// PUT /api/notifications/preferences
func (s *Server) putNotificationPreferences(c *gin.Context) {
	u := currentUser(c)
	var body notificationPrefsBody
	if !bind(c, &body) {
		return
	}
	prefs := s.preferencesFor(c, u.ID)
	if body.InApp != nil {
		prefs.InApp = *body.InApp
	}
	if body.Push != nil {
		prefs.Push = *body.Push
	}
	if body.Email != nil {
		prefs.Email = *body.Email
	}
	if body.SMS != nil {
		prefs.SMS = *body.SMS
	}
	if body.Kinds != nil {
		kinds := make(map[string]bool, len(*body.Kinds))
		for k, v := range *body.Kinds {
			k = strings.TrimSpace(k)
			if k != "" {
				kinds[k] = v
			}
		}
		prefs.Kinds = kinds
	}
	prefs.UserID = u.ID
	prefs.UpdatedAt = now()
	if writeFailed(c, s.db(c).SaveNotificationPreferences(prefs)) {
		return
	}
	s.audit(c, "notifications.preferences", u.ID,
		"Notification channels: in-app="+boolWord(prefs.InApp)+", push="+boolWord(prefs.Push)+
			", email="+boolWord(prefs.Email)+", SMS="+boolWord(prefs.SMS), "")
	sendJSON(c, gin.H{"preferences": prefs})
}

func boolWord(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

// --- Web push (VAPID) ---

// webPushVapidKey publishes the application server key a browser needs to
// subscribe. It is public by design; the private half never leaves the server.
func (s *Server) webPushVapidKey(c *gin.Context) {
	enabled := s.webPush != nil
	key := ""
	if enabled {
		key = s.webPush.PublicKey
	}
	sendJSON(c, gin.H{"enabled": enabled, "publicKey": key})
}

type pushSubscribeBody struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256DH string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
	UserAgent string `json:"userAgent"`
	Platform  string `json:"platform"`
}

// subscribeWebPush stores this browser's push endpoint for the signed-in user.
// POST /api/notifications/push/subscribe
//
// Re-subscribing the same endpoint is an upsert: browsers rotate keys, and the
// newest keys must replace the stale ones rather than create a second row.
func (s *Server) subscribeWebPush(c *gin.Context) {
	if s.webPush == nil {
		fail(c, http.StatusConflict,
			"Web push is not configured on this server (set VAPID_PRIVATE_KEY)")
		return
	}
	u := currentUser(c)
	var body pushSubscribeBody
	if !bind(c, &body) {
		return
	}
	body.Endpoint = strings.TrimSpace(body.Endpoint)
	if !strings.HasPrefix(body.Endpoint, "https://") {
		fail(c, http.StatusBadRequest, "endpoint must be an https push-service URL")
		return
	}
	if err := validateWebhookURL(body.Endpoint, s.cfg.Production); err != nil {
		fail(c, http.StatusBadRequest, "endpoint must be a public push-service URL")
		return
	}
	body.Keys.P256DH = strings.TrimSpace(body.Keys.P256DH)
	body.Keys.Auth = strings.TrimSpace(body.Keys.Auth)
	if body.Keys.P256DH == "" || body.Keys.Auth == "" {
		fail(c, http.StatusBadRequest, "keys.p256dh and keys.auth are required")
		return
	}
	sum := sha256.Sum256([]byte(u.ID + "|" + body.Endpoint))
	sub := domain.PushSubscription{
		ID:        "WPUSH-" + hex.EncodeToString(sum[:])[:24],
		OwnerID:   u.ID,
		Endpoint:  body.Endpoint,
		P256DH:    body.Keys.P256DH,
		Auth:      body.Keys.Auth,
		UserAgent: strings.TrimSpace(body.UserAgent),
		Platform:  firstNonEmpty(strings.TrimSpace(body.Platform), "web"),
		CreatedAt: now(),
		UpdatedAt: now(),
	}
	if writeFailed(c, s.db(c).SavePushSubscription(sub)) {
		return
	}
	s.audit(c, "notifications.push.subscribe", sub.ID,
		"Web push subscription registered ("+sub.Platform+")", "")
	sendJSON(c, gin.H{"subscribed": true, "id": sub.ID})
}

type pushUnsubscribeBody struct {
	ID       string `json:"id"`
	Endpoint string `json:"endpoint"`
}

// unsubscribeWebPush removes one of the caller's own endpoints.
// POST /api/notifications/push/unsubscribe
func (s *Server) unsubscribeWebPush(c *gin.Context) {
	u := currentUser(c)
	var body pushUnsubscribeBody
	if !bind(c, &body) {
		return
	}
	id := strings.TrimSpace(body.ID)
	if id == "" && strings.TrimSpace(body.Endpoint) != "" {
		sum := sha256.Sum256([]byte(u.ID + "|" + strings.TrimSpace(body.Endpoint)))
		id = "WPUSH-" + hex.EncodeToString(sum[:])[:24]
	}
	if id == "" {
		fail(c, http.StatusBadRequest, "id or endpoint is required")
		return
	}
	if _, ok := s.db(c).PushSubscriptionByID(u.ID, id); !ok {
		fail(c, http.StatusNotFound, "Subscription not found")
		return
	}
	if writeFailed(c, s.db(c).DeletePushSubscription(u.ID, id)) {
		return
	}
	s.audit(c, "notifications.push.unsubscribe", id, "Web push subscription removed", "")
	sendJSON(c, gin.H{"unsubscribed": true})
}

// webPushStatus tells a client whether this deployment can deliver web push
// and which of the caller's browsers are registered. Endpoints stay server-side:
// they are bearer-like capabilities and are never echoed back.
func (s *Server) webPushStatus(c *gin.Context) {
	u := currentUser(c)
	subs := s.db(c).PushSubscriptions(u.ID)
	out := make([]gin.H, 0, len(subs))
	for _, sub := range subs {
		out = append(out, gin.H{
			"id":        sub.ID,
			"platform":  sub.Platform,
			"userAgent": sub.UserAgent,
			"createdAt": sub.CreatedAt,
			"updatedAt": sub.UpdatedAt,
		})
	}
	key := ""
	if s.webPush != nil {
		key = s.webPush.PublicKey
	}
	sendJSON(c, gin.H{
		"enabled":       s.webPush != nil,
		"publicKey":     key,
		"subscribed":    len(subs) > 0,
		"count":         len(subs),
		"subscriptions": out,
	})
}

// deliverWebPush sends one notification to a user's browser endpoints,
// respecting the push channel. Best-effort: a dead endpoint is removed, any
// other failure is logged by the caller's goroutine and never blocks.
func (s *Server) deliverWebPush(c *gin.Context, userID, kind, title, body string) {
	if s.webPush == nil {
		return
	}
	prefs := s.preferencesFor(c, userID)
	if !prefs.Allows(kind, domain.ChannelPush) {
		return
	}
	subs := s.db(c).PushSubscriptions(userID)
	if len(subs) == 0 {
		return
	}
	st := s.db(c)
	payload, _ := json.Marshal(map[string]string{"title": title, "body": body})
	client := s.webPush
	for _, sub := range subs {
		sub := sub
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			err := client.Send(ctx, sub.Endpoint, sub.P256DH, sub.Auth, payload)
			if err == webpush.ErrGone {
				_ = st.DeletePushSubscription(sub.OwnerID, sub.ID)
			}
		}()
	}
}
