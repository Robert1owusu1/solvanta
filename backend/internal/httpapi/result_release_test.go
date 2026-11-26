package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"solvanta/backend/internal/domain"
)

// TestParentResultsWaitForReportCard: a school that chooses the "published"
// policy must not leak marks through the analytics or live report-card
// endpoints before a report card is published. Publishing releases them.
func TestParentResultsWaitForReportCard(t *testing.T) {
	r, st := newTestServerWithStore(t, Config{})
	admin := login(t, r, "admin@solvanta.app", "admin123")
	parent := login(t, r, "akua.boaduwaa@school.gh", "parent123")
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")
	head := login(t, r, "head@school.gh", "head123")

	rec := do(r, "PUT", "/api/school", `{"resultRelease":"published"}`, bearer(admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("set release policy: %d %s", rec.Code, rec.Body.String())
	}

	// Before publication: no result rows, no live report card, no feedback.
	rec = do(r, "GET", "/api/analytics/students/STU-002/results", "", bearer(parent))
	if rec.Code != http.StatusOK {
		t.Fatalf("parent results: %d %s", rec.Code, rec.Body.String())
	}
	var rows []map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &rows)
	if len(rows) != 0 {
		t.Fatalf("parent saw %d unreleased results", len(rows))
	}
	if rec := do(r, "GET", "/api/reports/students/STU-002/report-card", "", bearer(parent)); rec.Code != http.StatusForbidden {
		t.Fatalf("unreleased report card: %d, want 403", rec.Code)
	}
	if rec := do(r, "GET", "/api/reports/marking/students/STU-002", "", bearer(parent)); rec.Code != http.StatusForbidden {
		t.Fatalf("unreleased marking feedback: %d, want 403", rec.Code)
	}

	// Publish the report card. The parent can now see the result and the card.
	rec = do(r, "POST", "/api/report-cards/publish", `{"studentId":"STU-002"}`, bearer(admin))
	if rec.Code != http.StatusCreated {
		t.Fatalf("publish report card: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(r, "GET", "/api/analytics/students/STU-002/results", "", bearer(parent))
	_ = json.Unmarshal(rec.Body.Bytes(), &rows)
	if len(rows) == 0 {
		t.Fatal("parent still sees no results after publication")
	}
	if rec := do(r, "GET", "/api/reports/students/STU-002/report-card", "", bearer(parent)); rec.Code != http.StatusOK {
		t.Fatalf("released report card: %d %s", rec.Code, rec.Body.String())
	}

	// Finalizing under the published policy records the marks but does not put
	// the score in the parent's notification.
	_, d := draftForSTU002(t, r, teacher, head)
	rec = do(r, "POST", "/api/marking-drafts/"+d.ID+"/finalize",
		finalizeBody(d, map[int]float64{1: 2, 2: 1, 3: 4}, nil), bearer(teacher))
	if rec.Code != http.StatusOK {
		t.Fatalf("finalize: %d %s", rec.Code, rec.Body.String())
	}
	found := false
	for _, n := range st.Notifications() {
		if n.StudentID == "STU-002" && n.Kind == domain.NotifMarking && strings.Contains(n.Title, "Work marked") {
			found = true
			if strings.Contains(n.Body, "scored") {
				t.Fatalf("parent notification leaked the score: %q", n.Body)
			}
			if !strings.Contains(n.Body, "after the school releases the report card") {
				t.Fatalf("parent notification did not explain the release gate: %q", n.Body)
			}
		}
	}
	if !found {
		t.Fatal("no parent marking notification")
	}
}

// TestCorrectionAfterPublicationWarnsToRepublish: published cards are frozen
// snapshots. A later correction must tell the teacher to publish a new version
// rather than silently leaving the family with an out-of-date card.
func TestCorrectionAfterPublicationWarnsToRepublish(t *testing.T) {
	r, st := newTestServerWithStore(t, Config{})
	admin := login(t, r, "admin@solvanta.app", "admin123")
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")
	head := login(t, r, "head@school.gh", "head123")

	if rec := do(r, "POST", "/api/report-cards/publish", `{"studentId":"STU-002"}`, bearer(admin)); rec.Code != http.StatusCreated {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body.String())
	}
	_, d := draftForSTU002(t, r, teacher, head)
	if rec := do(r, "POST", "/api/marking-drafts/"+d.ID+"/finalize",
		finalizeBody(d, map[int]float64{1: 2, 2: 1, 3: 4}, nil), bearer(teacher)); rec.Code != http.StatusOK {
		t.Fatalf("finalize: %d %s", rec.Code, rec.Body.String())
	}
	var teacherID string
	for _, u := range st.Users() {
		if u.Email == "efua.mensah@school.gh" {
			teacherID = u.ID
		}
	}
	if teacherID == "" {
		t.Fatal("teacher account not found")
	}
	found := false
	for _, n := range st.Notifications() {
		if n.UserID == teacherID && n.StudentID == "STU-002" &&
			strings.Contains(n.Title, "Report card is out of date") {
			found = true
			if !strings.Contains(n.Body, "Republish") {
				t.Fatalf("stale-card notification does not ask for a republish: %q", n.Body)
			}
		}
	}
	if !found {
		t.Fatal("no stale report-card notification")
	}

	// The publish screen's stale list is derived from the live marks, not the
	// notification alone.
	rec := do(r, "GET", "/api/report-cards/stale", "", bearer(admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("stale cards: %d %s", rec.Code, rec.Body.String())
	}
	var stale []staleReportCard
	_ = json.Unmarshal(rec.Body.Bytes(), &stale)
	if len(stale) != 1 || stale[0].StudentID != "STU-002" {
		t.Fatalf("stale cards = %+v", stale)
	}
}
