# Changelog

All notable changes to this project are documented here.
Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/);
versioning follows [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- Class and pupil performance analysis. The class overview now reports the
  previous-term average, the school's own performance bands, a grade
  distribution, and counts of pupils performing / needing help / not doing
  well. New projections add per-subject averages, pass and on-track rates, and
  exercise / homework / class-test / quiz / examination averages. The
  assignments module is analysed as homework: completion and, where an
  assignment was marked through a finalized marking draft, the marked average.
  Pupils carry a plain-language status with reasons (weak subject, attendance,
  incomplete homework), a trend and homework coverage; the pupil page shows
  subject bars, category bars, a paper-by-paper line, weak topics and the same
  status. Performance bands are school-configurable per grading scheme
  (`performanceOnTrackAt` / `performanceCriticalBelow`, falling back to the
  parent-meeting / repeat marks, then 50 / 40), not a platform-wide 60/40 rule.
  Charts use the existing dashboard chart primitives, extracted to
  `lib/core/ui/charts.dart`, plus a donut and sparkline; no second chart
  library was added. Tests: `backend/internal/domain/performance_test.go`,
  `backend/internal/httpapi/class_performance_test.go`, and the extended
  `test/analytics_parity_test.dart`.

### Security

- Session and credential hardening. Bearer tokens now carry the account's
  `token_version`; a password change/reset, an admin reset or a staff ban
  increments it, so tokens issued earlier are refused on every process and
  after a restart. Production requires a `SECRET` of at least 32 characters.
  Ordinary logout still revokes the current JTI, and a short-lived password
  reset/MFA challenge is version-bound too. Migration
  `033_user_token_version.sql`.
- The Flutter client stores the bearer token in the platform
  keystore/keychain (`flutter_secure_storage`) and removes any legacy
  SharedPreferences copy. Release builds refuse a non-loopback `http://` API.
- Analytics scope hardening. `at-risk` now requires a teacher's own class (or a
  named class for leaders), `class-gaps`, pupil results and weak-topic reads
  verify teacher class coverage, and class/pupil analytics keep using the
  school-scoped store. Parent reads remain limited to the students linked to
  their account. Added cross-class and parent-child regression tests.
- Teacher data scope extended to report cards, attendance, gate events,
  interventions, assessment detail/results/blueprint, assignment completion and
  assignment listings. Gate, attendance, intervention and assignment lists are
  now filtered by the same linked-student/class set; unknown roles default to
  no pupil data.
- Upload hardening: image uploads are sniffed and restricted to
  JPEG/PNG/WebP/GIF/HEIC; SVG/HTML is refused.
- Outbound SSRF hardening: production webhooks and web-push endpoints must be
  public HTTPS; the delivery client blocks loopback/private/link-local
  addresses at dial time, including redirects and DNS rebinding.
- Spreadsheet formula injection is neutralised in canteen, inventory, retail,
  compliance and teacher-report CSV exports (and already in client exports).
- All `/api/*` and `/auth/*` responses are `no-store`; production `/health`
  hides raw database errors; metrics token comparison is constant-time; the
  HTTP server now has read-header/read/write/idle timeouts; production CORS
  origins must be HTTPS; webhook URLs cannot embed credentials.
- `govulncheck ./...`: no reachable vulnerabilities. See `docs/SECURITY.md`.

### Added — marking, AI and storage

- Durable AI evaluation queue. `ai_jobs` is now the queue: a worker claims a
  queued row atomically (`FOR UPDATE SKIP LOCKED` in PostgreSQL), marks it
  processing, and completes/fails it; a processing row older than ten minutes
  is reclaimable, and retries are capped at three. The in-process channel is
  gone, so a restart or a second application process does not lose or duplicate
  a paper. Migration `032_ai_jobs.sql`; tests:
  `backend/internal/store/ai_jobs_test.go`,
  `backend/internal/store/ai_jobs_pg_test.go`,
  `backend/internal/httpapi/ai_queue_test.go`.

- AI accuracy and cost harness. `go run ./cmd/markingaccuracy -fixture …`
  evaluates anonymized scripts against teacher-approved reference marks and
  reports exact agreement, mean absolute error, false awards, missed marks,
  review rate, tokens, estimated cost and model usage. The fixture is supplied
  by the school/examiner. See `docs/AI_ACCURACY.md`.

- AI answer evaluation behind a provider abstraction (Gemini first). A marking
  draft can now be requested with `useAi: true`; the server routes each
  question between an economical and a complex model, escalates low-confidence
  or invalid results, validates the JSON against the marking scheme, and turns
  the result into the same reviewable draft the matching engine produces.
  Invalid or missing output is never a mark: the question is flagged for the
  teacher. The provider is optional — without `GEMINI_API_KEY` AI marking is
  refused with a clear 503 while the deterministic engine keeps working.
  Prompt safety treats the student answer as untrusted data; no student name is
  sent. Every attempt is written to the append-only `ai_usage` ledger (tokens,
  model, duration, retries, cost in pesewas, status), exposed by
  `GET /api/ai/usage` to school leaders; `GET /api/ai/status` reports the safe
  model/routing summary. Configurable model IDs, routing mode, confidence
  threshold, timeouts, concurrency and per-model pricing are documented in
  `backend/README.md` and `.env.example`. Drafts carry `evaluator`, `aiModel`,
  `aiCostPesewas`, `aiConfidence`, warnings, and per-question confidence,
  explanation and expected answer; the review screen shows them, polls a
  `processing` draft and refuses to edit a `failed` one. It also lets the
  teacher correct the extracted text — the engine's original reading is kept
  beside the correction, never overwritten. A `requestId` makes a
  retried draft create idempotent, so a lost response cannot buy the same AI
  paper twice. Marking Dashboard → AI marking shows the provider, models,
  routing and the spend ledger. A processing paper left behind by a restart is
  re-enqueued on boot and by a five-minute recovery pass, so a teacher is not
  left waiting forever; an in-flight map prevents the same paper being claimed
  twice. Migration `029_ai_marking.sql`. Tests:
  `backend/internal/ai/ai_test.go`,
  `backend/internal/httpapi/ai_marking_test.go`, and the extended
  `test/marking_review_test.dart`.

- Student-by-student marking workspace. Opening an assessment now shows the
  class roster with status (`not started`, `uploaded`, `processing`, `awaiting
  review`, `needs attention`, `completed`), search by name or admission number,
  status filters, marks and a `x of y marked` progress bar. One student opens a
  paper screen with multi-page camera/gallery capture, crop/rotate, reorder,
  remove and re-capture; **Process whole paper** reads every captured page through
  the OCR provider, links answers to the scheme and creates one draft (AI when
  configured, the matching engine otherwise). Previous/next move through the
  filtered roster without returning to the assessment. A paper that already
  has a recorded result is refused rather than silently overwritten. The
  untouched capture is kept beside the cropped page (tap the thumbnail to view
  it), so processing never destroys the original evidence. Backend:
  `GET /api/assessments/:id/marking-workspace` and
  `POST /api/assessments/:id/students/:studentId/process`; tests:
  `backend/internal/httpapi/marking_workspace_test.go` and
  `test/marking_workspace_test.dart`.

- Assignment captures keep the untouched camera photo beside the cropped,
  straightened page. The page image and its original are separate variants on
  `PUT/GET /api/assignment-submissions/:id/pages/:page/image`
  (`?variant=original`), so a crop or rotation can never destroy the evidence.
  Offline retries carry the variant through the parked-photo queue. Tests:
  `backend/internal/httpapi/assignment_submission_test.go`.

- Printable examination papers and personalized answer sheets. A teacher can
  print the assessment's paper as an A4 PDF (school branding, title, subject,
  class, date, instructions, question numbers, marks, options and ruled answer
  space; no answer key) from the marking workspace. Each student's answer sheet
  carries their name/admission number, a frozen unique submission id and a
  Code 39 barcode drawn as PDF vector bars, so a scanned page can be tied back
  to the correct paper. A sheet is refused after the student already has a
  recorded result. Endpoints:
  `GET /api/assessments/:id/paper.pdf` and
  `GET /api/assessments/:id/students/:studentId/answer-sheet.pdf`; tests:
  `backend/internal/httpapi/paper_export_test.go`.

