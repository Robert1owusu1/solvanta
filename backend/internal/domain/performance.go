package domain

import (
	"fmt"
	"math"
)

// Performance statuses are the three plain-language bands a class teacher
// needs: a pupil is performing, needs a little help, or is not doing well at
// all. They are deliberately derived from the school's own grading scheme, not
// from a platform-wide hard-coded scale: School A can call 70 on-track while
// School B calls 50 on-track.
const (
	PerformanceOnTrack      = "onTrack"
	PerformanceNeedsSupport = "needsSupport"
	PerformanceCritical     = "critical"
	PerformanceNoData       = "noData"
)

// PerformanceLabel is the teacher-facing wording for a status.
func PerformanceLabel(status string) string {
	switch status {
	case PerformanceOnTrack:
		return "Performing"
	case PerformanceNeedsSupport:
		return "Needs a little help"
	case PerformanceCritical:
		return "Not good at all"
	default:
		return "No marks yet"
	}
}

// PerformanceThresholds is the pair of marks that divides the three bands.
// Source says where the pair came from so the UI can explain it:
//
//	performance  — set on the grading scheme for analytics
//	schoolPolicy — the scheme's parent-meeting / repeat marks were reused
//	default      — the conventional 50 / 40 fallback
type PerformanceThresholds struct {
	OnTrackAt     float64 `json:"onTrackAt"`
	CriticalBelow float64 `json:"criticalBelow"`
	Source        string  `json:"source"`
}

// PerformanceThresholds resolves the school's own bands. A school that has
// set performance marks gets exactly those. Otherwise the existing
// parent-meeting / repeat marks are reused, and only if those are blank does
// the conventional 50 / 40 fallback apply. Nothing is silently forced on a
// school that has configured its own policy.
func (s GradingScheme) PerformanceThresholds() PerformanceThresholds {
	on, crit := 50.0, 40.0
	source := "default"
	if s.InterventionBelow != nil {
		on = *s.InterventionBelow
		source = "schoolPolicy"
	}
	if s.RepeatBelow != nil {
		crit = *s.RepeatBelow
		source = "schoolPolicy"
	}
	if s.PerformanceOnTrackAt != nil {
		on = *s.PerformanceOnTrackAt
		source = "performance"
	}
	if s.PerformanceCriticalBelow != nil {
		crit = *s.PerformanceCriticalBelow
		source = "performance"
	}
	if crit > on {
		crit = on
	}
	return PerformanceThresholds{
		OnTrackAt:     roundPerf(on),
		CriticalBelow: roundPerf(crit),
		Source:        source,
	}
}

// PerformanceLevel classifies one mark against the school's bands.
func (s GradingScheme) PerformanceLevel(average float64) string {
	t := s.PerformanceThresholds()
	switch {
	case average < t.CriticalBelow:
		return PerformanceCritical
	case average < t.OnTrackAt:
		return PerformanceNeedsSupport
	default:
		return PerformanceOnTrack
	}
}

// PerformanceSubject is one subject's standing for a pupil. HasData is false
// when the pupil has no marked work in that subject: an empty record is never
// reported as a failure.
type PerformanceSubject struct {
	SubjectID   string  `json:"subjectId"`
	SubjectName string  `json:"subjectName"`
	Average     float64 `json:"average"`
	Grade       string  `json:"grade"`
	Assessments int     `json:"assessments"`
	HasData     bool    `json:"hasData"`
	Status      string  `json:"status"`
}

// PerformanceStatus is a pupil's (or a subject's) status with the reasons a
// teacher can act on.
type PerformanceStatus struct {
	Status       string                `json:"status"`
	Label        string                `json:"label"`
	Average      float64               `json:"average"`
	Grade        string                `json:"grade"`
	HasData      bool                  `json:"hasData"`
	Thresholds   PerformanceThresholds `json:"thresholds"`
	Reasons      []string              `json:"reasons"`
	WeakSubjects []string              `json:"weakSubjects"`
}

// EvaluatePerformance turns the term average and the pupil's subjects into a
// status. A single weak subject is "needs a little help"; two or more
// critical subjects, or a critical overall average, is "not good at all".
// The reasons list names the figures so a status is never an unexplained
// label.
func (s GradingScheme) EvaluatePerformance(average float64, hasData bool, subjects []PerformanceSubject, extraReasons ...string) PerformanceStatus {
	t := s.PerformanceThresholds()
	out := PerformanceStatus{
		Status:       PerformanceNoData,
		Label:        PerformanceLabel(PerformanceNoData),
		Thresholds:   t,
		Reasons:      []string{},
		WeakSubjects: []string{},
	}
	anySubject := false
	for _, sub := range subjects {
		if sub.HasData {
			anySubject = true
			break
		}
	}
	if !hasData && !anySubject {
		return out
	}

	weak := []string{}
	critical := 0
	for _, sub := range subjects {
		if !sub.HasData {
			continue
		}
		if sub.Average < t.OnTrackAt {
			weak = append(weak, sub.SubjectName)
		}
		if sub.Average < t.CriticalBelow {
			critical++
		}
	}

	status := PerformanceOnTrack
	switch {
	case (hasData && average < t.CriticalBelow) || critical >= 2:
		status = PerformanceCritical
	case (hasData && average < t.OnTrackAt) || len(weak) > 0:
		status = PerformanceNeedsSupport
	}

	out.Status = status
	out.Label = PerformanceLabel(status)
	out.HasData = hasData || anySubject
	if hasData {
		out.Average = roundPerf(average)
		if band := s.BandFor(average); band.Grade != "" {
			out.Grade = band.Grade
		}
	}
	out.WeakSubjects = weak

	reasons := []string{}
	if hasData && average < t.OnTrackAt {
		reasons = append(reasons, fmt.Sprintf(
			"Term average %.1f%% is below the school's %.0f%% on-track mark.",
			average, t.OnTrackAt))
	}
	if critical >= 2 {
		reasons = append(reasons, fmt.Sprintf(
			"%d subjects are below the school's %.0f%% critical mark.",
			critical, t.CriticalBelow))
	}
	for _, sub := range subjects {
		if !sub.HasData || sub.Average >= t.OnTrackAt {
			continue
		}
		reasons = append(reasons, fmt.Sprintf("%s %.1f%%", sub.SubjectName, sub.Average))
		if len(reasons) >= 5 {
			break
		}
	}
	for _, r := range extraReasons {
		if r == "" {
			continue
		}
		reasons = append(reasons, r)
	}
	out.Reasons = reasons
	return out
}

// AssessmentTypeLabel is the readable name for an assessment type. The type
// keys are the Flutter enum names; an unknown type keeps its key so a newly
// added type is never silently hidden.
func AssessmentTypeLabel(t string) string {
	switch t {
	case TypeExercise:
		return "Exercise"
	case TypeHomework:
		return "Homework"
	case TypeQuiz:
		return "Quiz"
	case TypeClassTest:
		return "Class Test"
	case TypeMidTerm:
		return "Mid-Term Examination"
	case TypeEndTerm:
		return "End-of-Term Examination"
	case TypeMock:
		return "Mock Examination"
	case TypeDiagnostic:
		return "Diagnostic Assessment"
	case TypeRemedial:
		return "Remedial Assessment"
	case TypeVacation:
		return "Vacation Exercise"
	default:
		return t
	}
}

func roundPerf(v float64) float64 {
	return math.Round(v*10) / 10
}
