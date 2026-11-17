package httpapi

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
	"solvanta/backend/internal/store"
)

// SMS credits (parity Phase 5).
//
// The platform buys texts in bulk and every text the provider actually sends
// costs one credit. The ledger is append-only: a purchase is a positive delta,
// a send is -1, and the balance is the sum — never a stored counter that could
// disagree with the activity it is supposed to explain. A send's debit id is
// derived from its SMS-log id, so a retry or a replayed job cannot charge twice.

const (
	smsCreditPurchase = "purchase"
	smsCreditGrant    = "grant"
	smsCreditAdjust   = "adjustment"
	smsCreditSend     = "send"
)

// maxSMSCreditMove bounds one manual ledger movement. The provider's own
// purchase sizes are far below this; a request above it is a typo, not a plan.
const maxSMSCreditMove = 1_000_000

// smsCreditAccountOf builds the balance and activity from the ledger. limit
// caps the activity rows returned (0 = all); the running balance is always
// computed from every row, so the newest row's balanceAfter equals Balance.
func smsCreditAccountOf(st store.Store, limit int) domain.SMSCreditAccount {
	entries := st.SMSCreditEntries() // oldest first
	acct := domain.SMSCreditAccount{}
	running := 0
	month := time.Now().Format("2006-01")
	all := make([]domain.SMSActivity, 0, len(entries))
	for _, e := range entries {
		running += e.Delta
		if e.Delta > 0 {
			acct.Purchased += e.Delta
		} else {
			acct.Spent += -e.Delta
		}
		if e.Reason == smsCreditSend && strings.HasPrefix(e.At, month) {
			acct.SentThisMonth++
		}
		all = append(all, domain.SMSActivity{SMSCreditEntry: e, BalanceAfter: running})
	}
	acct.Balance = running
	// Newest first for display; the per-row balance was computed in order.
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].At != all[j].At {
			return all[i].At > all[j].At
		}
		return all[i].ID > all[j].ID
	})
	if limit > 0 && len(all) > limit {
		all = all[:limit]
	}
	acct.Activity = all
	return acct
}

// chargeSMSCredit debits one credit for a text the provider accepted. The id
// is derived from the SMS log row, so calling it twice (a replayed job, a
// retried delivery) is a no-op at the store.
func (s *Server) chargeSMSCredit(st store.Store, logID, at string) {
	if logID == "" {
		return
	}
	if at == "" {
		at = now()
	}
	_ = st.AddSMSCreditEntry(domain.SMSCreditEntry{
		ID:     "SMSCRED-" + logID,
		Delta:  -1,
		Reason: smsCreditSend,
		Ref:    logID,
		At:     at,
	})
}

// GET /api/platform/sms/credits — the platform's balance and recent activity.
func (s *Server) getSMSCredits(c *gin.Context) {
	sendJSON(c, gin.H{"account": smsCreditAccountOf(s.db(c), 50)})
}

// GET /api/platform/sms/activity — the ledger alone, newest first.
func (s *Server) getSMSActivity(c *gin.Context) {
	limit := 100
	if v := c.Query("limit"); v != "" {
		if n := atoiSafe(v); n > 0 {
			limit = n
		}
	}
	if limit > 500 {
		limit = 500
	}
	acct := smsCreditAccountOf(s.db(c), limit)
	sendJSON(c, gin.H{"balance": acct.Balance, "activity": acct.Activity})
}

// smsCreditsBody is a single movement: either a top-up ("buy 500 more") or an
// absolute balance ("set the account to 0 after a reconciliation"). Exactly
// one of them is required so a request cannot mean two things at once.
type smsCreditsBody struct {
	TopUp   *int   `json:"topUp"`
	Balance *int   `json:"balance"`
	Note    string `json:"note"`
}

// PUT /api/platform/sms/credits — record a purchase or an absolute correction.
func (s *Server) putSMSCredits(c *gin.Context) {
	var body smsCreditsBody
	if !bind(c, &body) {
		return
	}
	if (body.TopUp == nil) == (body.Balance == nil) {
		fail(c, http.StatusBadRequest, "send exactly one of topUp or balance")
		return
	}
	st := s.db(c)
	current := smsCreditAccountOf(st, 0).Balance
	note := strings.TrimSpace(body.Note)
	if len(note) > 200 {
		fail(c, http.StatusBadRequest, "Keep the note under 200 characters")
		return
	}

	delta, reason := 0, smsCreditGrant
	switch {
	case body.TopUp != nil:
		delta = *body.TopUp
		reason = smsCreditPurchase
		if delta <= 0 || delta > maxSMSCreditMove {
			fail(c, http.StatusBadRequest, "topUp must be between 1 and 1000000")
			return
		}
	case body.Balance != nil:
		if *body.Balance < 0 || *body.Balance > maxSMSCreditMove {
			fail(c, http.StatusBadRequest, "balance must be between 0 and 1000000")
			return
		}
		delta = *body.Balance - current
		reason = smsCreditAdjust
		if delta == 0 {
			fail(c, http.StatusBadRequest, "The balance is already "+itoa(current))
			return
		}
	}

	u := currentUser(c)
	entry := domain.SMSCreditEntry{
		ID:     newID("SMSCRED"),
		Delta:  delta,
		Reason: reason,
		Actor:  u.Name,
		At:     now(),
	}
	if note != "" {
		entry.Ref = note
	}
	if writeFailed(c, st.AddSMSCreditEntry(entry)) {
		return
	}
	s.audit(c, "sms.credits", entry.ID,
		"SMS credits "+signedInt(delta)+" ("+reason+") from "+itoa(current)+
			" to "+itoa(current+delta), note)
	sendJSON(c, gin.H{"account": smsCreditAccountOf(st, 50)})
}

func signedInt(v int) string {
	if v >= 0 {
		return "+" + itoa(v)
	}
	return itoa(v)
}

func atoiSafe(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return n
}
