# Security model and deployment checklist

This is the security posture of the current build. It is deliberately concrete:
what the code enforces, what the operator must configure, and what remains a
policy decision.

## Authentication and sessions

- Bcrypt password hashes; no endpoint accepts or returns plaintext passwords.
- Login is constant-shaped for unknown emails (a dummy bcrypt compare), and
  failures are uniformly `401`.
- Bearer tokens are HMAC-SHA256 signed (`sub`, `sch`, `exp`, `iat`, `jti`,
  `ver`). Production requires a `SECRET` of at least 32 characters.
- `token_version` is stored per account. Changing/resetting a password, an
  admin reset, or a staff ban increments it; every older token is refused on
  every process and after a restart. Ordinary logout also blacklists the
  current `jti` for its remaining lifetime.
- Two-factor (TOTP) challenges are short-lived and carry the same version, so a
  password change invalidates an in-flight challenge.
- Optional TOTP; setup/enable/disable require an authenticated session and
  disable requires a current code.
- The Flutter client stores the bearer token in the platform keystore/keychain
  (`flutter_secure_storage`), migrating and removing any legacy
  SharedPreferences copy. Local offline passwords are salted and stretched,
  never stored in plain text.
- Release builds refuse a non-loopback `http://` API endpoint.

## Authorization and tenancy

- Every request is bound to one school's store from the signed token; handlers
  never see another tenant's store.
- Role middleware gates management actions. Teachers are limited to the classes
  in their staff assignments (main class plus allocations) for attendance,
  gate events, interventions, assessments, results, report cards, transcripts,
  marking and analytics. Parents are limited to the students linked to their
  account; students to themselves. Leaders and support staff have the wider
  read scope described in the role matrix.
- Generic classroom records, assignment listings/completion, attendance lists,
  gate lists and intervention lists apply the same student/class scope.
- Super-admin actions can target a named school; a non-super account naming
  another school is refused.
- Least-privilege defaults: an unknown role sees an empty roster/pupil set
  rather than inheriting "all".

## Inputs and uploads

- JSON bodies are capped at 1 MiB; scan/pages at 8 MiB; AI generate has its
  own larger cap. Oversize bodies answer `413`.
- Image uploads are content-sniffed and limited to JPEG/PNG/WebP/GIF/HEIC.
  SVG, HTML and other script-capable payloads are refused.
- Object keys and school ids are validated; the filesystem store cannot escape
  its root; S3 keys are school-prefixed.
- SQL uses bound parameters; no request value is concatenated into a query.
- CSV cells starting with `= + - @` (and tab/CR) are neutralised across server
  and client exports, preventing spreadsheet formula injection.

## Outbound requests

- Webhooks and web-push subscriptions must be HTTPS in production. A safe
  HTTP client resolves at dial time and refuses loopback, private, link-local,
  multicast and unspecified addresses, including after redirects/DNS rebind.
- Provider endpoints (Gemini, OCR, S3, SMTP, SMS, FCM) are operator-configured
  and should be allow-listed by the deployment firewall where possible.

## Transport and headers

- Production CORS origins must be HTTPS; no credentials are allowed.
- `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`,
  `Referrer-Policy: no-referrer`, restrictive CSP, permissions policy, and HSTS
  in production.
- `Cache-Control: no-store` on all `/auth/*` and `/api/*` responses.
- The HTTP server sets read-header/read/write/idle timeouts and a 1 MiB header
  cap, limiting slowloris-style resource exhaustion.

## Operator checklist

1. `ENV=production`, `SECRET` at least 32 random characters, `POSTGRES_DSN`
   with `sslmode=require` or stronger.
2. Serve the API over HTTPS only; set `TRUSTED_PROXIES` to the proxy CIDR(s),
   never leave it open to spoofed `X-Forwarded-For`.
3. Set `METRICS_TOKEN` (or firewall `/metrics` to the scraper).
4. Never set `SEED=true` in production.
5. Keep `backend/.env`/host secrets mode `0600`, outside the repository.
6. Set a real SMTP provider; without it password reset refuses rather than
   logging a live code.
7. Configure a public HTTPS object bucket or a `0600`/`0700` filesystem store.
8. Run `go run golang.org/x/vuln/cmd/govulncheck@latest ./...` and keep
   `flutter pub outdated` under review.
9. Back up PostgreSQL per schema and test restore; enable disk encryption.
10. Review the audit log and stale report-card warnings after corrections.

## Residual risks / policy decisions

- Login/API throttles and the ordinary-logout JTI denylist are in-process
  memory. A multi-instance deployment needs a shared limiter/denylist (or a
  short token TTL) to make those guarantees cluster-wide.
- Changing a password invalidates all sessions by design; the client must sign
  in again.
- MFA secrets and database contents rely on database/disk encryption; the app
  does not add a second at-rest layer for them.
- The app does not pin TLS certificates; use a trusted CA and a hardened host.
- Local offline data is protected by device encryption and the app lock, not by
  a separate encrypted database.
- TOTP codes are accepted within the standard adjacent time windows; replay of
  an intercepted code inside that window is not separately tracked.
