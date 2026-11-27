# Independent teacher workspaces — multi-teacher plan

Status: **IT-1 … IT-5 all shipped** (IT-4 and IT-5 on 2026-11-19). See each
phase for the current state and the decision log in §2 for what the product
owner confirmed.
Scope: an independent teacher's workspace (`school.kind = independent`) grows from
"one teacher, one tenant" to a small teaching team led by the teacher who paid,
with classes, streams, subjects, teacher accounts and freely editable assessments.

This document is the handoff: what exists today, the decisions already made, the
work split into phases (IT-1 … IT-5), and the tests each phase must leave green.

---

## 1. What already exists

Read these first; the plan builds on them rather than replacing them.

### Workspace and identity

- `POST /auth/register` (`backend/internal/httpapi/auth_register.go`) creates a
  fresh tenant per independent teacher (`WS-…`), `school.kind = independent`,
  `school.ownerUserId = the teacher`, and gives the owner the `schoolAdmin`
  role **inside that tenant**. They are also subscribed to the free independent
  plan (`plan-independent-testing`).
- The client mirror is `AuthRepository._registerIndependent`
  (`lib/features/auth/auth_repository.dart`) and
  `RemoteDataSource.registerIndependent`.
- `Capabilities.currentKind` / `Feature` (`lib/core/models/capabilities.dart`)
  and `domain.SchoolAllows` (`backend/internal/domain/capabilities.go`) are the
  single kind-based gate: `independentDenied` lists the school-only modules
  (fees, gate, SMS, staff management, announcements, report approval,
  school-wide analytics, audit, parent/student logins).
- Plans layer on top: `requirePlanFeature` / `requirePlanLimit`
  (`backend/internal/httpapi/billing.go`). Limits live in the plan's JSON
  (`max_students`, `max_classes`, AI pages, exports); `max_classes` is defined
  but **not enforced yet**.
- Module visibility is `_moduleFeature` + `_capabilityFiltered` in
  `lib/features/home/dashboards.dart`.

### Classes, streams and subjects

- A class is one row: `{id, name, stream, teacherId}`
  (`lib/core/models/class_room.dart`, `domain.ClassRoom`). "JHS1" + "A" and
  "JHS1" + "B" are two rows, so streams already work without a schema change.
- The client creates/edits classes in `SchoolAdminScreen` ("School & Classes"),
  deriving the id as `NAME+STREAM` uppercased.
- It writes locally, then `AdminRepository.saveClasses` sends
  `PUT /api/school/classes/:id`; deletes go through
  `DELETE /api/school/classes/:id`. Both require school admin/headteacher and
  the `classes.manage` plan feature.
- Subjects are a static catalogue (`domain.Subjects`, `/api/subjects`).
  Class↔subject rows: `/api/structure/classes/:id/subjects/:subjectId`
  (`structureWriters` = super admin, school admin, headteacher).
- Teacher allocations: `/api/staff/assignments` (`StaffAssignment`:
  user, class, subject, year, term, `isMainTeacher`), same writers.
- A **teacher's scope is their main class plus staff allocations**:
  `users.class_id` combined with `staff_assignments` through the server's
  `teacherClassIDs` / `teacherCoversClass` helpers (see §IT-3). Students,
  records, analytics, marking schemes, questions, assignments and attendance
  all read through that scope. A teacher with no allocation keeps exactly the
  old single-main-class behaviour.

### Assessments

- Create: `POST /api/assessments`; update: `PUT /api/assessments/:id`
  (`updateAssessment`, `backend/internal/httpapi/sync.go`).
- `listAssessments` returns **every** assessment to school staff (teachers
  included), so "all uploaded papers are there" is already true.
- `AssessmentBuilderScreen` both creates and edits: it prefills an existing
  paper, keeps its id on save (so scores stay attached) and the list offers
  **Edit** only to its uploader (or a school leader in a normal school).
- Editing a paper is **not audited** (decision 9): creation and marking keep
  their `assessment.create` / `marking.*` / `score.*` rows.
- `assessments.created_by_id` stores the uploader's `USR-…` id; legacy rows
  with an empty id fall back to a case-insensitive `created_by` name match
  (`assessmentAuthoredBy`). A legacy paper's successful edit backfills the id.

### Existing tests to keep green

- Backend: `backend/internal/httpapi/independent_test.go`, `rbac_test.go`,
  `billing_test.go`, `transfers_test.go`, `audit_fixes_test.go`,
  `assessments_edit_test.go`, `postgres_integration_test.go`.
- Client: `test/features/auth/capabilities_test.dart`,
  `test/billing_plan_test.dart`, `test/rbac_access_test.dart`,
  `test/schools_screen_test.dart`, `test/assessment_*`, `test/students*`.
- CI already runs `flutter analyze`, unit/widget tests, Go tests (Postgres
  integration on a service), and deploys Hosting from `main`.

---

## 2. Decisions

Confirmed by the product owner on 2026-11-18. Superseded decisions are marked
**changed** so a later reader can see what moved and why.

1. **The payer is the boss; only the owner builds structure.** The workspace
   owner (`school.ownerUserId`, role `schoolAdmin`) creates classes/streams,
   allocates subjects and creates teacher accounts. A teammate never creates a
   class. This keeps one accountable administrator.
2. **The owner may appoint one co-admin.** The owner can promote at most one
   teammate to co-admin (role `schoolAdmin` inside the tenant) with the same
   class/team powers, so the workspace is never locked out in an emergency
   (owner ill, travelling, unreachable). Only the owner appoints or removes the
   co-admin, the owner cannot be demoted, and there is never more than one
   co-admin. Everything this document says "owner" also applies to the co-admin
   except ownership transfer and erasure.
