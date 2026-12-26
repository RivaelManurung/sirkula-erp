-- +goose Up

-- 4. Permintaan pembelian (PUR-01)
CREATE TABLE IF NOT EXISTS purchase_request (
    id text PRIMARY KEY,
    number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    needed_date date,
    requester_id text NOT NULL,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    notes text,
    terms_template_id text,
    terms_text text,
    cancel_reason text,
    created_by text NOT NULL,
    approved_by text,
    approved_at timestamptz,
    posted_by text,
    posted_at timestamptz,
    cancelled_by text,
    cancelled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT purchase_request_status_chk CHECK (status IN ('draft', 'pending_approval', 'approved', 'posted', 'cancelled'))
);

CREATE INDEX IF NOT EXISTS purchase_request_branch_idx ON purchase_request(branch_id, doc_date);

CREATE TABLE IF NOT EXISTS purchase_request_line (
    id text PRIMARY KEY,
    request_id text NOT NULL REFERENCES purchase_request(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    item_id text REFERENCES item(id) ON DELETE RESTRICT,
    description text NOT NULL,
    uom_id text REFERENCES uom(id) ON DELETE RESTRICT,
    qty numeric(20,6) NOT NULL CHECK (qty > 0),
    notes text,
    UNIQUE (request_id, line_no)
);

-- 5. Purchase order (PUR-02, PUR-14, PUR-17, ADM-26, TAX-02)
CREATE TABLE IF NOT EXISTS purchase_order (
    id text PRIMARY KEY,
    number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    vendor_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    payment_term_id text REFERENCES payment_term(id) ON DELETE RESTRICT,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    purchase_request_id text REFERENCES purchase_request(id) ON DELETE SET NULL,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    currency text NOT NULL DEFAULT 'IDR',
    exchange_rate numeric(20,8) NOT NULL DEFAULT 1.00000000,
    subtotal numeric(20,2) NOT NULL DEFAULT 0.00,
    discount_total numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_total numeric(20,2) NOT NULL DEFAULT 0.00,
    charges_total numeric(20,2) NOT NULL DEFAULT 0.00,
    grand_total numeric(20,2) NOT NULL DEFAULT 0.00,
    short_closed boolean NOT NULL DEFAULT false,
    short_close_reason text,
    short_closed_by text,
    short_closed_at timestamptz,
    terms_template_id text,
    terms_text text,
    notes text,
    cancel_reason text,
    period_id text REFERENCES accounting_period(id) ON DELETE RESTRICT,
    amended_from_id text,
    print_count integer NOT NULL DEFAULT 0,
    created_by text NOT NULL,
    approved_by text,
    approved_at timestamptz,
    posted_by text,
    posted_at timestamptz,
    cancelled_by text,
    cancelled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT purchase_order_status_chk CHECK (status IN ('draft', 'pending_approval', 'approved', 'posted', 'cancelled'))
);

CREATE INDEX IF NOT EXISTS purchase_order_branch_idx ON purchase_order(branch_id, doc_date);

CREATE INDEX IF NOT EXISTS purchase_order_vendor_idx ON purchase_order(vendor_id);

CREATE TABLE IF NOT EXISTS purchase_order_line (
    id text PRIMARY KEY,
    po_id text NOT NULL REFERENCES purchase_order(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    description text,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    conversion_factor numeric(20,9) NOT NULL DEFAULT 1.000000000,
    qty numeric(20,6) NOT NULL CHECK (qty > 0),
    qty_received numeric(20,6) NOT NULL DEFAULT 0.000000,
    qty_billed numeric(20,6) NOT NULL DEFAULT 0.000000,
    qty_returned numeric(20,6) NOT NULL DEFAULT 0.000000,
    unit_price numeric(20,6) NOT NULL CHECK (unit_price >= 0),
    discount_percent numeric(7,4) NOT NULL DEFAULT 0.0000,
    tax_code_id text REFERENCES tax_code(id) ON DELETE RESTRICT,
    tax_rate_id text,
    tax_treatment text,
    price_inclusive boolean NOT NULL DEFAULT false,
    tax_rate_percent numeric(10,4) NOT NULL DEFAULT 0.0000,
    dpp_numerator integer NOT NULL DEFAULT 1,
    dpp_denominator integer NOT NULL DEFAULT 1,
    tax_base numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    line_subtotal numeric(20,2) NOT NULL DEFAULT 0.00,
    line_discount numeric(20,2) NOT NULL DEFAULT 0.00,
    line_net numeric(20,2) NOT NULL DEFAULT 0.00,
    line_total numeric(20,2) NOT NULL DEFAULT 0.00,
    source_line_id text,
    warehouse_id text REFERENCES warehouse(id) ON DELETE RESTRICT,
    notes text,
    UNIQUE (po_id, line_no)
);

CREATE TABLE IF NOT EXISTS purchase_order_charge (
    id text PRIMARY KEY,
    po_id text NOT NULL REFERENCES purchase_order(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    description text NOT NULL,
    amount numeric(20,2) NOT NULL CHECK (amount > 0),
    adds_to_stock boolean NOT NULL DEFAULT true,
    adds_to_payable boolean NOT NULL DEFAULT true,
    account_id text REFERENCES account(id) ON DELETE RESTRICT,
    UNIQUE (po_id, line_no)
);

ALTER TABLE purchase_order ADD COLUMN IF NOT EXISTS custom jsonb NOT NULL DEFAULT '{}'::jsonb;

ALTER TABLE purchase_order DROP CONSTRAINT IF EXISTS purchase_order_custom_is_object;

ALTER TABLE purchase_order ADD CONSTRAINT purchase_order_custom_is_object CHECK (jsonb_typeof(custom) = 'object');

ALTER TABLE purchase_order DROP CONSTRAINT IF EXISTS purchase_order_custom_max_size;

ALTER TABLE purchase_order ADD CONSTRAINT purchase_order_custom_max_size CHECK (pg_column_size(custom) <= 65536);

-- +goose Down
SELECT 1;
