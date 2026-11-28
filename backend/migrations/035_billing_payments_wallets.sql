-- =============================================================================
-- Paystack checkout, payment ledger, credit wallets and audit
-- =============================================================================
--
-- Every payment starts as an intent written before the client is redirected.
-- The intent carries the server-calculated amount and the purpose, so a
-- webhook or verify call can prove that the money received matches what was
-- expected. The transaction table is immutable; the webhook event table is the
-- deduplication gate.

CREATE TABLE IF NOT EXISTS public.payment_intents (
    reference                   TEXT PRIMARY KEY,
    tenant_id                   TEXT NOT NULL,
    user_id                     TEXT NOT NULL DEFAULT '',
    purpose                     TEXT NOT NULL CHECK (purpose IN ('subscription', 'topup', 'expert_review')),
    expected_amount_pesewas     INTEGER NOT NULL CHECK (expected_amount_pesewas >= 0),
    currency                    TEXT NOT NULL DEFAULT 'GHS',
    status                      TEXT NOT NULL DEFAULT 'pending'
                                CHECK (status IN ('pending', 'processing', 'succeeded', 'failed', 'expired', 'abandoned')),
    plan_id                     TEXT NOT NULL DEFAULT '',
    billing_cycle               TEXT NOT NULL DEFAULT '',
    topup_pack_id               TEXT NOT NULL DEFAULT '',
    credit_type                 TEXT NOT NULL DEFAULT '',
    credits                     INTEGER NOT NULL DEFAULT 0,
    paystack_access_code        TEXT NOT NULL DEFAULT '',
    paystack_authorization_url  TEXT NOT NULL DEFAULT '',
    metadata                    JSONB NOT NULL DEFAULT '{}'::jsonb,
    expires_at                  TIMESTAMPTZ NOT NULL,
    created_at                  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at                  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_payment_intents_tenant
    ON public.payment_intents (tenant_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_payment_intents_status
    ON public.payment_intents (status, expires_at);

CREATE TABLE IF NOT EXISTS public.payment_transactions (
    id                      TEXT PRIMARY KEY,
    reference               TEXT NOT NULL UNIQUE,
    provider                TEXT NOT NULL DEFAULT 'paystack',
    provider_reference      TEXT NOT NULL,
    event_id                TEXT NOT NULL DEFAULT '',
    tenant_id               TEXT NOT NULL,
    user_id                 TEXT NOT NULL DEFAULT '',
    purpose                 TEXT NOT NULL DEFAULT '',
    amount_pesewas          INTEGER NOT NULL CHECK (amount_pesewas >= 0),
    fees_pesewas            INTEGER NOT NULL DEFAULT 0,
    currency                TEXT NOT NULL DEFAULT 'GHS',
    status                  TEXT NOT NULL DEFAULT 'success'
                            CHECK (status IN ('success', 'failed', 'reversed', 'pending')),
    channel                 TEXT NOT NULL DEFAULT '',
    gateway_response        TEXT NOT NULL DEFAULT '',
    paid_at                 TEXT NOT NULL DEFAULT '',
    authorization_code      TEXT NOT NULL DEFAULT '',
    last4                   TEXT NOT NULL DEFAULT '',
    card_brand              TEXT NOT NULL DEFAULT '',
    bank                    TEXT NOT NULL DEFAULT '',
    customer_code           TEXT NOT NULL DEFAULT '',
    payer_email             TEXT NOT NULL DEFAULT '',
    raw                     JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at              TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (provider, provider_reference)
);

CREATE INDEX IF NOT EXISTS idx_payment_transactions_tenant
    ON public.payment_transactions (tenant_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_payment_transactions_status
    ON public.payment_transactions (status, created_at DESC);

CREATE TABLE IF NOT EXISTS public.billing_invoices (
    id                      TEXT PRIMARY KEY,
    number                  TEXT NOT NULL UNIQUE,
    tenant_id               TEXT NOT NULL,
    user_id                 TEXT NOT NULL DEFAULT '',
    subscription_id         TEXT NOT NULL DEFAULT '',
    purpose                 TEXT NOT NULL DEFAULT '',
    status                  TEXT NOT NULL DEFAULT 'open'
                            CHECK (status IN ('draft', 'open', 'paid', 'void', 'uncollectible')),
    amount_due_pesewas      INTEGER NOT NULL DEFAULT 0,
    amount_paid_pesewas     INTEGER NOT NULL DEFAULT 0,
    currency                TEXT NOT NULL DEFAULT 'GHS',
    period_start            TEXT NOT NULL DEFAULT '',
    period_end              TEXT NOT NULL DEFAULT '',
    due_date                TEXT NOT NULL DEFAULT '',
    paystack_invoice_code   TEXT NOT NULL DEFAULT '',
    payment_reference       TEXT NOT NULL DEFAULT '',
    paid_at                 TEXT NOT NULL DEFAULT '',
    created_at              TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_billing_invoices_tenant
    ON public.billing_invoices (tenant_id, created_at DESC);

CREATE TABLE IF NOT EXISTS public.billing_invoice_lines (
    id                  TEXT PRIMARY KEY,
    invoice_id          TEXT NOT NULL REFERENCES public.billing_invoices(id) ON DELETE CASCADE,
    description         TEXT NOT NULL,
    quantity            INTEGER NOT NULL DEFAULT 1,
    unit_amount_pesewas INTEGER NOT NULL DEFAULT 0,
    amount_pesewas      INTEGER NOT NULL DEFAULT 0,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_billing_invoice_lines_invoice
    ON public.billing_invoice_lines (invoice_id);

-- One wallet per tenant per credit type. The ledger is the source of truth;
-- these balances are updated in the same transaction as the ledger row.
CREATE TABLE IF NOT EXISTS public.credit_wallets (
    id          TEXT PRIMARY KEY,
    tenant_id   TEXT NOT NULL,
    credit_type TEXT NOT NULL CHECK (credit_type IN ('ai_marking_credit', 'expert_review_credit')),
    available   INTEGER NOT NULL DEFAULT 0 CHECK (available >= 0),
    reserved    INTEGER NOT NULL DEFAULT 0 CHECK (reserved >= 0),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, credit_type)
);

CREATE TABLE IF NOT EXISTS public.credit_ledger (
    id                      TEXT PRIMARY KEY,
    wallet_id               TEXT NOT NULL,
    tenant_id               TEXT NOT NULL,
    credit_type             TEXT NOT NULL,
    entry_type              TEXT NOT NULL
                            CHECK (entry_type IN ('grant', 'purchase', 'reserve', 'consume', 'release', 'refund', 'expire', 'adjustment')),
    delta_available         INTEGER NOT NULL DEFAULT 0,
    delta_reserved          INTEGER NOT NULL DEFAULT 0,
    balance_available_after INTEGER NOT NULL,
    balance_reserved_after  INTEGER NOT NULL,
    reason                  TEXT NOT NULL DEFAULT '',
    reference               TEXT NOT NULL DEFAULT '',
    idempotency_key         TEXT NOT NULL UNIQUE,
    actor_user_id           TEXT NOT NULL DEFAULT '',
    resource_type           TEXT NOT NULL DEFAULT '',
    resource_id             TEXT NOT NULL DEFAULT '',
    metadata                JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at              TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_credit_ledger_wallet
    ON public.credit_ledger (wallet_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_credit_ledger_tenant
    ON public.credit_ledger (tenant_id, created_at DESC);

CREATE TABLE IF NOT EXISTS public.credit_reservations (
    id              TEXT PRIMARY KEY,
    reference       TEXT NOT NULL UNIQUE,
    tenant_id       TEXT NOT NULL,
    credit_type     TEXT NOT NULL,
    quantity        INTEGER NOT NULL CHECK (quantity > 0),
    status          TEXT NOT NULL DEFAULT 'reserved'
                    CHECK (status IN ('reserved', 'consumed', 'released', 'expired')),
    resource_type   TEXT NOT NULL DEFAULT '',
    resource_id     TEXT NOT NULL DEFAULT '',
    reason          TEXT NOT NULL DEFAULT '',
    expires_at      TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    settled_at      TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_credit_reservations_resource
    ON public.credit_reservations (resource_type, resource_id);
CREATE INDEX IF NOT EXISTS idx_credit_reservations_status
    ON public.credit_reservations (status, expires_at);

-- The webhook deduplication gate. event_id is Paystack's event id (or a
-- deterministic hash when a provider omits one). A failed row may be retried;
-- a processed row is answered 200 without touching the ledger again.
CREATE TABLE IF NOT EXISTS public.webhook_events (
    id           TEXT PRIMARY KEY,
    provider     TEXT NOT NULL DEFAULT 'paystack',
    event_id     TEXT NOT NULL,
    event_type   TEXT NOT NULL DEFAULT '',
    reference    TEXT NOT NULL DEFAULT '',
    payload_hash TEXT NOT NULL DEFAULT '',
    status       TEXT NOT NULL DEFAULT 'received'
                 CHECK (status IN ('received', 'processed', 'ignored', 'failed')),
    error        TEXT NOT NULL DEFAULT '',
    ip           TEXT NOT NULL DEFAULT '',
    received_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    processed_at TIMESTAMPTZ,
    UNIQUE (provider, event_id)
);

CREATE INDEX IF NOT EXISTS idx_webhook_events_status
    ON public.webhook_events (status, received_at DESC);

CREATE TABLE IF NOT EXISTS public.billing_audit_logs (
    id              TEXT PRIMARY KEY,
    actor_user_id   TEXT NOT NULL DEFAULT '',
    actor_role      TEXT NOT NULL DEFAULT '',
    action          TEXT NOT NULL,
    target_type     TEXT NOT NULL DEFAULT '',
    target_id       TEXT NOT NULL DEFAULT '',
    tenant_id       TEXT NOT NULL DEFAULT '',
    detail          TEXT NOT NULL DEFAULT '',
    reason          TEXT NOT NULL DEFAULT '',
    ip              TEXT NOT NULL DEFAULT '',
    user_agent      TEXT NOT NULL DEFAULT '',
    amount_pesewas  INTEGER NOT NULL DEFAULT 0,
    currency        TEXT NOT NULL DEFAULT 'GHS',
    metadata        JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_billing_audit_logs_created
    ON public.billing_audit_logs (created_at DESC);
CREATE INDEX IF NOT EXISTS idx_billing_audit_logs_tenant
    ON public.billing_audit_logs (tenant_id, created_at DESC);

CREATE TABLE IF NOT EXISTS public.refunds (
    id                  TEXT PRIMARY KEY,
    payment_id          TEXT NOT NULL,
    tenant_id           TEXT NOT NULL,
    provider_refund_id  TEXT NOT NULL DEFAULT '',
    amount_pesewas      INTEGER NOT NULL CHECK (amount_pesewas >= 0),
    currency            TEXT NOT NULL DEFAULT 'GHS',
    status              TEXT NOT NULL DEFAULT 'pending'
                        CHECK (status IN ('pending', 'processed', 'failed')),
    reason              TEXT NOT NULL DEFAULT '',
    requested_by        TEXT NOT NULL DEFAULT '',
    approved_by         TEXT NOT NULL DEFAULT '',
    paystack_status     TEXT NOT NULL DEFAULT '',
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    processed_at        TIMESTAMPTZ
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_refunds_provider
    ON public.refunds (provider_refund_id) WHERE provider_refund_id <> '';

CREATE TABLE IF NOT EXISTS public.reconciliation_runs (
    id            TEXT PRIMARY KEY,
    from_date     TEXT NOT NULL,
    to_date       TEXT NOT NULL,
    status        TEXT NOT NULL DEFAULT 'running'
                  CHECK (status IN ('running', 'ok', 'mismatches', 'failed')),
    checked       INTEGER NOT NULL DEFAULT 0,
    matched       INTEGER NOT NULL DEFAULT 0,
    mismatched    INTEGER NOT NULL DEFAULT 0,
    error         TEXT NOT NULL DEFAULT '',
    started_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at   TIMESTAMPTZ
);

CREATE TABLE IF NOT EXISTS public.reconciliation_flags (
    id                  TEXT PRIMARY KEY,
    run_id              TEXT NOT NULL,
    kind                TEXT NOT NULL,
    reference           TEXT NOT NULL DEFAULT '',
    provider_reference  TEXT NOT NULL DEFAULT '',
    expected_amount     INTEGER NOT NULL DEFAULT 0,
    actual_amount       INTEGER NOT NULL DEFAULT 0,
    detail              TEXT NOT NULL DEFAULT '',
    resolved            BOOLEAN NOT NULL DEFAULT FALSE,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_reconciliation_flags_unresolved
    ON public.reconciliation_flags (resolved, created_at DESC);

-- Append-only enforcement. A compromised application account can still write
-- rows, but cannot rewrite history through the ordinary SQL path.
CREATE OR REPLACE FUNCTION public.billing_forbid_mutation() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'billing ledger is append-only: % is not permitted', TG_OP;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS credit_ledger_no_update ON public.credit_ledger;
CREATE TRIGGER credit_ledger_no_update
    BEFORE UPDATE OR DELETE ON public.credit_ledger
    FOR EACH ROW EXECUTE FUNCTION public.billing_forbid_mutation();

DROP TRIGGER IF EXISTS billing_audit_no_update ON public.billing_audit_logs;
CREATE TRIGGER billing_audit_no_update
    BEFORE UPDATE OR DELETE ON public.billing_audit_logs
    FOR EACH ROW EXECUTE FUNCTION public.billing_forbid_mutation();

DROP TRIGGER IF EXISTS payment_transactions_no_update ON public.payment_transactions;
CREATE TRIGGER payment_transactions_no_update
    BEFORE UPDATE OR DELETE ON public.payment_transactions
    FOR EACH ROW EXECUTE FUNCTION public.billing_forbid_mutation();
