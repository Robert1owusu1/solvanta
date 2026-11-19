package domain

// Analytics (parity Phase 4).
//
// Everything in this phase is a projection of the marks, attendance, staffing
// and audit rows the school already has. The only new stored configuration is
// a scoring profile: a named composition of report weights that a school can
// apply to a class range, and the departments it belongs to.

// Scoring sources. A component names where its score comes from:
//
//	all        every graded assessment in the term
//	classScore continuous assessment (everything that is not an exam type)
//	exam       examination types (Mid-Term, End-of-Term, Mock, Diagnostic,
//	           Remedial — see IsExamType)
//	attendance the term's attendance percentage
//
// Any concrete assessment type ("quiz", "homework", "mock"…) is also valid,
// so a school can weight one category on its own. An unknown source is
// rejected rather than silently scoring zero.
const (
	ScoringSourceAll        = "all"
	ScoringSourceClassScore = "classScore"
	ScoringSourceExam       = "exam"
	ScoringSourceAttendance = "attendance"
)

// ScoringComponent is one weighted line of a profile. Weights are percentages
// and must add up to 100 across the profile.
type ScoringComponent struct {
	Key    string  `json:"key"`
	Label  string  `json:"label"`
	Source string  `json:"source"`
	Weight float64 `json:"weight"`
}

// ScoringProfile is a named final-score composition. ClassNames is a list of
// class levels (JHS1, B4…) it applies to; empty means every class. It is
// school configuration: leaders write it, everyone who reads marks may read
// and compute it.
type ScoringProfile struct {
	ID           string             `json:"id"`
	Name         string             `json:"name"`
	Description  string             `json:"description,omitempty"`
	ClassNames   []string           `json:"classNames"`
	Components   []ScoringComponent `json:"components"`
	Active       bool               `json:"active"`
	CreatedBy    string             `json:"createdBy,omitempty"`
	CreatedAt    string             `json:"createdAt,omitempty"`
	UpdatedAt    string             `json:"updatedAt,omitempty"`
	LastEditedBy string             `json:"lastEditedBy,omitempty"`
}

func (p ScoringProfile) Key() string { return p.ID }

// AppliesTo reports whether the profile names [classLevel] (or every class).
func (p ScoringProfile) AppliesTo(classLevel string) bool {
	if len(p.ClassNames) == 0 {
		return true
	}
	for _, n := range p.ClassNames {
		if n == classLevel {
			return true
		}
	}
	return false
}

// ScoringProfileLink ties a profile to a department (optionally one academic
// year). Links are how a school says "the science department scores with the
// 20/20/60 profile" without duplicating the weights.
type ScoringProfileLink struct {
	ID             string `json:"id"`
	ProfileID      string `json:"profileId"`
	DepartmentID   string `json:"departmentId"`
	AcademicYearID string `json:"academicYearId,omitempty"`
	CreatedAt      string `json:"createdAt,omitempty"`
}

func (l ScoringProfileLink) Key() string { return l.ID }

// ScoringBreakdown is one component's contribution to a computed final score.
type ScoringBreakdown struct {
	Key          string  `json:"key"`
	Label        string  `json:"label"`
	Source       string  `json:"source"`
	Weight       float64 `json:"weight"`
	Score        float64 `json:"score"`
	Contribution float64 `json:"contribution"`
	Assessments  int     `json:"assessments"`
	// Available is false when the pupil has no data for the component. Such a
	// component contributes nothing and is excluded from the weighted mean —
	// an unrecorded exam is not a zero.
	Available bool `json:"available"`
}

// ScoringResult is the final score with its working shown.
type ScoringResult struct {
	ProfileID   string             `json:"profileId"`
	ProfileName string             `json:"profileName"`
	StudentID   string             `json:"studentId"`
	StudentName string             `json:"studentName"`
	ClassID     string             `json:"classId"`
	Term        string             `json:"term"`
	Year        string             `json:"year"`
	Components  []ScoringBreakdown `json:"components"`
	FinalScore  float64            `json:"finalScore"`
	Grade       string             `json:"grade"`
	// Coverage is the share of the profile's weights that had data (100 when
	// every component could be scored). Complete is Coverage == 100.
	Coverage float64 `json:"coverage"`
	Complete bool    `json:"complete"`
}
