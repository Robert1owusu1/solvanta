package httpapi

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
	"solvanta/backend/internal/marking"
)

// Notify guardians about a recorded assessment (parity Phase 4).
//
// This is an explicit release: a caller must send confirm:true, and the
// message quotes the marks already in the ledger — never an estimate. It
// queues an in-app notification for each linked parent and, where the school
// has turned on the `assessments` SMS purpose, a text through the existing
// family-number path.

type notifyGuardiansBody struct {
	AssessmentID string   `json:"assessmentId"`
	StudentIDs   []string `json:"studentIds"`
	Note         string   `json:"note"`
	Confirm      bool     `json:"confirm"`
}

func (s *Server) notifyGuardians(c *gin.Context) {
	var body notifyGuardiansBody
	if !bind(c, &body) {
		return
	}
	if !body.Confirm {
		fail(c, http.StatusBadRequest,
			"Sending a result to families needs confirm: true")
		return
	}
	st := s.db(c)
	a, ok := st.AssessmentByID(strings.TrimSpace(body.AssessmentID))
	if !ok {
		fail(c, http.StatusNotFound, "Assessment not found")
		return
	}
	u := currentUser(c)
	if !s.teacherCoversClass(c, u, a.ClassID) {
		fail(c, http.StatusForbidden, "You may only notify your own class")
		return
	}
	if a.EffectiveTotal() <= 0 {
		fail(c, http.StatusBadRequest,
			"This paper has no total yet, so there is no result to send")
		return
	}

	// An explicit list is checked against the class; an empty list means the
	// whole class, which is the ordinary "results are out" announcement.
	targets := map[string]bool{}
	for _, id := range body.StudentIDs {
		id = strings.TrimSpace(id)
		if id != "" {
			targets[id] = true
		}
	}
	note := strings.TrimSpace(body.Note)
	if len(note) > 240 {
		fail(c, http.StatusBadRequest, "Keep the note under 240 characters")
		return
	}

	notified, sms, skipped := 0, 0, 0
	for _, student := range st.Students() {
		if student.ClassID != a.ClassID || (student.Status != "" && student.Status != "active") {
			continue
		}
		if len(targets) > 0 && !targets[student.ID] {
			continue
		}
		sub, recorded := st.SubmissionFor(a.ID, student.ID)
		if !recorded {
			// No marked script: a guardian must not be told a score that does
			// not exist.
			skipped++
			continue
		}
		bodyText := ""
		if sub.Absent {
			bodyText = student.FullName() + " was marked absent for " + a.Title + " (" + domain.SubjectName(a.SubjectID) + ")."
		} else {
			total := a.EffectiveTotal()
			pct := 100 * sub.Earned / total
			bodyText = student.FullName() + " scored " + formatMarks(sub.Earned) + "/" +
				formatMarks(total) + " (" + formatMarks(round1(pct)) + "%, Grade " +
				marking.GradeLetter(pct) + ") in " + a.Title + " — " + domain.SubjectName(a.SubjectID) + "."
		}
		if note != "" {
			bodyText += " " + note
		}
		if student.ParentUserID != "" {
			s.notify(c, student.ParentUserID, domain.NotifAssessment,
				a.Title+" — result for "+student.FullName(), bodyText, student.ID)
		}
		sms += s.textFamily(c, student.ID, smsAssessment,
			schoolLabel(st)+": "+bodyText)
		notified++
	}
	if notified == 0 {
		fail(c, http.StatusBadRequest,
			"No recorded results to send for that paper")
		return
	}
	s.audit(c, "assessment.notify", a.ID,
		"Notified guardians about "+a.Title+" ("+itoa(notified)+" pupils)", "")
	sendJSON(c, gin.H{
		"assessmentId": a.ID, "students": notified, "sms": sms,
		"skipped": skipped,
	})
}