- Marking scheme rubric presets. The scheme editor can insert an editable
  essay, diagram, mathematics or short-answer rubric whose criteria and marks
  sum exactly to the question total. The criteria are what the AI evaluation
  prompt receives, so a teacher can configure content, organisation, language,
  labels, method, working and final-answer weighting without hand-building
  every row.

- Reopening approved papers. A finalized marking draft can be reopened by the
  teacher whose class it is (a finished term, or a classroom paper the leader
  cannot normally finalize, needs a school leader). The
  recorded result stays in place until the paper is finalized again; the
  previous question marks go to the audit trail, and the review screen starts
  from the approved marks rather than a blank page. If a report card was
  already published for that term, the finalizing teacher is warned that the
  card is out of date and must be republished. `POST
  /api/marking-drafts/:id/reopen`; tests:
  `backend/internal/httpapi/marking_finalize_test.go`,
  `backend/internal/httpapi/leader_reopen_test.go`,
  `test/marking_review_test.dart`.

- Parent result-release policy. A school profile now carries `resultRelease`:
  `immediate` (the historical default) or `published`. Under `published`,
  parent analytics, the live report card and marking feedback stay hidden
  until a report card is published for the student's term, and the finalize
  notification says the result is waiting for release instead of disclosing
  the score. The School admin screen exposes the choice. Migration
  `030_result_release.sql`; tests: `backend/internal/httpapi/result_release_test.go`,
  `test/result_release_test.dart`.

- Alternative PaddleOCR provider. `PADDLE_OCR_URL` (with optional
  `PADDLE_OCR_API_KEY`) enables a PaddleOCR-compatible JSON endpoint selected
  per page with `ocrProvider="paddle"`; it is not a subject default, so the
  existing Mathematics/plain-text routing is unchanged. The response may carry
  word-level text and positions, exposed as `words` in the OCR summary. Test:
  `backend/internal/ocr/paddle_test.go`.

- Object storage seam for examination images. Setting `OBJECT_STORE_DIR`
  writes scan pages and assignment-page photos to a school-scoped filesystem
  directory instead of PostgreSQL `BYTEA`; an S3-compatible bucket can be used
  instead with `OBJECT_STORE_URL`/`OBJECT_STORE_BUCKET`/access keys. The
  handlers use an `objects.Store` interface. The filesystem store rejects
  traversal, uses `0600`/`0700` permissions and removes a school's directory on
  deletion; the S3 adapter prefixes every key with the school id and deletes
  only that prefix. Empty keeps the legacy database store for
  development/tests; production logs a warning. Tests:
  `backend/internal/objects/objects_test.go`,
  `backend/internal/objects/s3_test.go`.

- Stale report-card detection. `GET /api/report-cards/stale` (school leaders)
  recomputes each published card's live subjects, overall grade, attendance and
  remarks and lists any that no longer match the frozen snapshot. The publish
  screen shows a warning list; choosing a card fills the student and term so
  the school can publish a corrected version. This catches manual score
  corrections as well as reopened marking drafts. Tests:
  `backend/internal/httpapi/result_release_test.go` and
  `test/reports_parity_test.dart`.

- AI page allowance. The plan's `ai_pages_per_month` limit is now enforced on
  AI draft creation and whole-paper processing, counting distinct student
  papers in the current month so retries on the same paper do not consume a
  second allowance. Testing mode and unlimited plans still pass. Tests:
  `backend/internal/httpapi/ai_limit_test.go`.

- Events and RSVPs (roadmap 3). Staff post a class or school-wide event
  (school-wide is leadership-only) with date, time, place, an optional reply
  deadline and up to ten short questions. Parents and pupils reply **going /
  not going** with guests, form answers and a note; one reply per pupil is
  student-scoped, so a family sees only its own while staff see the roll-up,
  response counts, a progress bar and a CSV export. New reply-requesting events
  notify each guardian once per child through the existing notification
  pipeline; edits do not re-notify. Replies stop at the deadline or when the
  event is closed or cancelled, and deleting an event deletes its replies. The
  module is hidden for independent workspaces (no parent accounts), matching
  the API's `events` gate. Tests: `backend/internal/httpapi/events_test.go`,
  `test/events_test.dart`.

- Rooms, room booking and exam seating plans (roadmap 1–2). A school-wide
  `rooms` registry stores each hall's name, building, capacity and examination
  grid; leadership configures it, staff read it. `room_bookings` reserves a
  room for a date and time window and the API refuses an overlap — including
  one saved by another member of staff — while stamping the booking with the
  signed-in user. `seating_plans` turns a room and one or more classes into a
  checked snapshot: every candidate must be a real pupil in one of the plan's
  classes, every seat number and grid position is unique, and the room's
  capacity is enforced. The client generates a spaced, mixed-class chart with
  a serpentine walk (alternative rows run in opposite directions), leaves the
  configured empty desks between candidates, and prints an A4 landscape PDF or
  shares the same grid as CSV. Plans are staff-only reads (they name pupils)
  and the whole module is closed to independent teacher workspaces, matching
  the rest of the school-operations surface. Tests:
  `backend/internal/httpapi/rooms_test.go`, `test/rooms_seating_test.dart`.

- Team transfer, ownership handover and workspace hardening (workflow IT-5).
  Transferring an independent workspace into a school now previews and moves
  **every teaching account** — owner, co-admin and teachers — with an id remap
  where needed, keeping each teacher's main class and staff allocations and
  downgrading every account to the normal `teacher` role. A teacher whose email
  already exists in the destination (or belongs to another tenant) is skipped
  and listed in the response; the rest of the move proceeds and nothing is
  duplicated. The transfer screen shows the teacher count and reports skipped
  accounts. The owner can hand the workspace to a teammate
  (`POST /api/team/:id/owner`): the target becomes the owner/`schoolAdmin`, the
  former owner becomes a teacher, and `team.owner` is audited; My Team exposes
  **Make workspace owner**. A solo independent owner may now delete their
  account, which suspends the empty workspace; an owner with teammates is
  refused with a message to remove them, hand over, or transfer the workspace.
  `GET /api/billing/me` now reports the teacher seat count, My Plan shows it in
  usage, and My Classes prompts an upgrade when the plan's `max_classes` is
  reached instead of only relying on the server's refusal. Data-protection
  roles for a shared workspace (owner = controller, teammates = processors) are
  documented in `docs/INDEPENDENT_TEACHER_WORKSPACES.md` §8.

- Uploader-only assessment editing with subject scope (workflow IT-4). Every
  member of a workspace still sees every uploaded paper, but only the account
  that uploaded one can change it: a teammate's paper is refused with `403`,
  and in an independent workspace the owner and co-admin do **not** get the
  normal-school leader override. Each paper now carries `createdById` (a new
  `assessments.created_by_id` column, migration `028`); legacy papers with no
  id fall back to a case-insensitive author-name match and get the id written
  back on their next edit. A teacher may only upload or edit a paper for a
  subject they teach (staff allocation, else the subjects configured for the
  class, else the old unrestricted behaviour), and the same rule now guards
  marking-scheme writes; the owner, co-admin and normal-school leaders are
  exempt. Editing keeps the paper's id and its recorded marks, warns without
  blocking when questions changed on a scored paper, and is no longer audited
  (`assessment.create` and marking rows remain). The client's assessment
  builder edits an existing paper in place (prefilled fields, same id), filters
  the subject picker to the subjects the teacher may use, and shows **Edit**
  only where `canEdit` allows it — phone rows, grid cards and the desktop row
  menu. Tests: `backend/internal/httpapi/assessments_edit_test.go` and
  `test/assessment_edit_test.dart`.