3. **No second workspace for teachers.** A teacher joins the owner's tenant by
   signing in with an account the owner created. Registration stays solo-only;
   `POST /auth/register` must never let a teacher create their own tenant by
   accident.
4. **New features, not a broader `staff.manage`.** Add narrow feature keys so
   independent workspaces get team and structure management without unlocking
   parent/student accounts, guardian links or school-wide staff administration:
   - `team.manage` — owner/co-admin creates/lists/edits/reset/ban teacher
     accounts and appoints the co-admin.
   - `structure.manage` — academic years, class↔subject allocation, staff
     allocations, departments.
   `staff.manage` stays denied to independent workspaces.
5. **Seats include the owner — changed.** `max_teachers` counts every teacher
   account in the workspace, the owner included: a 5-seat workspace is the owner
   plus four teammates. The owner is created by registration and is therefore
   the first seat; there is no off-by-one. Exceeding the limit returns the usual
   `403 {"upgrade": true}`. The plan editor and My Plan must say "teachers,
   including you".
6. **One main class per teacher in IT-2, many classes in IT-3.** IT-2 reuses
   `users.class_id` (which every existing role check already understands) so a
   small team ships without touching scope-sensitive code. IT-3 generalises the
   scope to staff allocations.
7. **Assessments are always editable, but only by their uploader — changed.**
   Every workspace member sees every paper (the requirement is that all
   uploaded assessments stay available). Only the account that uploaded a paper
   may edit it; nobody else, not even the owner or co-admin, silently rewrites
   another teacher's paper. Editing keeps the id and the recorded scores; the
   builder warns when questions changed on a paper that already has marks but
   never blocks.
   - Enforcement uses a stable actor id. `assessments.created_by_id` stores
     the uploader's `USR-…` id; it is set on create, returned as `createdById`,
     and a legacy paper is accepted only when `createdById` is empty and
     `createdBy` matches the caller's name. A successful legacy edit backfills
     the id.
   - Leaders in a normal school keep their existing behaviour: a schoolAdmin or
     headteacher may edit any paper for exam-integrity reasons.
8. **A teacher may only upload for a subject they teach — new.** Creating or
   editing an assessment checks that the paper's `subjectId` belongs to the
   caller: a mathematics teacher cannot upload a science paper. "Teaches" means
   a staff allocation for that subject (IT-3) or, before allocations are wired
   into scope, the subject allocations of the teacher's main class plus the
   subject of any paper they already own. Owner, co-admin and school leaders are
   exempt. This is enforced in `createAssessment`, `bulkCreateAssessments`,
   `updateAssessment` and the marking-scheme writes, with one shared helper and
   one test table.
9. **No `assessment.update` audit row.** Per the product requirement, editing a
   paper is not audited. Creation (`assessment.create`) and marking remain
   audited for schools. This is a deliberate trade-off: assessment edits lose
   their provenance. If a school later needs exam integrity back, gate the row
   on `!school.IsIndependent()` instead of re-enabling it everywhere.
10. **Owner-set temporary passwords, not email invites.** The platform already
    sends password-reset mail, but there is no general invitation flow. The
    owner creates the account with a temporary password and shares it; the
    teacher changes it from Account. An invite-link flow is a later backlog
    item.
11. **Transfer moves the whole team — confirmed.** When the owner transfers the
    workspace into a real school, every teacher account moves, keeping its
    class/allocation and being downgraded to the normal `teacher` role. An
    email clash is reported per teacher and that teacher is skipped; it never
    fails the whole move. See IT-5.

---

## 3. Phases

Each phase is independently shippable. Do them in order; later phases assume the
earlier ones.

### IT-1 — Solo workspace: first-class classes and streams — **shipped 2026-11-18**

Goal: the single independent teacher can set up their teaching structure without
seeing school-only language or dead ends.

Backend (done)

- `saveClass` (`backend/internal/httpapi/sync.go`) enforces `max_classes` with
  an inline count, not `requirePlanLimit`, because the same `PUT` creates and
  updates: a workspace already at its limit must still be able to edit an
  existing class. `planAllowsMore` / `refusePlanLimit` in `billing.go` expose
  the check and the shared `403 {"upgrade": true, "limit": "max_classes"}`
  response; `requirePlanLimit` now delegates to them, so behaviour is unchanged
  elsewhere.
- `saveClass` trims name/stream and refuses a **new** row whose name+stream
  (case-insensitive) already exists under a different id with `409`. Re-saving
  an existing id is an update and stays allowed. Class ids differ per stream, so
  a workspace can have JHS1A/JHS1B/JHS1C.
- Tests: `TestIndependentTeacherCreatesClassStreams`,
  `TestClassLimitCountsOnlyNewClasses` in
  `backend/internal/httpapi/independent_test.go` (three streams, duplicate 409,
  update at the limit 200, over-limit 403 with `upgrade: true`).

Client (done)

- `lib/features/independent/my_classes_screen.dart` — **My Classes** module for
  the independent owner. Groups rows by class name, shows stream and active
  student counts, adds `JHS2` + streams `A, B` in one save, adds more streams
  to an existing class, edits a stream (the class code/id stays stable so
  rosters and assessments keep pointing at it), deletes only empty classes, and
  edits the workspace name/motto. It also keeps the **Grading & scoring** route
  that used to live on the school screen.
