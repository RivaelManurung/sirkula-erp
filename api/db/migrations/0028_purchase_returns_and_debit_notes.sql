-- +goose Up

-- 8. Retur pembelian (PUR-06) & nota debit/kredit harga (PUR-19)
CREATE TABLE IF NOT EXISTS purchase_return (
    id text PRIMARY KEY,
    number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    vendor_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    receipt_id text NOT NULL REFERENCES goods_receipt(id) ON DELETE RESTRICT,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    bill_id text REFERENCES vendor_bill(id) ON DELETE RESTRICT,
    reason text NOT NULL,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    notes text,
    cancel_reason text,
    period_id text REFERENCES accounting_period(id) ON DELETE RESTRICT,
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
    CONSTRAINT purchase_return_status_chk CHECK (status IN ('draft', 'pending_approval', 'approved', 'posted', 'cancelled'))
);

CREATE INDEX IF NOT EXISTS purchase_return_receipt_idx ON purchase_return(receipt_id);

CREATE TABLE IF NOT EXISTS purchase_return_line (
    id text PRIMARY KEY,
    return_id text NOT NULL REFERENCES purchase_return(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    receipt_line_id text NOT NULL REFERENCES goods_receipt_line(id) ON DELETE RESTRICT,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    conversion_factor numeric(20,9) NOT NULL DEFAULT 1.000000000,
    qty numeric(20,6) NOT NULL CHECK (qty > 0),
    base_qty numeric(20,6) NOT NULL DEFAULT 0.000000,
    unit_cost numeric(20,6) NOT NULL DEFAULT 0.000000,
    stock_value numeric(20,2) NOT NULL DEFAULT 0.00,
    net_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    total_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    grni_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    billed boolean NOT NULL DEFAULT false,
    bill_line_id text,
    tax_code_id text,
    tax_rate_percent numeric(10,4) NOT NULL DEFAULT 0.0000,
    dpp_numerator integer NOT NULL DEFAULT 1,
    dpp_denominator integer NOT NULL DEFAULT 1,
    notes text,
    UNIQUE (return_id, line_no)
);

CREATE TABLE IF NOT EXISTS debit_note (
    id text PRIMARY KEY,
    number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    vendor_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    bill_id text REFERENCES vendor_bill(id) ON DELETE RESTRICT,
    direction text NOT NULL,
    reason text NOT NULL,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    subtotal numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_total numeric(20,2) NOT NULL DEFAULT 0.00,
    grand_total numeric(20,2) NOT NULL DEFAULT 0.00,
    period_id text REFERENCES accounting_period(id) ON DELETE RESTRICT,
    notes text,
    cancel_reason text,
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
    CONSTRAINT debit_note_direction_chk CHECK (direction IN ('debit', 'credit')),
    CONSTRAINT debit_note_status_chk CHECK (status IN ('draft', 'pending_approval', 'approved', 'posted', 'cancelled'))
);

CREATE TABLE IF NOT EXISTS debit_note_line (
    id text PRIMARY KEY,
    debit_note_id text NOT NULL REFERENCES debit_note(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    description text NOT NULL,
    item_id text REFERENCES item(id) ON DELETE RESTRICT,
    qty numeric(20,6) NOT NULL DEFAULT 1.000000,
    unit_price numeric(20,6) NOT NULL DEFAULT 0.000000,
    tax_code_id text REFERENCES tax_code(id) ON DELETE RESTRICT,
    tax_rate_id text,
    tax_treatment text,
    price_inclusive boolean NOT NULL DEFAULT false,
    tax_rate_percent numeric(10,4) NOT NULL DEFAULT 0.0000,
    dpp_numerator integer NOT NULL DEFAULT 1,
    dpp_denominator integer NOT NULL DEFAULT 1,
    tax_base numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    line_net numeric(20,2) NOT NULL DEFAULT 0.00,
    line_total numeric(20,2) NOT NULL DEFAULT 0.00,
    UNIQUE (debit_note_id, line_no)
);

-- +goose Down
SELECT 1;
