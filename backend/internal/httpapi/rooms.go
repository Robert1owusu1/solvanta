package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
)

// Rooms, room booking and exam seating plans.
//
// All three are client-modelled collections behind the generic record API, but
// the server owns the rules that make them safe to rely on:
//
//   - a room is unique by name, so two "Main Hall" rows cannot split a hall;
//   - a booking is refused when it overlaps another booking of the same room
//     on the same day — including a booking by a different member of staff;
//     the check runs against every stored booking on each save;
//   - a seating plan is a snapshot of the roster with every candidate checked
//     against the classes in the plan and every grid position used once.
//
// Bookings are stamped with the signed-in member of staff. A client cannot
// claim somebody else reserved a room.

// roomWriters configure the physical registry: leadership only.
var roomWriters = []string{
	domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher,
}

// staffOnly hides a pupil-naming collection from families and pupils even
// though the record itself is school-scoped.
func staffOnly(u domain.User, _ domain.Record) bool { return u.IsSchoolStaff() }

type roomBody struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Building string `json:"building"`
	Notes    string `json:"notes"`
	Capacity int    `json:"capacity"`
	Rows     int    `json:"rows"`
	Columns  int    `json:"columns"`
}

type roomBookingBody struct {
	ID           string `json:"id"`
	RoomID       string `json:"roomId"`
	Date         string `json:"date"`
	Start        string `json:"start"`
	End          string `json:"end"`
	Title        string `json:"title"`
	Kind         string `json:"kind"`
	Notes        string `json:"notes"`
	BookedByID   string `json:"bookedById"`
	BookedByName string `json:"bookedByName"`
}

type seatingSeatBody struct {
	Number      int    `json:"number"`
	Row         int    `json:"row"`
	Column      int    `json:"column"`
	StudentID   string `json:"studentId"`
	StudentName string `json:"studentName"`
	ClassID     string `json:"classId"`
	AdmissionNo string `json:"admissionNo"`
}

type invigilatorBody struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type seatingPlanBody struct {
	ID            string            `json:"id"`
	Title         string            `json:"title"`
	Date          string            `json:"date"`
	Start         string            `json:"start"`
	End           string            `json:"end"`
	RoomID        string            `json:"roomId"`
	RoomName      string            `json:"roomName"`
	ClassIDs      []string          `json:"classIds"`
	Rows          int               `json:"rows"`
	Columns       int               `json:"columns"`
	Spacing       int               `json:"spacing"`
	Seats         []seatingSeatBody `json:"seats"`
	Invigilators  []invigilatorBody `json:"invigilators"`
	Status        string            `json:"status"`
	CreatedByID   string            `json:"createdById"`
	CreatedByName string            `json:"createdByName"`
	CreatedAt     string            `json:"createdAt"`
}

// parseClock reads a strict 24-hour HH:MM into minutes past midnight.
func parseClock(value string) (int, bool) {
	h, m, ok := strings.Cut(strings.TrimSpace(value), ":")
	if !ok || len(h) == 0 || len(h) > 2 || len(m) != 2 {
		return 0, false
	}
	hour, err := strconv.Atoi(h)
	if err != nil || hour < 0 || hour > 23 {
		return 0, false
	}
	minute, err := strconv.Atoi(m)
	if err != nil || minute < 0 || minute > 59 {
		return 0, false
	}
	return hour*60 + minute, true
}

func validDate(value string) bool {
	_, err := time.Parse("2006-01-02", strings.TrimSpace(value))
	return err == nil
}

func decodeRecordBody[T any](raw json.RawMessage) (T, bool) {
	var body T
	if err := json.Unmarshal(raw, &body); err != nil {
		return body, false
	}
	return body, true
}

func writeBack(next *domain.Record, body any) {
	raw, err := json.Marshal(body)
	if err != nil {
		return
	}
	next.Data = raw
}

