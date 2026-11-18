# Independent teacher workspaces — multi-teacher plan

Status: planned, not implemented.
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
- A **teacher's scope is one class**: `users.class_id`, read as `u.ClassID` by
  students, records, analytics, marking schemes, questions and assignments
  (see the list in §IT-3). Staff allocations exist but the read scope ignores
  them.

### Assessments

- Create: `POST /api/assessments`; update: `PUT /api/assessments/:id`
  (`updateAssessment`, `backend/internal/httpapi/sync.go`).
- `listAssessments` returns **every** assessment to school staff (teachers
  included), so "all uploaded papers are there" is already true.
- The client can create an assessment (`AssessmentBuilderScreen`) but has **no
  edit path**: the list only opens results/capture and the marking scheme.
- `updateAssessment` writes an audit row: `assessment.update`.
- The audit module is denied to independent workspaces, but the row is still
  stored in the tenant's audit chain.

### Existing tests to keep green

- Backend: `backend/internal/httpapi/independent_test.go`, `rbac_test.go`,
  `billing_test.go`, `transfers_test.go`, `audit_fixes_test.go`,
  `postgres_integration_test.go`.
- Client: `test/features/auth/capabilities_test.dart`,
  `test/billing_plan_test.dart`, `test/rbac_access_test.dart`,
  `test/schools_screen_test.dart`, `test/assessment_*`, `test/students*`.
- CI already runs `flutter analyze`, unit/widget tests, Go tests (Postgres
  integration on a service), and deploys Hosting from `main`.

---

## 2. Decisions

1. **The payer is the boss.** Only the workspace owner (`school.ownerUserId`,
   role `schoolAdmin`) creates classes/streams, allocates subjects and creates
   teacher accounts. Other teachers consume what the owner set up. This keeps a
   single accountable administrator and matches how a school admin works.
2. **No second workspace for teachers.** A teacher joins the owner's tenant by
   signing in with an account the owner created. Registration stays solo-only;
   `POST /auth/register` must never let a teacher create their own tenant by
   accident.
3. **New features, not a broader `staff.manage`.** Add narrow feature keys so
   independent workspaces get team and structure management without unlocking
   parent/student accounts, guardian links or school-wide staff administration:
   - `team.manage` — owner creates/lists/edits/reset/ban teacher accounts.
   - `structure.manage` — academic years, class↔subject allocation, staff
     allocations, departments.
   `staff.manage` stays denied to independent workspaces.
4. **Seats are a plan limit.** `max_teachers` counts additional teacher
   accounts (the owner does not count). Exceeding it returns the usual
   `403 {"upgrade": true}`.
5. **One main class per teacher in IT-2, many classes in IT-3.** IT-2 reuses
   `users.class_id` (which every existing role check already understands) so a
   small team ships without touching scope-sensitive code. IT-3 generalises the
   scope to staff allocations.
6. **Assessments are always editable.** No lock after marks or submissions.
   Editing a paper keeps its id and its scores; the builder warns when questions
   changed on a paper that already has marks, but never blocks.
7. **No `assessment.update` audit row.** Per the product requirement, editing a
   paper is not audited. Creation (`assessment.create`) and marking remain
   audited for schools. This is a deliberate trade-off: assessment edits lose
   their provenance. If a school later needs exam integrity back, gate the row
   on `!school.IsIndependent()` instead of re-enabling it everywhere.
8. **Owner-set temporary passwords, not email invites.** The platform already
   sends password-reset mail, but there is no general invitation flow. The owner
   creates the account with a temporary password and shares it; the teacher
   changes it from Account. An invite-link flow is a later backlog item.

---

## 3. Phases

Each phase is independently shippable. Do them in order; later phases assume the
earlier ones.

### IT-1 — Solo workspace: first-class classes and streams

Goal: the single independent teacher can set up their teaching structure without
seeing school-only language or dead ends.

Backend

- `saveClass` (`sync.go`): enforce `max_classes` with `requirePlanLimit` (or an
  inline count) for the tenant; keep the current behaviour in testing mode.
  Exclude nothing else.
- `saveClass`: reject a duplicate `NAME+STREAM` id for the same workspace with a
  clear 409 (today the client silently overwrites). Also reject a blank stream
  if the workspace is independent? No — blank streams stay legal (a single
  unstreamed class).
- Tests in `backend/internal/httpapi/independent_test.go`:
  owner creates JHS1A/JHS1B/JHS1C; duplicate id refused; over-limit refused in
  live billing mode; teacher role still refused.

Client

- Add an independent-only module **My Classes**
  (`lib/features/independent/my_classes_screen.dart`) registered ahead of
  `School & Classes` in `dashboards.dart` when
  `Capabilities.currentKind == SchoolKind.independent` and the role is the
  owner. It lists classes grouped by name with their streams, student counts
  and the main teacher.
- "Add class" dialog: class name + **streams** (comma/space separated: `A, B,
  C` creates three rows in one save), plus an optional main teacher (only the
  owner exists in IT-1). "Edit" changes name/stream/teacher; "Delete" keeps the
  existing "no students" rule.