- Multi-class teaching scope (workflow IT-3). A teacher now follows their main
  class **plus every class they are allocated to in Staff Allocations**, so a
  teacher timetabled for JHS1A and JHS2B sees both rosters, marks attendance
  and enters marks for both, and is refused JHS1C. The student list, attendance
  picker, bulk assessments, assessment builder and dashboard panels all use the
  same scope; a teacher with no allocation behaves exactly as before. Leaders
  and the workspace owner are never narrowed. On the API the rule is one helper
  (`teacherClassIDs` / `teacherCoversClass`) reused by marks, analytics,
  reports, score sheets, transcripts, marking schemes and assignment/question
  writes. Structure and staff-allocation **writes** are now gated by the new
  `structure.manage` feature (separate from the school-only `staff.manage`),
  while reads stay open; the independent owner keeps the Academic Years, School
  Structure and Staff Allocations screens.

- Independent-workspace teaching team (workflow IT-2). The teacher who owns an
  independent workspace now has a **My Team** module: they add a teacher with
  name, email, phone, a temporary password and a main class; edit the name,
  phone or main class; reset a password (which signs the teacher out
  everywhere); suspend and reinstate an account; and appoint exactly one
  co-admin who can run the team while the owner is away. Seats count the owner,
  so a 5-seat plan is the owner plus four teachers, and the screen says
  "Seats include you, the owner"; going over the plan's `max_teachers` returns
  the shared `403 {"upgrade": true}` prompt. New API routes live under
  `/api/team` and are available only in an independent workspace (a normal
  school keeps `staff.manage` and `POST /api/users`); a teammate cannot reach
  them, and no team action can target or demote the owner. The sign-in screen
  now links to the privacy/data-protection notice for a teacher's first
  sign-in.

- Independent-teacher classes and streams (workflow IT-1). An independent
  workspace now has a **My Classes** module that lists classes grouped with
  their streams and active student counts, adds a class with several streams in
  one save (`JHS2` + `A, B`), adds streams to an existing class, edits a stream
  without changing the class code, deletes only empty classes, renames the
  workspace, and keeps the grading route that used to live on the school
  screen. `School & Classes` is hidden in this workspace and a teammate never
  sees My Classes. On the API, `PUT /api/school/classes/:id` now enforces the
  plan's `max_classes` for **new** rows only (an update at the limit still
  works) and refuses a second row with the same name and stream under a
  different id with `409`. Two streams on one class are two rows (`JHS1A`,
  `JHS1B`), so attendance, marks and reports keep their existing class
  semantics. The phased plan for the rest of the workflow (team accounts,
  co-admin, seats, multi-class scope, uploader-only assessment edits and
  subject scoping, transfer) is in
  `docs/INDEPENDENT_TEACHER_WORKSPACES.md`.

- Firebase Hosting for the web app. `firebase.json` / `.firebaserc` publish
  `build/web` to project `solvedu-36af6` (`https://solvedu-36af6.web.app`) with
  a `no-cache` shell so a new release is picked up immediately. The CI
  `build-web` job on `main` now deploys the bundle it already builds, once the
  `FIREBASE_SERVICE_ACCOUNT_SOLVEDU_36AF6` secret exists; without it the job
  stays green and only skips the deploy. `docs/DEPLOYMENT.md` documents the
  one-command deploy and Firebase App Distribution for Android testers.