// checkRoom enforces the registry's invariants before a room is stored.
func checkRoom(s *Server, c *gin.Context, _ domain.User, _ *domain.Record, next *domain.Record) bool {
	body, ok := decodeRecordBody[roomBody](next.Data)
	if !ok {
		fail(c, http.StatusBadRequest, "Body must be a room")
		return false
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" {
		fail(c, http.StatusBadRequest, "name is required")
		return false
	}
	if body.Capacity < 0 || body.Rows < 0 || body.Columns < 0 {
		fail(c, http.StatusBadRequest, "capacity, rows and columns cannot be negative")
		return false
	}
	body.Rows = clampInt(body.Rows, 1, 60)
	body.Columns = clampInt(body.Columns, 1, 60)
	if body.Capacity == 0 {
		body.Capacity = body.Rows * body.Columns
	}
	for _, r := range s.db(c).Records(domain.RecordRooms) {
		if r.ID == next.ID {
			continue
		}
		other, ok := decodeRecordBody[roomBody](r.Data)
		if ok && strings.EqualFold(strings.TrimSpace(other.Name), body.Name) {
			fail(c, http.StatusConflict, "A room with that name already exists")
			return false
		}
	}
	writeBack(next, body)
	return true
}

// checkRoomBooking refuses an overlapping reservation of the same room and
// stamps the booking with the signed-in user.
func checkRoomBooking(s *Server, c *gin.Context, u domain.User, prev *domain.Record, next *domain.Record) bool {
	body, ok := decodeRecordBody[roomBookingBody](next.Data)
	if !ok {
		fail(c, http.StatusBadRequest, "Body must be a room booking")
		return false
	}
	// Only leadership may amend somebody else's reservation; the booker keeps
	// control of their own.
	if prev != nil && !roleIn(u.Role, roomWriters) {
		if old, ok := decodeRecordBody[roomBookingBody](prev.Data); ok &&
			old.BookedByID != "" && old.BookedByID != u.ID {
			fail(c, http.StatusForbidden, "This booking belongs to another member of staff")
			return false
		}
	}
	body.Title = strings.TrimSpace(body.Title)
	if body.Title == "" {
		fail(c, http.StatusBadRequest, "title is required")
		return false
	}
	body.RoomID = strings.TrimSpace(body.RoomID)
	if body.RoomID == "" {
		fail(c, http.StatusBadRequest, "roomId is required")
		return false
	}
	if !validDate(body.Date) {
		fail(c, http.StatusBadRequest, "date must be yyyy-MM-dd")
		return false
	}
	start, okStart := parseClock(body.Start)
	end, okEnd := parseClock(body.End)
	if !okStart || !okEnd || end <= start {
		fail(c, http.StatusBadRequest, "start and end must be HH:MM and end must follow start")
		return false
	}
	if !recordExists(s, c, domain.RecordRooms, body.RoomID) {
		fail(c, http.StatusBadRequest, "Unknown roomId")
		return false
	}
	for _, r := range s.db(c).Records(domain.RecordRoomBookings) {
		if r.ID == next.ID {
			continue
		}
		other, ok := decodeRecordBody[roomBookingBody](r.Data)
		if !ok || other.RoomID != body.RoomID || other.Date != body.Date {
			continue
		}
		otherStart, ok1 := parseClock(other.Start)
		otherEnd, ok2 := parseClock(other.End)
		if !ok1 || !ok2 {
			continue
		}
		if start < otherEnd && end > otherStart {
			fail(c, http.StatusConflict, "The room is already booked then")
			return false
		}
	}
	body.BookedByID = u.ID
	body.BookedByName = u.Name
	writeBack(next, body)
	return true
}

