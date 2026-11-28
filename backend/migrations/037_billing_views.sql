-- =============================================================================
-- Read-only billing views for the admin console and reconciliation
-- =============================================================================
--
-- Views never hold money; every figure is a projection of the append-only
-- ledger, the immutable transaction table and the invoice table. Keeping them
-- here means a reporting bug cannot corrupt a balance.

CREATE OR REPLACE VIEW public.billing_wallet_summary AS
SELECT
    w.tenant_id,
    w.credit_type,
    w.available,
    w.reserved,
    COALESCE((
        SELECT SUM(l.delta_available + l.delta_reserved)
        FROM public.credit_ledger l
        WHERE l.wallet_id = w.id
    ), 0) AS lifetime_delta,
    w.updated_at
FROM public.credit_wallets w;

CREATE OR REPLACE VIEW public.billing_revenue_daily AS
SELECT
    LEFT(paid_at, 10) AS day,
    currency,
    purpose,
    COUNT(*)            AS payments,
    SUM(amount_pesewas) AS gross_pesewas,
    SUM(fees_pesewas)   AS fees_pesewas,
    SUM(amount_pesewas - fees_pesewas) AS net_pesewas
FROM public.payment_transactions
WHERE status = 'success' AND paid_at <> ''
GROUP BY LEFT(paid_at, 10), currency, purpose;

CREATE OR REPLACE VIEW public.billing_open_invoices AS
SELECT
    i.id,
    i.number,
    i.tenant_id,
    i.user_id,
    i.status,
    i.amount_due_pesewas,
    i.amount_paid_pesewas,
    (i.amount_due_pesewas - i.amount_paid_pesewas) AS balance_pesewas,
    i.currency,
    i.period_start,
    i.period_end,
    i.due_date
FROM public.billing_invoices i
WHERE i.status IN ('open', 'draft');

CREATE OR REPLACE VIEW public.expert_review_sla AS
SELECT
    r.id,
    r.tenant_id,
    r.status,
    r.expert_user_id,
    r.due_at,
    r.submitted_at,
    CASE
        WHEN r.status IN ('accepted', 'rejected', 'cancelled', 'expired') THEN NULL
        WHEN r.due_at = '' THEN NULL
        WHEN now()::date > to_date(r.due_at, 'YYYY-MM-DD') THEN TRUE
        ELSE FALSE
    END AS overdue
FROM public.expert_reviews r;