- `modulesFor` (`lib/features/home/dashboards.dart`) inserts My Classes ahead of
  the module grid and hides **School & Classes** in an independent workspace.
  A teammate (`teacher`) never sees My Classes — decision 1/2. Plan gating uses
  `Feature.classesManage` via `_moduleFeature`.
- Pure helpers moved to `lib/core/models/class_room.dart`
  (`classCodeFor`, `classStreamKey`, `parseStreams`) so the limits, duplicate
  rule and id convention are tested without a widget.
- Tests: `test/independent_classes_test.dart` (helpers; multi-stream add;
  duplicate refused atomically; stream edit keeps the code; no Delete with
  students; module grid).

Acceptance (met)

- A solo teacher creates JHS1 A/B/C in one action, edits a stream, and cannot
  delete a class that still has students.
- The same classes appear after signing in on another device (rows are
  server-authoritative and already mirrored by `ServerSync`).
- No school-only module appears in the independent workspace.

Follow-ups deliberately left to later phases:

- Assigning a **main teacher** to a class in the add/edit dialog needs team
  accounts, so it lands with IT-2.
- "Add class" currently shows duplicate errors in a snackbar behind the dialog;
  if that proves awkward on a phone, switch the dialog to inline field errors.


---

### IT-2 — Team workspace: owner creates teachers — **shipped 2026-11-18**

Goal: teachers who want to share the platform form one workspace owned by the
teacher who paid; the owner registers them and assigns their main class.

Backend

- Feature catalogue (`backend/internal/domain/capabilities.go`):
  add `FeatTeamManage = "team.manage"`, include it in `AllFeatures`, and keep it
  **out of** `independentDenied` (so independent workspaces may use it). Add the
  matching `Feature.teamManage` in `lib/core/models/capabilities.dart`.
- Limit catalogue (`backend/internal/domain/billing.go`): add
  `LimitMaxTeachers = "max_teachers"`, add it to `unlimited()`, document it in
  the plan editor, and make `MyPlanScreen` show it.
- New owner-only route group in `server.go`:

  ```
  team := api.Group("/team", s.schoolScope(), s.requireIndependent(),
                      s.requireRole(domain.RoleSuperAdmin, domain.RoleSchoolAdmin),
                      s.requirePlanFeature(domain.FeatTeamManage))
  team.GET("",            s.listTeam)
  team.POST("",           s.createTeamTeacher,
                          s.requirePlanLimit(domain.LimitMaxTeachers, seatCount))
  team.PATCH("/:id",      s.updateTeamTeacher)
  team.POST("/:id/reset-password", s.resetTeamTeacherPassword)
  team.POST("/:id/ban",   s.banTeamTeacher)
  team.POST("/:id/unban", s.unbanTeamTeacher)
  team.POST("/:id/co-admin",   s.appointCoAdmin)   // owner only
  team.DELETE("/:id/co-admin", s.removeCoAdmin)    // owner only
  ```

  `requireIndependent` is a small new middleware (kind must be `independent`)
  so these routes cannot be reached from a normal school. In an independent
  tenant the only `schoolAdmin` accounts are the owner and the one co-admin, so
  the role gate covers normal team work; `appointCoAdmin` / `removeCoAdmin`
  additionally check `school.ownerUserId == currentUser.ID`. `listTeam` and
  every write refuse to target the owner for demotion/ban.
- Handlers in a new `backend/internal/httpapi/team.go`:
  - `listTeam`: every teacher plus the owner and co-admin, never password
    hashes, with `isOwner` / `isCoAdmin` flags so the client does not infer from
    the role.
  - `createTeamTeacher`: name, email, phone, temporary password, optional
    `classId`. Force `role = teacher`, force `schoolId = tenant`, reuse
    `provisionUser` validation (email shape, password policy, duplicate email
    through `tenants`). Audit `team.create`.
  - `updateTeamTeacher`: name/phone/`classId` only; role cannot change; the
    account must belong to this tenant and be a teacher. The owner may edit the
    co-admin's details; the co-admin may edit teachers but not the owner.
  - reset password / ban / unban: same rules; the owner cannot be targeted.
  - `appointCoAdmin`: promotes exactly one teacher to `schoolAdmin`, refuses if
    a co-admin already exists, audits `team.co_admin`. `removeCoAdmin`
    demotes back to `teacher`, audits `team.co_admin_removed`; the co-admin may
    also step down.
  - `seatCount` counts **every** teaching account in the tenant — owner,
    co-admin and teachers — because decision 5 makes the owner the first seat.
    A 5-seat plan is 1 owner + 4 teammates. The owner is not a new seat, so
    registration itself is never blocked by the limit.
