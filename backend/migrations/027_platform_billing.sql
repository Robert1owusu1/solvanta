-- Platform-wide billing data (Phase 4), stored in `public` because it is
-- shared by every school rather than living in a school's schema:
-- the billing-mode switch, the plan catalogue, subscriptions, price history
-- and per-tenant usage counters.
--
-- Before this migration these lived only in the server's memory, so a restart
-- silently reverted live billing and every plan assignment. These tables make
-- the super admin's settings survive a restart.

CREATE TABLE IF NOT EXISTS public.platform_settings (
    id              BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (id),
    billing_mode    TEXT NOT NULL DEFAULT 'testing',
    live_start_date TEXT NOT NULL DEFAULT '',
    grace_days      INTEGER NOT NULL DEFAULT 7,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

INSERT INTO public.platform_settings (id, billing_mode, live_start_date, grace_days)
VALUES (TRUE, 'testing', '', 7)
ON CONFLICT (id) DO NOTHING;

CREATE TABLE IF NOT EXISTS public.plans (
    id                       TEXT PRIMARY KEY,
    name                     TEXT NOT NULL,
    kind                     TEXT NOT NULL DEFAULT 'independent',
    is_free_tier             BOOLEAN NOT NULL DEFAULT false,
    price_per_student_month  INTEGER NOT NULL DEFAULT 0,
    price_per_student_term   INTEGER NOT NULL DEFAULT 0,
    currency                 TEXT NOT NULL DEFAULT 'GHS',
    active                   BOOLEAN NOT NULL DEFAULT true,
    features                 JSONB NOT NULL DEFAULT '{}'::jsonb,
    limits                   JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at               TEXT NOT NULL DEFAULT '',
    updated_at               TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS public.plan_price_history (
    plan_id          TEXT NOT NULL,
    cycle            TEXT NOT NULL,
    price_per_student INTEGER NOT NULL DEFAULT 0,
    effective_from   TEXT NOT NULL,
    changed_at       TEXT NOT NULL DEFAULT '',
    changed_by       TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS plan_price_history_plan_cycle
    ON public.plan_price_history (plan_id, cycle, effective_from);

CREATE TABLE IF NOT EXISTS public.subscriptions (
    tenant_id     TEXT PRIMARY KEY,
    plan_id       TEXT NOT NULL,
    billing_cycle TEXT NOT NULL DEFAULT 'month',
    period_start  TEXT NOT NULL DEFAULT '',
    period_end    TEXT NOT NULL DEFAULT '',
    status        TEXT NOT NULL DEFAULT 'testing'
);

CREATE TABLE IF NOT EXISTS public.tenant_usage (
    tenant_id        TEXT NOT NULL,
    month            TEXT NOT NULL,
    peak_students    INTEGER NOT NULL DEFAULT 0,
    classes          INTEGER NOT NULL DEFAULT 0,
    ai_pages         INTEGER NOT NULL DEFAULT 0,
    exports          INTEGER NOT NULL DEFAULT 0,
    ocr_cost_pesewas INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (tenant_id, month)
);
