package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"solvanta/backend/internal/domain"
)

// Role endpoint acceptance matrix — the "what may each role do" contract.
// Every case asserts the exact HTTP status each of the six seeded demo roles
// receives, so a regression in route-level authorization fails loudly here.
// Record/data-level scoping assertions live alongside them.

type rbacCase struct {
	name    string
	method  string
	path    string
	body    string
	allowed []string // role keys that must NOT be 403
	denied  []string // role keys that must be 403
}

var demoAccounts = map[string][2]string{
	"superAdmin":  {"super@solvanta.app", "super123"},
	"schoolAdmin": {"admin@solvanta.app", "admin123"},
	"headteacher": {"head@school.gh", "head123"},
	"teacher":     {"efua.mensah@school.gh", "teacher123"},
	"parent":      {"ama.owusu@school.gh", "parent123"},
	"student":     {"kojo.owusu@school.gh", "student123"},
	"staff":       {"staff@school.gh", "staff123"},
	"accountant":  {"bursar@school.gh", "bursar123"},
}

func TestRoleEndpointMatrix(t *testing.T) {
	// Each role gets one token per server instance (fresh servers per group
	// would defeat the purpose; one seeded server keeps ids stable).
	r := newTestServer(t, Config{})
	tokens := map[string]string{}
	for role, acct := range demoAccounts {
		tokens[role] = login(t, r, acct[0], acct[1])
	}
	tokens["contentEditor"] = contentEditorToken(t, r, tokens["schoolAdmin"])

	cases := []rbacCase{

		// Analytics parity (Phase 4). Academic analytics are for the
		// assessment-facing roles; finance and content seats see no marks.
		{
			name: "scoring profiles are readable by academic roles", method: "GET",
			path: "/api/scoring-profiles", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher", "staff"},
			denied:  []string{"parent", "student", "accountant", "contentEditor"},
		},
		{
			name: "scoring profiles are written by leaders", method: "POST",
			path:    "/api/scoring-profiles",
			body:    `{"name":"RBAC","components":[{"source":"all","weight":100}]}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher"},
			denied:  []string{"teacher", "staff", "parent", "student", "accountant", "contentEditor"},
		},
		{
			name: "scoring weights are leader-only", method: "PUT",
			path:    "/api/scoring-profiles/SP-GES-3070/weights",
			body:    `{"components":[{"source":"all","weight":100}]}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher"},
			denied:  []string{"teacher", "staff", "accountant", "contentEditor"},
		},
		{
			name: "scoring compute follows analytics read scope", method: "POST",
			path:    "/api/scoring-profiles/compute",
			body:    `{"profileId":"SP-GES-3070","studentId":"STU-001"}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher", "staff"},
			denied:  []string{"parent", "student", "accountant", "contentEditor"},
		},
		{
			name: "department links are leader-only", method: "POST",
			path:    "/api/scoring-profiles/department-links",
			body:    `{"profileId":"SP-GES-3070","departmentId":"DEP-X"}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher"},
			denied:  []string{"teacher", "staff", "accountant", "contentEditor"},
		},
		{
			name: "mock analysis is academic", method: "GET",
			path: "/api/mock-analysis/school", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher", "staff"},
			denied:  []string{"parent", "student", "accountant", "contentEditor"},
		},
		{
			name: "class analysis overview is academic", method: "GET",
			path: "/api/class-analysis/overview?classId=JHS2A", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher", "staff"},
			denied:  []string{"parent", "student", "accountant", "contentEditor"},
		},
		{
			name: "class analysis rankings are academic", method: "GET",
			path: "/api/class-analysis/student-rankings?classId=JHS2A", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher", "staff"},
			denied:  []string{"parent", "student", "accountant", "contentEditor"},
		},
		{
			name: "student analysis is academic", method: "GET",
			path: "/api/student-analysis?studentId=STU-001", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher", "staff"},
			denied:  []string{"parent", "student", "accountant", "contentEditor"},
		},
		{
			name: "teacher reports are leader-only", method: "GET",
			path: "/api/teacher-report/overview", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher"},
			denied:  []string{"teacher", "staff", "parent", "student", "accountant", "contentEditor"},
		},
		{
			name: "teacher report CSV export is leader-only", method: "GET",
			path: "/api/teacher-report/by-teacher/export?teacherId=USR-TCH-001", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher"},
			denied:  []string{"teacher", "staff", "accountant", "contentEditor"},
		},
		{
			name: "activity feed is leaders and support staff", method: "GET",
			path: "/api/activity", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "staff"},
			denied:  []string{"teacher", "parent", "student", "accountant", "contentEditor"},
		},
		{
			name: "activity analytics is leaders and support staff", method: "GET",
			path: "/api/activity/analytics", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "staff"},
			denied:  []string{"teacher", "parent", "student", "accountant", "contentEditor"},
		},
		{
			name: "assessment frequency is academic", method: "GET",
			path: "/api/assessments/analytics/frequency", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher", "staff"},
			denied:  []string{"parent", "student", "accountant", "contentEditor"},
		},
		{
			name: "score progress is academic", method: "GET",
			path: "/api/assessments/score-progress/grouped", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher", "staff"},
			denied:  []string{"parent", "student", "accountant", "contentEditor"},
		},
		{
			name: "per-assessment term analysis is academic", method: "GET",
			path: "/api/assessments/ASSMT-ENG-T1/term-analysis", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher", "staff"},
			denied:  []string{"parent", "student", "accountant", "contentEditor"},
		},
		{
			name: "per-assessment student drill-down is academic", method: "GET",
			path: "/api/assessments/ASSMT-ENG-T1/student/STU-001", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher", "staff"},
			denied:  []string{"parent", "student", "accountant", "contentEditor"},
		},
		{
			name: "guardian notify is assessment writers only", method: "POST",
			path:    "/api/assessments/notify",
			body:    `{"assessmentId":"ASSMT-ENG-T1"}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher"},
			denied:  []string{"staff", "parent", "student", "accountant", "contentEditor"},
		},
		{
			name: "create student is admin+head only", method: "POST",
			path: "/api/students", body: `{"firstName":"Test","lastName":"Child","gender":"M","classId":"JHS1A"}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher"},
			denied:  []string{"teacher", "parent", "student"},
		},
		{
			name: "edit student is admin+head only", method: "PATCH",
			path: "/api/students/STU-001", body: `{"firstName":"Kojo2"}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher"},
			denied:  []string{"teacher", "parent", "student"},
		},
		{
			name: "promote student is admin+head only", method: "POST",
			// Promote a pupil that no later case depends on: promoting STU-001
			// would legitimately make its own-class assignment case fail.
			path: "/api/students/STU-003/promote", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher"},
			denied:  []string{"teacher", "parent", "student"},
		},
		{
			name: "question bank (with answers) is staff-only", method: "GET",
			path: "/api/questions", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher", "contentEditor"},
			denied:  []string{"parent", "student"},
		},
		{
			name: "AI draft requests are staff-only", method: "GET",
			path: "/api/questions/ai/requests", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher"},
			denied:  []string{"parent", "student"},
		},
		{
			name: "create question is teacher+", method: "POST",
			path: "/api/questions", body: `{"type":"mcq","subjectId":"MATH","classId":"JHS2A","stem":"1+1?","options":["2","3"],"correctAnswer":"2"}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher", "contentEditor"},
			denied:  []string{"parent", "student"},
		},
		{
			name: "delete question is admin+head", method: "DELETE",
			path: "/api/questions/Q-MATH-003", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher"},
			denied:  []string{"teacher", "parent", "student", "contentEditor"},
		},
		{
			name: "create assessment is teacher+", method: "POST",
			path: "/api/assessments", body: `{"title":"T","type":"classTest","subjectId":"MATH","classId":"JHS2A"}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher"},
			denied:  []string{"parent", "student", "contentEditor"},
		},
		{
			name: "create exam assessment is school leaders only (midTerm)", method: "POST",
			path: "/api/assessments", body: `{"title":"EOT","type":"midTerm","subjectId":"MATH","classId":"JHS2A","questions":[{"stem":"q","marks":2}]}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher"},
			denied:  []string{"teacher", "parent", "student"},
		},
		{
			name: "create formal diagnostic/remedial is school leaders only", method: "POST",
			path: "/api/assessments", body: `{"title":"DG","type":"diagnostic","subjectId":"SCI","classId":"JHS2A","questions":[{"stem":"q","marks":2}]}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher"},
			denied:  []string{"teacher", "parent", "student"},
		},
		{
			name: "create assignment is teacher+", method: "POST",
			path: "/api/assignments", body: `{"title":"HW","classId":"JHS2A","subjectId":"MATH","deadline":"2026-10-01"}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher"},
			denied:  []string{"parent", "student"},
		},
		{
			name: "create intervention is teacher+", method: "POST",
			path: "/api/interventions", body: `{"studentId":"STU-001","subjectId":"MATH","topic":"Fractions","plan":"Practice"}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher"},
			denied:  []string{"parent", "student"},
		},
		{
			name: "create announcement is staff+", method: "POST",
			path: "/api/announcements", body: `{"title":"Assembly","body":"Tomorrow 8am","audience":"school"}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher"},
			denied:  []string{"parent", "student"},
		},
		{
			name: "list users is admin+head", method: "GET",
			path: "/api/users", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher"},
			denied:  []string{"teacher", "parent", "student", "contentEditor"},
		},
		{
			name: "audit log is admin+head", method: "GET",
			path: "/api/audit", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher"},
			denied:  []string{"teacher", "parent", "student", "contentEditor"},
		},
		{
			name: "mark assessment verdicts is teacher+", method: "POST",
			path: "/api/assessments/ASSMT-MAT-HALF/verdicts", body: `{"verdicts":[{"studentId":"STU-001","verdict":{}}]}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher"},
			denied:  []string{"parent", "student"},
		},
		{
			name: "save attendance day is staff+", method: "PUT",
			path: "/api/attendance/class/JHS2A/date/2026-09-20", body: `{"records":[]}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher"},
			denied:  []string{"parent", "student", "contentEditor"},
		},
		{
			name: "attendance correction is teacher+", method: "POST",
			path: "/api/attendance/correction", body: `{"studentId":"STU-001","date":"2026-09-20","status":"present","reason":"test"}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher"},
			denied:  []string{"parent", "student"},
		},
		{
			name: "publish AI draft is teacher+", method: "POST",
			path: "/api/questions/ai/requests/REQ-1/publish", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher"},
			denied:  []string{"parent", "student"},
		},
		{
			name: "student can complete own assignment", method: "POST",
			path: "/api/assignments/ASG-001/complete", body: ``,
			allowed: []string{"student"},
			denied:  []string{"superAdmin", "schoolAdmin", "headteacher", "teacher", "parent"},
		},
		{
			name: "student cannot read audit", method: "GET",
			path: "/api/audit", body: ``,
			allowed: nil,
			denied:  []string{"parent", "student", "teacher"},
		},
		{
			name: "structure writes are leaders only", method: "PUT",
			path: "/api/structure/classes/JHS2A/subjects/ENG", body: `{"academicYearId":""}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher"},
			denied:  []string{"teacher", "parent", "student", "contentEditor"},
		},
		{
			name: "academic year writes are leaders only", method: "POST",
			path: "/api/academic/years", body: `{"name":"2030/2031"}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher"},
			denied:  []string{"teacher", "parent", "student", "contentEditor"},
		},
		{
			name: "staff allocation writes are leaders only", method: "POST",
			path: "/api/staff/assignments", body: `{"userId":"USR-TCH-001","classId":"JHS2A","subjectId":"SCI"}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher"},
			denied:  []string{"teacher", "parent", "student", "contentEditor"},
		},
		{
			name: "guardian link request is parent-only", method: "POST",
			path: "/api/guardian-link-requests", body: `{"studentId":"STU-002"}`,
			allowed: []string{"parent"},
			denied:  []string{"superAdmin", "schoolAdmin", "headteacher", "teacher", "student", "contentEditor"},
		},
		{
			name: "guardian queue is leaders only", method: "GET",
			path: "/api/guardian-link-requests", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher"},
			denied:  []string{"teacher", "parent", "student", "contentEditor"},
		},
		{
			name: "guardian registry is leaders only", method: "GET",
			path: "/api/students/guardians", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher"},
			denied:  []string{"teacher", "parent", "student", "contentEditor"},
		},
		{
			name: "bulk provisioning is admin-only", method: "POST",
			path:    "/api/user/register/bulk",
			body:    `{"users":[{"name":"Bulk","email":"bulk.matrix@school.gh","password":"Strong123","role":"teacher"}]}`,
			allowed: []string{"superAdmin", "schoolAdmin"},
			denied:  []string{"headteacher", "teacher", "parent", "student", "contentEditor"},
		},
		{
			name: "resource records accept content editors", method: "PUT",
			path:    "/api/records/resources/RES-MATRIX-1",
			body:    `{"id":"RES-MATRIX-1","classId":"JHS2A","title":"Notes"}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher", "contentEditor"},
			denied:  []string{"parent", "student"},
		},
		{
			name: "record payment includes the bursar", method: "POST",
			path: "/api/payments",
			body: `{"id":"PAY-RBAC-BURSAR","invoiceId":"INV-2026T1-STU-004","studentId":"STU-004",` +
				`"amount":10,"method":"cash","paidAt":"2026-10-01 10:00","recordedBy":"RBAC"}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher", "staff", "accountant"},
			denied:  []string{"parent", "student", "contentEditor"},
		},
		{
			name: "transcripts are read by staff", method: "GET",
			path: "/api/transcripts", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher", "staff"},
			denied:  []string{"parent", "student", "contentEditor", "accountant"},
		},
		{
			name: "transcript generation is leaders + teacher", method: "POST",
			path: "/api/transcripts", body: `{"studentId":"STU-002"}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher"},
			denied:  []string{"staff", "parent", "student", "contentEditor", "accountant"},
		},
		{
			name: "transcript batches are leaders-only", method: "GET",
			path: "/api/transcripts/batches", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher"},
			denied:  []string{"teacher", "staff", "parent", "student", "contentEditor", "accountant"},
		},
		{
			name: "transcript batch generation is leaders-only", method: "POST",
			path: "/api/transcripts/batches", body: `{"classId":"JHS2A"}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher"},
			denied:  []string{"teacher", "staff", "parent", "student", "contentEditor", "accountant"},
		},
		{
			name: "transcript revocation is leaders-only", method: "POST",
			path: "/api/transcripts/TRN-NOT-A-DOCUMENT/revoke", body: `{"reason":"test"}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher"},
			denied:  []string{"teacher", "staff", "parent", "student", "contentEditor", "accountant"},
		},
		{
			name: "report card publish is leaders-only", method: "POST",
			path: "/api/report-cards/publish", body: `{"studentId":"STU-001"}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher"},
			denied:  []string{"teacher", "staff", "parent", "student", "contentEditor", "accountant"},
		},
		{
			name: "published report cards are read by staff", method: "GET",
			path: "/api/report-cards", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher", "staff"},
			denied:  []string{"parent", "student", "contentEditor", "accountant"},
		},
		{
			name: "report card batch export is leaders-only", method: "POST",
			path: "/api/report-cards/batch-pdf", body: `{"classId":"JHS2A"}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher"},
			denied:  []string{"teacher", "staff", "parent", "student", "contentEditor", "accountant"},
		},
		{
			name: "report card preview is read by staff", method: "GET",
			path: "/api/report-cards/preview/pdf?studentId=STU-002", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher", "staff"},
			denied:  []string{"parent", "student", "contentEditor", "accountant"},
		},
		{
			name: "independent report generator is staff-only", method: "POST",
			path:    "/api/report-cards/independent/preview",
			body:    `{"csv":"student,class,subject,score\nAma,JHS1A,MATH,80\n"}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher", "staff"},
			denied:  []string{"parent", "student", "contentEditor", "accountant"},
		},
		{
			name: "report card templates are read by staff", method: "GET",
			path: "/api/report-card-templates", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher", "staff"},
			denied:  []string{"parent", "student", "contentEditor", "accountant"},
		},
		{
			name: "report card template writes are leaders-only", method: "POST",
			path: "/api/report-card-templates", body: `{"name":"Termly","layout":"terminal"}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher"},
			denied:  []string{"teacher", "staff", "parent", "student", "contentEditor", "accountant"},
		},
		{
			name: "remarks bank is read by staff", method: "GET",
			path: "/api/report-card-remarks", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher", "staff"},
			denied:  []string{"parent", "student", "contentEditor", "accountant"},
		},
		{
			name: "remarks are written by leaders + teachers", method: "POST",
			path: "/api/report-card-remarks", body: `{"text":"A steady term."}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher"},
			denied:  []string{"staff", "parent", "student", "contentEditor", "accountant"},
		},

		// Notifications & platform parity (Phase 5). Preferences and web push
		// are per-account: every signed-in role may manage its own. These run
		// before the "account bans" case below, which suspends the teacher.
		{
			name: "notification preferences are self-service", method: "GET",
			path: "/api/notifications/preferences", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher", "staff", "parent", "student", "accountant", "contentEditor"},
			denied:  nil,
		},
		{
			name: "notification preferences can be changed by their owner", method: "PUT",
			path:    "/api/notifications/preferences",
			body:    `{"sms":false}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher", "staff", "parent", "student", "accountant", "contentEditor"},
			denied:  nil,
		},
		{
			name: "web push status is self-service", method: "GET",
			path: "/api/notifications/push/status", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher", "staff", "parent", "student", "accountant", "contentEditor"},
			denied:  nil,
		},
		{
			name: "vapid key is readable by any signed-in account", method: "GET",
			path: "/api/notifications/push/vapid-key", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher", "staff", "parent", "student", "accountant", "contentEditor"},
			denied:  nil,
		},
		{
			name: "bulk assessment creation is for assessment writers", method: "POST",
			path: "/api/assessments/bulk-create-with-marks",
			body: `{"rows":[{"assessment":{"title":"Bulk RBAC","type":"quiz",` +
				`"subjectId":"MATH","classId":"JHS2A","maxScore":10},"scores":[]}]}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher"},
			denied:  []string{"staff", "parent", "student", "accountant", "contentEditor"},
		},
		{
			name: "draft preview links are minted by assessment writers", method: "POST",
			path: "/api/assessments/ASSMT-MAT-HALF/draft-link", body: `{}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher"},
			denied:  []string{"staff", "parent", "student", "accountant", "contentEditor"},
		},
		{
			name: "sms credits are platform-owner only", method: "GET",
			path: "/api/platform/sms/credits", body: ``,
			allowed: []string{"superAdmin"},
			denied:  []string{"schoolAdmin", "headteacher", "teacher", "staff", "parent", "student", "accountant", "contentEditor"},
		},
		{
			name: "sms credits can only be changed by the platform owner", method: "PUT",
			path:    "/api/platform/sms/credits",
			body:    `{"topUp":100}`,
			allowed: []string{"superAdmin"},
			denied:  []string{"schoolAdmin", "headteacher", "teacher", "staff", "parent", "student", "accountant", "contentEditor"},
		},
		{
			name: "sms activity is platform-owner only", method: "GET",
			path: "/api/platform/sms/activity", body: ``,
			allowed: []string{"superAdmin"},
			denied:  []string{"schoolAdmin", "headteacher", "teacher", "staff", "parent", "student", "accountant", "contentEditor"},
		},

		// Canteen parity (Phase 6a). The ledger is money: opening a class's
		// purses, moving a balance and the arrears view belong to the leaders
		// and the bursar (support staff may take a top-up at the desk). Reads
		// are per-pupil scoped for every signed-in role, like fees.
		{
			name: "canteen account reads are scoped for every role", method: "GET",
			path: "/api/canteen/accounts", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher", "staff", "parent", "student", "accountant"},
			denied:  []string{"contentEditor"},
		},
		{
			name: "canteen initialisation is finance-only", method: "POST",
			path: "/api/canteen/accounts/initialize", body: `{"classId":"JHS2A","termFee":10}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "accountant"},
			denied:  []string{"teacher", "staff", "parent", "student", "contentEditor"},
		},
		{
			name: "canteen top-ups include canteen staff", method: "POST",
			path: "/api/canteen/top-ups", body: `{"accountId":"CAN-NOPE","amount":5}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "staff", "accountant"},
			denied:  []string{"teacher", "parent", "student", "contentEditor"},
		},
		{
			name: "canteen transaction posting is for money writers", method: "POST",
			path: "/api/canteen/transactions", body: `{"accountId":"CAN-NOPE","kind":"purchase","amount":5}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "staff", "accountant"},
			denied:  []string{"teacher", "parent", "student", "contentEditor"},
		},
		{
			name: "canteen term fees are finance-only", method: "POST",
			path: "/api/canteen/term-fees", body: `{"classId":"JHS2A","amount":10}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "accountant"},
			denied:  []string{"teacher", "staff", "parent", "student", "contentEditor"},
		},
		{
			name: "canteen analytics are finance-only", method: "GET",
			path: "/api/canteen-analytics/overview", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "accountant"},
			denied:  []string{"teacher", "staff", "parent", "student", "contentEditor"},
		},
		{
			name: "canteen account export is finance-only", method: "GET",
			path: "/api/canteen/accounts/export", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "accountant"},
			denied:  []string{"teacher", "staff", "parent", "student", "contentEditor"},
		},
		// Inventory parity (Phase 6b). Stock is money on a shelf: support
		// staff may read the catalogue and run the counter, but configuring
		// it, the exports and the school-wide money views stay with leaders
		// and the bursar. Teachers and families never see the shop ledger.
		{
			name: "inventory catalogue reads include counter staff", method: "GET",
			path: "/api/inventory/products", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "staff", "accountant"},
			denied:  []string{"teacher", "parent", "student", "contentEditor"},
		},
		{
			name: "inventory catalogue writes are finance-only", method: "POST",
			path:    "/api/inventory/products",
			body:    `{"name":"Exercise book","salePrice":5,"costPrice":3}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "accountant"},
			denied:  []string{"teacher", "staff", "parent", "student", "contentEditor"},
		},
		{
			name: "inventory movements include counter staff", method: "POST",
			path:    "/api/inventory/movements",
			body:    `{"productId":"IPRD-NOPE","reason":"adjustment","direction":"in","quantity":1}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "staff", "accountant"},
			denied:  []string{"teacher", "parent", "student", "contentEditor"},
		},
		{
			name: "inventory sales include counter staff", method: "POST",
			path:    "/api/inventory/sales",
			body:    `{"lines":[{"productId":"IPRD-NOPE","quantity":1}]}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "staff", "accountant"},
			denied:  []string{"teacher", "parent", "student", "contentEditor"},
		},
		{
			name: "inventory analytics are finance-only", method: "GET",
			path: "/api/inventory-analytics/overview", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "accountant"},
			denied:  []string{"teacher", "staff", "parent", "student", "contentEditor"},
		},
		{
			name: "inventory sales export is finance-only", method: "GET",
			path: "/api/inventory/sales/export", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "accountant"},
			denied:  []string{"teacher", "staff", "parent", "student", "contentEditor"},
		},
		// Retail POS parity (Phase 6c). The counter sells from the same stock
		// ledger but posts money: staff may sell and read the register, while
		// promotions, the drawer view and exports stay with leaders and the
		// bursar. Teachers and families never see the shop's takings.
		{
			name: "retail sales reads include counter staff", method: "GET",
			path: "/api/retail/sales", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "staff", "accountant"},
			denied:  []string{"teacher", "parent", "student", "contentEditor"},
		},
		{
			name: "retail sales include counter staff", method: "POST",
			path:    "/api/retail/sales",
			body:    `{"lines":[{"productId":"IPRD-NOPE","quantity":1}]}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "staff", "accountant"},
			denied:  []string{"teacher", "parent", "student", "contentEditor"},
		},
		{
			name: "retail discounts are readable at the counter", method: "GET",
			path: "/api/retail/discounts", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "staff", "accountant"},
			denied:  []string{"teacher", "parent", "student", "contentEditor"},
		},
		{
			name: "retail discount writes are finance-only", method: "POST",
			path:    "/api/retail/discounts",
			body:    `{"name":"Launch","kind":"amount","value":1}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "accountant"},
			denied:  []string{"teacher", "staff", "parent", "student", "contentEditor"},
		},
		{
			name: "retail till is finance-only", method: "GET",
			path: "/api/retail/till", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "accountant"},
			denied:  []string{"teacher", "staff", "parent", "student", "contentEditor"},
		},
		{
			name: "retail sales export is finance-only", method: "GET",
			path: "/api/retail/sales/export", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "accountant"},
			denied:  []string{"teacher", "staff", "parent", "student", "contentEditor"},
		},

		// OMR bubble sheets (Phase 6d). Leaders own the shared sheet layouts;
		// teachers run the paper; support staff may read the results; the
		// finance and curriculum seats stay out of the exam room entirely.
		{
			name: "omr templates are readable by exam-facing roles", method: "GET",
			path: "/api/omr/templates", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher", "staff"},
			denied:  []string{"parent", "student", "accountant", "contentEditor"},
		},
		{
			name: "omr template writes are leader-only", method: "POST",
			path:    "/api/omr/templates",
			body:    `{"name":"Matrix","gridConfig":{"rows":5,"cols":4,"bubble_radius_px":10,"start_x":200,"start_y":400,"step_x":60,"step_y":60}}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher"},
			denied:  []string{"teacher", "staff", "parent", "student", "accountant", "contentEditor"},
		},
		{
			name: "omr assessments are readable by support staff", method: "GET",
			path: "/api/omr/assessments", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher", "staff"},
			denied:  []string{"parent", "student", "accountant", "contentEditor"},
		},
		{
			name: "omr assessments are written by teachers", method: "POST",
			path:    "/api/omr/assessments",
			body:    `{"name":"Matrix","subjectId":"MATH","classId":"JHS2A","maxScore":10}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher"},
			denied:  []string{"staff", "parent", "student", "accountant", "contentEditor"},
		},
		{
			name: "omr answer keys are written by teachers", method: "POST",
			path:    "/api/omr/answer-keys",
			body:    `{"omrAssessmentId":"NOPE","templateId":"NOPE","answers":{"1":"A"}}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher"},
			denied:  []string{"staff", "parent", "student", "accountant", "contentEditor"},
		},
		{
			name: "omr scan uploads are written by teachers", method: "POST",
			path:    "/api/omr/jobs",
			body:    `{"omrAssessmentId":"NOPE","imageBase64":""}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher"},
			denied:  []string{"staff", "parent", "student", "accountant", "contentEditor"},
		},
		{
			name: "omr review is a teacher action", method: "POST",
			path:    "/api/omr/results/OMRJ-NOPE/review",
			body:    `{"corrections":{}}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher"},
			denied:  []string{"staff", "parent", "student", "accountant", "contentEditor"},
		},
		{
			name: "omr manual scores are not for support staff", method: "POST",
			path:    "/api/omr/assessments/NOPE/scores",
			body:    `{"studentId":"STU-001","score":1}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "teacher"},
			denied:  []string{"staff", "parent", "student", "accountant", "contentEditor"},
		},

		// Compliance reports (Phase 6e). A filed return is readable by the
		// census team (support staff) and a visiting authority; generating it
		// is a leader's filing. Teachers, families and the finance seat stay
		// out of it.
		{
			name: "compliance reports are readable by the census team", method: "GET",
			path: "/api/compliance/reports", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "staff"},
			denied:  []string{"teacher", "parent", "student", "accountant", "contentEditor"},
		},
		{
			name: "compliance returns are generated by leaders", method: "POST",
			path:    "/api/compliance/reports",
			body:    `{"reportType":"ENROLLMENT"}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher"},
			denied:  []string{"teacher", "staff", "parent", "student", "accountant", "contentEditor"},
		},
		{
			name: "compliance downloads follow the report read scope", method: "GET",
			path: "/api/compliance/reports/CMP-NOPE/download", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "staff"},
			denied:  []string{"teacher", "parent", "student", "accountant", "contentEditor"},
		},
		{
			name: "account bans are leaders only", method: "POST",
			path: "/api/user/USR-TCH-001/ban", body: `{"reason":"matrix"}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher"},
			denied:  []string{"teacher", "parent", "student", "contentEditor"},
		},
		{
			name: "suspended-account register is leaders only", method: "GET",
			path: "/api/user/banned", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher"},
			denied:  []string{"teacher", "parent", "student", "contentEditor"},
		},
		{
			name: "bulk allocations are leaders only", method: "POST",
			path: "/api/staff/assignments/bulk", body: `{"assignments":[]}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher"},
			denied:  []string{"teacher", "parent", "student", "contentEditor"},
		},
		{
			name: "bulk allocation delete is leaders only", method: "POST",
			path: "/api/staff/assignments/bulk-delete", body: `{"ids":[]}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher"},
			denied:  []string{"teacher", "parent", "student", "contentEditor"},
		},
		{
			name: "fee type writes are leaders + bursar", method: "POST",
			path: "/api/fees/types", body: `{"name":"Excursion levy","defaultAmount":50,"appliesTo":"all"}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "accountant"},
			denied:  []string{"teacher", "staff", "parent", "student", "contentEditor"},
		},
		{
			name: "fee analytics are finance-only", method: "GET",
			path: "/api/fees-analytics/overview", body: ``,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "accountant"},
			denied:  []string{"teacher", "staff", "parent", "student", "contentEditor"},
		},
		{
			name: "bulk invoice generation is finance-only", method: "POST",
			path: "/api/fees/invoices/bulk-generate",
			body: `{"classId":"JHS2A","term":"Term 2 · 2026/2027","issueDate":"2027-01-11",` +
				`"dueDate":"2027-02-10","feeTypeIds":["FEE-EXAM"]}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "accountant"},
			denied:  []string{"teacher", "staff", "parent", "student", "contentEditor"},
		},
		{
			name: "bulk invoice void is finance-only", method: "POST",
			path:    "/api/fees/invoices/bulk-void",
			body:    `{"invoiceIds":[],"reason":"test"}`,
			allowed: []string{"superAdmin", "schoolAdmin", "headteacher", "accountant"},
			denied:  []string{"teacher", "staff", "parent", "student", "contentEditor"},
		},
		{
			name: "accountant can read the ledger", method: "GET",
			path: "/api/invoices", body: ``,
			allowed: []string{"accountant"},
			denied:  nil,
		},
		{
			name: "accountant cannot read the pupil roster", method: "GET",
			path: "/api/students", body: ``,
			allowed: nil,
			denied:  []string{"accountant"},
		},
		{
			name: "accountant cannot read assessments", method: "GET",
			path: "/api/assessments", body: ``,
			allowed: nil,
			denied:  []string{"accountant"},
		},
	}

	for _, tc := range cases {
		for _, role := range tc.allowed {
			hdr := map[string]string{"Authorization": "Bearer " + tokens[role]}
			rec := do(r, tc.method, tc.path, tc.body, hdr)
			if rec.Code == http.StatusForbidden || rec.Code == http.StatusUnauthorized {
				t.Errorf("%s: role %s got %d, want allowed (200-201 etc): %s",
					tc.name, role, rec.Code, rec.Body.String())
			}
		}
		for _, role := range tc.denied {
			hdr := map[string]string{"Authorization": "Bearer " + tokens[role]}
			rec := do(r, tc.method, tc.path, tc.body, hdr)
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s: role %s got %d, want 403 (body: %s)",
					tc.name, role, rec.Code, rec.Body.String())
			}
		}
	}
}