- Tenant safety: every handler goes through `s.db(c)` (the caller's tenant), so
  one workspace can never touch another's accounts. Add a test that a teacher
  from workspace B cannot see or edit workspace A's team even with a guessed id.
- Keep `POST /api/users` exactly as it is (still 403 for independent), so
  parent/student/guardian provisioning stays school-only.
- Tests: `backend/internal/httpapi/independent_team_test.go` — owner succeeds;
  teammate gets 403; other workspace gets 404/403; duplicate email 409; seats
  count the owner (a 2-seat plan allows the owner + 1 teacher, not 2 teachers);
  over-limit 403 with `upgrade: true`; banned teacher cannot sign in; reset
  password works; owner appoints one co-admin; a second appointment refused; the
  co-admin can create a teacher and cannot appoint another co-admin or ban the
  owner; audit rows `team.create` / `team.co_admin` exist.

Client

- New module **My Team** (`lib/features/independent/team_screen.dart`) in the
  independent owner's and co-admin's dashboard (`_moduleFeature['My Team'] =
  Feature.teamManage`), hidden from plain teachers.
- Screen: owner card ("You — owner"), co-admin card (badge, "Remove co-admin"),
  teacher cards (name, email, main class, status), actions Create teacher /
  Edit / Reset password / Ban / Unban / **Make co-admin** (owner only, and only
  when no co-admin exists).
- Show seat usage (`N of max_teachers, including you`) and an upgrade link when
  the limit is reached (`MyPlanScreen`).
- Class assignment: the owner picks a main class in the create/edit dialog and
  the client saves it to the teacher's `classId`
  (`PATCH /api/team/:id`). The class list and teacher list then agree.
- First sign-in: show the existing data-protection notice to a teammate who has
  not seen it (reuse the registration notice; record acceptance locally and,
  if a server field is added, on the user). Minimum: the sign-in screen links to
  the notice.
- Teacher dashboard: unchanged `_teacherModules`; make sure none of the new
  owner-only modules leak into `modulesFor(AppRole.teacher)`.
- Tests: `test/team_screen_test.dart` (owner sees/adds/resets, co-admin badge,
  teacher role cannot open it), extend `test/rbac_access_test.dart` and
  `test/features/auth/capabilities_test.dart` for `team.manage`.

Implementation notes (2026-11-18, as shipped)

- `team.manage` is a narrow feature separate from the school-only
  `staff.manage`; the seed plan includes it and it is not in
  `independentDenied`, so an independent workspace may use it in every mode.
- Routes live in `backend/internal/httpapi/team.go` under
  `/api/team` (independent tenants only): `GET`, `POST`, `PATCH /:id`,
  `POST /:id/reset-password`, `POST /:id/ban`, `POST /:id/unban`,
  `POST /:id/co-admin`, `DELETE /:id/co-admin`. Reads stay available to
  `schoolAdmin` even when a plan omits `team.manage`; writes are gated by
  `requirePlanFeature(domain.FeatTeamManage)` and `POST` additionally by
  `requirePlanLimit(domain.LimitMaxTeachers, s.seatCount)`.
- `seatCount` counts every teaching account in the tenant — owner, co-admin
  and teachers — enforcing decision 5 (a 5-seat plan is the owner + 4).
  Registration itself is never blocked by the limit.
- The owner is `school.ownerUserId`. No team route can target the owner:
  `teamMember` refuses that id, so the owner cannot be reset, suspended or
  demoted from this screen. The co-admin is the one non-owner `schoolAdmin`;
  only the owner may edit, reset, suspend, appoint or remove them (the co-admin
  may edit themselves and step down).
- `POST /api/users` is untouched and still school-only; `/api/team` never
  provisions parents, students or guardians.
- Client: `lib/features/independent/team_screen.dart` is the **My Team**
  module for the independent owner/co-admin, wired as
  `_moduleFeature['My Team'] = Feature.teamManage`. It shows seat usage
  ("N of limit seats used … Seats include you, the owner"), the owner and
  co-admin badges, main class, suspended state, and create/edit/reset/ban/
  unban/co-admin actions. A teammate who deep-links to it sees an owner-only
  message, and `modulesFor(AppRole.teacher)` never contains it.
- The sign-in screen now links to the privacy/data-protection notice, the
  minimum the plan asked for a teammate's first sign-in.
- Tests: `backend/internal/httpapi/independent_team_test.go` (owner creates a
  teacher who then signs in; teammate 403; cross-workspace 404; duplicate email
  409; seats include the owner; read at the limit; one co-admin; co-admin runs
  the team but cannot appoint or suspend the owner; ban/unban/reset; routes
  refused in a normal school) and `test/team_screen_test.dart` (owner sees the
  team and the seat copy, adds with a main class, resets, appoints a co-admin,
  teammate never manages, module grid).

Acceptance

- The owner creates two teachers, assigns JHS1A and JHS1B, and each teacher
  signs in on a separate device with their own email/password.
- Each teacher sees their own class roster, attendance and assessments; neither
  can create a teacher, edit the team, or see the other's class roster.
- The owner sees both teachers and every class.
- The owner can appoint one co-admin who can run the team while the owner is
  away; the co-admin cannot remove the owner or appoint a second co-admin.
- Adding a teacher beyond the plan limit is refused with an upgrade prompt, and
  the owner is counted in the limit.


---

### IT-3 — Multiple classes and streams per teacher — **shipped 2026-11-18**

Goal: a teammate can teach more than one class (e.g. JHS1A and JHS2B), switch
between them, and use the subject/stream structure the owner configured.

Backend

- New feature `FeatStructureManage = "structure.manage"`, allowed for
  independent workspaces (not in `independentDenied`). Add to `AllFeatures` and
  the Dart catalogue.
- Apply `requirePlanFeature(FeatStructureManage)` to the structure and staff
  allocation **writes** (`/api/academic/years/*`, `/api/structure/*`,
  `/api/staff/assignments*`) so a plan can omit them. Reads stay open.
- Introduce a single server helper, e.g. in `structure.go`:

  ```go
  // teacherClassIDs is the classes a teacher follows: the explicit main class
  // plus every class they hold a staff allocation for. Leaders and support
  // staff are not limited (callers keep their existing role checks).
  func (s *Server) teacherClassIDs(c *gin.Context, u domain.User) map[string]bool
  ```

  Fallback to `u.ClassID` keeps every existing single-class teacher working.
- Replace the single-class checks in:
  - `students.go` `listStudents` (and `canViewStudent` if it should narrow for
    teachers — it currently lets any school staff read any student; decide per
    phase and test it),
  - `sync.go` student/record filters around `u.ClassID`,
  - `records.go` class scoping,
  - `assessments.go` `teacherCoversClass` and the marking-scheme class check,
  - `analytics_agg.go`, `assessment_analytics.go`, `teacher_reports.go`
    (default class filter),
  - `questions.go` and `assignments.go` default `classId`.
  Keep the old `u.ClassID` behaviour when no allocations exist; this is the
  compatibility guarantee.
- Class write permissions: owner creates/deletes classes. In this phase allow
  a teacher to edit only their own allocated classes' details (name/stream is
  probably owner-only; keep teacher edits to subject/roster work). Document the
  matrix in §4.
