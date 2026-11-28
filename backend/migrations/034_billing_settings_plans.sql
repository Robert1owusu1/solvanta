-- =============================================================================
-- Platform billing settings and plan catalogue
-- =============================================================================
--
-- The Phase-4 scaffold stored a single switch in public.platform_settings.
-- The complete billing system needs the enforcement flag, sales contacts,
-- credit prices and dunning policy in the same row. The table is renamed to
-- billing_settings so its purpose is explicit; migration 027 remains immutable
-- for databases that have not applied it yet.
--
-- Money is always integer pesewas. 100 pesewas = GHS 1.

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM information_schema.tables
        WHERE table_schema = 'public' AND table_name = 'platform_settings'
    ) AND NOT EXISTS (
        SELECT 1 FROM information_schema.tables
        WHERE table_schema = 'public' AND table_name = 'billing_settings'
    ) THEN
        ALTER TABLE public.platform_settings RENAME TO billing_settings;
    END IF;
END $$;

CREATE TABLE IF NOT EXISTS public.billing_settings (
    id                                  BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (id),
    billing_mode                        TEXT NOT NULL DEFAULT 'testing',
    enforcement_enabled                 BOOLEAN NOT NULL DEFAULT FALSE,
    live_start_date                     TEXT NOT NULL DEFAULT '',
    grace_days                          INTEGER NOT NULL DEFAULT 7,
    currency                            TEXT NOT NULL DEFAULT 'GHS',
    default_billing_cycle               TEXT NOT NULL DEFAULT 'month',
    ai_credit_price_pesewas             INTEGER NOT NULL DEFAULT 0,
    expert_review_credit_price_pesewas  INTEGER NOT NULL DEFAULT 0,
    expert_review_sla_hours             INTEGER NOT NULL DEFAULT 72,
    low_credit_threshold                INTEGER NOT NULL DEFAULT 5,
    renewal_reminder_days               INTEGER NOT NULL DEFAULT 7,
    dunning_days                        TEXT NOT NULL DEFAULT '1,3,5',
    proration_mode                      TEXT NOT NULL DEFAULT 'next_cycle',
    school_topup_enabled                BOOLEAN NOT NULL DEFAULT TRUE,
    sales_phone                         TEXT NOT NULL DEFAULT '',
    sales_whatsapp                      TEXT NOT NULL DEFAULT '',
    sales_email                         TEXT NOT NULL DEFAULT '',
    paystack_callback_url               TEXT NOT NULL DEFAULT '',
    updated_at                          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by                          TEXT NOT NULL DEFAULT ''
);

ALTER TABLE public.billing_settings
    ADD COLUMN IF NOT EXISTS enforcement_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS currency TEXT NOT NULL DEFAULT 'GHS',
    ADD COLUMN IF NOT EXISTS default_billing_cycle TEXT NOT NULL DEFAULT 'month',
    ADD COLUMN IF NOT EXISTS ai_credit_price_pesewas INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS expert_review_credit_price_pesewas INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS expert_review_sla_hours INTEGER NOT NULL DEFAULT 72,
    ADD COLUMN IF NOT EXISTS low_credit_threshold INTEGER NOT NULL DEFAULT 5,
    ADD COLUMN IF NOT EXISTS renewal_reminder_days INTEGER NOT NULL DEFAULT 7,
    ADD COLUMN IF NOT EXISTS dunning_days TEXT NOT NULL DEFAULT '1,3,5',
    ADD COLUMN IF NOT EXISTS proration_mode TEXT NOT NULL DEFAULT 'next_cycle',
    ADD COLUMN IF NOT EXISTS school_topup_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN IF NOT EXISTS sales_phone TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS sales_whatsapp TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS sales_email TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS paystack_callback_url TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS updated_by TEXT NOT NULL DEFAULT '';

INSERT INTO public.billing_settings (id, billing_mode, live_start_date, grace_days)
VALUES (TRUE, 'testing', '', 7)
ON CONFLICT (id) DO NOTHING;

-- Plan catalogue. Prices remain per student per cycle, so a plan's price is
-- never hardcoded in Go or Flutter. The included-credit columns let a school
-- plan carry a monthly AI allowance that is granted when the super admin
-- activates or renews the subscription.
ALTER TABLE public.plans
    ADD COLUMN IF NOT EXISTS description TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS billing_period TEXT NOT NULL DEFAULT 'month',
    ADD COLUMN IF NOT EXISTS sort_order INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS ai_credits_included INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS expert_review_credits_included INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS paystack_plan_code_test TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS paystack_plan_code_live TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS public.feature_prices (
    feature_key     TEXT PRIMARY KEY,
    free            BOOLEAN NOT NULL DEFAULT TRUE,
    price_pesewas   INTEGER NOT NULL DEFAULT 0,
    billing_unit    TEXT NOT NULL DEFAULT 'month',
    active          BOOLEAN NOT NULL DEFAULT TRUE,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Top-up packs are the only self-service purchase for schools. The audience
-- keeps independent-teacher packs out of a school's catalogue and vice versa.
CREATE TABLE IF NOT EXISTS public.topup_packs (
    id                  TEXT PRIMARY KEY,
    name                TEXT NOT NULL,
    description         TEXT NOT NULL DEFAULT '',
    credit_type         TEXT NOT NULL CHECK (credit_type IN ('ai_marking_credit', 'expert_review_credit')),
    credits             INTEGER NOT NULL CHECK (credits > 0),
    price_pesewas       INTEGER NOT NULL CHECK (price_pesewas > 0),
    currency            TEXT NOT NULL DEFAULT 'GHS',
    audience            TEXT NOT NULL DEFAULT 'both' CHECK (audience IN ('independent', 'school', 'both')),
    active              BOOLEAN NOT NULL DEFAULT TRUE,
    sort_order          INTEGER NOT NULL DEFAULT 0,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_topup_packs_active
    ON public.topup_packs (active, audience, sort_order);

-- A subscription is still one per tenant (the independent workspace or the
-- school). Paystack authorization fields are populated after the first
-- successful charge. School subscriptions are written manually by the super
-- admin; teacher subscriptions are written by verified payment fulfilment.
ALTER TABLE public.subscriptions
    ADD COLUMN IF NOT EXISTS user_id TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS source TEXT NOT NULL DEFAULT 'manual',
    ADD COLUMN IF NOT EXISTS notes TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS paystack_customer_code TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS paystack_authorization_code TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS paystack_email_token TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS payer_email TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS paystack_plan_code TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS next_payment_date TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS cancel_at_period_end BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS grace_until TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS last_payment_at TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS last_payment_reference TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT now();

CREATE INDEX IF NOT EXISTS idx_subscriptions_status
    ON public.subscriptions (status, next_payment_date);