- Compliance reports (EduMetrics parity, Phase 6e). `compliance/reports` stores
  a snapshot of what the school already holds: enrolment per class by gender
  and age band, attendance compliance over a window (the last 90 days by
  default), recorded assessment outcomes, the fee ledger by term, and the
  **GES EMIS** return. A report is filed once and never edited — re-generating
  writes a new row — so a return sent to the district keeps the enrolment it
  was built from even after a pupil transfers. There is one export path:
  `GET /api/compliance/reports/:id/download` formats the stored snapshot's own
  columns and rows as CSV, and the EMIS return is a report type with the
  national enrolment columns (`domain.EMISColumns`), not a second endpoint.
  Nothing is invented: a pupil with no birth date counts as `ageUnknown`, a
  cell the school does not hold is blank, and a report with nothing to report
  is refused with a message instead of being stored as a page of zeros. This
  resolves the deferred "GES EMIS export" (ROADMAP #6). Generating a return is
  a leader's filing; support staff preparing the census and the education
  authority may read and download it, while teachers, families, the bursar and
  the curriculum seat are refused. Schema in `026_compliance.sql`; the client
  renders the snapshot's table without a second schema, the module is
  registered for leaders and support staff (hidden from independent
  workspaces), and both RBAC matrices cover the new routes.

- OMR bubble sheets (EduMetrics parity, Phase 6d). Answer keys, assessments,
  scan jobs, results and reusable templates under `/api/omr`. A job uploads a
  page as bytes (`imageBase64`); the server refuses an `imageUrl` so the API
  never becomes an outbound request proxy. The detector in `internal/omr` is a
  geometry reader, not the handwriting OCR pipeline: it samples the printed
  circles from the template's A4/200-DPI grid, flags a row with two competing
  marks as ambiguous and refuses a page whose proportions are not a portrait
  A4 sheet. The answer key grades the reading (`correct × maxScore ÷
  questions`, blanks are blank, never wrong) and the detector never records a
  mark by itself: a person assigns the pupil (the index box is handwriting)
  and reviews anything ambiguous. One current score row per pupil per paper,
  marked `omr`/`review`/`manual` so a mark always says how it was produced.
  `GET /api/omr/templates/:id/sheet` prints the matching bubble sheet as a
  PDF. Leaders own the shared layouts; leaders and teachers run papers, keys
  and reviews; support staff and the education authority may read results.
  A template whose bubbles run off the page is refused when saved, not
  misread later. Schema in `025_omr.sql`; the paper, answer-key, scan, review
  and template screens are registered for the roles the server admits, and
  both RBAC matrices cover the new routes.

- Retail POS (EduMetrics parity, Phase 6c). The shop counter sells from the
  Phase 6b catalogue and stock ledger, but posts money too: one sale writes its
  stock-out movements and its till movement in a single transaction
  (`POST /api/retail/sales`), so the shelf and the drawer can never disagree.
  A replayed sale id returns the original receipt; an oversell rolls the whole
  sale back with 409 and leaves the till untouched. Line prices and line
  discounts remain the catalogue's; `retail/discounts` adds basket promotions
  (a percentage or a flat GHS amount, with a minimum subtotal and an optional
  date window) and the server applies the best live one after the line
  discounts. `GET /api/retail/till` derives the drawer balance, per-method
  totals and the append-only entries from the ledger — nothing is stored
  twice. Staff may run the counter and read its register; promotions, the
  drawer view and exports stay with leaders and the bursar. Schema in
  `024_retail.sql`; the counter, register, promotions and drawer screens are
  registered for the roles the server admits, and both RBAC matrices cover the
  new routes.

- Inventory (EduMetrics parity, Phase 6b). The school shop's catalogue, stock
  and sales. On-hand stock is never a stored number: `inventory_movements` is
  append-only and every read folds it, so a product's `stock`, `stockValue`,
  low/out status and a batch's remaining `quantity` are always derived. A batch
  and its opening receipt are one write (`POST /api/inventory/batches`); a
  counter sale and its stock-out rows are one transaction
  (`POST /api/inventory/sales`), so a replayed sale id returns the original
  sale instead of taking the goods twice and a line that would oversell rolls
  the whole sale back with 409. The client sends only a product and a
  quantity: unit price comes from the catalogue and the best active discount
  (a product, category or product-group rule with an optional date window, or
  a group's own standing percentage) is applied server-side. Catalogue CRUD
  for products, categories, batches, groups and discounts; a stock and
  low-stock report, CSV exports for stock, movements and sales, and four
  read-only analytics projections
  (`/api/inventory-analytics/{overview,by-category,sales-trends,top-products}`).
  Support staff may read the catalogue and run the counter; configuring it,
  exports and the school-wide money views stay with leaders and the bursar.
  Schema in `023_inventory.sql`; the catalogue, product, counter, sales and
  analytics screens are registered for the roles the server admits, and both
  RBAC matrices cover the new routes.

- Canteen (EduMetrics parity, Phase 6a). Every pupil gets one prepaid purse
  per term (`/api/canteen/accounts`, idempotent per pupil + term) and an
  append-only ledger (`/api/canteen/transactions`): a term fee is posted once
  as a debit, top-ups and refunds credit, purchases and adjustments debit, and
  the balance is always `SUM(signed amount)` — never a stored figure a second
  write could disagree with. A class can be opened in one step
  (`POST /api/canteen/accounts/initialize`) with its term fee
  (`/api/canteen/term-fees`, one row per class + term), a top-up or purchase
  replayed with the client's id is the same row rather than the family's money
  twice, and bulk posting reports each row separately so one unknown purse
  cannot lose a good one. Reads follow the fee per-pupil scope (staff see all,
  a family sees its own and gets 403 for another purse); moving money also
  admits support staff at the canteen desk, while term fees, initialisation
  and the school-wide arrears view stay with leaders and the bursar. Thirteen
  read-only projections (`/api/canteen-analytics/*`) cover the overview,
  class and payment-method mix, owing pupils by group/report/summary, top
  funded pupils, daily trends, term summaries, one pupil's term report, a
  batch report and status counts — all from the same ledger. Purse and
  transaction exports are CSV. Schema in `022_canteen.sql`; the register,
  purse ledger and analytics screens are registered for every role the server
  admits, and both RBAC matrices cover the new routes.

- Notifications & platform (EduMetrics parity, Phase 5). Notification
  preferences are now per account and server-stored
  (`GET/PUT /api/notifications/preferences`): four channel switches — in-app,
  push, email, SMS — plus optional per-kind overrides, defaulting to on so an
  existing account sees no change until it opts out. The fan-out honours them:
  a disabled channel is skipped for the in-app row, the device push and the
  guardian text alike, while a school-wide broadcast (addressed to no single
  account) still reaches its readers. Web push is real VAPID delivery
  (`/api/notifications/push/{vapid-key,status,subscribe,unsubscribe}`): the
  server signs an ES256 JWT, encrypts the payload with RFC 8291 aes128gcm and
  stores one endpoint per browser per account, never echoing the
  capability URL back; keys come from `VAPID_PRIVATE_KEY`/`VAPID_SUBJECT` and
  the feature stays off, not broken, when unset. Bulk assessment creation
  (`POST /api/assessments/bulk-create-with-marks`) validates every row first
  and writes each paper with its marks as one all-or-nothing transaction,
  returning a per-row report (200 when anything landed, 422 when nothing did).
  Draft papers can be shared through a signed, expiring, read-only link
  (`POST /api/assessments/:id/draft-link`,
  `GET /api/public/assessments/drafts/preview`) whose public response always
  redacts the answer key and every pupil field. The platform's SMS credit
  ledger (`GET/PUT /api/platform/sms/credits`, `GET /api/platform/sms/activity`,
  super-admin only) is append-only: balance is `SUM(delta)`, every accepted
  send debits exactly one credit keyed by its SMS log id, so a retry cannot
  charge twice, while failed or unconfigured sends cost nothing. Schema in
  `021_notifications_platform.sql`; four new screens are registered in the
  dashboard, notification settings for every role and SMS credits for the
  platform owner, and both RBAC matrices cover every new route.

- Analytics (EduMetrics parity, Phase 4). A scoring-profile catalogue
  (`/api/scoring-profiles`, leaders write, academic roles read) defines named
  final-score compositions from weighted components — continuous assessment,
  examinations, all graded work, attendance or a concrete paper type — with
  weights required to total 100; `POST /api/scoring-profiles/compute` shows its
  working per component, excludes components with no recorded work and reports
  `coverage`/`complete` instead of scoring unrecorded work as zero. A class
  analysis suite (`/api/class-analysis/*`) projects the overview, per-paper
  statistics, attendance breakdown and trends, performance by paper and term,
  and pupil rankings from the same gradebook and attendance ledger the report
  cards use; a teacher is scoped by the server to their own class. Mock
  analysis, whole-pupil term-by-term analysis, and per-assessment frequency,
  score progress, term analysis and pupil drill-down reuse the Phase 3
  aggregation helpers. Guarded result release
  (`POST /api/assessments/notify`, explicit `confirm: true`) queues an in-app
  notification and, where the new `assessments` SMS purpose is on, a text to
  each guardian number, and refuses to announce a pupil with no recorded
  script. Teacher reports (`/api/teacher-report/*`, leaders only) attribute
  papers to the creating account, state unattributed papers rather than
  guessing, and export the same table as CSV. The activity feed
  (`/api/activity`, leaders and support staff) is a read-only, categorised
  projection of the existing tamper-evident audit chain — not a second log.
  Reports project recorded marks only; empty mocks and unmarked pupils show no
  invented average. Schema in `020_analytics.sql`; six new screens are
  registered in the dashboard and are server-only; RBAC matrices on both sides
  cover every new route, including teacher class scoping and the leaders-only
  release actions.

- Records, report cards & transcripts (EduMetrics parity, Phase 3). A
  transcript is issued from the marks and attendance already in the ledger and
  frozen at generation time, so a later mark correction never rewrites a
  document that has left school; it can be revoked (the document stays in the
  history with a reason, but public verification reports it as revoked) and
  verified by number without an account at
  `GET /api/public/transcripts/verify/:id` (rate-limited; only school, pupil,
  year and validity are exposed, never marks). Class batches issue one
  transcript per pupil with marked work, report pupils without graded work as
  skipped rather than inventing an empty record, and keep a downloadable ZIP
  that omits revoked documents. Report cards now have a deliberate publish step
  (`POST /api/report-cards/publish`): each publication is an immutable version
  per pupil and term, re-publishing creates version+1, and every earlier
  version re-downloads byte-identically. A class batch exports only the latest
  published card per pupil (`POST /api/report-cards/batch-pdf`), a preview
  renders without writing, and the server-managed template catalogue
  (`/api/report-card-templates`, leaders only) plus a shared remarks bank
  (`/api/report-card-remarks`, teachers may edit their own) keep layout and
  wording with the school instead of one browser. The independent CSV → PDF
  generator accepts a long (one row per subject) or wide (one column per
  subject) sheet and creates no students and no published cards, so a CSV-only
  school gets report cards before importing its roster. PDFs are rendered by a
  dependency-free paginated writer. Schema in `019_records_reports.sql`; the
  four new client screens are registered in the dashboard and are server-only
  (never the offline outbox); RBAC matrices on both sides cover every new
  route, including teacher class scoping and the leaders-only release actions.

- Fees & finance (EduMetrics parity, Phase 2). A reusable fee-type catalogue
  (tuition, feeding, PTA levy, exam fee…, scoped to everyone, one class or one
  student) and per-class, per-term fee structures priced from it, published
  singly or in bulk (`POST /api/fees/structures/bulk`). Bulk invoicing raises
  one invoice per pupil for a whole class in a single action
  (`POST /api/fees/invoices/bulk-generate`, with a dry-run preview), billing
  only charges that pupil has not already been billed for that term, and
  append-only voids with a mandatory reason
  (`POST /api/fees/invoices/bulk-void`) that refuse any invoice with money
  recorded. Five fee-analytics projections read the same invoice/payment ledger
  — `overview`, `by-class`, `by-fee-type` (collected allocated per line in
  proportion to its share), `outstanding-balances` with ageing buckets and
  `payment-trends` by month and channel — and voided invoices are excluded from
  every figure. A finance-only `accountant` role (bursar) reaches fees, the
  catalogue, bulk invoicing, analytics, subjects, the school profile and its own
  billing/export, and no pupil, mark, roster or audit surface. Fee/structure
  writes and voids are audited. Schema in `018_fees.sql`; the three new screens
  are registered in the dashboard and are server-only (never the offline
  outbox); RBAC matrices on both sides cover every new route, and the seeded
  bursar demo account is `bursar@school.gh`.

- Structure & people (EduMetrics parity, Phase 1). Academic years with terms
  and an explicit current year; an academic-year rollover that copies
  class-subject and staff-allocation configuration only (never promoting a
  pupil); class↔subject allocation; departments with an optional head of
  department; and an explicit staff-allocation register (teacher × class ×
  subject × year/term, one class teacher per class/year/term). A new
  `contentEditor` role writes the question bank and resource library and is
  refused every pupil, money, marking, audit and account surface. Guardian
  linking now has a parent request form (`POST /api/guardian-link-requests`,
  unknown student ids accepted but flagged and unapprovable so the roster
  cannot be enumerated), a leader decision queue, a family registry
  (`GET /api/students/guardians`) and a bulk import that creates parents or
  adds children to an existing account. Accounts can be suspended with a
  reason and optional expiry, enforced at sign-in and on every authenticated
  request, with a suspended-account register and one-call lift; bulk account
  provisioning (`POST /api/user/register/bulk`) reports per-row failures
  instead of discarding good rows. Class-subject, department, allocation,
  academic-year, guardian and ban writes are audited. Schema in
  `017_people_structure.sql`; the six new screens are server-only (never the
  offline outbox) and registered in the dashboard; RBAC matrices on both sides
  cover every new route.

- Teacher cover & substitution: a new "Cover & substitution" planner (reached
  from the Timetable header) shows a chosen date's lessons and, per lesson, lets
  school leaders record an absence and assign a substitute (or leave it open),
  with "covered" / "needs cover" badges so the substitute and class know who is
  teaching. Backed by a new `cover_assignments` record kind — school-scoped
  reads, leaders-only writes — that syncs offline-first like the timetable.

- In-app student health editor: staff can add or edit a pupil's emergency
  medical record (blood group, allergies, conditions, medications,
  immunizations, notes) directly from the student profile ("Add/Edit health"),
  closing the earlier follow-up where the data was only settable via the API.
  List fields accept one item per line; saving is audited.

- Public API reference: the REST contract is described in an OpenAPI 3.0.3 spec
  embedded in the server (`backend/internal/httpapi/openapi.json`) and served at
  `GET /openapi.json`, with a rendered Redoc viewer at `GET /docs`. Both are
  public (the spec describes the contract, not data) and cover auth, students,
  assessments/scores, reports, fees, webhooks, account self-service, billing and
  ops endpoints. Embedding keeps the spec from drifting from the build.

- Outbound webhooks: school leaders can register URLs
  (`GET/POST/DELETE /api/webhooks`) that receive a signed JSON event
  (`X-Solvanta-Signature: sha256=HMAC(secret, body)`) when a student is
  registered, a payment recorded or a gate event logged. Delivery is async,
  best-effort with retries, and never affects the triggering request; the
  signing secret is shown once and never returned again.

- Student health records: an optional emergency medical record per pupil (blood
  group, allergies, conditions, medications, immunizations, notes), carried on
  the student model/API (migration adds a `health` JSONB column) and shown as a
  "Health & emergency" section on the student profile — visible to staff and the
  child's own family, with allergies highlighted. (An in-app editor form for it
  is a small follow-up; the data is settable via the student API today.)

- Remote push notifications (infrastructure): an `internal/push` provider
  (Firebase Cloud Messaging via `FCM_SERVER_KEY`, log-only until set), device
  token registration (`POST /api/push/register`), and fan-out — every in-app
  notification now also pushes to that user's registered devices (best-effort).
  Ships working with no keys; add `FCM_SERVER_KEY` and the client's Firebase
  config to light it up.
- CD: a `deploy` workflow builds and publishes the backend container image to
  GHCR on every push to `main` and every version tag (authenticates with the
  built-in token — no external credentials), ready to pull and run.

- Super admins can move every tenant from one plan to another in one step, with
  a dry-run count first: `GET /api/plans/:id/move?fromPlanId=…` and
  `POST /api/plans/:id/move`.
- `docs/OPERATIONS.md`: backup/restore runbook (per-schema `pg_dump`, retention,
  PITR), the offline sync & conflict strategy (idempotent client ids,
  last-writer-wins on mutable rows, server-enforced protected transitions), and
  observability/security-ops notes.

- Transactional email channel (`internal/email`, env-configured SMTP, log-only
  until set — mirrors the SMS design) and self-service password reset:
  `POST /auth/password/forgot` emails a short-lived, one-time reset code (always
  answering the same way, so it never reveals whether an address is registered),
  and `POST /auth/password/reset` exchanges the code plus a new password. A
  "Forgot password?" link on the login screen drives the flow. The reset token
  is accepted only by the reset endpoint, never as a session.

- Tamper-evident audit log: every entry is hash-chained to the previous one, so
  altering or dropping any entry breaks the chain. `GET /api/audit/verify`
  recomputes it and reports whether it is intact (and the first broken index).
- In-app Help & support screen (common questions + where to get help), linked
  from Settings.

- Observability baseline: a Prometheus `/metrics` endpoint (request counts by
  status, total request duration, uptime), gated behind `METRICS_TOKEN` when
  set and open otherwise, plus one structured log line per request
  (method/path/status/latency/ip) in place of Gin's default logger.

- Data-subject rights (data protection). Any signed-in user can **download a
  copy of their own data** (`GET /api/me/export` — account plus, for a student
  or parent, the records SOLVANTA holds about them/their children; passwords are
  never included) and **erase their account** (`DELETE /api/me`, password
  required). Erasure refuses accounts whose removal would orphan data or lock a
  school out — the platform operator, an independent workspace owner, and the
  last admin of a school — and revokes the session on success. Both are exposed
  in Settings → Your data.

- Two-factor authentication (TOTP). Any user can enrol from Settings → Account
  security: scan the QR with an authenticator app, confirm a code to turn it on,
  and turn it off with a current code. Sign-in then becomes two-step — the
  password returns a short-lived challenge that only `/auth/mfa/verify` accepts,
  exchanged for a session with the one-time code. RFC 6238 (SHA-1, 6 digits, 30s)
  implemented with no external dependency and unit-tested against the RFC vector.
- Terms of Service and Privacy Policy screens, linked from Settings and from the
  registration form.
- CI now reports test coverage (Go `-coverprofile`, Flutter `--coverage`) and
  uploads it as an artifact.

- Supply-chain scanning in CI: a (non-blocking) `govulncheck` step and a
  Dependabot config (gomod / pub / github-actions, weekly); bumped `quic-go` to
  v0.59.1 to clear a known advisory.
- Student bulk import: register a whole class from a prefilled `.xlsx`/`.csv`
  template with the same preview-then-confirm flow as scores and payments
  (missing name, bad gender and unknown class are errors; a duplicate admission
  number warns but still registers), wired into the Students screen.
- Super-admin **Usage** screen: each tenant's activity this month (peak
  students, classes, AI pages, OCR cost), exportable to `.xlsx`.