- Tests: `backend/internal/httpapi/teacher_scope_test.go` — main class +
  allocation, allocation-only, no allocation fallback, cross-class refusal,
  owner unaffected; plus the existing `rbac_test.go`.

Client

- `_moduleFeature`: move `Academic Years`, `School Structure`, `Staff
  Allocations` from `Feature.staffManage` to `Feature.structureManage`.
- Add a **class switcher** used by `My Students`, Attendance, Assessments,
  Score sheet and reports: a dropdown/chips of the classes the signed-in user
  may use. Persist the last selection per user (local preference); default to
  the main class.
- `StudentsRepository.visibleToUser` (`lib/features/students/students_repository.dart`)
  gains a sibling `classesFor(user)` that reads the local `staff_assignments`
  mirror/API and falls back to `user.classId`. Screens use it instead of
  `user.classId`.
- Ensure the local structure repository pulls staff assignments for teachers
  (they are read-open on the API) so a fresh device offline after a pull still
  knows its classes.
- Tests: `test/teacher_scope_test.dart` (two assigned classes visible, third
  not; switcher persists; owner sees all; offline fallback to main class).

Implementation notes (2026-11-18, as shipped)

- `structure.manage` is a new feature separate from the school-only
  `staff.manage`. Structure and staff-allocation **writes** now require it;
  reads stay open so every teacher can discover their classes. An independent
  workspace may buy it, and the owner/co-admin therefore keeps Academic Years,
  School Structure and Staff Allocations in the module grid.
- One server helper decides classroom scope: `teacherClassIDs` returns the
  teacher's main class (`users.class_id`) plus every `staff_assignments` row
  for that user; `teacherCoversClass` is its boolean form. Leaders (owner,
  co-admin, headteacher) are never narrowed. This replaced the old
  `teacherCoversClass(u, classID)` helper and is used by every marking,
  analytics, report-card, transcript, score-sheet, marking-scheme, assignment
  and question-bank path that used to compare with `u.ClassID`.
- Student reads (`listStudents`, `visibleStudents`) and attendance read/write
  use the same set, so a teacher allocated to JHS1A and JHS2B sees and marks
  both and is refused JHS1C with `403`. Assignment and question writes refuse
  a class outside the teacher's set. A teacher with no allocation keeps exactly
  the old single-main-class behaviour.
- Client: `TeacherScope` (`lib/core/scope/teacher_scope.dart`) caches the
  server's allocation answer per account in local preferences, falls back to
  the main class offline, and is used by `StudentsRepository.visibleToUser`,
  the attendance class picker, bulk assessments and the assessment builder.
  The builder no longer silently saves to a hard-coded `JHS2A`; it defaults to
  the first class the teacher may use and asks for a class if there is none.
- The dashboard home panels and the student list use the same scope, so a
  multi-class teacher's numbers cover both classes.
- Tests: `backend/internal/httpapi/teacher_scope_test.go` (main class only
  before an allocation, main + allocation after, JHS1C refused for attendance,
  owner unaffected, allocation read stays open, no-allocation fallback);
  `test/teacher_scope_test.dart` (cached multi-class scope, allocation-only,
  fallback, class list narrowed for a teacher and full for the owner, no class
  means no classes). `rbac_access_test.dart` now expects the independent owner
  to keep the structure modules.

Acceptance

- A teacher allocated to JHS1A and JHS2B sees both in the switcher, takes
  attendance and enters marks for both, and cannot open JHS1C.
- A teacher with only a main class behaves exactly as before.
- The owner can allocate subjects and teachers to any class from the structure
  screens.
- A normal school's teacher scoping is unchanged (regression tests).

---

### IT-4 — Assessments: visible to all, editable by their uploader, subject-scoped — **shipped 2026-11-19**

Goal: every uploaded paper stays available to the whole workspace, but only the
teacher who uploaded it can change it, and a teacher can only upload papers for
subjects they teach. Editing is never audited.

Backend

- **Author identity.** `assessments.created_by` currently stores the uploader's
  display name (`u.Name`), which cannot authorise anything. Add
  `created_by_id TEXT` in migration `028_assessment_author.sql`, map it in
  `store/postgres.go`, and add `CreatedByID` to `domain.Assessment`
  (`json:"createdById"`). `createAssessment` (and the bulk path) set it to
  `u.ID`; the client persists it. Legacy rows with an empty id fall back to a
  case-insensitive `createdBy == u.Name` match so existing papers remain
  editable by their author.
- **Uploader-only edit.** In `updateAssessment` (`sync.go`) refuse when the
  caller is a plain `teacher` and `CreatedByID` (or the legacy `CreatedBy`
  fallback) is not the caller. `schoolAdmin` / `headteacher` in a normal school
  keep their existing edit rights for exam integrity; the independent owner may
  not silently rewrite a teammate's paper either — the rule is uploader-only
  inside an independent workspace. Return `403` with a clear message.