// checkSeatingPlan validates the snapshot: the room exists, each class is a
// real class, every candidate is a real pupil in a class the plan covers, and
// no seat number, grid position or pupil appears twice.
func checkSeatingPlan(s *Server, c *gin.Context, u domain.User, prev *domain.Record, next *domain.Record) bool {
	body, ok := decodeRecordBody[seatingPlanBody](next.Data)
	if !ok {
		fail(c, http.StatusBadRequest, "Body must be a seating plan")
		return false
	}
	body.Title = strings.TrimSpace(body.Title)
	body.RoomName = strings.TrimSpace(body.RoomName)
	body.RoomID = strings.TrimSpace(body.RoomID)
	if body.Title == "" {
		fail(c, http.StatusBadRequest, "title is required")
		return false
	}
	if !validDate(body.Date) {
		fail(c, http.StatusBadRequest, "date must be yyyy-MM-dd")
		return false
	}
	start, ok := parseClock(body.Start)
	if !ok {
		fail(c, http.StatusBadRequest, "start must be HH:MM")
		return false
	}
	if body.End != "" {
		end, ok := parseClock(body.End)
		if !ok || end <= start {
			fail(c, http.StatusBadRequest, "end must be HH:MM and follow start")
			return false
		}
	}
	if body.RoomID == "" && body.RoomName == "" {
		fail(c, http.StatusBadRequest, "Choose a room or name one")
		return false
	}
	if body.RoomID != "" {
		room, found := s.db(c).RecordByID(domain.RecordRooms, body.RoomID)
		if !found {
			fail(c, http.StatusBadRequest, "Unknown roomId")
			return false
		}
		if r, ok := decodeRecordBody[roomBody](room.Data); ok {
			if body.RoomName == "" {
				body.RoomName = r.Name
			}
			if r.Capacity > 0 && len(body.Seats) > r.Capacity {
				fail(c, http.StatusConflict, "More candidates than the room's capacity")
				return false
			}
		}
	}
	body.Rows = clampInt(body.Rows, 1, 80)
	body.Columns = clampInt(body.Columns, 1, 80)
	body.Spacing = clampInt(body.Spacing, 0, 3)
	if len(body.Seats) == 0 {
		fail(c, http.StatusBadRequest, "A plan needs at least one seat")
		return false
	}
	if len(body.Seats) > body.Rows*body.Columns {
		fail(c, http.StatusBadRequest, "The grid has fewer seats than candidates")
		return false
	}

	classes := map[string]bool{}
	for _, classID := range body.ClassIDs {
		classID = strings.TrimSpace(classID)
		if classID == "" {
			continue
		}
		if _, ok := s.db(c).ClassByID(classID); !ok {
			fail(c, http.StatusBadRequest, "Unknown classId "+classID)
			return false
		}
		classes[classID] = true
	}

	seatNumbers := map[int]bool{}
	positions := map[[2]int]bool{}
	candidates := map[string]bool{}
	for _, seat := range body.Seats {
		if seat.StudentID == "" || seat.StudentName == "" {
			fail(c, http.StatusBadRequest, "Every seat needs a student")
			return false
		}
		st, ok := s.db(c).StudentByID(seat.StudentID)
		if !ok {
			fail(c, http.StatusBadRequest, "Unknown studentId "+seat.StudentID)
			return false
		}
		if len(classes) > 0 && !classes[seat.ClassID] {
			fail(c, http.StatusBadRequest, "Seat classId is not one of the plan's classes")
			return false
		}
		// Creation is checked against the live roster. Later saves keep the
		// snapshot: a pupil promoted after the chart was printed must not make
		// an invigilator change impossible.
		if prev == nil && len(classes) > 0 && st.ClassID != seat.ClassID {
			fail(c, http.StatusBadRequest, "A candidate is not in the class recorded on their seat")
			return false
		}
		if seat.Number <= 0 || seatNumbers[seat.Number] {
			fail(c, http.StatusBadRequest, "Seat numbers must be unique and positive")
			return false
		}
		if seat.Row < 0 || seat.Row >= body.Rows || seat.Column < 0 || seat.Column >= body.Columns {
			fail(c, http.StatusBadRequest, "A seat lies outside the grid")
			return false
		}
		pos := [2]int{seat.Row, seat.Column}
		if positions[pos] {
			fail(c, http.StatusBadRequest, "Two candidates share a grid position")
			return false
		}
		if candidates[seat.StudentID] {
			fail(c, http.StatusBadRequest, "A pupil is seated twice")
			return false
		}
		seatNumbers[seat.Number] = true
		positions[pos] = true
		candidates[seat.StudentID] = true
	}

	body.CreatedByID = u.ID
	body.CreatedByName = u.Name
	if body.CreatedAt == "" {
		body.CreatedAt = now()
	}
	if body.Status == "" {
		body.Status = "draft"
	}
	writeBack(next, body)
	return true
}

func recordExists(s *Server, c *gin.Context, kind, id string) bool {
	if kind == "" {
		return false
	}
	_, ok := s.db(c).RecordByID(kind, id)
	return ok
}

func clampInt(v, low, high int) int {
	if v < low {
		return low
	}
	if v > high {
		return high
	}
	return v
}
