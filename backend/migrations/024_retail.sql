-- Retail POS (EduMetrics parity, Phase 6c).
--
-- The counter sells from the same stock ledger as the school shop: a sale
-- writes its stock-out rows to inventory_movements and its money row to
-- retail_till_movements in one transaction. The till balance is the fold of
-- the ledger, never a stored column.

CREATE TABLE IF NOT EXISTS retail_discounts (
    id           TEXT PRIMARY KEY,
    name         TEXT NOT NULL,
    kind         TEXT NOT NULL CHECK (kind IN ('percent', 'amount')),
    value        INTEGER NOT NULL CHECK (value > 0),
    min_subtotal INTEGER NOT NULL DEFAULT 0 CHECK (min_subtotal >= 0),
    active       BOOLEAN NOT NULL DEFAULT TRUE,
    starts_at    TEXT NOT NULL DEFAULT '',
    ends_at      TEXT NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS retail_discounts_name_uq
    ON retail_discounts (lower(name));

CREATE TABLE IF NOT EXISTS retail_till_movements (
    id          TEXT PRIMARY KEY,
    sale_id     TEXT NOT NULL DEFAULT '',
    direction   TEXT NOT NULL CHECK (direction IN ('in', 'out')),
    method      TEXT NOT NULL,
    amount      INTEGER NOT NULL CHECK (amount >= 0),
    reference   TEXT NOT NULL DEFAULT '',
    recorded_by TEXT NOT NULL DEFAULT '',
    at          TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS retail_till_sale_idx
    ON retail_till_movements (sale_id);
CREATE INDEX IF NOT EXISTS retail_till_at_idx
    ON retail_till_movements (at);

-- lines is the price snapshot at the counter, like inventory_sales: a later
-- catalogue or promotion change must not rewrite what a customer paid.
CREATE TABLE IF NOT EXISTS retail_sales (
    id               TEXT PRIMARY KEY,
    reference        TEXT NOT NULL DEFAULT '',
    note             TEXT NOT NULL DEFAULT '',
    customer         TEXT NOT NULL DEFAULT '',
    student_id       TEXT NOT NULL DEFAULT '',
    lines            JSONB NOT NULL DEFAULT '[]'::jsonb,
    subtotal         INTEGER NOT NULL DEFAULT 0,
    line_discount    INTEGER NOT NULL DEFAULT 0,
    basket_discount  INTEGER NOT NULL DEFAULT 0,
    discount         INTEGER NOT NULL DEFAULT 0,
    total            INTEGER NOT NULL DEFAULT 0,
    method           TEXT NOT NULL DEFAULT 'cash',
    amount_paid      INTEGER NOT NULL DEFAULT 0,
    change           INTEGER NOT NULL DEFAULT 0,
    status           TEXT NOT NULL DEFAULT 'completed',
    till_movement_id TEXT NOT NULL DEFAULT '',
    sold_by          TEXT NOT NULL DEFAULT '',
    at               TEXT NOT NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS retail_sales_at_idx ON retail_sales (at);
CREATE INDEX IF NOT EXISTS retail_sales_student_idx ON retail_sales (student_id);