- **Subject scope.** One helper, e.g. `teacherTeachesSubject(c, u, subjectID)`,
  used by `createAssessment`, `bulkCreateAssessmentsWithMarks`,
  `updateAssessment` and the marking-scheme writes: a teacher may only upload
  or edit a paper for a subject they are allocated to (staff allocation, else
  the subject allocations of their main class, else the subject of a paper they
  already own). Owner, co-admin and normal-school leaders are exempt. This is
  what stops a mathematics teacher uploading a science paper.
- **No edit audit.** Delete the `s.audit(c, "assessment.update", …)` call in
  `updateAssessment`. Do not remove `assessment.create`, `submission.submit`,
  `marking.verdicts` or score audit rows.
- Keep the assessment id on update so scores keyed by student stay attached,
  and keep the existing role/type rules (`canCreateAssessmentType` for both the
  old and new type).
- No lock after submissions or marks: a paper remains editable. If changing
  `questions` would orphan score components, return the current scores unchanged
  and let the client warn; do not reject the save.
- `listAssessments`: keep the staff branch returning every paper. Add an explicit
  test that a teacher-role member sees papers created by the owner, and that the
  same teacher is refused when editing one.
- Tests: `backend/internal/httpapi/assessments_edit_test.go` — uploader can
  edit; another teacher cannot (403); owner/co-admin in an independent workspace
  cannot edit a teammate's paper; a leader in a normal school still can; a
  mathematics teacher is refused a science paper on create/update/bulk; subject
  allocation allows it; id and scores preserved; no `assessment.update` audit
  entry; list returns all papers. Update `audit_fixes_test.go` if it asserts the
  removed row.

Client

- `AssessmentBuilderScreen({Assessment? existing})`: prefill title, type,
  subject, class, date, `maxScore`, questions and score-only state. Save uses
  the existing `AssessmentRepository.saveAssessment`, which already PUTs when
  the id exists.
- `AssessmentsScreen`: add **Edit** to the phone list (long-press/menu), grid
  card menu, and desktop row actions — shown only when
  `canEditAssessment(user, paper)` is true (uploader, or a normal-school
  leader). Tapping a row still opens capture/results.
- Filter the subject picker to subjects the signed-in teacher may upload for
  (owner/co-admin see all). Show "You can add papers for the subjects you
  teach" when the list is short.