- Bulk payment recording. SOLVANTA takes no money in-app — schools collect fees
  their own way (cash, mobile money, bank) and record what they received: one at
  a time (search a student on the Fees screen → their invoice → enter the
  payment, which already existed) or in bulk from a prefilled `.xlsx`/`.csv`
  template. The upload previews every row as valid / warning / error (unknown
  student, no outstanding invoice, non-numeric amount, amount over the balance)
  before anything is written, matching students on id then admission number —
  never name — and applying each payment to the student's oldest outstanding
  invoice (or a named one). Paid subscription plans are now explicitly
  **"contact sales"** (only the free tier is self-serve); the app never charges,
  so the Plans screen and the independent teacher's billing badge point to sales
  rather than any in-app checkout.

- Plans, pricing & free-vs-paid machinery (Phase 4), built in full but **shipped
  switched off**. A platform-wide **billing mode** (`testing` | `live`, default
  `testing`, super-admin only): in testing nothing is blocked and no invoices
  are raised, but **usage is still counted**. Going live is confirmed, audited
  and effective only from a chosen start date (before which nothing is
  enforced). **Plans** (`plans` / `plan_features` / `plan_limits`, amounts in
  pesewas) with per-feature toggles and per-limit values (**NULL = unlimited**),
  seeded with a free "Independent — Testing" plan (every feature, no limits,
  price 0). A super-admin **Plans & Pricing** screen to edit plans, prices and
  limits with a live "a teacher with 45 students pays GHS X/month or Y/term"
  preview; price changes are recorded in history and apply from the next period,
  never retroactively. **Enforcement** (live mode only) blocks new actions that
  exceed a plan limit or use a feature the plan excludes (with an upgrade hint),
  never reads/edits/exports of existing data, with a configurable `past_due`
  grace period. **Usage counters** per tenant per month (peak students, classes,
  AI pages, OCR cost) feed `GET /api/platform/usage`. Independent teachers see a
  "Testing — free access" badge (and a pre-live warning) in Settings. A
  `PaymentProvider` interface with a mock implementation stands in for the real
  mobile-money gateway. New endpoints under `/api/platform/*`, `/api/plans`,
  `/api/subscriptions` and `/api/billing/me`. Platform billing data — the mode
  switch, plans, price history, subscriptions and usage counters — lives in
  `public` (`027_platform_billing.sql`) instead of server memory, so a restart
  no longer reverts live billing or plan assignments; a self-registered
  independent teacher gets an explicit subscription to the free plan, and the
  independent workspace's **My Plan** screen lets them see and change it.

