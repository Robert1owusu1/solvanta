package domain

// Structure & people (parity Phase 1): the school's configuration tables —
// academic years, class↔subject allocation, departments, the explicit staff
// allocation register, and the guardian-link request workflow.
//
// These are server-side configuration rows, not domain.Record kinds: they are
// school set-up and identity data, never a teacher's per-student class record,
// so they do not belong in the offline sync queue.

// AcademicYear is one school year, with the terms it runs. Only one year is
// current at a time; the client still reads SchoolTerm for "the term I am in".
type AcademicYear struct {
	ID        string       `json:"id"`
	Name      string       `json:"name"`      // e.g. 2026/2027
	StartDate string       `json:"startDate"` // yyyy-mm-dd
	EndDate   string       `json:"endDate"`   // yyyy-mm-dd
	Current   bool         `json:"current"`
	Terms     []SchoolTerm `json:"terms"`
	CreatedAt string       `json:"createdAt,omitempty"`
}

func (y AcademicYear) Key() string { return y.ID }

// Term returns the year's term with this name.
func (y AcademicYear) Term(name string) (SchoolTerm, bool) {
	for _, t := range y.Terms {
		if t.Name == name {
			return t, true
		}
	}
	return SchoolTerm{}, false
}

// ClassSubject records that a class studies a subject in an academic year.
// The same class/subject pair is either allocated or not — sparse by design.
type ClassSubject struct {
	ClassID        string `json:"classId"`
	SubjectID      string `json:"subjectId"`
	AcademicYearID string `json:"academicYearId,omitempty"`
	CreatedAt      string `json:"createdAt,omitempty"`
}

// Department groups subjects (used by scoring profiles in Phase 4). The head
// is a staff account; SubjectIDs are domain.Subjects ids.
type Department struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	HeadUserID string   `json:"headUserId,omitempty"`
	SubjectIDs []string `json:"subjectIds"`
	Notes      string   `json:"notes,omitempty"`
	CreatedAt  string   `json:"createdAt,omitempty"`
}

func (d Department) Key() string { return d.ID }

// StaffAssignment is the explicit "who teaches what" register: one row per
// teacher × class × subject × year (and optionally term). IsMainTeacher marks
// the class teacher, of whom there is at most one per class/year/term.
type StaffAssignment struct {
	ID             string `json:"id"`
	UserID         string `json:"userId"`
	ClassID        string `json:"classId"`
	SubjectID      string `json:"subjectId"`
	AcademicYearID string `json:"academicYearId,omitempty"`
	Term           string `json:"term,omitempty"`
	IsMainTeacher  bool   `json:"isMainTeacher"`
	CreatedAt      string `json:"createdAt,omitempty"`
	UpdatedAt      string `json:"updatedAt,omitempty"`
}

func (a StaffAssignment) Key() string { return a.ID }

// Guardian link request statuses.
const (
	GuardianRequestPending  = "pending"
	GuardianRequestApproved = "approved"
	GuardianRequestRejected = "rejected"
)

// GuardianLinkRequest is a parent asking the school to add a child to their
// portal. A leader approves or rejects it; approval links both sides. The
// parent's request never reveals whether a student id exists — StudentFound is
// only serialised to leaders.
type GuardianLinkRequest struct {
	ID           string `json:"id"`
	ParentUserID string `json:"parentUserId"`
	StudentID    string `json:"studentId"`
	Relation     string `json:"relation,omitempty"`
	Note         string `json:"note,omitempty"`
	Status       string `json:"status"`
	StudentFound bool   `json:"studentFound"`
	DecidedBy    string `json:"decidedBy,omitempty"`
	DecidedAt    string `json:"decidedAt,omitempty"`
	CreatedAt    string `json:"createdAt,omitempty"`
}

func (r GuardianLinkRequest) Key() string { return r.ID }

// Guardian is the registry's view of one linked family: the parent account and
// the children currently on it.
type Guardian struct {
	UserID     string    `json:"userId"`
	Name       string    `json:"name"`
	Email      string    `json:"email"`
	Phone      string    `json:"phone,omitempty"`
	StudentIDs []string  `json:"studentIds"`
	Students   []Student `json:"students"`
}

// HasSubject reports whether id is a curriculum subject.
func HasSubject(id string) bool {
	for _, s := range Subjects {
		if s.ID == id {
			return true
		}
	}
	return false
}
