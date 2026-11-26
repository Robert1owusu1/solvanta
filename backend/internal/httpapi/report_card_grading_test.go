package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"solvanta/backend/internal/domain"
)

// TestPublishedReportCardUsesTheSchoolGradingPolicy proves the server-side
// report card does not use a hard-coded A–F scale or a simple average: it
// applies the school's class/exam weights and its own grade bands.
func TestPublishedReportCardUsesTheSchoolGradingPolicy(t *testing.T) {
	r, st := newTestServerWithStore(t, Config{})
	admin := login(t, r, "admin@solvanta.app", "admin123")

	grading := `{"schemes":[{"id":"custom","name":"Custom JHS","isDefault":true,"classNames":[],"classWeight":40,"examWeight":60,"bands":[{"min":70,"grade":"A","remark":"Excellent"},{"min":65,"grade":"B","remark":"Good"},{"min":0,"grade":"F","remark":"Fail"}],"showAggregate":false,"coreSubjects":[],"bestOthers":0}]}`
	if rec := do(r, "PUT", "/api/school/grading", grading, bearer(admin)); rec.Code != http.StatusOK {
		t.Fatalf("save grading: %d %s", rec.Code, rec.Body.String())
	}

	body := `{"title":"End of Term Maths","type":"endTerm","subjectId":"MATH","classId":"JHS2A","date":"2026-09-20","maxScore":10,"questions":[]}`
	rec := do(r, "POST", "/api/assessments", body, bearer(admin))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create end-term: %d %s", rec.Code, rec.Body.String())
	}
	var a domain.Assessment
	_ = json.Unmarshal(rec.Body.Bytes(), &a)
	if rec := do(r, "PUT", fmt.Sprintf("/api/assessments/%s/scores/STU-001", a.ID), `{"score":5}`, bearer(admin)); rec.Code != http.StatusOK {
		t.Fatalf("end-term score: %d %s", rec.Code, rec.Body.String())
	}

	rec = do(r, "POST", "/api/report-cards/publish", `{"studentId":"STU-001"}`, bearer(admin))
	if rec.Code != http.StatusCreated {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body.String())
	}
	var card domain.PublishedReportCard
	_ = json.Unmarshal(rec.Body.Bytes(), &card)
	var snap domain.ReportCardSnapshot
	if err := json.Unmarshal(card.Snapshot, &snap); err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	var math *domain.ReportCardSubject
	for i := range snap.Subjects {
		if snap.Subjects[i].SubjectID == "MATH" {
			math = &snap.Subjects[i]
		}
	}
	if math == nil {
		t.Fatalf("no MATH subject in %+v", snap.Subjects)
	}
	// Class work 8/9 = 88.9%, exam 5/10 = 50%; 40/60 gives 65.6%.
	if math.Average != 65.6 {
		t.Fatalf("MATH average = %v, want 65.6 (weighted)", math.Average)
	}
	if math.Grade != "B" || math.Remark != "Good" {
		t.Fatalf("MATH grade = %q/%q, want B/Good from the school bands", math.Grade, math.Remark)
	}
	if math.Assessments != 2 {
		t.Fatalf("MATH assessments = %d, want 2", math.Assessments)
	}
	if snap.GradingSchemeID != "custom" || snap.ClassWeight != 40 || snap.ExamWeight != 60 {
		t.Fatalf("policy not recorded: scheme=%q weights=%v/%v", snap.GradingSchemeID, snap.ClassWeight, snap.ExamWeight)
	}

	// A finished term carries the grading it ended under, even if the live
	// configuration changes later.
	if len(st.PublishedReportCards()) != 1 {
		t.Fatalf("published cards = %d", len(st.PublishedReportCards()))
	}
}
