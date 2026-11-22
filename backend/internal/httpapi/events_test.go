package httpapi

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"solvanta/backend/internal/domain"
)

// Events and RSVPs (roadmap 3).
//
// The contracts worth pinning: a school-wide event is leadership-only, a class
// event stays with that class's families, a reply can only be written by the
// pupil or their guardian, and the roll-up is visible to staff.

func eventDate(days int) string {
	return time.Now().AddDate(0, 0, days).Format("2006-01-02")
}

func TestEventNotifiesGuardiansAndFamiliesReply(t *testing.T) {
	r := newTestServer(t, Config{})
	head := login(t, r, demoAccounts["headteacher"][0], demoAccounts["headteacher"][1])
	parent := login(t, r, demoAccounts["parent"][0], demoAccounts["parent"][1])
	otherParent := login(t, r, "akua.boaduwaa@school.gh", "parent123")
	teacher := login(t, r, demoAccounts["teacher"][0], demoAccounts["teacher"][1])

	const eventID = "EVT-TRIP-1"
	event := `{"id":"` + eventID + `","title":"Kakum trip","date":"` + eventDate(7) +
		`","start":"06:30","end":"17:00","location":"Kakum National Park",` +
		`"audience":"school","requiresRsvp":true,"rsvpDeadline":"` + eventDate(3) +
		`","questions":[{"id":"EVQ-1","prompt":"Any allergies?","required":true}]}`
	if rec := do(r, "PUT", "/api/records/events/"+eventID, event, bearer(head)); rec.Code != http.StatusOK {
		t.Fatalf("create school event: %d %s", rec.Code, rec.Body.String())
	}

	// The guardian hears about the new reply-requesting event, once for the
	// child it concerns.
	rec := do(r, "GET", "/api/notifications", "", bearer(parent))
	if rec.Code != http.StatusOK {
		t.Fatalf("guardian notifications: %d %s", rec.Code, rec.Body.String())
	}
	var notes []domain.Notification
	decodeRec(t, rec, &notes)
	found := false
	for _, n := range notes {
		if strings.Contains(n.Title, "Kakum trip") && n.StudentID == "STU-001" {
			found = true
		}
	}
	if !found {
		t.Errorf("guardian was not notified about the event: %+v", notes)
	}

	// The parent replies for their own child.
	const rsvpID = "RSVP-" + eventID + "-STU-001"
	reply := `{"id":"` + rsvpID + `","eventId":"` + eventID + `","studentId":"STU-001",` +
		`"response":"going","guests":2,"answers":{"EVQ-1":"None"},"note":"Coming by car"}`
	rec = do(r, "PUT", "/api/records/rsvps/"+rsvpID, reply, bearer(parent))
	if rec.Code != http.StatusOK {
		t.Fatalf("parent RSVP: %d %s", rec.Code, rec.Body.String())
	}
	var stored rsvpBody
	decodeRec(t, rec, &stored)
	if stored.RespondedByID != "USR-PRN-001" {
		t.Errorf("rsvp stamped with %q, want the parent", stored.RespondedByID)
	}
	if stored.Answers["EVQ-1"] != "None" || stored.Guests != 2 {
		t.Errorf("rsvp answers/guests not kept: %+v", stored)
	}

	// A second row for the same pupil is refused; the same id is an edit.
	duplicate := strings.Replace(reply, rsvpID, "RSVP-DUP", 1)
	if rec := do(r, "PUT", "/api/records/rsvps/RSVP-DUP", duplicate, bearer(parent)); rec.Code != http.StatusConflict {
		t.Errorf("duplicate reply: got %d, want 409", rec.Code)
	}
	changed := strings.Replace(reply, `"response":"going"`, `"response":"not_going"`, 1)
	if rec := do(r, "PUT", "/api/records/rsvps/"+rsvpID, changed, bearer(parent)); rec.Code != http.StatusOK {
		t.Errorf("editing own reply: got %d %s", rec.Code, rec.Body.String())
	}

	// The parent sees their own reply; another family does not.
	rec = do(r, "GET", "/api/records/rsvps", "", bearer(parent))
	if !strings.Contains(rec.Body.String(), "STU-001") {
		t.Error("parent cannot see their own reply")
	}
	rec = do(r, "GET", "/api/records/rsvps", "", bearer(otherParent))
	if strings.Contains(rec.Body.String(), "STU-001") {
		t.Error("another family's reply leaked")
	}
	// Staff see the roll-up (the teacher covers JHS2A, the parent's class).
	rec = do(r, "GET", "/api/records/rsvps", "", bearer(teacher))
	if !strings.Contains(rec.Body.String(), "STU-001") {
		t.Error("staff roll-up is missing the reply")
	}

	// Deleting the event removes its replies.
	if rec := do(r, "DELETE", "/api/records/events/"+eventID, "", bearer(head)); rec.Code != http.StatusOK {
		t.Fatalf("delete event: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(r, "GET", "/api/records/rsvps", "", bearer(parent))
	if strings.Contains(rec.Body.String(), rsvpID) {
		t.Error("reply survived its event's deletion")
	}
}

func TestEventAudienceDeadlineAndRoles(t *testing.T) {
	r := newTestServer(t, Config{})
	head := login(t, r, demoAccounts["headteacher"][0], demoAccounts["headteacher"][1])
	teacher := login(t, r, demoAccounts["teacher"][0], demoAccounts["teacher"][1])
	staff := login(t, r, demoAccounts["staff"][0], demoAccounts["staff"][1])
	parent := login(t, r, demoAccounts["parent"][0], demoAccounts["parent"][1])
	otherParent := login(t, r, "akua.boaduwaa@school.gh", "parent123")

	classEvent := `{"id":"EVT-CLASS-1","title":"JHS2 parents meeting","date":"` +
		eventDate(5) + `","start":"15:00","audience":"class","classId":"JHS2A",` +
		`"requiresRsvp":true}`
	if rec := do(r, "PUT", "/api/records/events/EVT-CLASS-1", classEvent, bearer(teacher)); rec.Code != http.StatusOK {
		t.Fatalf("teacher class event: %d %s", rec.Code, rec.Body.String())
	}
	// A teacher may not post to the whole school.
	schoolEvent := strings.Replace(classEvent, `"audience":"class","classId":"JHS2A"`,
		`"audience":"school"`, 1)
	schoolEvent = strings.Replace(schoolEvent, `"EVT-CLASS-1"`, `"EVT-SCHOOL-1"`, 1)
	if rec := do(r, "PUT", "/api/records/events/EVT-SCHOOL-1", schoolEvent, bearer(teacher)); rec.Code != http.StatusForbidden {
		t.Errorf("teacher school-wide event: got %d, want 403", rec.Code)
	}

	// A class event belongs only to that class's families.
	if rec := do(r, "GET", "/api/records/events", "", bearer(parent)); rec.Code != http.StatusOK ||
		!strings.Contains(rec.Body.String(), "EVT-CLASS-1") {
		t.Fatalf("parent cannot see their class event: %d %s", rec.Code, rec.Body.String())
	}
	otherClass := `{"id":"EVT-CLASS-2","title":"JHS1 meeting","date":"` + eventDate(5) +
		`","start":"10:00","audience":"class","classId":"JHS1A","requiresRsvp":true}`
	if rec := do(r, "PUT", "/api/records/events/EVT-CLASS-2", otherClass, bearer(head)); rec.Code != http.StatusOK {
		t.Fatalf("head JHS1 event: %d %s", rec.Code, rec.Body.String())
	}
	rec := do(r, "GET", "/api/records/events", "", bearer(parent))
	if strings.Contains(rec.Body.String(), "EVT-CLASS-2") {
		t.Error("another class's event leaked to the parent")
	}

	// The reply deadline is enforced.
	expired := `{"id":"EVT-EXPIRED","title":"Expired","date":"` + eventDate(2) +
		`","start":"09:00","audience":"school","requiresRsvp":true,` +
		`"rsvpDeadline":"` + eventDate(-1) + `"}`
	if rec := do(r, "PUT", "/api/records/events/EVT-EXPIRED", expired, bearer(head)); rec.Code != http.StatusOK {
		t.Fatalf("expired event: %d %s", rec.Code, rec.Body.String())
	}
	late := `{"id":"RSVP-LATE-STU-001","eventId":"EVT-EXPIRED","studentId":"STU-001","response":"going"}`
	if rec := do(r, "PUT", "/api/records/rsvps/RSVP-LATE-STU-001", late, bearer(parent)); rec.Code != http.StatusConflict {
		t.Errorf("late reply: got %d, want 409", rec.Code)
	}

	// A parent cannot answer for somebody else's child; staff cannot answer
	// at all.
	wrongChild := `{"id":"RSVP-WRONG-STU-003","eventId":"EVT-CLASS-1","studentId":"STU-003","response":"going"}`
	if rec := do(r, "PUT", "/api/records/rsvps/RSVP-WRONG-STU-003", wrongChild, bearer(parent)); rec.Code != http.StatusForbidden {
		t.Errorf("parent replying for another child: got %d, want 403", rec.Code)
	}
	staffReply := `{"id":"RSVP-STAFF","eventId":"EVT-CLASS-1","studentId":"STU-001","response":"going"}`
	if rec := do(r, "PUT", "/api/records/rsvps/RSVP-STAFF", staffReply, bearer(staff)); rec.Code != http.StatusForbidden {
		t.Errorf("staff RSVP: got %d, want 403", rec.Code)
	}

	// Closing the event stops replies.
	closed := strings.Replace(classEvent, `"requiresRsvp":true`,
		`"status":"closed","requiresRsvp":true`, 1)
	if rec := do(r, "PUT", "/api/records/events/EVT-CLASS-1", closed, bearer(teacher)); rec.Code != http.StatusOK {
		t.Fatalf("close event: %d %s", rec.Code, rec.Body.String())
	}
	reply := `{"id":"RSVP-CLOSED-STU-002","eventId":"EVT-CLASS-1","studentId":"STU-002","response":"going"}`
	if rec := do(r, "PUT", "/api/records/rsvps/RSVP-CLOSED-STU-002", reply, bearer(otherParent)); rec.Code != http.StatusConflict {
		t.Errorf("reply after close: got %d, want 409", rec.Code)
	}
}

func TestEventsAreClosedToIndependentWorkspaces(t *testing.T) {
	r, _ := newTestServerWithStore(t, Config{})
	tok, _ := registerIndependent(t, r, "events-indie@teach.gh")
	body := `{"id":"EVT-1","title":"Trip","date":"` + eventDate(3) +
		`","start":"09:00","audience":"class","classId":"JHS1A"}`
	if rec := do(r, "PUT", "/api/records/events/EVT-1", body, tok); rec.Code != http.StatusForbidden {
		t.Errorf("independent event write: got %d, want 403", rec.Code)
	}
}
