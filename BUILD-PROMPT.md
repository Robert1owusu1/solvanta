# Build prompt — EduMetrics parity for SOLVANTA

Paste the block below into a fresh session whose working directory is
`/mnt/devdrive/DevTools/SOLVANTA`.

---

## PROMPT

You are working in `/mnt/devdrive/DevTools/SOLVANTA` — SOLVANTA, a school management,
assessment and student-safety platform: Flutter client (`lib/`, one codebase for web +
Android), Go + Gin API (`backend/`), PostgreSQL or in-memory storage, offline-first client.

**Read first, in this order:** `README.md` (especially the RBAC contract and offline-first
decision), `docs/ROADMAP.md`, `CHANGELOG.md`, `lib/features/home/dashboards.dart`,
`backend/internal/httpapi/server.go`, `backend/internal/httpapi/records.go`,
`lib/core/sync/server_sync.dart`.

Then read the two comparison documents that define this work:

- `/mnt/devdrive/DevTools/edu_metricscln/recon/comparison/edumetrics-only.md` — the gap
  register: 44 things EduMetrics Pro has and SOLVANTA does not, with endpoints and effort.
- `/mnt/devdrive/DevTools/edu_metricscln/recon/comparison/SOLVANTA-vs-EduMetrics.md` — the
  full feature/screen/API comparison.

Evidence tags in those docs: **[E]** route/endpoint string found in the EduMetrics bundle,
**[L]** observed in a live session, **[S]** read directly in SOLVANTA source. Treat the
EduMetrics endpoint lists as the **contract reference** (paths, verbs, field names), not as
code to copy. Do not invent behaviour that is not in the docs; where a doc says "content
unknown" or "not verified", design it yourself and record the decision.

## Non-negotiable rules

1. **Branch.** Create `git checkout -b parity-build`. Never commit to `main`. One commit per
   phase, conventional message (`feat(fees): fee types + bulk invoices`).
2. **Never weaken RBAC or tests.** Every privileged route gets `requireRole(...)` on the
   server; every client affordance goes through the `AppRole` capability helpers. Update
   `backend/internal/httpapi/rbac_test.go` and `test/rbac_access_test.dart` in the same
   phase. A feature is not done if a role can see a control the API would refuse.
3. **Offline-first only where it belongs.** Use a `domain.Record` kind (local write → mirror
   to `/api/records/<kind>/<id>`, pull mirror in `server_sync.dart`) for per-student,
   staff-authored data that a teacher records in class. Use normal server-side tables for
   school configuration and money (fees, canteen, transcripts, scoring profiles, academic
   years) — do not put a ledger in the sync queue.
4. **Schema.** One numbered migration per phase (`backend/migrations/017_…` onward; never edit
   an applied migration). Implement the same behaviour in the in-memory store so tests and
   offline demos run without Postgres.
5. **Every screen must be reachable.** Register it in the role's module list in
   `lib/features/home/dashboards.dart` with the right `NavSection` and a subtitle, and add
   the RBAC test row. No orphan screens.
6. **No secrets. No invented data.** Never read/print/commit `.env`, keys or passwords.
   Money and marks are never fabricated. A grade is never finalised automatically.
7. **Test gate after every phase:**
   `flutter analyze && flutter test`
   `cd backend && go vet ./... && go test -count=1 ./...`
   Report the exact output. Fix anything you broke before stopping.
8. **One phase at a time.** Stop after each phase, summarise (files touched, endpoints
   added, migrations, test counts), and wait for approval before the next.

## Conventions to follow (do not invent a new pattern)

**Go**
- Handler file: `backend/internal/httpapi/<feature>.go`.
- Register routes in `server.go` inside the existing `api := r.Group("/api", …)` with
  `requireRole(...)`; feature groups follow `api.Group("/fees", …)`.
- Responses: `sendJSON(c, payload)`; errors: `fail(c, http.StatusBadRequest, "message")`.
- Tenant data: `s.db(c)` (never a global store). Current user: `currentUser(c)`.
- Role constants: `domain.RoleSuperAdmin`, `RoleSchoolAdmin`, `RoleHeadteacher`, `RoleTeacher`,
  `RoleParent`, `RoleStudent`, `RoleStaff`, `RoleEducationAuthority` (values are camelCase,
  e.g. `"superAdmin"`).
- Record kinds: add `domain.Record<Name>` in `backend/internal/domain/models.go`, then an
  entry in the `recordKinds` map in `records.go` with `scope`, `writers`, and optionally
  `readable` / `check`.
- Tests: table-driven handler tests in `backend/internal/httpapi/<feature>_test.go`; RBAC
  rows in `rbac_test.go`.

**Store**
- Interface: `backend/internal/store/store.go`. Memory: `store.go`/`seed.go`. Postgres:
  `postgres.go`.
