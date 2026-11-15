-- Phase 2 — Finance.
--
-- School configuration (fee type catalogue, published fee structures) and
-- invoice voiding. Money stays in whole GHS integers, matching the payments /
-- invoices tables and the client's int amounts. Additive and idempotent.

-- The finance-only seat. An accountant manages fees (and, from Phase 6,
-- canteen/inventory) and is refused academic data by the API.
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_role_check;
ALTER TABLE users ADD CONSTRAINT users_role_check CHECK (role IN
    ('superAdmin','schoolAdmin','headteacher','teacher','parent','student','staff',
     'educationAuthority','contentEditor','accountant'));

-- Reusable charge definitions: tuition, feeding, PTA levy, exam fee …
-- default_amount is a starting point for bulk generation, not a cap.
CREATE TABLE IF NOT EXISTS fee_types (
    id             TEXT PRIMARY KEY,
    name           TEXT NOT NULL,
    default_amount INTEGER NOT NULL DEFAULT 0 CHECK (default_amount >= 0),
    applies_to     TEXT NOT NULL DEFAULT 'all'
                   CHECK (applies_to IN ('all','class','student')),
    class_id       TEXT,
    description    TEXT,
    active         BOOLEAN NOT NULL DEFAULT TRUE,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS fee_types_active_idx ON fee_types (active, name);

-- Published fee structures: a reusable charge offered to a class (or '*', the
-- whole school) for a term. An invoice is generated from these; the structure
-- is not itself a bill.
CREATE TABLE IF NOT EXISTS fee_structures (
    id               TEXT PRIMARY KEY,
    name             TEXT NOT NULL,
    class_id         TEXT NOT NULL DEFAULT '*',
    amount           INTEGER NOT NULL DEFAULT 0 CHECK (amount >= 0),
    term             TEXT NOT NULL DEFAULT '',
    due_date         DATE,
    fee_type_id      TEXT REFERENCES fee_types(id) ON DELETE SET NULL,
    academic_year_id TEXT NOT NULL DEFAULT '',
    active           BOOLEAN NOT NULL DEFAULT TRUE,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS fee_structures_term_idx ON fee_structures (term, class_id);
CREATE INDEX IF NOT EXISTS fee_structures_type_idx ON fee_structures (fee_type_id);

-- Voiding is a recorded decision, never a delete: the invoice and its payment
-- history remain for the audit chain, while balances and analytics exclude it.
-- A void is refused once a payment has been recorded (money must be reversed,
-- not erased).
ALTER TABLE invoices ADD COLUMN IF NOT EXISTS voided BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE invoices ADD COLUMN IF NOT EXISTS voided_at TEXT;
ALTER TABLE invoices ADD COLUMN IF NOT EXISTS void_reason TEXT;
CREATE INDEX IF NOT EXISTS invoices_voided_idx ON invoices (voided, term);