- Independent teacher workspaces (Phase 3). A teacher whose school is not on
  SOLVANTA can self-register an **independent workspace** — a tenant of their
  own (`school.kind = independent`, owned by them), fixing the old bug that
  dropped every self-registered teacher into the default school. They accept a
  data-protection notice at registration (stored with a timestamp), and inside
  their workspace they create classes, register students and build assessments
  of any type, use AI marking, manual score entry and the score sheet. A shared
  **capability catalogue** (`capabilities.go` / `capabilities.dart`) keyed on
  `school.kind` keeps the workspace out of the school-only modules — fees, gate,
  SMS, staff management, parent/student logins, announcements, report-card
  approval, school-wide analytics and audit — hidden in the module grid and
  returning 403 on the API. New `POST /auth/register`. A super admin can
  **transfer** a workspace into a school: `POST /api/schools/:id/transfers/preview`
  (dry-run counts + conflicts) and `POST /api/schools/:id/transfers` (moves the
  classes, students, assessments and scores, keeping ids or remapping with a
  stored old→new map, turns the teacher into a normal teacher, and archives the
  workspace read-only). Every transfer is audited in both tenants.

- Score sheet / gradebook (Phase 2): a per-class, per-subject grid of students
  (rows) against assessments (columns), each cell the score out of the max and
  marked AI / Manual / Absent, with empty cells highlighted. A term-total column
  applies the school's grading config (class-score/exam split and grade bands)
  and shows each pupil's position in class; absent scores are excluded from the
  total. Filters for class, subject, term and assessment type; tapping a cell
  opens manual entry, a column header opens the assessment. Download the sheet
  as `.xlsx`, PDF or `.csv` (and a single assessment's results), shared via
  `saveAndShareFile` on mobile. New endpoint
  `GET /api/reports/score-sheet?classId=&subjectId=&term=` with the same RBAC as
  the class-results report. Bulk score upload now accepts a picked `.xlsx`/`.csv`
  file (file_picker) as well as pasted text.

- Manual score entry (Phase 1) for schools that mark on paper. A school-level
  **marking mode** (`ai` / `manual` / `both`, default `both`) set by school
  admins hides the AI capture/marking entry points when `manual`, and manual
  entry when `ai`, enforced on the API (403) as well as the UI. Assessments can
  be **score-only** — a title, type, subject, class, date and max score with no
  questions; every grade, percentage and average is computed against the
  effective total (max score when set, else the sum of the question marks).
  Scores carry a **source** (`ai` / `manual` / `online`), an optional remark,
  and an **absent** flag (not a zero — excluded from averages). Teachers record
  a single score against the class roster, or bulk-upload from a prefilled
  `.xlsx` / `.csv` template with a valid/warning/error preview before saving.
  New endpoints `PUT /api/assessments/:id/scores/:studentId` and
  `POST /api/assessments/:id/scores/bulk` (idempotent, atomic), same RBAC as
  marking; edits are allowed until the term is finished, each is audited
  old→new, and overwriting an AI-marked score needs an explicit override.

- Quick search (Ctrl/⌘+K, or the search button): jump to any page and, for
  staff, a student by name or admission number or an assessment by title;
  arrow keys and Enter, Esc to close, with a hand-off to the full search.
- Pinned pages: a star on hover (long press on a phone) pins a page to a
  "Pinned" group at the top of the menu, remembered per person.
- Web addresses and Back beside the sidebar: each module has its own
  address (`/#/take-attendance`), so a refresh or a bookmark reopens it;
  the browser's Back closes a page opened inside a module, then returns
  through the modules visited, then home. The top bar shows breadcrumbs
  (Home › section › module).
- Dashboard charts: attendance trend (line), results per assessment and
  grade spread (bars), each with tooltips and a table view, scoped to the
  person (a teacher's class, a parent's children, the whole school for
  leaders). Chart colours are validated for contrast in light and dark.
- Dashboard panels: the latest notices (emergencies first) and what's
  coming up (assessments and assignment deadlines), beside the charts on
  desktop and below the shortcuts on phones, each with a "View all" link.
- Desktop tables for students, invoices and assessments: sortable columns,
  paging, and row actions.
- New navigation. On large screens (1000px and up) a navy sidebar lists
  every module, grouped (People, Attendance & Safety, Teaching & Learning,
  Marking & Insights, Reports & Records, Communication, Finance), and the
  chosen module loads beside it under a white top bar with search,
  notifications and an account menu. The sidebar collapses to icons
  (remembered per person) and its search is focused with Ctrl/⌘+K. On phones
  and small tablets the same menu is a hamburger drawer. Home shows the
  overview and the modules opened most recently ("Jump back in") instead of
  a long grid of cards.
- AI marking, Phases 1–5: structured marking schemes with versioning,
  multi-page assignment capture with blur and lighting checks, an OCR pipeline
  (Mathpix / Cloud Vision / mock) with teacher confirmation, and a matching
  engine that drafts marks with a reason for each and flags anything
  uncertain. Drafts are stored apart from real marks (migration
  `006_marking_drafts.sql`) and are never final.
- AI marking Phase 6: a teacher review screen (Marking Dashboard → AI Marking
  Review) showing what was read, the proposed mark and why, per question.
  "Accept confident" fills in the confident marks; flagged questions must be
  ticked as checked or changed; finalizing is an explicit, confirmed action
  that records the marks and tells the parent. A "Draft marks" screen asks
  for a draft from confirmed readings or typed answers.
- AI marking Phase 7: feedback reports from finalized marks only. A
  per-student report lists the questions that lost marks, the likely
  misconception where the scheme names one, and a suggested next step
  (Marking Feedback for teachers and leaders, from Reports & Export, and a
  "Marking feedback" button on the Results screens parents and students
  already have). A per-class report
  shows how the class did on each question, which ones it struggled with,
  and who to go over them with. The last copy of each report is kept on the
  device, per account, for use offline.
- OCR readings are kept on the server for the teacher who asked for them,
  so a reading lost on a bad connection is fetched again rather than re-read.
- `docs/DEPLOYMENT.md`, `deploy/production.env.example`, `scripts/check.sh`
  and `scripts/build-web.sh` for deploying the web version first.
- `TRUSTED_PROXIES` for running the API behind a host's proxy.

### Fixed

- Server-side report cards, results exports, ranking and notification grades
  now use the school's configured grading scheme and class/exam weights instead
  of a hard-coded A–F scale and a simple average. A published report card
  records the scheme id/name and weights it was calculated under; a finished
  term is read with the grading it ended under. This removes the disagreement
  between the app's report card and the server's published copy. Tests:
  `backend/internal/httpapi/report_card_grading_test.go`.

- A session the server no longer honours (expired, revoked, signed with another
  secret, or naming a school/user that no longer exists) kept the app
  "signed in": every background pull and screen retried the dead bearer token,
  logging 401 forever while the operator saw stale local data with no way back
  to the sign-in form. A 401 on any request that carried a token now drops the
  token once, signs out, and returns to sign-in with a notice. Credential
  checks (`/auth/*`, `DELETE /api/me`, password changes) are excluded, and a
  client left over from before a re-login cannot end the new session. The
  Schools screen also shares one in-flight read, so a burst of retries cannot
  stack `/api/schools` calls.
- PostgreSQL: the seed wrote `fee_structures.academic_year_id` as `NULL` into a
  `NOT NULL` column, so the demo fee structures were logged and dropped on a
  real database. The empty id is now written as `''`, matching the schema's
  default and the memory store.
- PostgreSQL: migration 017 recreated `users_role_check` without `accountant`,
  so an upgrade over a database that already had a bursar failed to boot. The
  check now lists every role in `domain`, including `contentEditor` and
  `accountant`.
- Accessibility: menu section labels and the menu filter's placeholder
  were below 4.5:1 against the sidebar; both now pass in light and dark.
  Main lists and the dashboard show content-shaped placeholders while
  loading instead of a spinner.
- Dark mode: text and icons coloured with the fixed brand navy were nearly
  invisible on dark backgrounds; they now use the theme-aware brand colour
  (pale navy in dark mode) across 30 screens.
- Dark mode: switching the theme now repaints screens that are already open
  (the home page under Settings kept the light palette, dark text on dark).
- Attendance: once every student in a class is marked for the day, the roll
  opens as taken and read-only instead of a fresh roll. "Edit attendance"
  unlocks it; saving a change asks for a reason and writes it to the audit
  log, and the roll locks again.
- Students and parents could read marking schemes (the answer key).
- On PostgreSQL a submission lost its marking-scheme link, so editing a
  scheme after marking rewrote it in place instead of versioning it.
- A pupil resubmitting a paper wiped the teacher's marks.
- Teachers could capture and mark work for classes other than their own.
- A classroom sharing one IP was locked out after ten sign-ins a minute,
  even correct ones.
- The OCR endpoint refused real-sized photos (over 1 MB).
- The scheme editor saved misconception patterns with their symbols
  stripped ("4/10" as "410"); new and re-saved schemes keep them as typed.

- The timetable, resources, safety-training completions, corrections, study
  targets and scan pages now reach the server (`/api/records/:kind`, migration
  `004_client_records.sql`) and follow each user to their other devices. Scan
  photos upload to `PUT /api/scans/:id/image` (up to 8 MB) and can be viewed
  from Capture on any staff device; a photo taken offline uploads later.
- Message delivery receipts travel to the sender (`POST
  /api/messages/:id/receipt`).
- Administrators can reset a forgotten password from Staff & Teachers or
  Parent linking (`POST /api/users/:id/reset-password`); the account is signed
  out everywhere. Editing an account's password now reaches the server too.
- A pupil un-ticking an assignment is synced (`DELETE
  /api/assignments/:id/complete`).
- Study targets are kept per user instead of per device.

- PostgreSQL store chosen by `POSTGRES_DSN`, with schema in
  `backend/migrations` applied automatically at boot (all statements are
  `IF NOT EXISTS`).
- Stable development signing key: `run-dev.cmd`/`run-dev.ps1` generate a
  `SECRET` once and persist it in `.env`, so bearer tokens survive a backend
  restart instead of being invalidated on every boot.
- `run-dev.ps1 -Check` — parse the environment and report it (secrets redacted)
  without starting the server.
- Pool hardening: `SetMaxOpenConns(10)`, `SetMaxIdleConns(5)`,
  `SetConnMaxLifetime(30m)`, `SetConnMaxIdleTime(5m)`.
- Regression tests: on-device secret hashing, stored API token session
  recovery, gate check-in role gating, message/notification visibility
  scoping, a Postgres data-race guard, and auth-failure outbox handling.
- PostgreSQL integration tests are runnable against a real database by setting
  `TEST_POSTGRES_DSN`; the workflow (and the three ways a failure there
  misleads) is documented in `backend/README.md`.
- `GET /health` reports storage failures next to `"status": "ok"` as
  `storageErrors`, `lastStorageError` and `lastStorageErrorAt`.
- `Postgres.StoreErrors()` records every storage failure. The `Store` contract
  has no error channel — a failed `INSERT` was logged and then reported to the
  caller as success — so failures are now latched where the boot path, `/health`
  and the tests can ask about them.
- `POST /api/payments` — the fees module's missing write endpoint. The
  cashier's device firm-commits a payment to its local store and keeps
  replaying `payment.record` at `/api/payments`, but no such route existed, so
  every one of those pushes landed on `404`; `ApiClient` treats a 4xx as a
  permanent rejection and drops it from the outbox, leaving the collected cash
  on one device and in no record the school owns. The handler validates
  `invoiceId` and `amount`, then writes through an idempotent `SavePayment` —
  the client chooses the id and the insert is `ON CONFLICT (id) DO NOTHING`, so
  a retried push is answered `201` without the money being recorded twice —
  behind `IsSchoolStaff()`, the same five roles the client's fees screens gate
  the "Record payment" affordance on. Tests cover replay, validation, role
  gating and a failed write.
- The migration runner embeds every `backend/migrations/*.sql` in filename
  order instead of one hard-coded file, so a numbered migration is applied at
  boot rather than silently ignored.
- The fees module gained a read side: an `invoices` table behind
  `GET /api/invoices`, `GET /api/invoices/:id` and `POST /api/invoices`, plus
  `GET /api/payments?studentId=&invoiceId=` and a `student_id` column on
  payments. Fees were previously readable only on the device that raised them,
  so a bursar on a second device, a parent portal or any report could not ask
  what was billed or what had been paid. Invoice `amountPaid` and `status` are
  deliberately **not stored**: they are derived on every read by summing the
  payments table and resolving the client's own rule (paid / overdue / partial
  / due), because a copy written when the bill was raised would be right only
  until the next payment — which may arrive from another device. `student_id`
  is nullable and carries no FK on purpose: a payment must never be rejected
  over its index, as `ApiClient` drops a 4xx from the outbox and the money
  would go with it. Reads apply one rule — staff see every student, a parent
  their own children, a student themselves — and a student outside the
  caller's scope yields an empty list rather than an error naming them. The
  seed now raises the same one-invoice-per-term bill the app's `_buildSeed`
  does, so both sides describe the same fees.
