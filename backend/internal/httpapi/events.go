package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
)

// Events and RSVPs (roadmap 3).
//
// A teacher or leader posts an event to a class or the whole school; families
// reply going / not going, add guests and answer the event's short questions.
// The reply is one record per pupil, student-scoped, so a parent sees only
// their own child's reply while staff see the roll-up. New reply-requesting
// events notify each guardian once per child through the existing notification
// pipeline; editing an event does not buzz them again.

type eventQuestionBody struct {
	ID       string `json:"id"`
	Prompt   string `json:"prompt"`
	Required bool   `json:"required"`
}

type eventBody struct {
	ID            string              `json:"id"`
	Title         string              `json:"title"`
	Description   string              `json:"description"`
	Date          string              `json:"date"`
	Start         string              `json:"start"`
	End           string              `json:"end"`
	Location      string              `json:"location"`
	Audience      string              `json:"audience"`
	ClassID       string              `json:"classId"`
	RequiresRsvp  bool                `json:"requiresRsvp"`
	RSVPDeadline  string              `json:"rsvpDeadline"`
	Questions     []eventQuestionBody `json:"questions"`
	Status        string              `json:"status"`
	CreatedByID   string              `json:"createdById"`
	CreatedByName string              `json:"createdByName"`
	CreatedAt     string              `json:"createdAt"`
}

type rsvpBody struct {
	ID              string            `json:"id"`
	EventID         string            `json:"eventId"`
	StudentID       string            `json:"studentId"`
	Response        string            `json:"response"`
	Guests          int               `json:"guests"`
	Answers         map[string]string `json:"answers"`
	Note            string            `json:"note"`
	RespondedByID   string            `json:"respondedById"`
	RespondedByName string            `json:"respondedByName"`
	RespondedAt     string            `json:"respondedAt"`
}

