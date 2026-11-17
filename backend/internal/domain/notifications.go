package domain

// Notifications & platform (parity Phase 5).
//
// The data here is small but has to outlive a device: a parent who turns off
// texts must still have them off after reinstalling, and the platform's SMS
// balance must reconcile with the sends already logged. Both therefore live in
// the server store, not in the client's local database.

// Notification channels. A channel is the master switch; Kinds can refine it.
const (
	ChannelInApp = "inApp"
	ChannelPush  = "push"
	ChannelEmail = "email"
	ChannelSMS   = "sms"
)

// NotificationPreferences is one user's channel choices. Absent rows mean "the
// default", which is every channel on — the behaviour before preferences
// existed, so an existing account sees no change until it opts out.
type NotificationPreferences struct {
	UserID string `json:"userId"`
	InApp  bool   `json:"inApp"`
	Push   bool   `json:"push"`
	Email  bool   `json:"email"`
	SMS    bool   `json:"sms"`
	// Kinds overrides a channel for one notification kind, e.g.
	// {"feeReminder": false}. An absent kind follows its channel flag.
	Kinds     map[string]bool `json:"kinds,omitempty"`
	UpdatedAt string          `json:"updatedAt,omitempty"`
}

// DefaultNotificationPreferences is what an account with no saved row gets:
// every channel on, matching the pre-Phase-5 behaviour.
func DefaultNotificationPreferences(userID string) NotificationPreferences {
	return NotificationPreferences{
		UserID: userID, InApp: true, Push: true, Email: true, SMS: true,
	}
}

// ChannelEnabled reports the master switch for one channel.
func (p NotificationPreferences) ChannelEnabled(channel string) bool {
	switch channel {
	case ChannelInApp:
		return p.InApp
	case ChannelPush:
		return p.Push
	case ChannelEmail:
		return p.Email
	case ChannelSMS:
		return p.SMS
	}
	return true
}

// Allows reports whether a notification of kind may go out on channel. A
// per-kind override wins over the channel flag, so "no fee-reminder texts"
// can be expressed without turning texts off entirely.
func (p NotificationPreferences) Allows(kind, channel string) bool {
	if !p.ChannelEnabled(channel) {
		return false
	}
	if v, ok := p.Kinds[kind]; ok {
		return v
	}
	return true
}

// PushSubscription is one browser's VAPID web-push endpoint for one account.
// The endpoint is the primary identity; the keys decrypt the payload. OwnerID
// scopes it so a shared browser never leaks another account's pushes.
type PushSubscription struct {
	ID        string `json:"id"`
	OwnerID   string `json:"ownerId"`
	Endpoint  string `json:"endpoint"`
	P256DH    string `json:"p256dh"`
	Auth      string `json:"auth"`
	UserAgent string `json:"userAgent,omitempty"`
	Platform  string `json:"platform"`
	CreatedAt string `json:"createdAt,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

// Key returns the primary identifier; used by the store upsert helper.
func (s PushSubscription) Key() string { return s.ID }

// SMSCreditEntry is one movement in the platform's SMS credit ledger. Delta is
// positive for a purchase/grant and -1 for each text the provider actually
// sent. Ref is the SMS log id for a send, which makes the debit idempotent.
type SMSCreditEntry struct {
	ID     string `json:"id"`
	Delta  int    `json:"delta"`
	Reason string `json:"reason"`
	Actor  string `json:"actor,omitempty"`
	Ref    string `json:"ref,omitempty"`
	At     string `json:"at"`
}

// Key returns the primary identifier; used by the store upsert helper.
func (e SMSCreditEntry) Key() string { return e.ID }

// SMSActivity is one ledger row with the balance it produced. The running
// balance is computed from the deltas in order, never stored as a fact of its
// own, so the last row's balance always equals Balance.
type SMSActivity struct {
	SMSCreditEntry
	BalanceAfter int `json:"balanceAfter"`
}

// SMSCreditAccount is the platform's credit position plus the recent activity
// needed to reconcile it.
type SMSCreditAccount struct {
	Balance       int           `json:"balance"`
	Purchased     int           `json:"purchased"` // sum of positive deltas
	Spent         int           `json:"spent"`     // sum of send debits, positive
	SentThisMonth int           `json:"sentThisMonth"`
	Activity      []SMSActivity `json:"activity"`
}