- Rename the "School & Classes" module label to "My Classes" in the
  independent workspace, or hide it there in favour of the new screen. Keep
  `SchoolAdminScreen` for normal schools.
- Class pickers across the app (`My Students`, Attendance, Assessments, Score
  sheet) must list every class in the workspace; the owner already sees all
  because `canViewAllStudents` is true for `schoolAdmin`.
- Tests: `test/independent_classes_test.dart` (add multiple streams, duplicate
  refused, delete with students refused, lists after pull).

Acceptance

- A solo teacher creates JHS1 A/B/C in one action, edits a stream, and cannot
  delete a class that still has students.
- The same classes appear after signing in on another device.
- No school-only module appears in the independent workspace.

---

### IT-2 — Team workspace: owner creates teachers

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
                      s.requirePlanFeature(domain.FeatTeamManage))
  team.GET("",            s.listTeam)
  team.POST("",           s.createTeamTeacher,
                          s.requirePlanLimit(domain.LimitMaxTeachers, teacherCount))
  team.PATCH("/:id",      s.updateTeamTeacher)
  team.POST("/:id/reset-password", s.resetTeamTeacherPassword)
  team.POST("/:id/ban",   s.banTeamTeacher)
  team.POST("/:id/unban", s.unbanTeamTeacher)
  ```

  `requireIndependent` is a small new middleware (kind must be `independent`)
  so these routes cannot be reached from a normal school; the owner check is
  `school.ownerUserId == currentUser.ID` (a helper `requireWorkspaceOwner`).
- Handlers in a new `backend/internal/httpapi/team.go`:
  - `listTeam`: the owner plus accounts whose role is `teacher`, never password
    hashes.
  - `createTeamTeacher`: name, email, phone, temporary password, optional
    `classId`. Force `role = teacher`, force `schoolId = tenant`, reuse
    `provisionUser` validation (email shape, password policy, duplicate email
    through `tenants`). Audit `team.create`.
  - `updateTeamTeacher`: name/phone/`classId` only; role cannot change; the
    account must belong to this tenant and be a teacher.
  - reset password / ban / unban: same rules; cannot target the owner.
  - `teacherCount` counts `role == teacher` in the tenant (owner excluded).
- Tenant safety: every handler goes through `s.db(c)` (the caller's tenant), so
  one workspace can never touch another's accounts. Add a test that a teacher
  from workspace B cannot see or edit workspace A's team even with a guessed id.
- Keep `POST /api/users` exactly as it is (still 403 for independent), so
  parent/student/guardian provisioning stays school-only.
- Tests: `backend/internal/httpapi/independent_team_test.go` — owner succeeds;
  teammate gets 403; other workspace gets 404/403; duplicate email 409; over
  `max_teachers` 403 with `upgrade: true`; banned teacher cannot sign in; reset
  password works; audit row `team.create` exists.

Client

- New module **My Team** (`lib/features/independent/team_screen.dart`) in the
  independent owner's dashboard only (`_moduleFeature['My Team'] =
  Feature.teamManage`, and hide when role is not the owner).
- Screen: owner card ("You — owner"), teacher cards (name, email, main class,
  status), actions Create teacher / Edit / Reset password / Ban / Unban.
  Create dialog: name, email, phone, temporary password, main class (from
  `AdminRepository.classes()`), with a clear note that the teacher signs in with
  that email and password.
- Show seat usage (`1 owner + N of max_teachers`) and an upgrade link when the
  limit is reached (`MyPlanScreen`).
- Class assignment: the owner picks a main class in the create/edit dialog and
  the client saves it to the teacher's `classId`
  (`PATCH /api/team/:id`). The class list and teacher list then agree.
- First sign-in: show the existing data-protection notice to a teammate who has
  not seen it (reuse the registration notice; record acceptance locally and,
  if a server field is added, on the user). Minimum: the sign-in screen links to
  the notice.
- Teacher dashboard: unchanged `_teacherModules`; make sure none of the new
  owner-only modules leak into `modulesFor(AppRole.teacher)`.
- Tests: `test/team_screen_test.dart` (owner sees/adds/resets, teacher role
  cannot open it), extend `test/rbac_access_test.dart` and
  `test/features/auth/capabilities_test.dart` for `team.manage`.

Acceptance

- The owner creates two teachers, assigns JHS1A and JHS1B, and each teacher
  signs in on a separate device with their own email/password.
- Each teacher sees their own class roster, attendance and assessments; neither
  can create a teacher, edit the team, or see the other's class roster.
- The owner sees both teachers and every class.
- Adding a teacher beyond the plan limit is refused with an upgrade prompt.

---

### IT-3 — Multiple classes and streams per teacher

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

Acceptance

- A teacher allocated to JHS1A and JHS2B sees both in the switcher, takes
  attendance and enters marks for both, and cannot open JHS1C.
- A teacher with only a main class behaves exactly as before.
- The owner can allocate subjects and teachers to any class from the structure
  screens.
- A normal school's teacher scoping is unchanged (regression tests).

---

### IT-4 — Assessments: always listed, freely editable, no edit audit

Goal: every uploaded paper is available and can be edited at any time, without
an audit entry for the change.

Backend

- Delete the `s.audit(c, "assessment.update", …)` call in `updateAssessment`
  (`backend/internal/httpapi/sync.go`). Do not remove `assessment.create`,
  `submission.submit`, `marking.verdicts` or score audit rows.
- `updateAssessment` keeps the existing role/type checks (`canCreateAssessmentType`
  for both the old and new type) and keeps the assessment id, so scores keyed by
  student stay attached.
- No new lock: a paper with submissions or marks remains editable. If changing
  `questions` would orphan score components, return the current scores unchanged
  and let the client warn; do not reject the save.
- `listAssessments`: leave the staff branch returning all papers. Add an explicit
  test that a teacher-role member sees papers created by the owner (all
  assessments are there).
- Tests: `backend/internal/httpapi/assessments_edit_test.go` — update as owner
  and as teammate (allowed types), id preserved, scores preserved, no
  `assessment.update` audit entry, list returns all papers; update
  `audit_fixes_test.go` expectations if they assert that row.

Client

- `AssessmentBuilderScreen({Assessment? existing})`: prefill title, type,
  subject, class, date, `maxScore`, questions and score-only state. Save uses
  the existing `AssessmentRepository.saveAssessment`, which already PUTs when
  the id exists.
- `AssessmentsScreen`: add **Edit** to the phone list (long-press/menu), grid
  card menu, and desktop row actions. Tapping a row still opens capture/results.
- Editing is available regardless of marks; if `submissions` exist and the
  question set changed, show a non-blocking confirmation ("Marks already
  recorded will not be deleted; check the score sheet").
- Keep the per-role type rules: the owner (schoolAdmin) may edit exams; a
  teammate may edit the types their role may create.
- Tests: `test/assessment_edit_test.dart` — open an existing paper, fields
  prefill, save sends PUT with the same id, the list still shows every paper,
  no audit call is made (repository-level assertion), teacher type restrictions
  still apply.

Acceptance

- Any paper in the list can be opened, changed and saved at any time, including
  after marks were entered.
- No paper disappears from the list after an edit or after marks exist.
- The audit log no longer records `assessment.update`; creation and marking
  still appear.

---

### IT-5 — Hardening, transfer and release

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

Acceptance

- A three-teacher workspace can be transferred into a school; every teacher is
  either moved with their classes or explicitly listed as skipped, and nothing
  is duplicated.
- Deleting the owner account cannot orphan a team.
- The plan page shows seats and class limits.
- The full test suite and analyze are green on `solvedu/main`.

---

## 4. Permission matrix (target state)

| Action | Owner (`schoolAdmin`, owner) | Teammate (`teacher`) | Normal school |
|---|---|---|---|
| Create/edit/delete classes & streams | yes | no | admin/headteacher |
| Allocate class↔subject, staff assignments | yes | read own | admin/headteacher |
| Create teacher accounts / reset / ban | yes | no | via `staff.manage` |
| See all students in workspace | yes | only allocated classes | staff see all |
| Take attendance / enter marks | any class | allocated classes | existing rules |
| Create assessments | any type | types their role may create | existing rules |
| Edit any assessment | yes | types their role may create | existing rules |
| See all assessments | yes | yes | all staff |
| Audit log | no (independent) | no | leaders |
| Parent/student/guardian accounts | no | no | admin + `staff.manage` |

Notes:

- "Allocated classes" in IT-2 is `users.class_id`; in IT-3 it is the main class
  plus `staff_assignments`.
- The owner is always a `schoolAdmin`; a workspace never contains a second
  `schoolAdmin` unless ownership is transferred.

## 5. Data and schema

- **No schema change is required for IT-1, IT-2, IT-3 or IT-4.**
  - classes/streams are existing `classes` rows;
  - class↔subject rows and staff allocations already exist
    (`017_people_structure.sql`);
  - teacher accounts are existing `users` rows;
  - `max_teachers` is a plan JSON limit, not a column.
- If invitations (email/link) are added later, that needs a table
  (`workspace_invites`, migration `028_*.sql`). Owner-set passwords avoid it.
- The local store mirrors users, classes, staff allocations and assessments, so
  teammates get the workspace on first pull. Any new collection must be added
  to `ServerSync._pull` and to the repository that reads it.

## 6. Open decisions (resolve before the phase that needs them)

1. Should a teammate see **all** papers or only their classes' papers? This plan
   keeps all papers visible (the requirement says all uploaded assessments are
   there). If it changes, adjust `listAssessments` and the assessment list
   filter together.
2. Should `max_teachers` count the owner? This plan excludes the owner (seats are
   additional teachers). The plan editor must say so.
3. Should a teammate be able to create a class? This plan says no; the owner
   creates, the teacher manages their assigned classes. If teachers need to
   create their own, gate it on the owner's approval or a `classes.manage`
   grant per teacher.
4. Assessment audit: removed for every workspace per the requirement. If a
   school needs exam integrity, change the row to
   `if !s.db(c).School().IsIndependent() { s.audit(...) }`.
5. Ownership transfer: recommended in IT-5, but not required to ship IT-1…IT-4.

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
