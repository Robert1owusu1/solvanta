package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// Rooms, room booking and exam seating.
//
// The rules worth pinning: leadership owns the room registry, any staff member
// can reserve a room but never double-book it, a seating plan is a checked
// snapshot of the roster, and families never receive the seating chart.

func TestRoomRegistryAndBookings(t *testing.T) {
	r := newTestServer(t, Config{})
	head := login(t, r, demoAccounts["headteacher"][0], demoAccounts["headteacher"][1])
	teacher := login(t, r, demoAccounts["teacher"][0], demoAccounts["teacher"][1])

	const roomID = "ROOM-HALL-1"
	room := `{"id":"` + roomID + `","name":"Main Hall","building":"Block A",` +
		`"capacity":120,"rows":8,"columns":15,"notes":"Exam hall"}`

	// Only leadership configures the registry.
	if rec := do(r, "PUT", "/api/records/rooms/"+roomID, room, bearer(teacher)); rec.Code != http.StatusForbidden {
		t.Fatalf("teacher creating a room: got %d, want 403", rec.Code)
	}
	rec := do(r, "PUT", "/api/records/rooms/"+roomID, room, bearer(head))
	if rec.Code != http.StatusOK {
		t.Fatalf("head creating a room: got %d %s", rec.Code, rec.Body.String())
	}

	// A second room with the same name (any case) is refused.
	dupe := strings.Replace(room, `"Main Hall"`, `"main hall"`, 1)
	dupe = strings.Replace(dupe, roomID, "ROOM-HALL-2", 1)
	if rec := do(r, "PUT", "/api/records/rooms/ROOM-HALL-2", dupe, bearer(head)); rec.Code != http.StatusConflict {
		t.Errorf("duplicate room name: got %d, want 409", rec.Code)
	}

	first := `{"id":"RBK-1","roomId":"` + roomID + `","date":"2026-11-25",` +
		`"start":"08:00","end":"10:00","title":"Maths mock","kind":"exam",` +
		`"bookedById":"someone-else","bookedByName":"Someone Else"}`
	rec = do(r, "PUT", "/api/records/room_bookings/RBK-1", first, bearer(teacher))
	if rec.Code != http.StatusOK {
		t.Fatalf("teacher booking a room: got %d %s", rec.Code, rec.Body.String())
	}
	var stored roomBookingBody
	decodeRec(t, rec, &stored)
	if stored.BookedByID != "USR-TCH-001" || stored.BookedByName != "Ms. Efua Mensah" {
		t.Errorf("booking stamped with %q / %q, want the signed-in teacher",
			stored.BookedByID, stored.BookedByName)
	}

	// An overlapping reservation of the same room is refused, whoever makes it.
	overlap := `{"id":"RBK-2","roomId":"` + roomID + `","date":"2026-11-25",` +
		`"start":"09:30","end":"11:00","title":"English mock","kind":"exam"}`
	if rec := do(r, "PUT", "/api/records/room_bookings/RBK-2", overlap, bearer(head)); rec.Code != http.StatusConflict {
		t.Errorf("overlapping booking: got %d, want 409", rec.Code)
	}
	// Touching at the boundary is not an overlap; another day is free.
	adjacent := strings.Replace(overlap, `"09:30"`, `"10:00"`, 1)
	adjacent = strings.Replace(adjacent, "RBK-2", "RBK-3", 1)
	if rec := do(r, "PUT", "/api/records/room_bookings/RBK-3", adjacent, bearer(head)); rec.Code != http.StatusOK {
		t.Errorf("back-to-back booking: got %d %s", rec.Code, rec.Body.String())
	}

	// Another member of staff cannot amend or cancel the teacher's booking;
	// leadership can.
	staff := login(t, r, demoAccounts["staff"][0], demoAccounts["staff"][1])
	amended := strings.Replace(first, `"title":"Maths mock"`, `"title":"Changed"`, 1)
	if rec := do(r, "PUT", "/api/records/room_bookings/RBK-1", amended, bearer(staff)); rec.Code != http.StatusForbidden {
		t.Errorf("another staff editing the booking: got %d, want 403", rec.Code)
	}
	if rec := do(r, "DELETE", "/api/records/room_bookings/RBK-1", "", bearer(staff)); rec.Code != http.StatusForbidden {
		t.Errorf("another staff deleting the booking: got %d, want 403", rec.Code)
	}
	if rec := do(r, "DELETE", "/api/records/room_bookings/RBK-1", "", bearer(head)); rec.Code != http.StatusOK {
		t.Errorf("leader cancelling the booking: got %d %s", rec.Code, rec.Body.String())
	}
}

