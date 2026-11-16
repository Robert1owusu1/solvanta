package httpapi

import (
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
)

// Activity feed (parity Phase 4).
//
// This is a projection of the tamper-evident audit chain, not a second log.
// Every write that already calls s.audit appears here; nothing is recorded
// twice and nothing here can be edited from the feed.

// auditCategory groups an action by its prefix so the feed can filter without
// hard-coding dozens of action names in the client.
func auditCategory(action string) string {
	prefix := action
	if i := strings.IndexByte(action, '.'); i >= 0 {
		prefix = action[:i]
	}
	switch prefix {
	case "assessment", "submission", "marking", "score", "question", "questiongen":
		return "assessment"
	case "attendance", "gate":
		return "attendance"
	case "invoice", "payment":
		return "fees"
	case "user", "auth", "guardian", "me":
		return "people"
	case "student", "class", "department", "term", "grading", "plan", "subscription":
		return "structure"
	case "record", "transcript", "remark":
		return "records"
	case "scoring":
		return "scoring"
	case "school", "platform", "webhook":
		return "school"
	case "sms", "message", "announcement":
		return "communication"
	case "intervention", "assignment", "pickup":
		return "welfare"
	}
	return "other"
}

// activityEntry is one feed row. The hash is deliberately omitted: it is the
// chain's integrity value, and the chain is verified server-side, not by a
// scrolling list.
type activityEntry struct {
	ID        string `json:"id"`
	Action    string `json:"action"`
	Category  string `json:"category"`
	Actor     string `json:"actor"`
	Target    string `json:"target"`
	Detail    string `json:"detail"`
	Reason    string `json:"reason,omitempty"`
	Timestamp string `json:"timestamp"`
}

// activityFiltered applies the feed's query filters. It keeps the audit order
// (oldest first) so the caller can reverse or count deterministically.
func activityFiltered(c *gin.Context, logs []domain.AuditEntry) ([]activityEntry, bool) {
	category := strings.ToLower(strings.TrimSpace(c.Query("category")))
	actor := strings.ToLower(strings.TrimSpace(c.Query("actor")))
	search := strings.ToLower(strings.TrimSpace(c.Query("q")))
	since := strings.TrimSpace(c.Query("since"))
	until := strings.TrimSpace(c.Query("until"))
	if since != "" && !isISODate(since) {
		fail(c, http.StatusBadRequest, "since must be yyyy-mm-dd")
		return nil, false
	}
	if until != "" && !isISODate(until) {
		fail(c, http.StatusBadRequest, "until must be yyyy-mm-dd")
		return nil, false
	}
	out := make([]activityEntry, 0, len(logs))
	for _, e := range logs {
		cat := auditCategory(e.Action)
		if category != "" && category != "all" && cat != category {
			continue
		}
		if actor != "" && !strings.Contains(strings.ToLower(e.Actor), actor) {
			continue
		}
		if search != "" {
			haystack := strings.ToLower(e.Action + " " + e.Target + " " + e.Detail + " " + e.Actor)
			if !strings.Contains(haystack, search) {
				continue
			}
		}
		day := e.Timestamp
		if len(day) > 10 {
			day = day[:10]
		}
		if since != "" && day < since {
			continue
		}
		if until != "" && day > until {
			continue
		}
		out = append(out, activityEntry{
			ID: e.ID, Action: e.Action, Category: cat, Actor: e.Actor,
			Target: e.Target, Detail: e.Detail, Reason: e.Reason,
			Timestamp: e.Timestamp,
		})
	}
	return out, true
}

func (s *Server) activityFeed(c *gin.Context) {
	rows, ok := activityFiltered(c, s.db(c).AuditLogs())
	if !ok {
		return
	}
	limit := 100
	if v := strings.TrimSpace(c.Query("limit")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			fail(c, http.StatusBadRequest, "limit must be a positive number")
			return
		}
		if n > 500 {
			n = 500
		}
		limit = n
	}
	offset := 0
	if v := strings.TrimSpace(c.Query("offset")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			fail(c, http.StatusBadRequest, "offset must be zero or more")
			return
		}
		offset = n
	}
	total := len(rows)
	// Newest first, then slice the page.
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	if offset >= len(rows) {
		rows = []activityEntry{}
	} else {
		rows = rows[offset:]
		if len(rows) > limit {
			rows = rows[:limit]
		}
	}
	sendJSON(c, gin.H{
		"entries": rows, "total": total, "limit": limit, "offset": offset,
		"hasMore": offset+len(rows) < total,
	})
}

// activityAnalytics summarises the filtered feed: how much happened, where,
// and which days were busiest. It reads the same projection as the feed.
func (s *Server) activityAnalytics(c *gin.Context) {
	rows, ok := activityFiltered(c, s.db(c).AuditLogs())
	if !ok {
		return
	}
	byCategory := map[string]int{}
	byActor := map[string]int{}
	byDay := map[string]int{}
	for _, e := range rows {
		byCategory[e.Category]++
		byActor[e.Actor]++
		day := e.Timestamp
		if len(day) > 10 {
			day = day[:10]
		}
		if day != "" {
			byDay[day]++
		}
	}
	type countRow struct {
		Key   string `json:"key"`
		Label string `json:"label"`
		Count int    `json:"count"`
	}
	catRows := make([]countRow, 0, len(byCategory))
	for k, v := range byCategory {
		catRows = append(catRows, countRow{Key: k, Label: k, Count: v})
	}
	sort.SliceStable(catRows, func(i, j int) bool {
		if catRows[i].Count != catRows[j].Count {
			return catRows[i].Count > catRows[j].Count
		}
		return catRows[i].Key < catRows[j].Key
	})
	actorRows := make([]countRow, 0, len(byActor))
	for k, v := range byActor {
		actorRows = append(actorRows, countRow{Key: k, Label: k, Count: v})
	}
	sort.SliceStable(actorRows, func(i, j int) bool {
		if actorRows[i].Count != actorRows[j].Count {
			return actorRows[i].Count > actorRows[j].Count
		}
		return actorRows[i].Key < actorRows[j].Key
	})
	if len(actorRows) > 10 {
		actorRows = actorRows[:10]
	}
	days := make([]string, 0, len(byDay))
	for d := range byDay {
		days = append(days, d)
	}
	sort.Strings(days)
	dayRows := make([]gin.H, 0, len(days))
	for _, d := range days {
		dayRows = append(dayRows, gin.H{"date": d, "count": byDay[d]})
	}
	out := gin.H{
		"total": len(rows), "categories": catRows,
		"actors": actorRows, "days": dayRows,
	}
	if len(rows) > 0 {
		out["first"] = rows[0].Timestamp
		out["last"] = rows[len(rows)-1].Timestamp
	}
	sendJSON(c, out)
}
