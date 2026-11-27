# SOLVANTA Backend

Production-oriented Go API for the SOLVANTA education platform, built to match
the **current state of the Flutter client** — same camelCase JSON contracts,
same enum string keys, same marking & analytics math. Feature mapping to the
project documentation is noted against each route/section (doc §…).

## Stack (per doc §52–54)

- **API:** Go + Gin
- **Storage:** PostgreSQL (schema applied automatically from every
  `migrations/*.sql`, concatenated in filename order); an in-memory store is used
  for development and
  kept in parity with the app seed. `POSTGRES_DSN` switches between them with
  the same `Store` interface as the seam.
- **Auth:** HMAC-signed bearer tokens (`base64url(claims).base64url(hmac)` with
  `sub/exp/iat/jti` claims), role + tenant middleware with token-revocation
  blacklist. Passwords are **bcrypt-hashed** (seeded at low cost for demo speed;
  runtime hashing uses the default cost); no plaintext passwords anywhere.
- **AI / OCR:** `POST /api/questions/ai/...` runs a real OCR provider behind an
  `ocr.Provider` interface — Mathpix for math-notation content, Google Cloud
  Vision `DOCUMENT_TEXT_DETECTION` for plain handwriting — and derives drafts
  from what it actually reads. Neither key is required: see
  [OCR providers](#ocr-providers).
- **Marking:** mirrors the app's `computeEarned`, `gradeLetter`, blueprint pick,
  gap analytics, weak-topic analysis (§17–18, §26–32)

## Run

Requires Go ≥ 1.22. From this directory:

```sh
# development (in-memory store, seeded with demo data)
go run ./cmd/server

# customise
PORT=8080 SECRET=my-secret go run ./cmd/server

# tests — the PostgreSQL integration tests SKIP unless TEST_POSTGRES_DSN is set
go test ./...
go vet ./...
```

### OCR providers

The engine for each route is chosen once at startup, from the environment:

| Variable | Enables | When unset |
| --- | --- | --- |
| `MATHPIX_APP_ID` **and** `MATHPIX_APP_KEY` | Mathpix for **math-notation** content (Mathematics by default) | that route serves the mock |
| `GOOGLE_VISION_API_KEY` | Google Cloud Vision `DOCUMENT_TEXT_DETECTION` for plain handwriting (every other subject by default) | that route serves the mock |
| `PADDLE_OCR_URL` (optional `PADDLE_OCR_API_KEY`) | An explicit PaddleOCR-compatible endpoint, selected per page with `ocrProvider="paddle"` | the override falls back to the mock |

Both Mathpix fields are needed together. One alone leaves the route on the
mock rather than half-configured: a key that fails on the first student's page
is worse than one that is honestly absent.

```sh
MATHPIX_APP_ID=… MATHPIX_APP_KEY=… GOOGLE_VISION_API_KEY=… go run ./cmd/server
```

The active choice is printed once at boot, and says why:

```
OCR routes — math-notation: mock (MATHPIX_APP_ID/MATHPIX_APP_KEY unset) · plain-text: mock (GOOGLE_VISION_API_KEY unset)
```

**No keys are needed.** The server boots, answers every request, and passes
the full test suite with none set — the mock returns deterministic text and
never opens a socket. It is the default, not a placeholder that breaks later.
Nothing in the app blocks or waits on credentials.

Routing is **subject-level** (Mathematics → Mathpix, everything else →
Vision) with a **question-level override** per request via `ocrProvider` in
the generate body; an unrecognised override value is ignored rather than
honoured, so a typo can never route a student's page to an unintended engine.

**Key handling.** Read from the environment only. Never committed, never
logged, never echoed in a response body, never asked for in chat. The Vision
key is sent in the `X-Goog-Api-Key` header rather than the usual `?key=`
query parameter — Google accepts both, and a key in a query string ends up in
error strings, proxy access logs and panic traces. There is no `.env` file to
put these in: set them in the process environment when the keys are purchased.

Google **service-account** authentication (`GOOGLE_APPLICATION_CREDENTIALS`)
is *not* implemented — that is an OAuth2 token exchange rather than a key on a
header, and faking it would be worse than leaving it out. API-key auth only.

**Cost logging.** Every recogniser call — keyed or mocked — writes one line:

```
ocr: cost page=… provider=mathpix lines=17 rate=high duration_ms=842
```

`rate` is `high` when the page is above Mathpix's ~12-line threshold, which
bills at a higher per-page rate; that case adds a second, separately greppable
line naming the threshold. This runs from day one because the failure it
prevents is a term's worth of quietly over-billed pages noticed only when the
invoice arrives. The line carries a page id and nothing about the student —
a name in an application log is a name in a place nobody thought about — and
one test asserts that a request containing student data leaves no trace in it.

**OCR jobs collection.** Readings and the teacher's confirmation of them are
mirrored to `PUT /api/records/ocr_jobs/:id`, an **owner-scoped** collection:
the owner is stamped server-side from the session (a `ownerId` field in the
body is stored but decides nothing), reads return only your own rows, and a
second teacher cannot overwrite one you confirmed. No migration — it reuses
the generic records store.

### AI evaluation providers

Provider-backed answer evaluation is optional and disabled unless a Gemini key
is present. **No key means no AI marking** — the deterministic matching engine
still works, and the API refuses an AI draft with a clear 503 rather than
fabricating marks.

| Variable | Purpose | Default |
| --- | --- | --- |
| `GEMINI_API_KEY` | Enables AI evaluation. Server-side only. | empty (AI off) |
| `AI_MODEL_COMPLEX` | Essays, structured answers, maths with working, escalated answers. | `gemini-3.8-flash` |
| `AI_MODEL_ECONOMY` | Short, objective and straightforward answers. | `gemini-3.1-flash-lite` |
| `AI_MODEL_FALLBACK` | Used **only** when the selected model is unavailable, and only because it was explicitly configured. | empty |
| `AI_ROUTING_MODE` | `auto`, `economy` or `complex`. | `auto` |
| `AI_MIN_CONFIDENCE` | Below this, an economy result is escalated to the complex model and a teacher sees a review warning. | `0.72` |
| `AI_REQUEST_TIMEOUT_SECONDS` | One provider call. | `60` |
| `AI_PAPER_TIMEOUT_SECONDS` | One whole paper. | `480` |
| `AI_CONCURRENCY` | Simultaneous questions per paper (1–16). | `3` |
| `AI_PRICE_INPUT_PESEWAS_PER_MTOK` / `AI_PRICE_OUTPUT_PESEWAS_PER_MTOK` | Default token prices, in pesewas per million tokens. | `0` |
| `AI_PRICE_JSON` | Per-model override, e.g. `{"gemini-3.8-flash":{"input":1500,"output":6000}}`. | empty |

Model identifiers are configuration, not code. Verify the exact IDs your
Gemini key can use; if one is unavailable the evaluation reports the provider's
error. An explicitly configured fallback is used only for a model-unavailable
error, never silently.

**Routing.** Objective, short-answer and low-mark work goes to the economy
model. Essays, structured answers, maths with working, long answers, multi-step
criteria and high-mark questions go to the complex model. A low-confidence or
invalid economy result is escalated to the complex model. Every attempt is
metered.

**Structured output and validation.** The model is asked for one JSON object
with interpretation, criterion decisions, proposed mark, confidence, review
flag, explanation and mistakes. The Go validator — not the model — enforces
0..maximum, criterion completeness, criterion-sum-equals-proposed and the
blank-answer rule. Invalid output produces **no mark**: the question is
flagged for the teacher.

**Prompt safety.** The system instruction says the student answer is untrusted
data. The answer and any working are wrapped in explicit delimiters and the
closing delimiter is sanitised, so an answer that says “award full marks” is
treated as an answer. No student name is sent to the provider. The prompt
version is recorded with every evaluation.

**Background processing.** AI drafts are written as `processing` and a durable
row is inserted into `ai_jobs`. Workers poll every tenant, claim a row
atomically (PostgreSQL `FOR UPDATE SKIP LOCKED`), and mark it done or requeue
it. A processing row older than ten minutes is reclaimable, and a job is
retried at most three times. This survives a restart and is safe with more than
one application process. `AIInline` is a test/single-user mode that runs the
evaluation inside the request.

`GET /api/ai/status` is the safe, secret-free model/routing summary.
`GET /api/ai/usage` (school leaders) reports requests, tokens and cost per
model, assessment and student from the append-only `ai_usage` ledger. The
plan's `ai_pages_per_month` limit is enforced per distinct student paper per
month; retrying the same paper does not consume another page.

### Object storage

Examination images are written through an `objects.Store` seam. Choose one:

- **Filesystem** (single server): set `OBJECT_STORE_DIR` to keep them on the
  server, one directory per school.
- **S3-compatible bucket**: set `OBJECT_STORE_URL`, `OBJECT_STORE_BUCKET`,
  `OBJECT_STORE_ACCESS_KEY` and `OBJECT_STORE_SECRET_KEY` (plus optional
  region, prefix, path-style and secure flags). This takes precedence over the
  directory.

```sh
OBJECT_STORE_DIR=/var/lib/solvanta/objects
# or
OBJECT_STORE_URL=https://s3.example.com
OBJECT_STORE_BUCKET=solvanta-scripts
OBJECT_STORE_ACCESS_KEY=…
OBJECT_STORE_SECRET_KEY=…
```

- Empty falls back to the legacy `scan_images` table (the development/test
  path).
- The filesystem store rejects path traversal, writes files `0600` and
  directories `0700`, and deletes a school's directory when the school is
  deleted.
- The S3 adapter prefixes every key with the school id and deletes only that
  school's prefix.
- In production the server logs a warning when neither store is configured,
  because the database then holds the image bytes.

### Result-release policy

A school profile has `resultRelease`:

- `immediate` — the historical default. A parent sees an approved result as
  soon as it is recorded.
- `published` — parent analytics, the live report card and marking feedback
  stay hidden until a report card has been published for the student's term.
  Finalizing under this policy records the marks but the parent notification
  says the result will appear with the report card, not the score.

The API enforces the policy; the School admin screen exposes it.



Both vendors' current retention and model-training terms were checked before
any real key exists, deliberately: these are photographs of identifiable
schoolchildren, so this has to be settled first rather than discovered later.

### Data privacy — read before enabling real keys

**Mathpix — retention is opt-**in** by default, and we opt out.**

- Mathpix's `improve_mathpix` defaults to **`true`**. In that state they
  document retaining the submitted image for up to **90 days**, caching the
  OCR result for up to 30, making the request queryable through
  `/v3/ocr-results`, and routing processed images into an internal quality
  assurance database (with personally-identifying images dropped within 24h).
  That is exactly the behaviour this pipeline must not have.
- Every request we send carries `metadata: {"improve_mathpix": false}`
  (`ocr.ImproveMathpix`). Mathpix documents that in this state the image is
  **not written to disk**, the result is **not cached**, and the request is
  **not queryable** — only billing/audit metadata (timestamps, status, page
  counts, error codes) is retained.
- Mathpix also exposes retention as a **per-key** setting. When the key is
  purchased, confirm the key-level setting is off as well — a key configured
  to retain would contradict what each request asks for.
- ⚠️ **Flagged, not resolved:** Mathpix's own pages disagree on the retention
  window — the Data Retention page says QA images are removed after **90
  days**, the Snip privacy page says **60 days**. Noted rather than
  papered over; if a fixed number matters to the school's policy, confirm it
  with Mathpix directly before enabling a key.
- Source: `docs.mathpix.com` → *Data Retention*, *Privacy*.

**Google Cloud Vision — no training on submitted content.**

- Google states it does not use submitted content for any purpose other than
  providing the Vision API, does **not** use it to train or improve the
  Cloud Vision models, does not claim ownership, and does not share it
  publicly or with third parties. It complies with the Cloud Data Processing
  Addendum.
- Online annotation (`BatchAnnotateImages`, which is what this pipeline uses)
  processes the image **in memory and does not persist it to disk**. Only
  transient metadata (time, size, status) is logged. Retention concerns here
  apply to the async batch APIs, which we do not call.
- Processing region defaults to **global** and is constrained at the Google
  Cloud project level, not by this code. If the school has a data-residency
  requirement, set it deliberately when the project is created.
- Source: Cloud Vision API → *Data Usage FAQ*.

**Verdict:** as configured, neither vendor retains or trains on student
images. For Google that is their standing default; for Mathpix it holds *only*
because we explicitly opt out of a default that would otherwise do exactly
that. Because the opt-out is load-bearing, it is asserted directly by
`TestMathpixDisablesImprovementOptOut`, which fails if the flag is flipped,
removed, or left absent — a refactor cannot silently re-enable retention on
student pages.

### PostgreSQL integration tests

`internal/store/postgres_test.go` needs a **disposable** database: each test
truncates every table in `public` before it runs. Give it its own database, never
the one the server is serving from:

```sh
# 1. create an empty database (once)
psql "$POSTGRES_DSN" -c 'CREATE DATABASE solvanta_test'

# 2. point the suite at it and run
TEST_POSTGRES_DSN='postgres://…@aws-0-eu-west-2.pooler.supabase.com:5432/solvanta_test?sslmode=require' \
  go test ./internal/store/ -count=1 -timeout 30m
```

Both DSNs belong in `.env`, which `run-dev.*` exports to the server process:

```dotenv
POSTGRES_DSN=postgres://…/postgres?sslmode=require
TEST_POSTGRES_DSN=postgres://…/solvanta_test?sslmode=require
```

Unset `TEST_POSTGRES_DSN` and the suite skips — that is why `go test ./...`
stays green on a machine with no database.

Three properties worth knowing before reading a failure:

- **The tests are slow by design.** Each query is a round trip to a remote
  pooler (~150 ms), so a full run takes minutes. `NewPostgres` runs the
  migrations and the test's own setup, not just the assertions. Because of
  that, always pass an explicit budget — `go test` kills a package after the
  default `-timeout 10m`, and a degraded connection has been seen to push the
  store suite to 14 minutes:

  ```sh
  go test ./... -count=1 -timeout 30m
  ```

  The kill is reported as `*** Test killed: ran too long (11m0s)` with **no
  failing assertion**, which reads like a hang rather than an outage.
- **A failure can be an outage, not a bug.** Payload writes return an `error`
  now, but the connection itself can still drop minutes into a run. The suite
  records storage failures and reports them alongside the assertion
  (`N storage operation(s) failed and were only logged`), which tells a bad
  network from a bad change.
- **It is not safe to run twice concurrently** — the tests share one database.

### Windows

PowerShell's default execution policy refuses to load `.ps1` files, so go
through the `.cmd` wrapper:

```bat
run-dev.cmd -Check    &rem read .env, report what it parsed, do not start
run-dev.cmd           &rem run on :8080
```

`run-dev.ps1` loads the dotenv file `.env` (an optional PowerShell override,
`.env.ps1`, is applied on top). Copy `.env.example` → `.env` first.

### Supabase

Paste the **Session pooler** connection string from
*Dashboard → Project Settings → Database* into `.env`:

```dotenv
POSTGRES_DSN=postgres://postgres.<REF>:<PASSWORD>@aws-0-<REGION>.pooler.supabase.com:5432/postgres?sslmode=require
TEST_POSTGRES_DSN=postgres://postgres.<REF>:<PASSWORD>@aws-0-<REGION>.pooler.supabase.com:5432/solvanta_test?sslmode=require
```

* Host **`aws-0-<REGION>.pooler.supabase.com`**, not `db.<REF>.supabase.co`.
  The direct hostname resolves to AAAA only on some resolvers, and on a machine
  with no global IPv6 address `getaddrinfo` fails it outright with "no such
  host" — which looks like a DNS outage but is really an address-family one.
* Port **5432** selects the pooler's **Session** mode, **6543** its
  **Transaction** mode. Use Session: pgx prepares statements by default, and
  Transaction mode cannot keep a prepared statement alive across calls, so the
  first query fails with a "prepared statement" error. Session mode also
  permits `CREATE DATABASE`, which the test database needs.
* `sslmode=require` is mandatory; the pooler refuses `sslmode=disable`.
* The schema in `migrations/` is applied automatically at boot and every
  statement is `IF NOT EXISTS`, so pointing at an existing database is safe.
* The round trip to the pooler (~150 ms) dominates latency, so the store
  batches what it can: questions and completion lists load one query per
  *collection* rather than one per row, and multi-row writes (student contacts,
  user↔student links, attendance) go in as a single statement. Adding a
  per-row query inside a request handler is the easy way to add seconds.
* `SEED` stays off in production unless explicitly set, so seeding cannot
  silently grow a super-admin on a real database.

### Production

```sh
export POSTGRES_DSN="postgres://…?sslmode=require"   # see above
ENV=production SECRET=$(openssl rand -hex 32) PORT=8080 go run ./cmd/server

# skip the demo dataset on an existing production database
POSTGRES_DSN="$POSTGRES_DSN" SEED=false go run ./cmd/server
```

Environment variables:

| Var               | Default | Purpose                                              |
|-------------------|---------|------------------------------------------------------|
| `ADDR`            | `127.0.0.1:8080` | Listen address (overrides `PORT`). Loopback by default; set `:8080` in a container or behind a proxy |
| `PORT`            | `8080`  | Listen port                                          |
| `SECRET`          | random  | Token-signing key. **Required (32+ chars)** when `ENV=production`|
| `ALLOWED_ORIGINS` | (none)  | Comma-separated CORS allow-list (e.g. web dashboard) |
| `TRUSTED_PROXIES` | (none)  | Comma-separated IPs/CIDRs of your reverse proxy, so the login throttle sees each visitor's real IP. Leave empty when clients connect directly |
| `ENV`             | dev     | Set `production` to enforce `SECRET`, HSTS and quiet logging |
| `POSTGRES_DSN`    | (none)  | Enable PostgreSQL storage; schema is applied at boot |
| `SEED`            | on in dev, off in production | Seed the demo dataset on boot (`false` to skip; never `true` in production) |
| `METRICS_TOKEN`   | (none)  | Require `Authorization: Bearer <token>` on `GET /metrics`. Empty leaves metrics open (dev / firewalled scrape port) |
| `SMTP_HOST` / `SMTP_PORT` / `SMTP_USER` / `SMTP_PASS` / `EMAIL_FROM` | (none) | Transactional email (password resets). Unset = log-only provider: nothing is sent, so `/auth/password/forgot` **refuses** (503, same answer for every address) unless `ENV=development` (or `dev`) is set explicitly — then the code is logged instead. Missing SMTP is never by itself treated as "this is a dev box", so an unconfigured deployment fails loudly rather than writing reset codes to its logs |
| `FCM_SERVER_KEY`  | (none)  | Firebase Cloud Messaging key for remote push. Unset = log-only (in-app notifications still work; nothing is pushed) |

> Storage uses the `Store` interface as its seam: `store.New()` is the in-memory
> in-process store (default), `store.NewPostgres(dsn, seed)` talks to PostgreSQL
> and applies the embedded `migrations/*.sql` in filename order. Both return
> exactly the
> same camelCase domain objects, so no HTTP-layer code changes when switching.
> The boot-time seed is idempotent (upserts + `ON CONFLICT DO NOTHING`), safe to
> re-run against an already-seeded database. Its dates are anchored to a fixed
> `seedRefDate` rather than `time.Now()`: relative dates made it idempotent only
> within one calendar day, so each boot on a new date inserted a fresh set of
> gate events and a shifted attendance window that never collided with the
> previous day's — the tables grew daily and drifted away from the client's
> seed, which `LocalStore` computes once at first launch and then freezes.
>
> `GET /metrics` exposes Prometheus metrics (request counts by status, total
> request duration, uptime). It is open by default; set `METRICS_TOKEN` to
> require a bearer token when the scrape endpoint is reachable from outside.
>
> `GET /health` reports storage trouble alongside `"status": "ok"`. It stays `ok`
> deliberately: the client reads that field to decide whether the server is
> *reachable*, and reporting storage errors as "down" would push the app into
> offline-only mode exactly when it should be syncing. When the Postgres store
> has recorded a failure the body also carries `storageErrors`,
> `lastStorageError` and `lastStorageErrorAt`. A failure during the boot-time
> seed aborts startup instead of serving an empty application.

## Demo logins

| Role        | Email                  | Password    |
|-------------|------------------------|-------------|
| Super admin | super@solvanta.app     | super123    |
| Admin       | admin@solvanta.app     | admin123    |
| Headteacher | head@school.gh         | head123     |
| Teacher     | efua.mensah@school.gh  | teacher123  |
| Parent      | ama.owusu@school.gh    | parent123   |
| Student     | kojo.owusu@school.gh   | student123  |

Every student also has a linked parent account — `USR-PRN-002` (akua.boaduwaa@school.gh)
through `USR-PRN-008` (ama.amponsah@school.gh), all `parent123` — so gate
arrival/departure/pickup notices resolve for the whole school.

## Authentication

```sh
TOKEN=$(curl -s -X POST localhost:8080/auth/login -H 'Content-Type: application/json' \
  -d '{"email":"efua.mensah@school.gh","password":"teacher123"}' \
  | python3 -c 'import sys,json;print(json.load(sys.stdin)["token"])')

curl -H "Authorization: Bearer $TOKEN" localhost:8080/api/school
```

## Security

- **Passwords:** bcrypt at `DefaultCost`; seeded demo users use `MinCost` only
  to keep seeding fast (still verified with `bcrypt.CompareHashAndPassword`).
  `/auth/login`, `POST /api/users`, and `PATCH /api/users/:id/password` never
  accept or expose plaintext. Unknown emails burn a dummy bcrypt compare so
  login timing does not reveal which accounts exist.
- **Tokens:** signed `sub/exp/iat/jti/ver` → `base64url.hmac-sha256`
  (compact, no JWT dependency). `ver` is the user's `token_version`; a
  password change/reset, an admin reset or a staff ban increments it, so every
  older token is refused on every process and after a restart. `POST
  /auth/logout` also blacklists the current `jti` for its lifetime. The
  production `SECRET` must be at least 32 characters; the client stores the
  bearer token in the platform keystore/keychain, with a prefs migration only
  for older installs.
- **Rate limiting:** 10 login attempts/min/IP (brute-force), 300 API
  calls/min/user.
- **Input limits:** request bodies capped at 1 MiB (413 beyond); email, role and
  password policy (8+ chars, lower+upper+digit) validated on input.
- **Headers:** `nosniff`, frame `DENY`, no-referrer, restrictive CSP,
  permissions policy, HSTS in production, and `no-store` on every `/auth/*`
  and `/api/*` response (an image handler may deliberately override it with a
  private cache directive).
- **CORS:** `ALLOWED_ORIGINS` allow-list only; disallowed origins never receive
  CORS headers and preflight is only honoured for allowed origins. Production
  refuses any non-HTTPS origin at boot.
- **Uploads:** scan and assignment-page images are capped at 8 MiB, sniffed
  and limited to JPEG/PNG/WebP/GIF/HEIC. SVG/HTML is refused, so a script file
  cannot be stored and served back as an image from the school's origin.
- **Outbound URLs:** production webhooks and web-push endpoints must be public
  HTTPS. A dial-time resolver blocks loopback, private, link-local, multicast
  and unspecified addresses, including DNS-rebinding attempts and redirects.
- **Spreadsheet exports:** CSV cells beginning with `= + - @` are prefixed with
  `'`, covering canteen, inventory, retail, compliance and teacher-report
  exports as well as the client score templates.
- **Public health:** `/health` reports the storage-error count in production,
  but not the raw driver message.
- **Authorization:** role middleware (`requireRole`) gates privileged actions.
  Every school *management* gate lists `RoleSuperAdmin` explicitly (the
  platform operator may act anywhere, mirroring `schoolScope`), while purely
  student-self gates (assignment completion, assessment submission) stay
  student-only so an operator can never pollute a learner's records. Per-record
  scoping lets staff read any record, students only their own (self-only
  `check-in`), and parents only their own children. `listUsers` hides
  super-admin rows from non-super-admins. Exam-type assessments
  (Mid-Term / End-of-Term / Mock / Diagnostic / Remedial) may only be *created*
  by school leaders (`superAdmin`/`schoolAdmin`/`headteacher`) — teachers keep
  creating quizzes, class tests, exercises, homework and vacation work
  (enforced inside `createAssessment`, pinned in `rbac_test.go`).
- Dependency scan: `go run golang.org/x/vuln/cmd/govulncheck@latest ./...`
  reports no vulnerabilities called by this code (4 exist in required modules,
  none reachable).
- Tests: `internal/security` (primitives) and `internal/httpapi/security_test.go`
  (login rate-limit → 429, tampered/expired/revoked tokens → 401, password
  non-leak, oversized body → 413, CORS, scoping → 403, user-validation).
  `internal/httpapi/rbac_test.go` pins the full role × endpoint matrix (who may
  create/promote/edit students, questions, assessments, announcements, mark
  notifications, submit for others, and student-list scoping counts); the
  client mirrors this contract in `test/rbac_access_test.dart`.

## Route map

### Auth
`POST /auth/login` · `POST /auth/logout` · `GET /auth/me`

### School & SIS (doc §8–10)
`GET/PUT /api/school` · `GET/PUT /api/school/term` · `GET /api/school/classes`
`GET/POST /api/students` (role-scoped) · `GET /api/students/:id`
`PATCH /api/students/:id` · `POST /api/students/:id/promote|graduate`
`POST /api/students/:id/pickup/authorize|revoke`
`GET/POST /api/users` · `PATCH /api/users/:id/password`
`GET /api/subjects`

### Attendance & safety (doc §12–13)
`GET /api/attendance/class/:classId/date/:date` ·
`PUT /api/attendance/class/:classId/date/:date`
`GET /api/attendance/students/:studentId/history|summary` ·
`POST /api/attendance/check-in` · `POST /api/attendance/correction`
`GET/POST /api/gate/events` · `GET /api/gate/students/:studentId`

### Question bank & AI generation (doc §17, §43)
`GET/POST /api/questions` · `PATCH/DELETE /api/questions/:id`
`GET /api/questions/ai/requests` · `POST /api/questions/ai/requests`
`POST /api/questions/ai/requests/:id/generate|publish|reject`
(`generate` takes an optional body: `{"imageBase64":"…","contentType":"image/png","ocrProvider":"mathpix"}`;
only the teacher who made the request may run it, and only once)
`GET /api/questions/ai/requests/:id/ocr` — the reading `generate` saved, for
its requester only, so a reading whose response was lost can be recovered

### Assessments & marking (doc §16, §18, §26, §54)
`GET/POST /api/assessments` · `GET /api/assessments/:id`
`POST /api/assessments/:id/blueprint` · `POST /api/assessments/:id/submit`
`POST /api/assessments/:id/verdicts` · `GET /api/assessments/:id/results`

Marking schemes: `POST/GET /api/assessments/:id/marking-scheme` ·
`POST/GET /api/assignments/:id/marking-scheme` · `GET /api/marking-schemes` ·
`GET/PUT/DELETE /api/marking-schemes/:id`. A scheme is the answer key: only
school leaders (any class) and a class's teacher can read or write it, and
exam types are leaders-only. Editing the marks of a scheme that papers have
been submitted or drafted against creates a new version.

Draft marks (Phase 5, `internal/matching`): `POST /api/marking-drafts` with
`{"schemeId","submissionId","studentId"}` plus either `"ocrJobIds"` (the
caller's own OCR readings, which must be teacher-confirmed) or `"answers"`
(`[{"questionNumber":1,"text":"1/2","working":[]}]`, typed by the teacher) ·
`GET /api/marking-drafts?submissionId=` (one paper) or `?status=draft|finalized`
(the review queue) · `GET /api/marking-drafts/:id`. `submissionId` may be
omitted for an assessment (the server finds the student's paper).

Finalizing (Phase 6): `POST /api/marking-drafts/:id/finalize` with
`{"marks":[{"schemeQuestionId","marks","note"}]}` — an explicit mark for
every question, or nothing happens. The draft keeps the proposal
(`draftMarks`) beside the decision (`finalMarks`, `teacherNote`, migration
`007_draft_finalization.sql`). For an assessment the paper's teacher marks and
score are set to exactly what was finalized (scheme question n must be the
assessment's question n, with the same marks, or it is refused); a teacher
mark on a multiple-choice question now wins over the auto-mark. The parent is
notified.
Teachers for their own class, leaders for any; students, parents and staff
get 403. A draft is never a mark (`"final": false`); the recorded marks
change only when a teacher finalizes one (Phase 6). Matching runs exact →
normalized → same number → flagged (other form, unit, rounding) →
misconception → not in the scheme, and every question carries its reasons.

### Analytics & interventions (doc §27–32)
`GET /api/analytics/students/:studentId/results|weak-topics`
`GET /api/analytics/classes/:classId/gaps?assessmentId=` · `GET /api/analytics/at-risk`
`GET/POST /api/interventions` · `GET /api/interventions/students/:studentId`
`POST /api/interventions/:id/status|reassessment` ·
`GET /api/interventions/:id/improvement`

### Class and pupil performance (analytics Phase 4 extension)
`GET /api/class-analysis/overview` · `/subjects` · `/assessment-statistics` ·
`/assessment-types` · `/attendance-breakdown` · `/attendance-trends` ·
`/performance-trends` · `/student-rankings`
`GET /api/student-analysis?studentId=`

Every figure is a term-scoped projection of marks, attendance and the
assignments module. `overview` carries the school's performance bands, status
counts, a grade distribution and the previous term's average;
`assessment-types` carries exercise/class-test/quiz/exam averages and a
homework summary (assignment completion plus any marked assignment draft).
Pupils carry `status` (`onTrack` / `needsSupport` / `critical` / `noData`),
reasons, weak subjects, a trend and homework coverage. A school sets the bands
per grading scheme (`performanceOnTrackAt` / `performanceCriticalBelow`); blank
falls back to the parent-meeting / repeat marks, then 50 / 40. A pupil with no
marked work is `noData`, never a failure. Teachers are scoped to the classes in
their staff assignments; leaders may name a class; parents only reach the
students linked to their account.

### Communication (doc §36, §40)
`GET/POST /api/announcements` · `GET/POST /api/messages`
`GET /api/notifications/unread` · `POST /api/notifications/:id/read` ·
`POST /api/notifications/read-all`

### Assignments (doc §41)
`GET/POST /api/assignments` · `POST /api/assignments/:id/complete`

### Fees & payments
`GET /api/invoices` · `GET /api/invoices/:id` · `GET /api/payments?studentId=&invoiceId=`

`POST /api/invoices` · `POST /api/payments` (schoolStaff; idempotent on the
client-chosen id — the fees module's device-side outbox replays `payment.record`
here, and a bill may equally be re-sent after a lost response)

Every fees read is scoped in the handler: staff see every student, a parent
their own children, a student only themselves, and `?studentId=` narrows a
caller who is already entitled to it — asking for someone else's student
returns an empty list rather than an error naming them. Invoice `amountPaid`
and `status` are derived on read (summed from `payments`, resolved from the due
date with the client's paid/overdue/partial/due rule) instead of stored, so a
payment recorded on one device shows on the bill every device reads.

### Reports (doc §22, §33–34)
`GET /api/reports/students/:studentId/report-card` ·
`GET /api/reports/assessments/:id/class-results` (includes CSV body)

Marking feedback (Phase 7, `marking_reports.go`), built only from finalized
drafts — a draft awaiting review never appears:
`GET /api/reports/marking/students/:studentId` — per finalized paper, the
questions short of full marks, the scheme's likely misconception where one
matched, and a next step (blank answer → misconception → question topic →
"go over it with your teacher"). Same visibility as the report card (the
student, their parent, staff), but a teacher only for their own class; the
marker's note is sent to staff only, and no accepted answer is ever included.
`GET /api/reports/marking/classes/:classId` (staff roles; a teacher only their
own class) — per scheme, each question's average, full/zero/blank counts,
misconceptions seen, who lost marks, and `hardest`: questions averaging below
50%, worst first. `awaitingReview` counts drafts not yet finalized.

### Audit (doc §49)
`GET /api/audit` (superAdmin/schoolAdmin/headteacher)

## Project layout

```
cmd/server            entrypoint + config (env-driven)
internal/domain       models & enum constants (mirror of client core/models)
internal/store        Store interface + in-memory + PostgreSQL implementations + seed
internal/marking      computeEarned / grades / blueprint / analytics mirror
internal/security     bcrypt / password policy / opaque-token primitives
internal/httpapi      router, auth/middleware, handlers, reports
migrations/           embedded PostgreSQL schema (*.sql, filename order)
```

## Known follow-ups (roadmap)

- **`contextTODO()` propagation** — the Postgres store currently blocks on a
  plan for request-scoped cancellation/observability; the 55-method `Store`
  interface (and its in-memory partner) needs a mechanical
  `ctx context.Context` pass-through before deadlines/tracing are useful.
- **Out-of-scope modules documented in the product docs but not implemented:**
  the Next.js dashboard (uses `ALLOWED_ORIGINS` + the token flow). OCR
  recognition itself is still synchronous per page inside the generate
  request; AI evaluation is durable. The `/api/questions/ai/…` generate
  endpoint calls a real OCR provider (Mathpix / Cloud Vision / Paddle / mock);
  answer evaluation is implemented in `internal/ai` with Gemini. The Python
  FastAPI/Transformers pipeline from the original product docs is not used.
  Readings for the question-generation flow are returned once and held
  client-side in the owner-scoped `ocr_jobs` collection; a generate response
  lost in transit is recovered through the stored `ocr_result` column.

## Parity guarantees

- Question auto-marking (`mcq`/`trueFalse`) uses exact trimmed, lower-cased
  match — identical to the client (`submission.dart:computeEarned`).
- Blueprint generation uses subject/topic filter → subject fallback → shuffle →
  take n, identical to `AssessmentRepository.blueprintPick`.
- `gradeLetter`, gap ranking and at-risk thresholds use the client's cut-offs.
- Seed data is a verbatim port of `LocalStore` seeds (users, classes, students,
  attendance, gate, bank, assessments, submissions, interventions, messages,
  notifications, assignments).