package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
)

// Server-managed report card templates (parity Phase 3). The three layouts are
// still rendered by the client's designer; these records let a school rename
// them, choose the default, toggle attendance/positions/fees, and keep the
// choice with the school rather than in one teacher's browser.
//
// config is layout-owned JSON. The renderer reads the keys it knows and ignores
// the rest, so adding a toggle never invalidates a saved template.

var reportReaders = []string{
	domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher,
	domain.RoleTeacher, domain.RoleStaff,
}

// reportWriters may generate a transcript or write to the remarks bank:
// leaders and teachers (a teacher is scoped to their own class in the handler).
var reportWriters = []string{
	domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher,
	domain.RoleTeacher,
}

// reportManagers own the release decisions: publishing cards, batch exports,
// revoking a transcript, and editing the template catalogue.
var reportManagers = []string{
	domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher,
}

type templateBody struct {
	Name   string          `json:"name"`
	Layout string          `json:"layout"`
	Config json.RawMessage `json:"config"`
	Active *bool           `json:"active"`
}

func (s *Server) listReportCardTemplates(c *gin.Context) {
	sendJSON(c, s.db(c).ReportCardTemplates())
}

func (s *Server) saveReportCardTemplate(c *gin.Context) {
	var body templateBody
	if !bind(c, &body) {
		return
	}
	id := c.Param("id")
	var t domain.ReportCardTemplate
	if id == "" {
		t = domain.ReportCardTemplate{ID: newID("TPL"), Active: true, Layout: domain.LayoutTerminal}
	} else {
		existing, ok := s.db(c).ReportCardTemplateByID(id)
		if !ok {
			fail(c, http.StatusNotFound, "Report card template not found")
			return
		}
		t = existing
	}
	t.Name = strings.TrimSpace(body.Name)
	if t.Name == "" {
		fail(c, http.StatusBadRequest, "Give the template a name")
		return
	}
	if len(t.Name) > 80 {
		fail(c, http.StatusBadRequest, "Template names are limited to 80 characters")
		return
	}
	if body.Layout != "" {
		switch body.Layout {
		case domain.LayoutTerminal, domain.LayoutModern, domain.LayoutTranscript:
			t.Layout = body.Layout
		default:
			fail(c, http.StatusBadRequest, "layout must be terminal, modern or transcript")
			return
		}
	}
	if body.Config != nil {
		var probe map[string]any
		if err := json.Unmarshal(body.Config, &probe); err != nil || probe == nil {
			fail(c, http.StatusBadRequest, "config must be a JSON object")
			return
		}
		if len(body.Config) > 8192 {
			fail(c, http.StatusBadRequest, "Template config is too large")
			return
		}
		t.Config = body.Config
	}
	if t.Config == nil {
		t.Config = json.RawMessage(`{}`)
	}
	if body.Active != nil {
		t.Active = *body.Active
	}
	if id == "" {
		t.CreatedAt = now()
	}
	t.UpdatedAt = now()
	if writeFailed(c, s.db(c).SaveReportCardTemplate(t)) {
		return
	}
	action := "report_template.create"
	if id != "" {
		action = "report_template.update"
	}
	s.audit(c, action, t.ID, "Saved report card template "+t.Name, "")
	if id == "" {
		sendCreated(c, t)
		return
	}
	sendJSON(c, t)
}

func (s *Server) deleteReportCardTemplate(c *gin.Context) {
	id := c.Param("id")
	t, ok := s.db(c).ReportCardTemplateByID(id)
	if !ok {
		fail(c, http.StatusNotFound, "Report card template not found")
		return
	}
	if writeFailed(c, s.db(c).DeleteReportCardTemplate(id)) {
		return
	}
	s.audit(c, "report_template.delete", id, "Deleted report card template "+t.Name, "")
	sendJSON(c, gin.H{"deleted": id})
}