- The Flutter client builds and runs in a browser (`flutter build web`).
  Generated files — fee PDFs, report cards, report exports, QR badges — go
  through one `saveAndShareFile()` helper: the share sheet on devices, a
  download on web, where there is no temp directory. On web the API endpoint
  comes only from `--dart-define=SOLVANTA_API` (`Platform.environment` throws in
  the browser), the lock screen skips `local_auth` (no web implementation) and
  goes to the PIN, and scan capture previews the photo from memory because
  `Image.file` cannot load image_picker's blob URL. The web client's origin must
  be listed in `ALLOWED_ORIGINS`; `backend/.env.example` shows the value.
  Known gap: a scan page captured on web stores only that blob URL as its
  `imagePath`, which dies with the tab — web scans need the bytes persisted or
  uploaded before the page can be processed later.

- **Every module syncs with the backend.** With `--dart-define=SOLVANTA_API`
  set, only sign-in and gate events used to reach the server, so attendance,
  marks, announcements, messages and fees entered on one device never showed
  on another. `ServerSync` now pulls each collection into the offline store
  (at sign-in, startup, resume, reconnect and every two minutes, never over
  unsent outbox writes) and every repository mirrors its writes, queued while
  offline. New API routes support it: `GET /api/attendance`,
  `/api/submissions`, `/api/notifications`; `PATCH /api/users/:id`;
  `PUT`/`DELETE /api/school/classes/:id`; `PUT /api/assessments/:id`;
  `DELETE /api/announcements/:id` and `/api/assignments/:id`.
  `test/server_sync_live_test.dart` checks four cross-device flows live.
