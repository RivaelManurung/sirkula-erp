-- +goose Up

CREATE TABLE IF NOT EXISTS batch (
    id text PRIMARY KEY,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    batch_no text NOT NULL,
    mfg_date date,
    expiry_date date,
    supplier_id text REFERENCES party(id) ON DELETE SET NULL,
    source_receipt_id text,
    quality_status text NOT NULL DEFAULT 'tersedia',
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (item_id, batch_no),
    CONSTRAINT batch_quality_chk CHECK (quality_status IN ('tersedia', 'ditahan', 'ditolak'))
);

CREATE INDEX IF NOT EXISTS batch_item_expiry_idx ON batch(item_id, expiry_date);

CREATE TABLE IF NOT EXISTS serial (
    id text PRIMARY KEY,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    serial_no text NOT NULL,
    batch_id text REFERENCES batch(id) ON DELETE RESTRICT,
    warehouse_id text REFERENCES warehouse(id) ON DELETE RESTRICT,
    status text NOT NULL DEFAULT 'di_gudang',
    quality_status text NOT NULL DEFAULT 'tersedia',
    unit_cost_in numeric(20,6) NOT NULL DEFAULT 0.000000,
    supplier_id text REFERENCES party(id) ON DELETE SET NULL,
    customer_id text REFERENCES party(id) ON DELETE SET NULL,
    warranty_until date,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (item_id, serial_no),
    CONSTRAINT serial_status_chk CHECK (status IN ('di_gudang', 'dalam_perjalanan', 'terkirim', 'terpakai', 'dimusnahkan')),
    CONSTRAINT serial_quality_chk CHECK (quality_status IN ('tersedia', 'ditahan', 'ditolak'))
);

CREATE INDEX IF NOT EXISTS serial_item_wh_idx ON serial(item_id, warehouse_id);

CREATE TABLE IF NOT EXISTS doc_line_allocation (
    id text PRIMARY KEY,
    doc_type text NOT NULL,
    doc_line_id text NOT NULL,
    batch_id text REFERENCES batch(id) ON DELETE RESTRICT,
    serial_id text REFERENCES serial(id) ON DELETE RESTRICT,
    batch_no text,
    serial_no text,
    mfg_date date,
    expiry_date date,
    base_qty numeric(20,6) NOT NULL CHECK (base_qty > 0),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS doc_line_alloc_line_idx ON doc_line_allocation(doc_type, doc_line_id);

-- +goose Down
SELECT 1;
