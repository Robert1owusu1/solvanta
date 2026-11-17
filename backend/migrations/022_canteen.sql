-- Phase 6a — Canteen.
--
-- A pupil's canteen purse is derived from an append-only ledger: every row is
-- a credit (top-up, refund) or a debit (term fee, purchase). No balance column
-- exists, deliberately — the sum of the ledger is the only truth, so a replayed
-- write can never double-spend and two readers can never disagree.
--
-- Money is whole GHS integers, matching invoices/payments. Additive and
-- idempotent.

CREATE TABLE IF NOT EXISTS canteen_accounts (
    id         TEXT PRIMARY KEY,
    student_id TEXT NOT NULL,
    class_id   TEXT NOT NULL DEFAULT '',
    term       TEXT NOT NULL DEFAULT '',
    term_fee   INTEGER NOT NULL DEFAULT 0 CHECK (term_fee >= 0),
    status     TEXT NOT NULL DEFAULT 'active'
               CHECK (status IN ('active','closed')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- One purse per pupil per term: initialising a class twice must not open
    -- a second account (or post the term fee twice).
    UNIQUE (student_id, term)
);
CREATE INDEX IF NOT EXISTS canteen_accounts_term_idx
    ON canteen_accounts (term, class_id);

CREATE TABLE IF NOT EXISTS canteen_transactions (
    id          TEXT PRIMARY KEY,
    account_id  TEXT NOT NULL REFERENCES canteen_accounts(id) ON DELETE CASCADE,
    student_id  TEXT NOT NULL DEFAULT '',
    term        TEXT NOT NULL DEFAULT '',
    kind        TEXT NOT NULL
                CHECK (kind IN ('charge','topup','purchase','refund','adjustment')),
    direction   TEXT NOT NULL CHECK (direction IN ('credit','debit')),
    amount      INTEGER NOT NULL CHECK (amount > 0),
    method      TEXT,
    reference   TEXT,
    note        TEXT,
    recorded_by TEXT,
    at          TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS canteen_transactions_account_idx
    ON canteen_transactions (account_id, at DESC);
CREATE INDEX IF NOT EXISTS canteen_transactions_term_idx
    ON canteen_transactions (term, at DESC);
CREATE INDEX IF NOT EXISTS canteen_transactions_method_idx
    ON canteen_transactions (kind, method);

-- The term's opening charge per class (or '*', the whole school).
CREATE TABLE IF NOT EXISTS canteen_term_fees (
    id         TEXT PRIMARY KEY,
    class_id   TEXT NOT NULL DEFAULT '*',
    term       TEXT NOT NULL DEFAULT '',
    amount     INTEGER NOT NULL DEFAULT 0 CHECK (amount >= 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (class_id, term)
);
