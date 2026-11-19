package httpapi

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
)

// Report card remarks bank (parity Phase 3): reusable sentences a teacher can
// pick instead of writing every remark from scratch. Shared school content,
// filterable by subject, term and level.

type remarkBody struct {
	Text      string   `json:"text"`
	SubjectID string   `json:"subjectId"`
	Term      string   `json:"term"`
	Level     string   `json:"level"`
	Tags      []string `json:"tags"`
}

func (s *Server) listReportCardRemarks(c *gin.Context) {
	subject := c.Query("subjectId")
	termName := c.Query("term")
	level := c.Query("level")
	q := strings.ToLower(strings.TrimSpace(c.Query("q")))
	out := make([]domain.ReportCardRemark, 0)
	for _, r := range s.db(c).ReportCardRemarks() {
		if subject != "" && r.SubjectID != subject {
			continue
		}
		if termName != "" && r.Term != "" && r.Term != termName {
			continue
		}
		if level != "" && r.Level != "" && r.Level != level {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(r.Text), q) &&
			!strings.Contains(strings.ToLower(strings.Join(r.Tags, " ")), q) {
			continue
		}
		out = append(out, r)
	}
	sendJSON(c, out)
}

func (s *Server) saveReportCardRemark(c *gin.Context) {
	var body remarkBody
	if !bind(c, &body) {
		return
	}
	u := currentUser(c)
	id := c.Param("id")
	var r domain.ReportCardRemark
	if id == "" {
		r = domain.ReportCardRemark{ID: newID("REM"), AuthorID: u.ID, AuthorName: u.Name}
	} else {
		existing, ok := s.db(c).ReportCardRemarkByID(id)
		if !ok {
			fail(c, http.StatusNotFound, "Remark not found")
			return
		}
		if !isLeader(u) && existing.AuthorID != u.ID {
			fail(c, http.StatusForbidden, "You may only edit your own remarks")
			return
		}
		r = existing
	}
	r.Text = strings.TrimSpace(body.Text)
	if r.Text == "" {
		fail(c, http.StatusBadRequest, "Write the remark text")
		return
	}
	if len(r.Text) > maxRemark {
		fail(c, http.StatusBadRequest, "Remarks are limited to 600 characters")
		return
	}
	r.SubjectID = strings.TrimSpace(body.SubjectID)
	r.Term = strings.TrimSpace(body.Term)
	r.Level = strings.TrimSpace(body.Level)
	if len(body.Tags) > 10 {
		fail(c, http.StatusBadRequest, "Use at most 10 tags")
		return
	}
	tags := make([]string, 0, len(body.Tags))
	for _, tag := range body.Tags {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			continue
		}
		if len(tag) > 30 {
			fail(c, http.StatusBadRequest, "Tags are limited to 30 characters")
			return
		}
		tags = append(tags, tag)
	}
	r.Tags = tags
	if id == "" {
		r.CreatedAt = now()
	}
	r.UpdatedAt = now()
	if writeFailed(c, s.db(c).SaveReportCardRemark(r)) {
		return
	}
	action := "remark.create"
	if id != "" {
		action = "remark.update"
	}
	s.audit(c, action, r.ID, "Saved a report card remark", "")
	if id == "" {
		sendCreated(c, r)
		return
	}
	sendJSON(c, r)
}

func (s *Server) deleteReportCardRemark(c *gin.Context) {
	id := c.Param("id")
	r, ok := s.db(c).ReportCardRemarkByID(id)
	if !ok {
		fail(c, http.StatusNotFound, "Remark not found")
		return
	}
	u := currentUser(c)
	if !isLeader(u) && r.AuthorID != u.ID {
		fail(c, http.StatusForbidden, "You may only delete your own remarks")
		return
	}
	if writeFailed(c, s.db(c).DeleteReportCardRemark(id)) {
		return
	}
	s.audit(c, "remark.delete", id, "Deleted a report card remark", "")
	sendJSON(c, gin.H{"deleted": id})
}
