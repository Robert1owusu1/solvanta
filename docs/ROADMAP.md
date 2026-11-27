# SOLVANTA Roadmap / Backlog

Status as of **2026-11-22**. This tracks what is built and what is deliberately
deferred ("build later"). For shipped detail see `CHANGELOG.md`.

## ✅ Built

Independent teacher workspaces, end to end: classes/streams, owner-created
teacher accounts with one co-admin and plan seats, multi-class teaching scope,
uploader-only subject-scoped assessment editing, ownership handover, and
whole-team transfer/erasure. The phase plan and decisions live in
[`INDEPENDENT_TEACHER_WORKSPACES.md`](INDEPENDENT_TEACHER_WORKSPACES.md).

Core & assessment: manual scores, score sheet/gradebook, CSV/XLSX import
(scores, payments, students), year-end promotions, timetable, OCR background
queue (scan → read → confirm), homework upload (photo capture → crop → submit,
backend + UI), AI answer evaluation (Gemini provider, economy/complex routing,
schema validation, usage/cost ledger, background workers) and a
student-by-student marking workspace (roster status/progress/search, multi-page
capture, whole-paper OCR draft, previous/next student), audited reopen of an
approved paper, a school-configurable parent result-release policy, a durable
AI job queue, filesystem/S3 object storage, PaddleOCR as an explicit provider,
and an operator accuracy/cost harness.

Tenancy & commercial: independent teacher workspaces, plans/pricing
(contact-sales; only the free tier is self-serve — the platform never takes
money in-app), usage metering, workspace transfer.

People & safety: student health/emergency records **+ in-app editor**, gate
events, interventions, parent meetings, and **events with RSVP / consent
forms** (guardian notifications + staff roll-up).

Communication: parent↔teacher messaging, announcements, push notifications,
email + self-service password reset.

Operations & platform: teacher **cover/substitution** planner, **rooms &
exam seating** (registry, conflict-free booking, spaced invigilation charts
with PDF/CSV), outbound webhooks (HMAC-signed), MFA/TOTP, Prometheus metrics,
hash-chained tamper-evident audit, public OpenAPI spec + `/docs` viewer,
analytics / learning profiles, GHCR Docker deploy + CI/CD.

## 🔨 Deferred — build later

Ordered cheapest / highest-value first; row numbers are kept from the original
handoff. None of the open items have code yet.

| # | Feature | Scope / approach notes |
|---|---------|------------------------|
| 4 | **Library / inventory** | Asset & book catalogue with lending/returns and overdue tracking. New `inventory_items` + `loans` record kinds; scoped reads; audit on checkout/return. |
| 5 | **Transport** | Routes, pickup points, and vehicle/driver assignment; optionally link to gate events for pickup verification. New `transport_routes` + per-student assignment. |
| 6 | ~~**GES EMIS export**~~ | **Shipped** as the `GES_EMIS` compliance report (parity Phase 6e): one snapshot type among `compliance/reports`, with the national enrolment columns in `domain.EMISColumns` and the CSV formatted from the stored snapshot by the single export endpoint. There is no separate EMIS route. |
| 7 | **OneRoster export** | OneRoster CSV/REST interop so rosters sync with other systems. Read + format; new export endpoint. |
| 8 | **Golden PDF tests** | Test hardening: pin report-card PDF output against a committed golden so layout/glyph regressions are caught. Watch for font-dependent flakiness across environments. |

### Blocked / out of scope

- **SSO (Google / Microsoft)** — ⚠️ **blocked**: needs OAuth client
  credentials (client id/secret, redirect URIs) from the account owner before it
  can be implemented. Not started.
- **i18n (English + Twi)** — **out of scope** per owner instruction
  (2026); the platform stays English-only for now.

## Conventions when picking these up

- Keep the Go API and Flutter client in parity; model new collections as
  `domain.Record` kinds in `backend/internal/httpapi/records.go` with an explicit
  read scope + writer roles (see `cover_assignments` for the pattern).
- Offline-first on the client: persist locally, mirror to
  `/api/records/<kind>/<id>`, and add a pull mirror in `server_sync.dart`.
- Each feature ships as its own tested batch: `go test ./...`, `gofmt`,
  `flutter analyze`, `flutter test`, a `CHANGELOG.md` entry, then commit and push
  **to `main` only** (fast-forward; never push the feature branch).
