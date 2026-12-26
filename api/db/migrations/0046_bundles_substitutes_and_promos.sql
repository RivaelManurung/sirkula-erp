-- +goose Up

-- 5. Paket jual / bundle (MD-17)
CREATE TABLE IF NOT EXISTS item_bundle (
    id text PRIMARY KEY,
    item_id text NOT NULL UNIQUE REFERENCES item(id) ON DELETE RESTRICT,
    name text NOT NULL,
    active boolean NOT NULL DEFAULT true,
    notes text,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS item_bundle_component (
    id text PRIMARY KEY,
    bundle_id text NOT NULL REFERENCES item_bundle(id) ON DELETE CASCADE,
    component_item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    qty numeric(20,6) NOT NULL,
    UNIQUE (bundle_id, component_item_id),
    CONSTRAINT bundle_comp_qty_chk CHECK (qty > 0)
);

-- 6. Barang pengganti (MD-18)
CREATE TABLE IF NOT EXISTS item_substitute (
    id text PRIMARY KEY,
    item_id text NOT NULL REFERENCES item(id) ON DELETE CASCADE,
    substitute_item_id text NOT NULL REFERENCES item(id) ON DELETE CASCADE,
    is_bidirectional boolean NOT NULL DEFAULT false,
    priority integer NOT NULL DEFAULT 1,
    notes text,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (item_id, substitute_item_id),
    CONSTRAINT item_sub_self_chk CHECK (item_id <> substitute_item_id)
);

-- 7. Kode barang pemasok/pelanggan (MD-19)
CREATE TABLE IF NOT EXISTS partner_item_code (
    id text PRIMARY KEY,
    party_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    kind text NOT NULL DEFAULT 'customer',
    partner_sku text NOT NULL,
    partner_name text,
    notes text,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (party_id, item_id, kind),
    CONSTRAINT partner_item_kind_chk CHECK (kind IN ('customer', 'supplier'))
);

-- 8. Aturan promo (SAL-13)
CREATE TABLE IF NOT EXISTS promo_rule (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    promo_type text NOT NULL,
    branch_id text REFERENCES branch(id) ON DELETE RESTRICT,
    item_id text REFERENCES item(id) ON DELETE RESTRICT,
    min_qty numeric(20,6) NOT NULL DEFAULT 0.000000,
    min_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    discount_percent numeric(10,4) NOT NULL DEFAULT 0.0000,
    discount_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    free_item_id text REFERENCES item(id) ON DELETE RESTRICT,
    free_qty numeric(20,6) NOT NULL DEFAULT 0.000000,
    priority integer NOT NULL DEFAULT 10,
    stackable boolean NOT NULL DEFAULT false,
    start_date date NOT NULL,
    end_date date,
    active boolean NOT NULL DEFAULT true,
    notes text,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT promo_type_chk CHECK (promo_type IN ('percent_discount', 'fixed_discount', 'free_item'))
);

-- 9. Rakit / pecah / repack (MFG-07)
CREATE TABLE IF NOT EXISTS repack_order (
    id text PRIMARY KEY,
    number text,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    total_in_value numeric(20,2) NOT NULL DEFAULT 0.00,
    total_out_value numeric(20,2) NOT NULL DEFAULT 0.00,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    notes text,
    cancel_reason text,
    created_by text NOT NULL,
    posted_by text,
    posted_at timestamptz,
    cancelled_by text,
    cancelled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT repack_status_chk CHECK (status IN ('draft', 'posted', 'cancelled'))
);

CREATE INDEX IF NOT EXISTS repack_branch_status_idx ON repack_order(branch_id, status);

CREATE TABLE IF NOT EXISTS repack_line (
    id text PRIMARY KEY,
    repack_id text NOT NULL REFERENCES repack_order(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    direction text NOT NULL,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    qty numeric(20,6) NOT NULL,
    base_qty numeric(20,6) NOT NULL,
    unit_cost numeric(20,6) NOT NULL DEFAULT 0.000000,
    value_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    batch_no text,
    expiry_date date,
    serial_no text,
    UNIQUE (repack_id, line_no),
    CONSTRAINT repack_line_dir_chk CHECK (direction IN ('in', 'out')),
    CONSTRAINT repack_line_qty_chk CHECK (qty > 0 AND base_qty > 0)
);

-- +goose Down
SELECT 1;
