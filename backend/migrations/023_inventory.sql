-- Inventory (EduMetrics parity, Phase 6b).
--
-- On-hand stock is never a column: it is the sum of inventory_movements.
-- A sale writes its stock-out movements in the same transaction as the sale,
-- so a replayed sale cannot take the goods twice.

CREATE TABLE IF NOT EXISTS inventory_categories (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    active      BOOLEAN NOT NULL DEFAULT TRUE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS inventory_categories_name_uq
    ON inventory_categories (lower(name));

CREATE TABLE IF NOT EXISTS inventory_products (
    id            TEXT PRIMARY KEY,
    sku           TEXT NOT NULL DEFAULT '',
    name          TEXT NOT NULL,
    category_id   TEXT NOT NULL DEFAULT '',
    unit          TEXT NOT NULL DEFAULT '',
    cost_price    INTEGER NOT NULL DEFAULT 0,
    sale_price    INTEGER NOT NULL DEFAULT 0,
    reorder_level INTEGER NOT NULL DEFAULT 0,
    active        BOOLEAN NOT NULL DEFAULT TRUE,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS inventory_products_sku_uq
    ON inventory_products (lower(sku)) WHERE sku <> '';
CREATE INDEX IF NOT EXISTS inventory_products_category_idx
    ON inventory_products (category_id);

CREATE TABLE IF NOT EXISTS inventory_batches (
    id          TEXT PRIMARY KEY,
    product_id  TEXT NOT NULL,
    batch_no    TEXT NOT NULL,
    unit_cost   INTEGER NOT NULL DEFAULT 0,
    received_at TEXT NOT NULL,
    expiry_date TEXT NOT NULL DEFAULT '',
    note        TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS inventory_batches_product_idx
    ON inventory_batches (product_id);

-- direction + quantity are the only stock facts. reason explains why, and
-- reference ties a movement to its sale or batch.
CREATE TABLE IF NOT EXISTS inventory_movements (
    id          TEXT PRIMARY KEY,
    product_id  TEXT NOT NULL,
    batch_id    TEXT NOT NULL DEFAULT '',
    direction   TEXT NOT NULL CHECK (direction IN ('in', 'out')),
    quantity    INTEGER NOT NULL CHECK (quantity > 0),
    reason      TEXT NOT NULL,
    reference   TEXT NOT NULL DEFAULT '',
    note        TEXT NOT NULL DEFAULT '',
    recorded_by TEXT NOT NULL DEFAULT '',
    at          TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS inventory_movements_product_idx
    ON inventory_movements (product_id, at);
CREATE INDEX IF NOT EXISTS inventory_movements_batch_idx
    ON inventory_movements (batch_id);

CREATE TABLE IF NOT EXISTS inventory_groups (
    id           TEXT PRIMARY KEY,
    name         TEXT NOT NULL,
    product_ids  JSONB NOT NULL DEFAULT '[]'::jsonb,
    discount_pct INTEGER NOT NULL DEFAULT 0,
    active       BOOLEAN NOT NULL DEFAULT TRUE,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS inventory_discounts (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    scope      TEXT NOT NULL CHECK (scope IN ('product', 'category', 'group')),
    target_id  TEXT NOT NULL,
    percent    INTEGER NOT NULL CHECK (percent BETWEEN 0 AND 100),
    active     BOOLEAN NOT NULL DEFAULT TRUE,
    starts_at  TEXT NOT NULL DEFAULT '',
    ends_at    TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS inventory_discounts_target_idx
    ON inventory_discounts (scope, target_id);

-- lines is the price snapshot at the counter: a later catalogue change must
-- not rewrite what a family paid.
CREATE TABLE IF NOT EXISTS inventory_sales (
    id          TEXT PRIMARY KEY,
    reference   TEXT NOT NULL DEFAULT '',
    customer    TEXT NOT NULL DEFAULT '',
    student_id  TEXT NOT NULL DEFAULT '',
    lines       JSONB NOT NULL DEFAULT '[]'::jsonb,
    subtotal    INTEGER NOT NULL DEFAULT 0,
    discount    INTEGER NOT NULL DEFAULT 0,
    total       INTEGER NOT NULL DEFAULT 0,
    method      TEXT NOT NULL DEFAULT 'cash',
    amount_paid INTEGER NOT NULL DEFAULT 0,
    change      INTEGER NOT NULL DEFAULT 0,
    status      TEXT NOT NULL DEFAULT 'completed',
    sold_by     TEXT NOT NULL DEFAULT '',
    at          TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS inventory_sales_at_idx ON inventory_sales (at);
