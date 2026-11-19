-- Phase 5 — Notifications & platform.
--
-- Three small, additive tables:
--   * push_subscriptions       — one row per browser endpoint a user has
--                                subscribed for VAPID web push. Kept on the
--                                server so a reinstall (or a second device)
--                                still knows which endpoints to deliver to.
--   * notification_preferences — one row per user: which channels they accept.
--                                This is the setting that survives reinstall;
--                                a device-local copy would not.
--   * sms_credit_entries       — the platform SMS credit ledger. An append-only
--                                list of deltas; the balance is SUM(delta), so
--                                it can never drift from the activity log. A
--                                send's debit id is derived from the SMS log
--                                row, which makes replaying a send idempotent.
--
-- Additive and idempotent: safe on a database that already has the earlier
-- phases applied.

CREATE TABLE IF NOT EXISTS push_subscriptions (
    id         TEXT PRIMARY KEY,
    owner_id   TEXT NOT NULL,
    endpoint   TEXT NOT NULL,
    p256dh     TEXT NOT NULL,
    auth       TEXT NOT NULL,
    user_agent TEXT NOT NULL DEFAULT '',
    platform   TEXT NOT NULL DEFAULT 'web',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- One subscription per endpoint per account: the same browser signing in
    -- as a different user gets its own row instead of stealing the first one.
    UNIQUE (owner_id, endpoint)
);
CREATE INDEX IF NOT EXISTS push_subscriptions_owner_idx
    ON push_subscriptions (owner_id);

CREATE TABLE IF NOT EXISTS notification_preferences (
    user_id    TEXT PRIMARY KEY,
    in_app     BOOLEAN NOT NULL DEFAULT TRUE,
    push       BOOLEAN NOT NULL DEFAULT TRUE,
    email      BOOLEAN NOT NULL DEFAULT TRUE,
    sms        BOOLEAN NOT NULL DEFAULT TRUE,
    -- Optional per-kind overrides, e.g. {"feeReminder": false}. An absent kind
    -- follows its channel flag; the channel is the master switch.
    kinds      JSONB NOT NULL DEFAULT '{}'::jsonb,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS sms_credit_entries (
    id     TEXT PRIMARY KEY,
    delta  INTEGER NOT NULL,
    reason TEXT NOT NULL,
    actor  TEXT NOT NULL DEFAULT '',
    ref    TEXT NOT NULL DEFAULT '',
    at     TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS sms_credit_entries_at_idx
    ON sms_credit_entries (at, id);