- Migrations are embedded automatically: add `backend/migrations/NNN_name.sql` (next free
  number, 017 onward) and nothing else — `migrations.go` globs the directory and
  `store.applyMigrations` records each file once. Never edit an applied migration.
- Seed realistic Ghanaian demo data only where existing seeds already do (see `seed.go`).

**Flutter**
- Model: `lib/core/models/<name>.dart` with `fromJson` / `toJson` and a `copyWith` where the
  codebase already uses one.
- Repository: `lib/features/<feature>/<name>_repository.dart` (local store first, remote
  mirror when a token exists).
- Screen: `lib/features/<feature>/<name>_screen.dart`. Reuse `core/theme/app_theme.dart`
  tokens and `core/ui/ui_kit.dart`; copy the list/detail/form/empty/error patterns from an
  existing screen of the same shape. Never hard-code colours.
- Responsive: phone (drawer + bottom tabs) and desktop (sidebar ≥ 1000 px) both must work;
  add a widget test at 390 px width for any dense screen.
- Tests: `test/<feature>_test.dart` plus the RBAC matrix update.

## Phases

Build in this order. Each phase is a working, tested slice that can ship alone.

### Phase 1 — Structure & people (small, unblocks everything)

| Item | Endpoints to provide | Notes |
|---|---|---|
| Staff allocation register | `GET/POST/PUT/DELETE /api/staff/assignments`, `POST …/bulk`, `POST …/bulk-delete` | explicit class teacher + subject teacher per class/subject/term, `isMainTeacher` flag; leaders write, staff read |
| Class ↔ subject allocation | `GET/PUT /api/structure/classes/:id/subjects/:subjectId`, `GET /api/structure/classes-subjects` | per academic year |
| Departments | `GET/POST/PUT/DELETE /api/structure/departments` | used later by scoring profiles |
| Guardian link requests | `GET /api/guardian-link-requests`, `POST /:id/approve`, `POST /:id/reject` | parent requests, leaders decide; audit both |
| Guardian registry | `GET /api/students/guardians`, `POST /guardians/bulk`, `GET /guardians/me` | browse + bulk link + self view |
| Academic-year lifecycle | `GET/POST /api/academic/years`, `PUT /:id`, `GET /:id/current`, `POST /:id/rollover`, `GET /:id/terms` | rollover = create next year, copy classes/terms, no student mutation without confirmation |
| Account banning | `GET /api/user/banned`, `POST /api/user/:id/ban`, `POST /:id/unban` | reason + expiry; banned users rejected at login |
| Bulk user provisioning | `POST /api/user/register/bulk` | leaders only; per-row error report |
| `CONTENT_EDITOR` role | add to `domain` roles + RBAC matrix | content-only; no student/finance access |

Acceptance: allocation screen shows who teaches what and matches the timetable; a parent
request can be approved from the UI and the child appears in their portal; rollover produces
the next year without touching enrolment.

### Phase 2 — Finance

| Item | Endpoints | Notes |
|---|---|---|
| Fee types catalogue | `GET/POST/PUT/DELETE /api/fees/types` | reusable charge: name, default amount, applies-to, active |
| Bulk invoices | `POST /api/fees/invoices/bulk-generate`, `POST /api/fees/invoices/bulk-void` | idempotent per student+term+type; return per-row results |
| Bulk fee structures | `POST /api/fees/structures/bulk` | |
| Fee analytics | `GET /api/fees-analytics/{overview,by-class,by-fee-type,outstanding-balances,payment-trends}` | collected vs outstanding, ageing, term filter |
| Finance-only seat | `AppRole.accountant` + dashboard | sees fees/canteen/inventory only; never students' academic data |

Acceptance: bursar can publish term invoices for a whole class in one action and see
collected/outstanding by class and fee type. Money writes are audit-logged.

### Phase 3 — Records, report cards, transcripts

| Item | Endpoints | Notes |
|---|---|---|
| Transcript lifecycle | `/api/transcripts`, `/:id/pdf`, `/:id/revoke`, `/batches`, `/batches/:id/zip`, `/preview` | batch by class → ZIP; revocation invalidates public verification |
| Public verification | `GET /api/public/transcripts/verify/:id` | no auth, rate-limited, returns only name/school/year/validity |
| Report card publish + batch | `POST /api/report-cards/publish`, `POST /batch-pdf`, `GET /preview/pdf` | publish = immutable snapshot; re-publish creates a new version |
| Template management | `GET/POST/PUT/DELETE /api/report-card-templates` | server-managed layouts; leaders only |
| Remarks bank | `GET/POST/PUT/DELETE /api/report-card-remarks` | reusable by subject/term |
| Independent CSV report cards | `POST /api/reports/independent/preview`, `POST …/pdf` | upload CSV, no enrolment required; never writes students |

Acceptance: a school can generate, batch, revoke and verify a transcript; report cards can be
published and re-downloaded identically; a CSV-only school gets a PDF without creating students.