// checkEvent validates an event and decides who may post it. A school-wide
// event is leadership-only; a class event belongs to a class the teacher
// actually teaches.
func checkEvent(s *Server, c *gin.Context, u domain.User, prev *domain.Record, next *domain.Record) bool {
	body, ok := decodeRecordBody[eventBody](next.Data)
	if !ok {
		fail(c, http.StatusBadRequest, "Body must be an event")
		return false
	}
	body.Title = strings.TrimSpace(body.Title)
	body.Description = strings.TrimSpace(body.Description)
	body.Location = strings.TrimSpace(body.Location)
	body.Date = strings.TrimSpace(body.Date)
	body.Start = strings.TrimSpace(body.Start)
	body.End = strings.TrimSpace(body.End)
	body.ClassID = strings.TrimSpace(body.ClassID)
	body.Audience = strings.ToLower(strings.TrimSpace(body.Audience))
	body.RSVPDeadline = strings.TrimSpace(body.RSVPDeadline)
	if body.Audience == "" {
		if body.ClassID == "" {
			body.Audience = "school"
		} else {
			body.Audience = "class"
		}
	}
	if body.Title == "" {
		fail(c, http.StatusBadRequest, "title is required")
		return false
	}
	if !isISODate(body.Date) {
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
	switch body.Audience {
	case "school":
		if body.ClassID != "" {
			fail(c, http.StatusBadRequest, "A school-wide event has no classId")
			return false
		}
		if !roleIn(u.Role, roomWriters) {
			fail(c, http.StatusForbidden, "Only school leaders can post a school-wide event")
			return false
		}
	case "class":
		if body.ClassID == "" {
			fail(c, http.StatusBadRequest, "Choose the class this event is for")
			return false
		}
		if _, ok := s.db(c).ClassByID(body.ClassID); !ok {
			fail(c, http.StatusBadRequest, "Unknown classId "+body.ClassID)
			return false
		}
		if !s.teacherCoversClass(c, u, body.ClassID) {
			fail(c, http.StatusForbidden, "You may only post to your own classes")
			return false
		}
	default:
		fail(c, http.StatusBadRequest, "audience must be school or class")
		return false
	}
	if body.RSVPDeadline != "" {
		if !isISODate(body.RSVPDeadline) {
			fail(c, http.StatusBadRequest, "rsvpDeadline must be yyyy-MM-dd")
			return false
		}
		if body.RSVPDeadline > body.Date {
			fail(c, http.StatusBadRequest, "The RSVP deadline cannot be after the event")
			return false
		}
	}
	if !body.RequiresRsvp {
		body.RSVPDeadline = ""
		body.Questions = nil
	}
	// A short form, not a survey builder: at most ten questions, each with a
	// stable id so an answer always maps back to its prompt.
	questions := make([]eventQuestionBody, 0, len(body.Questions))
	for i, q := range body.Questions {
		q.Prompt = strings.TrimSpace(q.Prompt)
		if q.Prompt == "" {
			continue
		}
		if q.ID == "" {
			q.ID = "EVQ-" + itoa(i+1)
		}
		questions = append(questions, q)
		if len(questions) == 10 {
			break
		}
	}
	body.Questions = questions
	if body.Status == "" {
		body.Status = "open"
	}
	switch body.Status {
	case "open", "closed", "cancelled":
	default:
		fail(c, http.StatusBadRequest, "status must be open, closed or cancelled")
		return false
	}
	if prev == nil {
		body.CreatedByID = u.ID
		body.CreatedByName = u.Name
		body.CreatedAt = now()
	} else if old, ok := decodeRecordBody[eventBody](prev.Data); ok {
		body.CreatedByID = old.CreatedByID
		body.CreatedByName = old.CreatedByName
		body.CreatedAt = old.CreatedAt
	}
	writeBack(next, body)
	return true
}

// checkRsvp validates a family's reply. It is deliberately strict about the
// audience: a parent may only answer for their own child, a pupil only for
// themselves, and only when the event is still asking.
func checkRsvp(s *Server, c *gin.Context, u domain.User, _ *domain.Record, next *domain.Record) bool {
	body, ok := decodeRecordBody[rsvpBody](next.Data)
	if !ok {
		fail(c, http.StatusBadRequest, "Body must be an RSVP")
		return false
	}
	body.EventID = strings.TrimSpace(body.EventID)
	body.StudentID = strings.TrimSpace(body.StudentID)
	body.Response = strings.ToLower(strings.TrimSpace(body.Response))
	body.Note = strings.TrimSpace(body.Note)
	if body.EventID == "" || body.StudentID == "" {
		fail(c, http.StatusBadRequest, "eventId and studentId are required")
		return false
	}
	if body.Response != "going" && body.Response != "not_going" {
		fail(c, http.StatusBadRequest, "response must be going or not_going")
		return false
	}
	if body.Guests < 0 || body.Guests > 10 {
		fail(c, http.StatusBadRequest, "guests must be between 0 and 10")
		return false
	}
	if len(body.Note) > 500 {
		fail(c, http.StatusBadRequest, "Keep the note under 500 characters")
		return false
	}

	eventRec, found := s.db(c).RecordByID(domain.RecordEvents, body.EventID)
	if !found {
		fail(c, http.StatusBadRequest, "Unknown eventId")
		return false
	}
	event, ok := decodeRecordBody[eventBody](eventRec.Data)
	if !ok {
		fail(c, http.StatusBadRequest, "The event could not be read")
		return false
	}
	if !event.RequiresRsvp {
		fail(c, http.StatusBadRequest, "This event does not ask for replies")
		return false
	}
	if event.Status != "" && event.Status != "open" {
		fail(c, http.StatusConflict, "This event is no longer accepting replies")
		return false
	}
	if event.RSVPDeadline != "" {
		if today() > event.RSVPDeadline {
			fail(c, http.StatusConflict, "The RSVP deadline has passed")
			return false
		}
	} else if today() > event.Date {
		fail(c, http.StatusConflict, "This event has passed")
		return false
	}

	student, found := s.db(c).StudentByID(body.StudentID)
	if !found {
		fail(c, http.StatusBadRequest, "Unknown studentId")
		return false
	}
	if event.ClassID != "" && student.ClassID != event.ClassID {
		fail(c, http.StatusForbidden, "This pupil is not in the event's class")
		return false
	}
	if student.Status != "" && !strings.EqualFold(student.Status, "active") {
		fail(c, http.StatusConflict, "This pupil is no longer active")
		return false
	}
	switch u.Role {
	case domain.RoleParent:
		if student.ParentUserID != u.ID && !containsString(u.StudentIDs, student.ID) {
			fail(c, http.StatusForbidden, "Not your child")
			return false
		}
	case domain.RoleStudent:
		if stringToStudentID(u.ID) != student.ID {
			fail(c, http.StatusForbidden, "You may only reply for yourself")
			return false
		}
	default:
		fail(c, http.StatusForbidden, "Only a pupil or guardian may reply")
		return false
	}

	// Keep answers only for questions the event actually asked, and bound each
	// answer so one form cannot store an essay.
	allowed := map[string]bool{}
	for _, q := range event.Questions {
		allowed[q.ID] = true
	}
	answers := map[string]string{}
	for key, value := range body.Answers {
		if !allowed[key] {
			continue
		}
		value = strings.TrimSpace(value)
		if len(value) > 500 {
			value = value[:500]
		}
		if value != "" {
			answers[key] = value
		}
	}
	body.Answers = answers
	if body.Response != "going" {
		body.Guests = 0
	}

	for _, r := range s.db(c).Records(domain.RecordRsvps) {
		if r.ID == next.ID {
			continue
		}
		other, ok := decodeRecordBody[rsvpBody](r.Data)
		if ok && other.EventID == body.EventID && other.StudentID == body.StudentID {
			fail(c, http.StatusConflict, "This pupil has already replied to the event")
			return false
		}
	}

	body.RespondedByID = u.ID
	body.RespondedByName = u.Name
	body.RespondedAt = now()
	writeBack(next, body)
	return true
}

// notifyNewEvent tells each guardian of the audience that a reply is wanted.
// It runs after a successful save, so a rejected write never notifies anyone.
func (s *Server) notifyNewEvent(c *gin.Context, r domain.Record) {
	var event eventBody
	if err := json.Unmarshal(r.Data, &event); err != nil || !event.RequiresRsvp {
		return
	}
	if event.Status != "" && event.Status != "open" {
		return
	}
	when := event.Date + " " + event.Start
	if event.Location != "" {
		when += " · " + event.Location
	}
	if event.RSVPDeadline != "" {
		when += " · reply by " + event.RSVPDeadline
	}
	for _, student := range s.db(c).Students() {
		if student.Status != "" && !strings.EqualFold(student.Status, "active") {
			continue
		}
		if event.ClassID != "" && student.ClassID != event.ClassID {
			continue
		}
		if student.ParentUserID == "" {
			continue
		}
		s.notify(c, student.ParentUserID, domain.NotifEvent,
			"New event: "+event.Title, when, student.ID)
	}
}

func containsString(list []string, needle string) bool {
	for _, value := range list {
		if value == needle {
			return true
		}
	}
	return false
}