- Editing is available regardless of marks; if `submissions` exist and the
  question set changed, show a non-blocking confirmation ("Marks already
  recorded will not be deleted; check the score sheet").
- Tests: `test/assessment_edit_test.dart` — the uploader sees Edit and saves a
  PUT with the same id; another teacher does not see Edit and the repository
  surfaces the 403; fields prefill; the list still shows every paper; no audit
  call is made (repository-level assertion); subject restrictions apply.

Implementation notes (2026-11-19, as shipped)

- Migration `028_assessment_author.sql` adds nullable `assessments.created_by_id`;
  `store/postgres.go` scans it with `COALESCE(...,'')` and upserts it, and the
  memory store carries it on the struct. `domain.Assessment.CreatedByID` is
  `json:"createdById,omitempty"`.
- `createAssessment` and the bulk row writer force `CreatedBy = u.Name` and
  `CreatedByID = u.ID`; a client-sent author is never trusted. `updateAssessment`
  carries both fields over from the stored paper and backfills the id when a
  legacy paper is edited through the name fallback, so an edit can never
  re-attribute a paper.
- The uploader rule is enforced before the body is read: a plain teacher must
  be the uploader; in an independent workspace the same applies to the owner and
  the co-admin; a normal school's `schoolAdmin`/`headteacher` keep their
  exam-integrity override; `superAdmin` is exempt as the platform operator.
  `assessmentAuthoredBy` is the one place that compares `createdById`, falling
  back to a trimmed, case-insensitive display-name match for legacy rows.
- `updateAssessment` also applies the class and subject scope: a teacher cannot
  move a paper to a class outside `teacherClassIDs`, and cannot change its
  subject unless they teach it — except that the paper's existing subject stays
  allowed for its author. `s.audit(c, "assessment.update", …)` was removed;
  `assessment.create`, `submission.submit`, `marking.verdicts` and score rows
  remain.
- `teacherTeachesSubject` is shared by create, bulk create, update and the
  marking-scheme create/edit/delete paths. It checks the teacher's staff
  allocations first, then the class-subject configuration for the paper's
  class, then falls back to "unconfigured workspace" (no restriction) — so a
  school with no allocations behaves exactly as before, while an independent
  workspace that configured subjects is enforced.
- Client: `Assessment.createdById`; `AssessmentPermissions.authoredBy` /
  `canEdit` mirror the API (including the independent exception);
  `TeacherScope.allowedSubjects` / `subjectsFor` mirror the subject rule and
  fall back to "no restriction" offline. `AssessmentBuilderScreen(existing:)`
  prefills every field, keeps the id and date, and warns (never blocks) when the
  question set changed on a paper with recorded marks. The list adds **Edit** to
  the phone row, the grid card and the desktop row menu only when `canEdit` is
  true. A server refusal still reaches the user through the app's global
  rejection SnackBar; the local edit is replaced on the next pull.

Acceptance (met)

- Every member sees every paper, including after marks exist.
- Only the uploader can change a paper; another teacher's edit is refused with
  a clear message, in the UI and on the API.
- A mathematics teacher cannot create or edit a science paper.
- No paper disappears from the list after an edit or after marks exist.
- The audit log no longer records `assessment.update`; creation and marking
  still appear.


---

### IT-5 — Hardening, transfer and release — **shipped 2026-11-19**

Goal: the multi-teacher workspace survives the edges: transferring into a real
school, erasing a workspace, plan changes, and a release.

Backend / product edges

- **Transfer to a school** (`backend/internal/httpapi/transfers.go`): the
  preview and move currently handle only the owner. Extend them to report and
  move every teacher account:
  - preview counts teachers; conflicts list email clashes and unassignable
    classes;
  - move each teacher with an id remap (like the owner), keeping their main
    class/allocation; downgrade roles to `teacher`;
  - if an email already exists in the destination, mark that teacher as skipped
    in the report instead of failing the whole transfer.
  - Update `transfers_test.go` and the transfer screen copy.
- **Workspace erasure / account deletion** (`meDelete`): decide what happens to
  team accounts when the owner erases the workspace. Default: owner deletion is
  refused while other teachers exist, with a message to remove them first.
- **Ownership transfer**: optional but recommended — the owner may hand the
  workspace to a teammate. Route `POST /api/team/:id/owner` (owner only),
  updates `school.ownerUserId` and roles in one write, audit `team.owner`.
- **Billing**: `MyPlanScreen` shows seats and the limits that matter
  (`max_teachers`, `max_classes`, students); upgrade prompts from My Team and
  class creation; `subscribePlan` still owner-only.
- **Data protection**: the owner accepts on workspace creation; teammates see
  the notice on first sign-in. Document who is the data controller for a shared
  workspace.

Docs and release

- Update `CHANGELOG.md` under `### Added` / `### Changed` with IT-1…IT-4.
- Update `docs/ROADMAP.md` to point at this document.
- Run the full gate:
  - `flutter analyze`
  - `flutter test` (all files; live-backend tests skip without a server)
  - `go test ./...` in `backend` with `TEST_POSTGRES_DSN` for the Postgres
    suite (see `docs/OPERATIONS.md` / CI)
  - `scripts/check.sh` if it is the repository's aggregate check.
- Release: rebuild web (`scripts/build-web.sh https://solvedu.onrender.com`),
  deploy Hosting, rebuild the APK and upload it with
  `firebase appdistribution:distribute`. Remember App Distribution needs tester
  emails or a group; without them the upload succeeds and no invite is sent.

Implementation notes (2026-11-19, as shipped)

- **Transfer** (`transfers.go`): `teachingAccounts` lists the owner, the one
  co-admin and every teacher. The preview counts them (`counts.teachers`),
  returns the list, and reports `emailClash` per teacher plus
  `unassignableClass` for a dangling class/allocation. Execute moves every
  teaching account with an id remap when needed, keeps their main class
  (`users.class_id`) and copies their staff allocations (class, subject, term,
  main-teacher flag) — an academic year absent from the destination is cleared
  rather than left dangling. Every account is downgraded to `teacher`. An email
  already in the destination, or already owned by a third tenant, marks **that
  teacher** as skipped: the move continues and the response lists
  `teachers`/`skipped`. The workspace is archived and suspended as before. The
  transfer screen shows the teacher count and lists skipped accounts.
- **Erasure** (`meDelete`): a solo independent owner may delete their account;
  the empty workspace is then suspended so its rows are unreachable. An owner
  with teammates gets `409` and is told to remove them, hand the workspace over,
  or transfer it to a school.
- **Ownership transfer**: `POST /api/team/:id/owner` (owner only) promotes the
  target to `schoolAdmin`, updates `school.ownerUserId`, and drops the former
  owner to `teacher` in the same operation; audits `team.owner`. My Team offers
  **Make workspace owner** to the owner and closes the screen after the handover.
- **Billing**: `GET /api/billing/me` now includes the `teachers` seat count;
  My Plan's usage card shows it next to Students/Classes/AI/Exports, and the
  limits card keeps "Teachers (including you)". My Classes checks
  `max_classes` against the live plan and, at the limit, shows an upgrade card
  and refuses to open the add/add-streams dialogs without offering **See plans**
  (the API still enforces the limit).
- **Data protection**: §8 documents the controller/processor split and where
  each party accepts the notice.

Acceptance (met)

- A three-teacher workspace can be transferred into a school; every teacher is
  either moved with their classes or explicitly listed as skipped, and nothing
  is duplicated.
- Deleting the owner account cannot orphan a team.
- The plan page shows seats and class limits.
- The full test suite and analyze are green on `solvedu/main`.

---

## 4. Permission matrix (target state)

| Action | Owner (`schoolAdmin`, owner) | Co-admin (`schoolAdmin`, appointed) | Teammate (`teacher`) | Normal school |
|---|---|---|---|---|
| Create/edit/delete classes & streams | yes | yes | no | admin/headteacher |
| Allocate class↔subject, staff assignments | yes | yes | read own | admin/headteacher |
| Create teacher accounts / reset / ban | yes | yes | no | via `staff.manage` |
| Appoint/remove the co-admin | yes (the only one) | no (may step down) | no | n/a |
| See all students in workspace | yes | yes | only allocated classes | staff see all |
| Take attendance / enter marks | any class | any class | allocated classes | existing rules |
| Create assessments | any subject | any subject | **only subjects they teach** | existing rules |
| Edit an assessment | **only one they uploaded** | only one they uploaded | only one they uploaded | leaders any; teachers own |
| See all assessments | yes | yes | yes | all staff |
| Audit log | no (independent) | no | no | leaders |
| Parent/student/guardian accounts | no | no | no | admin + `staff.manage` |
| Hand the workspace to a teammate | yes (owner only) | no | no | n/a |
| Delete own account | yes when solo | yes | yes | existing rules |

Notes:

- "Allocated classes" in IT-2 is `users.class_id`; in IT-3 it is the main class
  plus `staff_assignments`.
- The owner is always a `schoolAdmin` and is the only account allowed to appoint
  the single co-admin. A teammate is always a `teacher` until promoted.
- In a normal school a schoolAdmin/headteacher keeps the existing "edit any
  paper" power for exam integrity; the uploader-only rule is the independent
  workspace's rule.

## 5. Data and schema

- **No schema change is required for IT-1, IT-2 or IT-3.**
  - classes/streams are existing `class_rooms` rows;
  - class↔subject rows and staff allocations already exist
    (`017_people_structure.sql`);
  - teacher accounts are existing `users` rows (the co-admin is the same row
    with role `schoolAdmin`);
  - `max_teachers` is a plan JSON limit, not a column.
- **IT-4 added one migration**: `028_assessment_author.sql` adds
  `assessments.created_by_id TEXT` (the uploader's `USR-…` id). `created_by`
  keeps the display name, so reports and legacy papers are unaffected. No
  backfill is possible for old rows; they fall back to the name match and the
  next successful edit writes the id.
- If invitations (email/link) are added later, that needs a table
  (`workspace_invites`, migration `029_*.sql`). Owner-set passwords avoid it.
- The local store mirrors users, classes, staff allocations and assessments, so
  teammates get the workspace on first pull. Any new collection must be added
  to `ServerSync._pull` and to the repository that reads it.

## 6. Decisions resolved (2026-11-18)

1. **A teammate sees all papers** — resolved: yes, every paper is visible; only
   the uploader may edit one.
2. **Does `max_teachers` count the owner?** — resolved: yes. A 5-seat workspace
   is the owner + 4 teachers. Copy must say "including you".
3. **Can a teammate create a class?** — resolved: no. The owner (and the one
   co-admin) creates structure; teammates manage teaching inside it.
4. **Assessment audit** — resolved: removed for every workspace. If a school
   later needs exam integrity back, gate the row on
   `!s.db(c).School().IsIndependent()` and keep the independent path quiet.
5. **Subject scope** — resolved: a teacher may only upload papers for subjects
   they teach; leaders are exempt.
6. **Co-admin** — resolved: exactly one, appointed by the owner, same powers
   except ownership transfer/erasure and appointing another co-admin.
7. **Transfer** — resolved: the whole team moves into the destination school.
8. **Ownership transfer** — resolved: yes. The owner may hand the workspace to
   the co-admin or a teacher with `POST /api/team/:id/owner`; the new owner
   becomes `schoolAdmin`, the former owner becomes `teacher`, and `team.owner`
   is audited.


## 7. How to continue (handoff checklist)

1. Work on `parity-build`, push only to `solvedu/main`:
   `git push solvedu parity-build:main`.
2. Build environment:
   `export PATH="$PATH:/mnt/devdrive/DevTools/flutter/bin:/mnt/devdrive/DevTools/go/go/bin"`.
3. Before each phase, read the current-state files in §1 and the tests listed
   there; do not duplicate an existing capability.
4. For every new server route: role/owner gate, kind gate, plan feature/limit,
   tenant isolation via `s.db(c)`, audit where the product wants it, and a Go
   test in `backend/internal/httpapi`.
5. For every new module: add it to the correct dashboard list, add its
   `_moduleFeature` entry, and test that an independent workspace and a teacher
   do not see what they cannot use.
6. Keep the client offline story: config rows (classes, structure, team) are
   server-authoritative and never queued; mirrored collections still pull.
7. Do not run `dart format` on legacy files with a Dart ≥ 3.7 formatter unless
   the whole file is intended to be reformatted; it rewrites unrelated code and
   bloats the diff.
8. Phase exit = code + tests + CHANGELOG + this document updated (mark the phase
   done and record any decision that changed).

---

## 8. Data protection for a shared workspace

A shared independent workspace processes the same pupil data a school does, so
the roles are written down rather than implied:

- **The workspace owner is the data controller.** They registered the
  workspace, accept the data-protection notice on its creation
  (`school.dataProtectionAcceptedAt`), decide who joins, and are accountable
  for what the team records. The co-admin acts for the owner while they are
  away but does not become the controller; handing the workspace over
  (`POST /api/team/:id/owner`) moves the controller role to the new owner.
- **Teammates are processors under the owner's instruction.** Their accounts are
  created by the owner, they see only the classes assigned to them (§IT-3), and
  their access ends when the owner suspends the account or removes the
  workspace. The sign-in screen links every teammate to the same notice, and a
  teammate sees it on first sign-in.
- **SOLVANTA is the processor/platform.** It stores the workspace's data in the
  workspace's own tenant, serves the owner a copy on request
  (`GET /api/me/export`), and erases an account on request (`DELETE /api/me`).
- **Erasure and transfer.** An owner cannot delete their account while
  teammates exist (remove them, hand the workspace over, or transfer it to a
  school); a solo owner may close the workspace, after which it is suspended.
  Transferring the workspace into a school moves every teacher and allocation,
  archives the source read-only and reports any teacher skipped on an email
  clash, so no controller is left with orphaned data.
- **Minimisation.** A teammate never gets parent/student/guardian accounts,
  fees, the audit log or school-wide analytics in an independent workspace
  (`independentDenied`); those remain school-only features.