### Phase 4 — Analytics

| Item | Endpoints | Notes |
|---|---|---|
| Scoring profiles | `/api/scoring-profiles` CRUD, `PUT /:id/weights`, `POST /compute`, `/department-links` CRUD | named compositions; compute returns the final score + breakdown |
| Mock analysis | `GET /api/mock-analysis/{school,classes/:id,students/:id}` | reads existing assessment data; no new storage |
| Class analysis suite | `GET /api/class-analysis/{overview,assessment-statistics,attendance-breakdown,attendance-trends,performance-trends,student-rankings}` | one screen with tabs, not six modules |
| Student analysis | `GET /api/student-analysis?studentId=…` | single student page across terms |
| Teacher reports | `GET /api/teacher-report/{overview,teachers,by-teacher,by-teacher/export}` | CSV/XLSX export |
| Assessment frequency / progress | `GET /api/assessments/analytics/frequency`, `GET /api/assessments/score-progress/grouped` | |
| Per-assessment term analysis | `GET /api/assessments/:id/term-analysis`, `…/student/:studentId` | |
| Activity feed | `GET /api/activity`, `GET /api/activity/analytics` | read-only projection of the audit chain; leaders + staff |
| Notify guardians | `POST /api/assessments/notify` | queues SMS/notification; never sends without explicit confirmation |

Acceptance: the class analysis screen and scoring-profile compute agree with the gradebook;
activity feed is derived from the existing audit log, not a second log.

### Phase 5 — Notifications & platform

| Item | Endpoints | Notes |
|---|---|---|
| Web push (VAPID) | `/api/notifications/push/{subscribe,unsubscribe,status,vapid-key}` | keys from env, never committed |
| Notification preferences | `GET/PUT /api/notifications/preferences` | per-user, per-channel |
| Bulk assessment + marks | `POST /api/assessments/bulk-create-with-marks` | one transaction per row, per-row report |
| Public draft preview | `GET /api/public/assessments/drafts/preview?token=…` | signed, expiring, read-only |
| SMS credits + activity | `GET/PUT /api/platform/sms/credits`, `GET /api/platform/sms/activity` | super admin only; meter every send |

Acceptance: a parent can enable/disable channels and the setting survives reinstall; SMS
credit balance decreases exactly once per send and the log reconciles.

### Phase 6 — Verticals (largest; split into 6a–6e)

- **6a Canteen:** accounts, `initialize`, `term-fees`, `top-ups`, `transactions` (+ bulk),
  exports, and the 13 `canteen-analytics` endpoints. Double-entry style ledger; balance is
  always derived, never stored as the source of truth.
- **6b Inventory:** products, categories, batches, groups, discounts, sales, reports, 4
  analytics endpoints. Stock moves only through a movement record.
- **6c Retail POS:** `retail/sales`, `retail/discounts`; one sale = one atomic stock + money
  movement.
- **6d OMR:** answer keys, assessments, jobs, results, templates. Reuse the existing scan
  upload + OCR queue where possible; OMR reads bubbles, so it is a separate detector, not a
  new pipeline for handwriting.
- **6e Compliance:** `compliance/reports`. Resolve against the existing deferred "GES EMIS
  export" (ROADMAP #6) — build **one** export path, not two.

For each: migration, memory + Postgres store, handlers, RBAC, client repository, screens,
module registrations, tests, CHANGELOG. Do not start 6b before 6a is merged; the ledger and
stock patterns must not fork.

## Definition of done (every item)

- [ ] Server route(s) with `requireRole`, input validation, tenant scoping.
- [ ] Migration + in-memory equivalent + Postgres implementation.
- [ ] Client model, repository, screen, empty/error/offline states.
- [ ] Module registered for the correct roles; RBAC tests updated on both sides.
- [ ] Audit entry for every write that changes money, marks, roles or enrolment.
- [ ] `flutter analyze`, `flutter test`, `go vet`, `go test` all green (report counts).
- [ ] `CHANGELOG.md` entry under `Unreleased → Added`.

## Start here

Phase 0 only: read the docs listed above, run the full test suite to establish the baseline,
then list the exact files you will touch for Phase 1 and stop. Do not write code yet.

---

## Model notes (optional, for the human)

- Primary: `opencode/glm-5.3-flash-free` — strongest all-round coding + tool use among the
  free set.
- Second opinion / review: `opencode/deepseek-v4.1-flash-free`.
- Big-file reading and exploration: `opencode/longcat-2.5-free` (subagent).
- Wildcard for a hard bug: `opencode/big-pickle`.
- Avoid for core work: `flint-40b-free`, `inkling-2-small-free` (small), `nemotron-3.5-super-vl-free`
  (vision-language), `iceman-free` / `beam-free` (unverified).
- Keep one phase per session. Free models degrade with very long context; the test gate is
  the real quality control.