// listIDs decodes the /api/students response into a slice of student ids.
func listIDs(t *testing.T, body []byte) []string {
	t.Helper()
	var list []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatalf("decode student list: %v", err)
	}
	ids := make([]string, 0, len(list))
	for _, s := range list {
		ids = append(ids, s.ID)
	}
	return ids
}

func TestStudentListScopingByRole(t *testing.T) {
	r := newTestServer(t, Config{})
	get := func(role string) []string {
		tok := login(t, r, demoAccounts[role][0], demoAccounts[role][1])
		rec := do(r, "GET", "/api/students", "", map[string]string{"Authorization": "Bearer " + tok})
		return listIDs(t, rec.Body.Bytes())
	}

	if ids := get("schoolAdmin"); len(ids) != 8 {
		t.Errorf("admin sees %d students, want 8 (%v)", len(ids), ids)
	}
	if ids := get("superAdmin"); len(ids) != 8 {
		t.Errorf("super admin sees %d students, want 8 (%v)", len(ids), ids)
	}
	if ids := get("teacher"); len(ids) != 6 {
		t.Errorf("teacher (JHS2A) sees %d students, want 6 (%v)", len(ids), ids)
	}
	if ids := get("parent"); len(ids) != 1 || ids[0] != "STU-001" {
		t.Errorf("parent sees %v, want only [STU-001]", ids)
	}
	if ids := get("student"); len(ids) != 1 || ids[0] != "STU-001" {
		t.Errorf("student sees %v, want only [STU-001]", ids)
	}
}

