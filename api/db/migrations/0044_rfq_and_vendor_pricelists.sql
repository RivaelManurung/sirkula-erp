-- +goose Up

-- 2. RFQ & perbandingan pemasok (PUR-09)
CREATE TABLE IF NOT EXISTS rfq (
    id text PRIMARY KEY,
    number text,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    due_date date,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    notes text,
    awarded_vendor_id text REFERENCES party(id) ON DELETE RESTRICT,
    awarded_po_id text REFERENCES purchase_order(id) ON DELETE RESTRICT,
    cancel_reason text,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT rfq_status_chk CHECK (status IN ('draft', 'sent', 'awarded', 'cancelled'))
);

CREATE INDEX IF NOT EXISTS rfq_branch_status_idx ON rfq(branch_id, status);

CREATE TABLE IF NOT EXISTS rfq_line (
    id text PRIMARY KEY,
    rfq_id text NOT NULL REFERENCES rfq(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    warehouse_id text REFERENCES warehouse(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    qty numeric(20,6) NOT NULL,
    notes text,
    UNIQUE (rfq_id, line_no),
    CONSTRAINT rfq_line_qty_chk CHECK (qty > 0)
);

CREATE TABLE IF NOT EXISTS rfq_vendor (
    id text PRIMARY KEY,
    rfq_id text NOT NULL REFERENCES rfq(id) ON DELETE CASCADE,
    vendor_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    sent_at timestamptz,
    UNIQUE (rfq_id, vendor_id)
);

CREATE TABLE IF NOT EXISTS rfq_quote (
    id text PRIMARY KEY,
    rfq_id text NOT NULL REFERENCES rfq(id) ON DELETE CASCADE,
    vendor_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    quote_date date NOT NULL,
    lead_time_days integer NOT NULL DEFAULT 0,
    payment_terms text,
    total_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    notes text,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (rfq_id, vendor_id)
);

CREATE TABLE IF NOT EXISTS rfq_quote_line (
    id text PRIMARY KEY,
    quote_id text NOT NULL REFERENCES rfq_quote(id) ON DELETE CASCADE,
    rfq_line_id text NOT NULL REFERENCES rfq_line(id) ON DELETE CASCADE,
    unit_price numeric(20,6) NOT NULL DEFAULT 0.000000,
    line_total numeric(20,2) NOT NULL DEFAULT 0.00,
    lead_time_days integer NOT NULL DEFAULT 0,
    notes text,
    UNIQUE (quote_id, rfq_line_id),
    CONSTRAINT rfq_quote_line_price_chk CHECK (unit_price >= 0)
);

-- 3. Daftar harga pemasok (PUR-10)
CREATE TABLE IF NOT EXISTS vendor_price_list (
    id text PRIMARY KEY,
    vendor_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    code text NOT NULL,
    name text NOT NULL,
    currency text NOT NULL DEFAULT 'IDR',
    effective_from date NOT NULL,
    effective_to date,
    active boolean NOT NULL DEFAULT true,
    notes text,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (vendor_id, code)
);

CREATE TABLE IF NOT EXISTS vendor_price_list_line (
    id text PRIMARY KEY,
    price_list_id text NOT NULL REFERENCES vendor_price_list(id) ON DELETE CASCADE,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    min_qty numeric(20,6) NOT NULL DEFAULT 1.000000,
    unit_price numeric(20,6) NOT NULL DEFAULT 0.000000,
    lead_time_days integer NOT NULL DEFAULT 0,
    UNIQUE (price_list_id, item_id, uom_id, min_qty),
    CONSTRAINT vpl_line_price_chk CHECK (unit_price >= 0),
    CONSTRAINT vpl_line_qty_chk CHECK (min_qty > 0)
);

-- +goose Down
SELECT 1;
