# Payments & billing (Paystack)

SOLVANTA bills in **GHS** through **Paystack only**. Money is always stored as
integer **pesewas** (100 pesewas = GHS 1); there are no floats anywhere in the
money path.

| Who | What they can buy | How |
|---|---|---|
| Independent teacher (workspace owner) | Subscription plans, AI-marking and expert-review top-ups | Self-service Paystack checkout |
| School admin, school accountant | AI-marking and expert-review top-ups only | Self-service Paystack checkout |
| Headteacher, teachers | Nothing — they see balances | — |
| School subscription | Arranged with sales | Super admin activates it (`POST /api/subscriptions`) |
| Super admin | Grants credits, refunds, edits catalogue | Admin console / `/api/platform/billing/*` |

## How a payment works

1. The app sends `POST /api/billing/checkout` with **only** a `planId` or
   `topupPackId`. The server computes the amount from the catalogue and its own
   student count, writes a `payment_intents` row with the expected amount, and
   initializes a Paystack transaction with a server-generated reference.
2. The app opens Paystack's hosted page (WebView on mobile, a new tab on web).
3. Paystack calls `POST /api/webhooks/paystack`. The server verifies the
   `x-paystack-signature` (HMAC-SHA512 of the raw body, constant-time compare),
   rejects a bad signature with **401** (and logs it), deduplicates the event,
   checks amount **and** currency against the intent, and only then activates
   the plan or credits the wallet.
4. The app calls `GET /api/billing/verify/:reference` as a fallback for a
   delayed webhook. Both paths are idempotent: unique constraints on the
   reference/provider reference and deterministic ledger idempotency keys mean
   a payment can never be credited twice.

Credits are added **instantly** once Paystack confirms; there is no approval
queue. A mobile-money approval that takes minutes is finished by the webhook —
the app tells the payer it will update automatically.

## Credits

Two independent wallets per tenant: `ai_marking_credit` and
`expert_review_credit`. Every movement is an append-only `credit_ledger` row
written in the same transaction as the wallet update, with the wallet row
locked (`SELECT … FOR UPDATE`).

* **AI marking:** one credit is *reserved* when an AI draft is queued,
  *consumed* when evaluation produces marks, and *released* if it fails, is
  discarded/replaced, or the job gives up after retries. Holds older than 24 h
  are released by the scheduler.
* **Expert review:** one credit is reserved on request, consumed when the
  requesting teacher accepts the expert's marks, and released on rejection,
  cancellation, or SLA expiry (`expertReviewSlaHours`, default 72). Completed
  reviews are recorded for future expert payouts; payouts are not built.

## The enforcement switch

Nothing is charged or deducted unless **both** are true:

* `billingMode = live` and the `liveStartDate` (if any) has arrived, and
* `enforcementEnabled = true`.

Otherwise the platform is free: features and limits pass, credits are not
reserved, plan changes activate without payment, and (with no Paystack key) a
top-up grants dev credits so the flow can be tried end to end.

## Catalogue (no hardcoded prices)

The super admin manages everything as data:

* Plans & per-student prices: `/api/plans`
* Top-up packs: `/api/platform/billing/packs`
* Feature prices: `/api/platform/billing/feature-prices`
* Settings (enforcement, credit prices, SLA, dunning, grace, sales contact):
  `PUT /api/platform/billing` — always send the full document.

Upgrades apply immediately and charge only the prorated difference; downgrades
apply at period end; a student-count change is billed from the next cycle.

## Renewals, dunning and reconciliation

Subscriptions renew with Paystack `charge_authorization` using the stored
reusable authorization code (per-student bills vary, so Paystack Plans are not
used). A failed renewal marks the subscription `past_due`, sets `graceUntil`,
retries on the configured dunning days, and notifies the owner. Features stop
only after the grace window. An expired card simply fails the charge and enters
the same dunning path; the owner pays again through checkout to store a new
authorization.

A daily reconciliation compares local successful transactions with Paystack
(status, amount, currency) and looks for platform charges Paystack has but the
ledger lacks. It **never changes balances**; mismatches become
`reconciliation_flags` for a human. Run it manually with
`POST /api/platform/billing/reconciliation` (empty body = yesterday).

Refunds: `POST /api/platform/billing/refunds`. A processed refund claws back
the purchased credits down to zero (never negative); a chargeback is flagged and
credits are left until it is resolved.

A teacher whose workspace is transferred into a school has their personal
subscription cancelled; the school's plan and wallet then apply.

## Local setup with Paystack test mode

1. Create a Paystack account and switch the dashboard to **Test mode**.
2. Copy the test keys into `backend/.env`:
   ```
   PAYSTACK_SECRET_KEY=sk_test_…
   PAYSTACK_PUBLIC_KEY=pk_test_…
   ```
3. Apply migrations and start the backend (`cd backend && go run ./cmd/server`).
4. Expose it for webhooks with ngrok:
   ```
   ngrok http 8080
   ```
   In Paystack → Settings → API Keys & Webhooks set the **Test Webhook URL** to
   `https://<id>.ngrok-free.app/api/webhooks/paystack`.
5. Sign in as the super admin, open **Plans & Pricing**, set prices, create a
   top-up pack, switch to **Live** and turn **Enforcement** on.
6. Sign in as an independent teacher (or a school admin/accountant), open
   **Credits & billing**, and buy a pack. Use Paystack's test card
   `4084 0840 8408 4081`, any future expiry, CVV `408`, PIN `0000`, OTP
   `123456`; or test mobile money with the numbers listed in Paystack's docs.
7. Watch the backend log for the webhook, then refresh the wallet.

Verify a signature failure is refused:
```
curl -i -X POST http://127.0.0.1:8080/api/webhooks/paystack \
  -H 'x-paystack-signature: bad' -d '{"event":"charge.success"}'
# → HTTP/1.1 401
```

## Go-live security checklist

- [ ] `sk_live_`/`pk_live_` keys set only in the server environment / secret
      manager; never in the Flutter build, logs or the repo.
- [ ] Live webhook URL set in the Paystack dashboard, HTTPS only.
- [ ] `ENV=production`, `SECRET` ≥ 32 chars, `ALLOWED_ORIGINS` https only,
      `TRUSTED_PROXIES` set so client IPs in audit logs are real.
- [ ] `POSTGRES_DSN` uses `sslmode=require` (or verify-full); migrations
      034–037 applied; append-only triggers present on `credit_ledger`,
      `billing_audit_logs`, `payment_transactions`.
- [ ] `BILLING_SCHEDULER=true` on exactly one instance.
- [ ] Catalogue reviewed: plan prices, top-up packs, credit prices, SLA,
      grace and dunning days, sales phone/WhatsApp/email.
- [ ] A real low-value live payment and a refund tested end to end.
- [ ] Bad-signature webhook returns 401 against production.
- [ ] Reconciliation run for the test day shows `ok`.
- [ ] Alerting on `billing: reconciliation failed` and on 401s from
      `/api/webhooks/paystack` in the logs.
- [ ] Super-admin accounts use MFA; demo seed data is off (`SEED` unset).
- [ ] Only then turn on `enforcementEnabled`.