- Responsive layouts for tablet and desktop widths (students, assessments,
  analytics, login, dashboard), and `test/screen_smoke_test.dart`, which opens
  every role's dashboard and modules at six widths and fails on any layout
  error.
- A support-staff demo account (`staff@school.gh` / `staff123`) and three
  seeded announcements, on both the app and the API.

### Performance

Every query against the remote pooler costs a round trip (~150 ms), so the
store's per-row loops dominated request latency. They now cost one round trip
per *collection*:

- `Assessments()` loaded each assessment's questions with its own query, making
  `GET /api/assessments` cost 1+N round trips and scale with the size of the
  school; `Assignments()` did the same for completion lists. Both are now a
  single query grouped by parent id.
- Multi-row writes are single statements built from a JSON array: user↔student
  links, assignment completions, student contacts (guardians, emergency
  contacts, authorized pickups), and both attendance writers. Seeding a term's
  attendance previously cost one round trip per student/day.
- `StudentByID` resolved one student's contacts by reading the **entire**
  contact table, so every gate check-in shipped every other student's
  guardians back across the pool. It now filters by student.

### Fixed

- A student-scoped notification read by one parent no longer shows as read
  for the child's other guardians.

- **A failed write was reported to the client as success.** `Store` methods
  returned nothing, so every handler discarded the outcome: when the connection
  to Supabase dropped mid-request the API logged the error, answered `200`/`201`
  and the row simply never existed — a gate arrival, a student's contacts, an
  announcement or a marked paper that the app then displayed as saved. The 21
  payload-writing methods now return `error`, and every call site maps a failure
  to `500` with a generic message, so a client can retry instead of moving on;
  the SQL stays in the log and on `/health`, never in the response.
  `AddAudit` and `AddNotification` deliberately stay best-effort: they are
  incurred *after* the primary write, so failing the parent there would make
  clients replay requests that already succeeded and duplicate the announcement
  or message. `store.SaveStudent` contacts ride the same transaction as the
  student row, so a failing contact kind rolls the whole save back rather than
  committing a student whose guardians were dropped. Covered by tests that
  inject a failing store and assert `500` (and no SQL leak) instead of `201`.
- **A gate arrival could appear twice.** The gate device records locally and
  pushes afterwards, but `POST /api/gate/events` discarded the client's `id`
  (the request struct had no such field) and minted a new one each time. A
  replayed push therefore stored a *second* record for one arrival, and
  `SafetyRepository` merges the local and server trails **by id** — so the
  safety log, and the pickup screen, showed the same arrival twice. The server
  now honours a client-supplied id, which also makes the POST idempotent via
  the existing `ON CONFLICT (id) DO NOTHING`. The in-memory store now mirrors
  that behaviour instead of appending unconditionally, so development matches
  production.
- **The seed drifted apart from the client and grew a little every day.**
  Gate events were keyed `GATE-<yesterday>-NNN` and the attendance window ended
  "yesterday", both taken from `time.Now()`. That is idempotent within a single
  calendar day — and no further: each boot on a new date wrote rows under brand
  new ids that collided with nothing, so the tables accumulated and the dataset
  slid forward while the client's copy stayed frozen where `LocalStore` first
  wrote it. "Local seed == remote store" could not hold for more than a day.
  The seed is now anchored to a fixed `seedRefDate`, so every boot emits
  byte-identical rows.
- `SaveDay` deleted the class/date bucket and then inserted replacement records
  one at a time; if an insert failed the error was only logged and the delete
  committed, leaving the day partly rewritten. It now aborts the transaction.
- **`SaveSubmission` silently dropped rows.** `toJSON` returns SQL NULL for an
  empty map while `submissions.answers` and `teacher_marks` are `NOT NULL`, so
  the seed's `SUB-M1-STU002` failed with SQLSTATE 23502 and was never written.
  The upsert now `COALESCE`s both columns to `{}`.
- **Expired sessions lost writes.** Only transport failures were queued in the
  offline outbox, so a 401/403 on a mutation was swallowed by callers: nothing
  queued, nothing retried, nothing surfaced, and the UI reported success.
  Mutations rejected with 401/403 are now enqueued on send and kept on replay
  (the real reason lands in `lastError`); `/auth/*` payloads are still never
  queued, and permanent 4xx rejections are still dropped so the outbox cannot
  be poisoned.
- A data race in the in-memory store: `deleteByID`/`removeMatch` filtered the
  store's own backing array in place while readers held an alias.
- Check-in role gating: the gate check-in no longer falls back to a permissive
  default role when the user object is incomplete, and scan mode is only
  offered to school staff.
- Global search and message repositories scope results to the signed-in user.
- PIN/passwords and other secrets are hashed at rest instead of stored in
  clear.
- **`TestTamperedAndExpiredTokens` failed about one run in six.** It "tampered"
  with the *last* character of the token, but when that character happened to
  be `w` the replacement `x` decoded to a byte-identical signature, so the
  request succeeded and the security assertion quietly passed for the wrong
  reason (measured: 6 failures in 100 runs; the trailing character is `w` in
  exactly 1 of 16 tokens). It now overwrites a middle signature character,
  separately proves a non-canonical twin is rejected, and checks the untouched
  token still works — so a broken login can no longer masquerade as a pass.

- Responsive screens crashed at most widths (every laptop browser and phones
  in landscape): `ResponsiveBuilder` threw for device classes it had no
  builder for, and the desktop class was unreachable. The dashboard module
  grid also never rendered (unbounded height inside a list).
- Phone overflows: long subject names in dropdowns, the ID-card footer and
  report-card subject rows.
- A parent with children in two classes only saw the first child's class
  work; parents now get notices for new absences, late arrivals and
  completed assignments from the server.
- Deleting a class is refused while it still has students.
- Self sign-up is hidden against a backend, where it created an account that
  could never sync.

### Security

- New staff accounts no longer get a hidden `pass1234` default password;
  the form requires one that meets the API's password policy.
- **Bearer tokens are no longer malleable.** `parseToken` decoded the signature
  with Go's raw base64url decoder, which ignores the trailing bits a 32-byte
  HMAC does not use: the final character of a signature could be any of four
  characters (`w`, `x`, `y`, `z`) and still decode to the same MAC. One session
  could therefore authenticate under many different bearer strings. Both token
  segments are now re-encoded and compared against the original text, so a
  token is canonical — exactly one string per session. Not exploitable on its
  own (the decoded MAC is unchanged and revocation is keyed by `jti`), but
  anything that compares tokens as text would have seen strings never issued.
- Added `LICENSE` (MIT), `SECURITY.md`, and Dependabot configuration for the
  `pub`, `gomod`, `github-actions` and `docker` ecosystems.
- iOS `Info.plist` now declares `NSCameraUsageDescription`,
  `NSPhotoLibraryUsageDescription` and `NSFaceIDUsageDescription` — without
  them iOS terminates the app when the QR scanner, image picker or biometric
  lock is opened.

## [0.1.0] - 2026-01-01

Baseline: offline-first Flutter client, Go/Gin API with an in-memory store
seeded to match the client, RBAC across five roles, assessment and marking
flows, gate safety, messaging, reports/PDF, fees, offline sync queue and
app lock.