func TestSeatingPlanSnapshot(t *testing.T) {
	r := newTestServer(t, Config{})
	head := login(t, r, demoAccounts["headteacher"][0], demoAccounts["headteacher"][1])
	teacher := login(t, r, demoAccounts["teacher"][0], demoAccounts["teacher"][1])
	parent := login(t, r, demoAccounts["parent"][0], demoAccounts["parent"][1])

	room := `{"id":"ROOM-EXAM-1","name":"Exam Hall","capacity":40,"rows":4,"columns":5}`
	if rec := do(r, "PUT", "/api/records/rooms/ROOM-EXAM-1", room, bearer(head)); rec.Code != http.StatusOK {
		t.Fatalf("create room: %d %s", rec.Code, rec.Body.String())
	}

	seats := `[{"number":1,"row":0,"column":0,"studentId":"STU-001",` +
		`"studentName":"Kojo Owusu","classId":"JHS2A","admissionNo":"ADM-001"},` +
		`{"number":2,"row":0,"column":2,"studentId":"STU-002",` +
		`"studentName":"Akosua Boaduwaa","classId":"JHS2A","admissionNo":"ADM-002"}]`
	plan := `{"id":"SEAT-1","title":"End of Term Mathematics","date":"2026-11-26",` +
		`"start":"09:00","end":"11:00","roomId":"ROOM-EXAM-1",` +
		`"classIds":["JHS2A"],"rows":4,"columns":5,"spacing":1,"seats":` + seats + `,` +
		`"invigilators":[{"id":"USR-TCH-001","name":"Ms. Efua Mensah"}],"status":"draft"}`

	if rec := do(r, "PUT", "/api/records/seating_plans/SEAT-1", plan, bearer(teacher)); rec.Code != http.StatusOK {
		t.Fatalf("teacher saving a seating plan: got %d %s", rec.Code, rec.Body.String())
	}
	var stored seatingPlanBody
	rec := do(r, "GET", "/api/records/seating_plans", "", bearer(head))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "SEAT-1") {
		t.Fatalf("head list seating plans: %d %s", rec.Code, rec.Body.String())
	}
	var plans []seatingPlanBody
	if err := json.Unmarshal(rec.Body.Bytes(), &plans); err != nil {
		t.Fatalf("decode plans: %v", err)
	}
	if len(plans) != 1 {
		t.Fatalf("got %d plans, want 1", len(plans))
	}
	stored = plans[0]
	if stored.RoomName != "Exam Hall" {
		t.Errorf("plan room name = %q, want the registry's name", stored.RoomName)
	}
	if stored.CreatedByID != "USR-TCH-001" {
		t.Errorf("plan createdById = %q, want the teacher", stored.CreatedByID)
	}

	// A pupil is never seated twice.
	dup := strings.Replace(plan, `"studentId":"STU-002"`, `"studentId":"STU-001"`, 1)
	dup = strings.Replace(dup, "SEAT-1", "SEAT-2", 1)
	if rec := do(r, "PUT", "/api/records/seating_plans/SEAT-2", dup, bearer(teacher)); rec.Code != http.StatusBadRequest {
		t.Errorf("duplicate pupil: got %d, want 400", rec.Code)
	}
	// A seat outside the declared grid is refused.
	out := strings.Replace(plan, `"row":0,"column":2`, `"row":9,"column":2`, 1)
	out = strings.Replace(out, "SEAT-1", "SEAT-3", 1)
	if rec := do(r, "PUT", "/api/records/seating_plans/SEAT-3", out, bearer(teacher)); rec.Code != http.StatusBadRequest {
		t.Errorf("seat outside the grid: got %d, want 400", rec.Code)
	}
	// A class that is not a real class is refused.
	badClass := strings.Replace(plan, `"classIds":["JHS2A"]`, `"classIds":["JHS9Z"]`, 1)
	badClass = strings.Replace(badClass, "SEAT-1", "SEAT-4", 1)
	if rec := do(r, "PUT", "/api/records/seating_plans/SEAT-4", badClass, bearer(teacher)); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown class: got %d, want 400", rec.Code)
	}

	// Families must not receive a chart naming the whole class.
	rec = do(r, "GET", "/api/records/seating_plans", "", bearer(parent))
	if rec.Code != http.StatusOK {
		t.Fatalf("parent list seating plans: %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "SEAT-1") {
		t.Error("seating plan leaked to a parent")
	}
}

func TestRoomsAreClosedToIndependentWorkspaces(t *testing.T) {
	r, _ := newTestServerWithStore(t, Config{})
	tok, _ := registerIndependent(t, r, "rooms-indie@teach.gh")
	body := `{"id":"ROOM-1","name":"Hall","capacity":20,"rows":4,"columns":5}`
	if rec := do(r, "PUT", "/api/records/rooms/ROOM-1", body, tok); rec.Code != http.StatusForbidden {
		t.Errorf("independent room write: got %d, want 403", rec.Code)
	}
}
