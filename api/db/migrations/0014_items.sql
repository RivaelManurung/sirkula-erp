-- +goose Up

CREATE TABLE IF NOT EXISTS item_category (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    parent_id text REFERENCES item_category(id) ON DELETE RESTRICT,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS uom (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    is_integer_only boolean NOT NULL DEFAULT false,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS item (
    id text PRIMARY KEY,
    sku text NOT NULL UNIQUE,
    name text NOT NULL,
    category_id text REFERENCES item_category(id) ON DELETE RESTRICT,
    item_type text NOT NULL DEFAULT 'stock',
    base_uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    purchase_uom_id text REFERENCES uom(id) ON DELETE RESTRICT,
    sales_uom_id text REFERENCES uom(id) ON DELETE RESTRICT,
    has_batch boolean NOT NULL DEFAULT false,
    has_serial boolean NOT NULL DEFAULT false,
    has_expiry boolean NOT NULL DEFAULT false,
    brand text,
    manufacturer text,
    part_number text,
    weight numeric(20,6),
    shelf_life_days integer,
    lead_time_days integer,
    warranty_days integer,
    tax_category text,
    min_shelf_life_days integer NOT NULL DEFAULT 0,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT item_type_chk CHECK (item_type IN ('stock', 'service')),
    CONSTRAINT item_expiry_requires_batch_chk CHECK (NOT has_expiry OR has_batch),
    CONSTRAINT item_service_no_tracking_chk CHECK (item_type = 'stock' OR (NOT has_batch AND NOT has_serial AND NOT has_expiry))
);

CREATE INDEX IF NOT EXISTS item_category_idx ON item(category_id);

CREATE TABLE IF NOT EXISTS item_uom (
    id text PRIMARY KEY,
    item_id text NOT NULL REFERENCES item(id) ON DELETE CASCADE,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    conversion_factor numeric(20,9) NOT NULL CHECK (conversion_factor > 0),
    UNIQUE (item_id, uom_id)
);

CREATE TABLE IF NOT EXISTS item_barcode (
    id text PRIMARY KEY,
    item_id text NOT NULL REFERENCES item(id) ON DELETE CASCADE,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    barcode text NOT NULL UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS item_barcode_item_idx ON item_barcode(item_id);

-- =========================================================================
-- 1. Item & Sales Settings Extensions (INV-26, SAL-03, SAL-04, SAL-10, SAL-23, SAL-26, SAL-27, SAL-29)
-- =========================================================================
ALTER TABLE item
    ADD COLUMN IF NOT EXISTS min_shelf_life_days integer NOT NULL DEFAULT 0 CHECK (min_shelf_life_days >= 0);

-- 9. Stok minimum (INV-08)
ALTER TABLE item
    ADD COLUMN IF NOT EXISTS min_stock_qty numeric(20,6) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS reorder_qty numeric(20,6) NOT NULL DEFAULT 0;

-- =========================================================================
-- Phase F5: Distribusi Lanjutan
-- INV-09, PUR-09, PUR-10, PUR-12
-- MD-12, MD-17, MD-18, MD-19, SAL-13, MFG-07
-- SAL-16, SAL-17, SAL-18, INV-13, INV-14
-- POS-01..POS-07
-- SAL-19, ADM-15, DOC-07
-- =========================================================================

-- 1. Item extensions for variants (MD-12), bundles (MD-17), restock max (INV-09), volume (PUR-12)
ALTER TABLE item
    ADD COLUMN IF NOT EXISTS max_stock_qty numeric(20,6) NOT NULL DEFAULT 0.000000,
    ADD COLUMN IF NOT EXISTS volume numeric(20,6),
    ADD COLUMN IF NOT EXISTS is_template boolean NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS parent_item_id text REFERENCES item(id) ON DELETE RESTRICT,
    ADD COLUMN IF NOT EXISTS variant_attributes jsonb NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN IF NOT EXISTS is_bundle boolean NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS default_sales_price numeric(20,2) NOT NULL DEFAULT 0.00;

CREATE INDEX IF NOT EXISTS item_parent_idx ON item(parent_item_id);

-- =============================================================================
-- F6.5 Custom Field JSONB, API Token & Webhook (ADM-16..ADM-18, AC-20..AC-27)
-- =============================================================================

ALTER TABLE item ADD COLUMN IF NOT EXISTS custom jsonb NOT NULL DEFAULT '{}'::jsonb;

ALTER TABLE item DROP CONSTRAINT IF EXISTS item_custom_is_object;

ALTER TABLE item ADD CONSTRAINT item_custom_is_object CHECK (jsonb_typeof(custom) = 'object');

ALTER TABLE item DROP CONSTRAINT IF EXISTS item_custom_max_size;

ALTER TABLE item ADD CONSTRAINT item_custom_max_size CHECK (pg_column_size(custom) <= 65536);

-- +goose Down
SELECT 1;
