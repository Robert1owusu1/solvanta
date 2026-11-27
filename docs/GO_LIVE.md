# Go-live checklist

Everything in the core marking, review, calculation, storage and queue paths
is implemented. The remaining work is configuration, credentials and
school-policy data. Optional enhancements that are not required for the core
workflow are listed under "Known limitations".

## 1. Required environment

### Core
```sh
ENV=production
SECRET=<at least 32 random characters; openssl rand -hex 32>
POSTGRES_DSN=postgres://…?sslmode=require
ALLOWED_ORIGINS=https://your-school.example
TRUSTED_PROXIES=<proxy CIDR, if behind one>
METRICS_TOKEN=<random token, or firewall /metrics>
```

`POSTGRES_DSN` is mandatory in production: the in-memory store loses data on
restart. Serve the API over HTTPS only. Migrations are applied automatically at
boot, including `029_ai_marking.sql`, `030_result_release.sql`,
`031_draft_reopen.sql`, `032_ai_jobs.sql` and
`033_user_token_version.sql`.

### AI evaluation
```sh
GEMINI_API_KEY=…
AI_MODEL_COMPLEX=…        # verify against your key
AI_MODEL_ECONOMY=…        # verify against your key
AI_MODEL_FALLBACK=…       # optional
AI_ROUTING_MODE=auto
AI_MIN_CONFIDENCE=0.72
AI_PRICE_INPUT_PESEWAS_PER_MTOK=…
AI_PRICE_OUTPUT_PESEWAS_PER_MTOK=…
# Optional per-model pricing:
# AI_PRICE_JSON={"model-id":{"input":1500,"output":6000}}
```
Without `GEMINI_API_KEY`, AI marking is refused and the deterministic matching
engine remains available.

### OCR
Choose at least one:
```sh
MATHPIX_APP_ID=…
MATHPIX_APP_KEY=…            # math-notation route
GOOGLE_VISION_API_KEY=…      # plain-handwriting route
# or an explicit alternative:
PADDLE_OCR_URL=…
PADDLE_OCR_API_KEY=…
```
Paddle is selected with `ocrProvider="paddle"`; Mathpix/Vision remain the
subject defaults.

### Object storage
Prefer a bucket:
```sh
OBJECT_STORE_URL=https://s3.example.com
OBJECT_STORE_BUCKET=…
OBJECT_STORE_ACCESS_KEY=…
OBJECT_STORE_SECRET_KEY=…
OBJECT_STORE_REGION=…
OBJECT_STORE_PREFIX=solvanta/
OBJECT_STORE_PATH_STYLE=true
OBJECT_STORE_SECURE=true
```
Or a single-server directory:
```sh
OBJECT_STORE_DIR=/var/lib/solvanta/objects
```
If neither is set, images fall back to PostgreSQL and production logs a
warning.

### Optional channels
```sh
SMTP_HOST/…        # password reset and notices
SMS_PROVIDER=…     # Arkesel or Hubtel
FCM_SERVER_KEY=…   # native push
VAPID_*            # browser push
```

## 2. School configuration (enter in the app)

- School profile, classes, terms and academic year.
- Grading schemes: grade bands, class/exam weights, class mapping.
- Performance bands for class/pupil analysis: **on track at** and **critical
  below**. Leave them blank to reuse the parent-meeting / repeat marks, then
  the 50 / 40 fallback. Each scheme can set its own bands.
- Class-teacher and subject allocations (staff assignments). A teacher sees the
  classes they are assigned to; the server enforces the same set.
- Parent accounts linked to their children. Parent result, weak-topic and
  homework reads are limited to those linked students; class analytics are not
  available to parents.
- Assessment categories/weights.
- Report-card template and remarks policy.
- Result release: `immediate` or `published`.
- Which roles may approve finished-term corrections.
- AI budget/allowance plan (`ai_pages_per_month`).

## 3. Accuracy validation (data you must provide)

- Anonymized, consented Ghanaian student scripts.
- Independently teacher-approved reference marks in the fixture shape
  documented in `docs/AI_ACCURACY.md`.
- Run:
  ```sh
  cd backend
  GEMINI_API_KEY=… go run ./cmd/markingaccuracy -fixture /path/to/fixture.json
  ```
- Review OCR accuracy, question association, exact score agreement, MAE,
  partial-mark agreement, false awards, missed marks, review rate, cost per
  paper and marking time.

## 4. Verification

```sh
cd backend
go test ./...
go vet ./...

cd ..
flutter analyze
flutter test
```

Then a staging smoke test with a real key:
1. Create an assessment and marking scheme.
2. Capture several pages for one student.
3. Process the whole paper.
4. Review AI proposals and finalize.
5. Confirm the result appears on the report card, and that a parent sees it
   only under the chosen release policy.
6. Reopen, correct, finalize, and confirm the stale-card warning/republish flow.
7. Set each scheme's performance bands, then check the class overview's status
   counts and grade distribution, the subject and assessment-type charts, and a
   pupil's status/trend. Confirm an unmarked pupil shows “No marks yet”, not a
   failure.
8. Record an assignment completion (and, if used, finalize an assignment
   marking draft). Confirm the homework card shows completion and any marked
   average separately from the report-card mark.

## 5. Security verification

- `ENV=production`: empty/short `SECRET`, non-HTTPS `ALLOWED_ORIGINS`, empty
  `POSTGRES_DSN` and in-memory storage are refused or warned about.
- `go run golang.org/x/vuln/cmd/govulncheck@latest ./...` — no reachable
  vulnerabilities in this build.
- `backend/.env` is mode `0600` and gitignored; never commit it.
- The Flutter client keeps the bearer token in the platform keystore/keychain.
  Release builds reject a non-loopback `http://` API endpoint.
- Webhooks and web-push subscriptions must be public HTTPS; the server blocks
  private/loopback destinations at dial time.
- See `docs/SECURITY.md` for the full model and residual risks.

## 6. Known limitations after this build

- OCR recognition itself is synchronous per page inside the generate request;
  AI evaluation is durable.
- Document AI is not implemented as a provider; Mathpix, Google Vision and
  Paddle-compatible endpoints are.
- The accuracy harness needs your reference scripts to produce evidence.
- Live provider/PostgreSQL behavior must be verified with your credentials.
- Optional assessment metadata not in the core workflow: publish/archive
  lifecycle states, duplication, duration and free-text instructions.
- Optional question-bank enhancements: curriculum/learning-objective tags,
  image-based questions, named collections and reusable question templates.
- The S3 adapter is implemented; its live bucket/credential path needs a
  staging run.