func TestNotificationReadScoping(t *testing.T) {
	r := newTestServer(t, Config{})

	// Seed notifications NOTIF-001..003 belong to STU-001 (parent-visible).
	parentTok := login(t, r, "ama.owusu@school.gh", "parent123")
	teacherTok := login(t, r, "efua.mensah@school.gh", "teacher123")
	studentTok := login(t, r, "kojo.owusu@school.gh", "student123")

	// parent may mark their own
	rec := do(r, "POST", "/api/notifications/NOTIF-001/read", "", map[string]string{"Authorization": "Bearer " + parentTok})
	if rec.Code != http.StatusOK {
		t.Errorf("parent mark own read: got %d (%s)", rec.Code, rec.Body.String())
	}

	// a teacher may not mark a parent-targeted notification
	rec = do(r, "POST", "/api/notifications/NOTIF-002/read", "", map[string]string{"Authorization": "Bearer " + teacherTok})
	if rec.Code != http.StatusForbidden {
		t.Errorf("teacher marking parent notification: got %d, want 403", rec.Code)
	}

	// an admin may not mark a parent-targeted notification they cannot see
	adminTok := login(t, r, "admin@solvanta.app", "admin123")
	rec = do(r, "POST", "/api/notifications/NOTIF-002/read", "", map[string]string{"Authorization": "Bearer " + adminTok})
	if rec.Code != http.StatusForbidden {
		t.Errorf("admin marking parent notification: got %d, want 403 (consistent with unread visibility)", rec.Code)
	}

	// a student may mark their own record's notification but no one else's
	rec = do(r, "POST", "/api/notifications/NOTIF-003/read", "", map[string]string{"Authorization": "Bearer " + studentTok})
	if rec.Code != http.StatusOK {
		t.Errorf("student marking own notification: got %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
}

// TestLearnersNeverReceiveAssessmentAnswerKey: an assessment payload may carry
// the paper (stems and options) to learners but never correctAnswer /
// explanation / markingScheme — those fields ARE the answer key. Staff keep
// them. The assessment used to be serialised verbatim for every role.
func TestLearnersNeverReceiveAssessmentAnswerKey(t *testing.T) {
	r := newTestServer(t, Config{})
	studentTok := login(t, r, "kojo.owusu@school.gh", "student123")
	teacherTok := login(t, r, "efua.mensah@school.gh", "teacher123")
	hdr := func(tok string) map[string]string {
		return map[string]string{"Authorization": "Bearer " + tok}
	}

	type qView struct {
		Stem          string `json:"stem"`
		CorrectAnswer string `json:"correctAnswer"`
		Explanation   string `json:"explanation"`
		MarkingScheme string `json:"markingScheme"`
	}
	type detailView struct {
		Assessment struct {
			Questions []qView `json:"questions"`
		} `json:"assessment"`
	}

	rec := do(r, "GET", "/api/assessments/ASSMT-MAT-HALF", "", hdr(studentTok))
	if rec.Code != http.StatusOK {
		t.Fatalf("student detail: got %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var detail detailView
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatalf("decode detail: %v", err)
	}
	if len(detail.Assessment.Questions) == 0 {
		t.Fatal("student received no questions")
	}
	for _, q := range detail.Assessment.Questions {
		if q.Stem == "" {
			t.Fatal("question stem stripped for student")
		}
		if q.CorrectAnswer != "" || q.Explanation != "" || q.MarkingScheme != "" {
			t.Fatalf("answer key leaked to student: %+v", q)
		}
	}

	rec = do(r, "GET", "/api/assessments", "", hdr(studentTok))
	if rec.Code != http.StatusOK {
		t.Fatalf("student list: got %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var list []struct {
		Questions []qView `json:"questions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(list) == 0 {
		t.Fatal("student assessment list empty")
	}
	for _, a := range list {
		for _, q := range a.Questions {
			if q.CorrectAnswer != "" {
				t.Fatalf("answer key leaked on list: %+v", q)
			}
		}
	}

	rec = do(r, "GET", "/api/assessments/ASSMT-MAT-HALF", "", hdr(teacherTok))
	if rec.Code != http.StatusOK {
		t.Fatalf("teacher detail: got %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var staff detailView
	if err := json.Unmarshal(rec.Body.Bytes(), &staff); err != nil {
		t.Fatalf("decode staff detail: %v", err)
	}
	withKey := 0
	for _, q := range staff.Assessment.Questions {
		if q.CorrectAnswer != "" {
			withKey++
		}
	}
	if withKey == 0 {
		t.Fatal("teacher lost the answer key")
	}
}

func TestStudentCannotActForOthers(t *testing.T) {
	r := newTestServer(t, Config{})
	// student submits an assessment: only for their own student record
	tok := login(t, r, "kojo.owusu@school.gh", "student123")
	body := fmt.Sprintf(`{"assessmentId":"ASSMT-MAT-HALF","studentId":"STU-002","answers":{}}`)
	rec := do(r, "POST", "/api/assessments/ASSMT-MAT-HALF/submit", body, map[string]string{"Authorization": "Bearer " + tok})
	if rec.Code != http.StatusForbidden {
		t.Errorf("student submitting for another: got %d, want 403", rec.Code)
	}
	// ASSMT-MAT-HALF is already submitted and teacher-marked for STU-001 in
	// the seed, so the "own submission" case uses one they have not taken.
	body = fmt.Sprintf(`{"assessmentId":"ASSMT-MOCK-BECE-MATH","studentId":"STU-001","answers":{}}`)
	rec = do(r, "POST", "/api/assessments/ASSMT-MOCK-BECE-MATH/submit", body, map[string]string{"Authorization": "Bearer " + tok})
	if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
		t.Errorf("student submitting own: got %d, want 2xx (%s)", rec.Code, rec.Body.String())
	}
	// Submitting again must not replace a result, marked or not.
	body = fmt.Sprintf(`{"assessmentId":"ASSMT-MAT-HALF","studentId":"STU-001","answers":{}}`)
	rec = do(r, "POST", "/api/assessments/ASSMT-MAT-HALF/submit", body, map[string]string{"Authorization": "Bearer " + tok})
	if rec.Code != http.StatusConflict {
		t.Errorf("student resubmitting a marked paper: got %d, want 409 (%s)", rec.Code, rec.Body.String())
	}
}

// classTestSchemeFixture matches ASSMT-ENG-T1 question for question: three
// questions, so the recorded marks line up with the assessment's own papers.
const classTestSchemeFixture = `[
  {"questionNumber":1,"totalMarks":1,
   "markBreakdown":[{"type":"final_answer","criteria":"True or false","marks":1}],
   "acceptedAnswers":[{"answerText":"True","normalizedForm":"true","marksAwarded":1,"isPrimary":true}],
   "misconceptions":[]},
  {"questionNumber":2,"totalMarks":2,
   "markBreakdown":[{"type":"final_answer","criteria":"The verb","marks":2}],
   "acceptedAnswers":[{"answerText":"goes","normalizedForm":"goes","marksAwarded":2,"isPrimary":true}],
   "misconceptions":[]},
  {"questionNumber":3,"totalMarks":3,
   "markBreakdown":[{"type":"method","criteria":"Cohesion","marks":1},{"type":"final_answer","criteria":"Accuracy","marks":2}],
   "acceptedAnswers":[{"answerText":"Kojo ran, but he was late.","normalizedForm":"kojo ran but he was late","marksAwarded":3,"isPrimary":true}],
   "misconceptions":[]}
]`

// TestFinalizeIsScopedByAssessmentType closes a gap the role x endpoint matrix
// structurally cannot reach: every leader role is ALLOWED to call finalize, so
// the matrix passes for a headteacher on a classroom draft just as happily as
// on an exam one. The rule lives inside the handler, so it is pinned here
// instead — a leader finalizes the exam papers they may create, but never
// another teacher's classroom work, and reading it stays open to them.
func TestFinalizeIsScopedByAssessmentType(t *testing.T) {
	r, st := newTestServerWithStore(t, Config{})
	teacher := login(t, r, demoAccounts["teacher"][0], demoAccounts["teacher"][1])
	head := login(t, r, demoAccounts["headteacher"][0], demoAccounts["headteacher"][1])

	// Classroom work: ASSMT-ENG-T1 is a class test, a type teachers create, so
	// the classroom is the teacher's to finalize. STU-001's paper is seeded.
	rec := do(r, "POST", "/api/assessments/ASSMT-ENG-T1/marking-scheme",
		`{"assessmentId":"ASSMT-ENG-T1","questions":`+classTestSchemeFixture+`}`, bearer(head))
	if rec.Code != http.StatusCreated {
		t.Fatalf("class test scheme: %d %s", rec.Code, rec.Body.String())
	}
	var engScheme domain.MarkingScheme
	_ = json.Unmarshal(rec.Body.Bytes(), &engScheme)
	code, classroom, body := postDraft(t, r, teacher, fmt.Sprintf(
		`{"schemeId":%q,"submissionId":"SUB-E1-STU001","studentId":"STU-001",`+
			`"answers":[{"questionNumber":1,"text":"True"},{"questionNumber":2,"text":"goes"},`+
			`{"questionNumber":3,"text":"Kojo ran, but he was late."}]}`,
		engScheme.ID))
	if code != http.StatusCreated {
		t.Fatalf("classroom draft: %d %s", code, body)
	}

	// Exam work: ASSMT-MAT-HALF is a diagnostic, a type leaders create, and
	// carries three questions like the assessment itself.
	_, exam := draftForSTU002(t, r, teacher, head)
	before, ok := st.SubmissionFor("ASSMT-ENG-T1", "STU-001")
	if !ok {
		t.Fatal("seed submission for ASSMT-ENG-T1/STU-001 is missing")
	}

	// A headteacher may finalize the exam paper they are entitled to create...
	rec = do(r, "POST", "/api/marking-drafts/"+exam.ID+"/finalize",
		finalizeBody(exam, map[int]float64{1: 2, 2: 3, 3: 4}, nil), bearer(head))
	if rec.Code != http.StatusOK {
		t.Errorf("headteacher finalizing an exam draft: got %d, want 200 (%s)",
			rec.Code, rec.Body.String())
	}

	// ...but not another teacher's classroom work, which stays the teacher's.
	rec = do(r, "POST", "/api/marking-drafts/"+classroom.ID+"/finalize",
		finalizeBody(classroom, map[int]float64{1: 1, 2: 1, 3: 2}, nil), bearer(head))
	if rec.Code != http.StatusForbidden {
		t.Errorf("headteacher finalizing classroom work: got %d, want 403 (%s)",
			rec.Code, rec.Body.String())
	}
	if after, _ := st.SubmissionFor("ASSMT-ENG-T1", "STU-001"); after.Earned != before.Earned {
		t.Errorf("a refused finalize still wrote marks: %v -> %v", before.Earned, after.Earned)
	}

	// Oversight is untouched: the leader reads the draft it may not commit.
	if rec := do(r, "GET", "/api/marking-drafts/"+classroom.ID, "", bearer(head)); rec.Code != http.StatusOK {
		t.Errorf("headteacher reading a classroom draft: got %d, want 200", rec.Code)
	}

	// The owning teacher still finalizes their own classroom work.
	rec = do(r, "POST", "/api/marking-drafts/"+classroom.ID+"/finalize",
		finalizeBody(classroom, map[int]float64{1: 1, 2: 1, 3: 2}, nil), bearer(teacher))
	if rec.Code != http.StatusOK {
		t.Errorf("teacher finalizing their own classroom draft: got %d, want 200 (%s)",
			rec.Code, rec.Body.String())
	}
}

// TestCanFinalizeDraftMatrix pins the policy itself — the split from
// adminOnlyAssessmentTypes applied to the write path — including superAdmin as
// a NAMED case rather than something inherited from the school-level roles by
// fall-through.
func TestCanFinalizeDraftMatrix(t *testing.T) {
	classroom := domain.TypeClassTest
	exam := domain.TypeMock
	assignment := "" // a scheme with no assessment is assignment work
	own := domain.User{Role: domain.RoleTeacher, ClassID: "JHS2A"}
	other := domain.User{Role: domain.RoleTeacher, ClassID: "JHS1B"}

	cases := []struct {
		name    string
		u       domain.User
		classID string
		typ     string
		want    bool
	}{
		// The owning teacher finalizes classroom work in their own class...
		{"teacher, own classroom", own, "JHS2A", classroom, true},
		{"teacher, own assignment", own, "JHS2A", assignment, true},
		// ...and nobody else's, whatever the type.
		{"teacher, another class", other, "JHS2A", classroom, false},
		{"teacher, another class's exam", other, "JHS2A", exam, false},
		// Leaders keep the exam types they are entitled to create...
		{"headteacher, exam", domain.User{Role: domain.RoleHeadteacher}, "JHS2A", exam, true},
		{"schoolAdmin, exam", domain.User{Role: domain.RoleSchoolAdmin}, "JHS2A", exam, true},
		// ...but never another teacher's classroom work.
		{"headteacher, classroom", domain.User{Role: domain.RoleHeadteacher}, "JHS2A", classroom, false},
		{"schoolAdmin, classroom", domain.User{Role: domain.RoleSchoolAdmin}, "JHS2A", classroom, false},
		{"headteacher, assignment", domain.User{Role: domain.RoleHeadteacher}, "JHS2A", assignment, false},
		// superAdmin is explicit: it acts in every school, so it finalizes
		// anywhere rather than inheriting the school-level restriction.
		{"superAdmin, classroom", domain.User{Role: domain.RoleSuperAdmin}, "JHS2A", classroom, true},
		{"superAdmin, assignment", domain.User{Role: domain.RoleSuperAdmin}, "JHS1B", assignment, true},
		// Roles the route already blocks must not pass here either.
		{"parent", domain.User{Role: domain.RoleParent}, "JHS2A", exam, false},
		{"student", domain.User{Role: domain.RoleStudent}, "JHS2A", exam, false},
		{"staff", domain.User{Role: domain.RoleStaff}, "JHS2A", exam, false},
		// A teacher without a class of their own cannot finalize anything.
		{"teacher, classless", domain.User{Role: domain.RoleTeacher}, "JHS2A", classroom, false},
		{"teacher, empty class", own, "", classroom, false},
	}
	for _, tc := range cases {
		if got := canFinalizeDraft(tc.u, tc.classID, tc.typ); got != tc.want {
			t.Errorf("%s: canFinalizeDraft = %v, want %v", tc.name, got, tc.want)
		}
	}
}
