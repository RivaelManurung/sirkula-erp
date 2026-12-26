-- +goose Up

-- 7. Potongan PPh (TAX-03) & tagihan pemasok (PUR-04, PUR-05, PUR-08, PUR-15)
CREATE TABLE IF NOT EXISTS withholding_tax (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    rate_percent numeric(10,4) NOT NULL CHECK (rate_percent >= 0),
    account_id text NOT NULL REFERENCES account(id) ON DELETE RESTRICT,
    effective_from date NOT NULL,
    effective_to date,
    verified boolean NOT NULL DEFAULT false,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS vendor_bill (
    id text PRIMARY KEY,
    number text UNIQUE,
    vendor_bill_no text NOT NULL,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    vendor_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    po_id text REFERENCES purchase_order(id) ON DELETE RESTRICT,
    payment_term_id text REFERENCES payment_term(id) ON DELETE RESTRICT,
    due_date date,
    currency text NOT NULL DEFAULT 'IDR',
    exchange_rate numeric(20,8) NOT NULL DEFAULT 1.00000000,
    status text NOT NULL DEFAULT 'draft',
    match_status text NOT NULL DEFAULT 'cocok',
    match_notes text,
    version integer NOT NULL DEFAULT 1,
    payment_hold boolean NOT NULL DEFAULT false,
    payment_hold_reason text,
    withholding_type_id text REFERENCES withholding_tax(id) ON DELETE RESTRICT,
    withholding_base numeric(20,2) NOT NULL DEFAULT 0.00,
    withholding_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    subtotal numeric(20,2) NOT NULL DEFAULT 0.00,
    discount_total numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_total numeric(20,2) NOT NULL DEFAULT 0.00,
    charges_total numeric(20,2) NOT NULL DEFAULT 0.00,
    grand_total numeric(20,2) NOT NULL DEFAULT 0.00,
    amount_payable numeric(20,2) NOT NULL DEFAULT 0.00,
    terms_template_id text,
    terms_text text,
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
    CONSTRAINT vendor_bill_status_chk CHECK (status IN ('draft', 'pending_approval', 'approved', 'posted', 'cancelled')),
    CONSTRAINT vendor_bill_match_chk CHECK (match_status IN ('cocok', 'selisih', 'tidak_berlaku'))
);

CREATE UNIQUE INDEX IF NOT EXISTS vendor_bill_vendor_no_uq ON vendor_bill(vendor_id, lower(vendor_bill_no));

CREATE INDEX IF NOT EXISTS vendor_bill_branch_idx ON vendor_bill(branch_id, doc_date);

CREATE INDEX IF NOT EXISTS vendor_bill_vendor_idx ON vendor_bill(vendor_id);

CREATE TABLE IF NOT EXISTS vendor_bill_line (
    id text PRIMARY KEY,
    bill_id text NOT NULL REFERENCES vendor_bill(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    item_id text REFERENCES item(id) ON DELETE RESTRICT,
    description text NOT NULL,
    uom_id text REFERENCES uom(id) ON DELETE RESTRICT,
    conversion_factor numeric(20,9) NOT NULL DEFAULT 1.000000000,
    qty numeric(20,6) NOT NULL DEFAULT 0.000000,
    unit_price numeric(20,6) NOT NULL DEFAULT 0.000000,
    discount_percent numeric(7,4) NOT NULL DEFAULT 0.0000,
    account_id text REFERENCES account(id) ON DELETE RESTRICT,
    po_line_id text REFERENCES purchase_order_line(id) ON DELETE RESTRICT,
    receipt_line_id text REFERENCES goods_receipt_line(id) ON DELETE RESTRICT,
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
    grni_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    billed_base_qty numeric(20,6) NOT NULL DEFAULT 0.000000,
    is_service boolean NOT NULL DEFAULT false,
    notes text,
    UNIQUE (bill_id, line_no)
);

CREATE TABLE IF NOT EXISTS vendor_bill_charge (
    id text PRIMARY KEY,
    bill_id text NOT NULL REFERENCES vendor_bill(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    description text NOT NULL,
    amount numeric(20,2) NOT NULL CHECK (amount > 0),
    adds_to_stock boolean NOT NULL DEFAULT false,
    adds_to_payable boolean NOT NULL DEFAULT true,
    account_id text REFERENCES account(id) ON DELETE RESTRICT,
    UNIQUE (bill_id, line_no)
);

-- +goose Down
SELECT 1;
