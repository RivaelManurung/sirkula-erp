-- +goose Up
-- +goose StatementBegin

-- =========================================================================
-- F2 — Pembelian dan Pembayaran Keluar (APR, PUR, FIN, INV-23, DOC, TAX-03)
-- =========================================================================

-- 1. Approval (APR-01, APR-02, APR-08, BR-13)
CREATE TABLE IF NOT EXISTS approval_rule (
    id text PRIMARY KEY,
    doc_type text NOT NULL,
    branch_id text REFERENCES branch(id) ON DELETE RESTRICT,
    min_amount numeric(20,2) NOT NULL DEFAULT 0.00 CHECK (min_amount >= 0),
    role_id text NOT NULL REFERENCES role(id) ON DELETE RESTRICT,
    active boolean NOT NULL DEFAULT true,
    created_by text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS approval_rule_lookup_idx ON approval_rule(doc_type, branch_id, min_amount);

CREATE TABLE IF NOT EXISTS approval_request (
    id text PRIMARY KEY,
    doc_type text NOT NULL,
    doc_id text NOT NULL,
    doc_number text,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    amount numeric(20,2) NOT NULL DEFAULT 0.00,
    rule_id text REFERENCES approval_rule(id) ON DELETE SET NULL,
    required_role_id text NOT NULL REFERENCES role(id) ON DELETE RESTRICT,
    on_approve_status text NOT NULL DEFAULT 'approved',
    status text NOT NULL DEFAULT 'menunggu',
    requested_by text NOT NULL,
    requested_at timestamptz NOT NULL DEFAULT now(),
    decided_by text,
    decided_at timestamptz,
    reason text,
    snapshot jsonb NOT NULL DEFAULT '{}'::jsonb,
    payload jsonb NOT NULL DEFAULT '{}'::jsonb,
    version integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT approval_request_status_chk CHECK (status IN ('menunggu', 'disetujui', 'ditolak', 'dikembalikan', 'kedaluwarsa'))
);
CREATE INDEX IF NOT EXISTS approval_request_doc_idx ON approval_request(doc_type, doc_id);
CREATE UNIQUE INDEX IF NOT EXISTS approval_request_pending_uq ON approval_request(doc_type, doc_id) WHERE status = 'menunggu';

-- 2. Rekening bank kontak (MD-16, APR-08) & pengaturan pemasok (PUR-16, PUR-18)
CREATE TABLE IF NOT EXISTS party_bank_account (
    id text PRIMARY KEY,
    party_id text NOT NULL REFERENCES party(id) ON DELETE CASCADE,
    bank_name text NOT NULL,
    bank_code text,
    account_number text NOT NULL,
    account_holder text NOT NULL,
    branch_name text,
    is_default boolean NOT NULL DEFAULT false,
    active boolean NOT NULL DEFAULT true,
    version integer NOT NULL DEFAULT 1,
    created_by text,
    updated_by text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS party_bank_account_party_idx ON party_bank_account(party_id);

CREATE TABLE IF NOT EXISTS supplier_setting (
    party_id text PRIMARY KEY REFERENCES party(id) ON DELETE CASCADE,
    require_po boolean NOT NULL DEFAULT true,
    require_receipt boolean NOT NULL DEFAULT true,
    match_tolerance numeric(20,2) NOT NULL DEFAULT 0.00 CHECK (match_tolerance >= 0),
    block_type text NOT NULL DEFAULT 'none',
    block_reason text,
    block_until date,
    updated_by text,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT supplier_setting_block_chk CHECK (block_type IN ('none', 'bills', 'payments', 'all'))
);

-- 3. Template syarat & ketentuan (DOC-09)
CREATE TABLE IF NOT EXISTS terms_template (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    content text NOT NULL,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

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

-- 6. Penerimaan barang (PUR-03, INV-27)
CREATE TABLE IF NOT EXISTS goods_receipt (
    id text PRIMARY KEY,
    number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    vendor_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    po_id text REFERENCES purchase_order(id) ON DELETE RESTRICT,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    inspection_warehouse_id text REFERENCES warehouse(id) ON DELETE RESTRICT,
    inspection_required boolean NOT NULL DEFAULT false,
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
    CONSTRAINT goods_receipt_status_chk CHECK (status IN ('draft', 'pending_approval', 'approved', 'posted', 'cancelled'))
);
CREATE INDEX IF NOT EXISTS goods_receipt_po_idx ON goods_receipt(po_id);
CREATE INDEX IF NOT EXISTS goods_receipt_vendor_idx ON goods_receipt(vendor_id);

CREATE TABLE IF NOT EXISTS goods_receipt_line (
    id text PRIMARY KEY,
    receipt_id text NOT NULL REFERENCES goods_receipt(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    po_line_id text REFERENCES purchase_order_line(id) ON DELETE RESTRICT,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    description text,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    conversion_factor numeric(20,9) NOT NULL DEFAULT 1.000000000,
    qty_received numeric(20,6) NOT NULL DEFAULT 0.000000,
    qty_rejected numeric(20,6) NOT NULL DEFAULT 0.000000,
    base_qty numeric(20,6) NOT NULL DEFAULT 0.000000,
    unit_cost numeric(20,6) NOT NULL DEFAULT 0.000000,
    line_value numeric(20,2) NOT NULL DEFAULT 0.00,
    qty_billed numeric(20,6) NOT NULL DEFAULT 0.000000,
    qty_returned numeric(20,6) NOT NULL DEFAULT 0.000000,
    qty_inspected_rejected numeric(20,6) NOT NULL DEFAULT 0.000000,
    inspection_status text NOT NULL DEFAULT 'lulus',
    stock_warehouse_id text REFERENCES warehouse(id) ON DELETE RESTRICT,
    tax_code_id text REFERENCES tax_code(id) ON DELETE RESTRICT,
    tax_rate_id text,
    tax_treatment text,
    price_inclusive boolean NOT NULL DEFAULT false,
    tax_rate_percent numeric(10,4) NOT NULL DEFAULT 0.0000,
    dpp_numerator integer NOT NULL DEFAULT 1,
    dpp_denominator integer NOT NULL DEFAULT 1,
    tax_base numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    notes text,
    UNIQUE (receipt_id, line_no),
    CONSTRAINT goods_receipt_line_insp_chk CHECK (inspection_status IN ('lulus', 'menunggu', 'ditolak'))
);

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

-- 9. Kas, bank, pembayaran, uang muka, alokasi (FIN-05, FIN-06, FIN-25, PUR-07)
CREATE TABLE IF NOT EXISTS bank_account (
    id text PRIMARY KEY,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    account_id text NOT NULL REFERENCES account(id) ON DELETE RESTRICT,
    bank_name text,
    account_number text,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS cash_transfer (
    id text PRIMARY KEY,
    number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    from_bank_account_id text NOT NULL REFERENCES bank_account(id) ON DELETE RESTRICT,
    to_bank_account_id text NOT NULL REFERENCES bank_account(id) ON DELETE RESTRICT,
    amount numeric(20,2) NOT NULL CHECK (amount > 0),
    fee numeric(20,2) NOT NULL DEFAULT 0.00 CHECK (fee >= 0),
    fee_account_id text REFERENCES account(id) ON DELETE RESTRICT,
    description text,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    period_id text REFERENCES accounting_period(id) ON DELETE RESTRICT,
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
    CONSTRAINT cash_transfer_status_chk CHECK (status IN ('draft', 'pending_approval', 'approved', 'posted', 'cancelled')),
    CONSTRAINT cash_transfer_diff_chk CHECK (from_bank_account_id <> to_bank_account_id)
);

CREATE TABLE IF NOT EXISTS cash_transaction (
    id text PRIMARY KEY,
    number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    bank_account_id text NOT NULL REFERENCES bank_account(id) ON DELETE RESTRICT,
    direction text NOT NULL,
    amount numeric(20,2) NOT NULL CHECK (amount > 0),
    offset_account_id text NOT NULL REFERENCES account(id) ON DELETE RESTRICT,
    party_id text REFERENCES party(id) ON DELETE RESTRICT,
    description text NOT NULL,
    reference text,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    period_id text REFERENCES accounting_period(id) ON DELETE RESTRICT,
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
    CONSTRAINT cash_transaction_direction_chk CHECK (direction IN ('masuk', 'keluar')),
    CONSTRAINT cash_transaction_status_chk CHECK (status IN ('draft', 'pending_approval', 'approved', 'posted', 'cancelled'))
);

CREATE TABLE IF NOT EXISTS payment (
    id text PRIMARY KEY,
    number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    vendor_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    kind text NOT NULL DEFAULT 'payment',
    bank_account_id text NOT NULL REFERENCES bank_account(id) ON DELETE RESTRICT,
    amount numeric(20,2) NOT NULL CHECK (amount > 0),
    allocated_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    pph_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    fee_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    bank_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    reference text,
    notes text,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    period_id text REFERENCES accounting_period(id) ON DELETE RESTRICT,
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
    CONSTRAINT payment_kind_chk CHECK (kind IN ('payment', 'advance')),
    CONSTRAINT payment_status_chk CHECK (status IN ('draft', 'pending_approval', 'approved', 'posted', 'cancelled'))
);
CREATE INDEX IF NOT EXISTS payment_vendor_idx ON payment(vendor_id);

CREATE TABLE IF NOT EXISTS payment_allocation (
    id text PRIMARY KEY,
    payment_id text NOT NULL REFERENCES payment(id) ON DELETE CASCADE,
    bill_id text REFERENCES vendor_bill(id) ON DELETE RESTRICT,
    target_type text NOT NULL,
    target_id text NOT NULL,
    amount numeric(20,2) NOT NULL CHECK (amount > 0),
    status text NOT NULL DEFAULT 'aktif',
    posting_date date NOT NULL,
    released_at timestamptz,
    release_reason text,
    release_posting_date date,
    created_by text,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT payment_allocation_target_chk CHECK (target_type IN ('vendor_bill', 'advance')),
    CONSTRAINT payment_allocation_status_chk CHECK (status IN ('aktif', 'dilepas'))
);
CREATE INDEX IF NOT EXISTS payment_allocation_payment_idx ON payment_allocation(payment_id);
CREATE INDEX IF NOT EXISTS payment_allocation_bill_idx ON payment_allocation(bill_id);

CREATE TABLE IF NOT EXISTS payment_deduction (
    id text PRIMARY KEY,
    payment_id text NOT NULL REFERENCES payment(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    deduction_type text NOT NULL,
    account_id text NOT NULL REFERENCES account(id) ON DELETE RESTRICT,
    amount numeric(20,2) NOT NULL CHECK (amount > 0),
    withholding_type_id text REFERENCES withholding_tax(id) ON DELETE RESTRICT,
    description text,
    UNIQUE (payment_id, line_no),
    CONSTRAINT payment_deduction_type_chk CHECK (deduction_type IN ('pph', 'bank_fee', 'rounding', 'other'))
);

-- 10. Permintaan transfer antar cabang (INV-23)
CREATE TABLE IF NOT EXISTS transfer_request (
    id text PRIMARY KEY,
    number text UNIQUE,
    requester_branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    source_branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    from_warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    to_warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    needed_date date,
    requester_id text NOT NULL,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    notes text,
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
    CONSTRAINT transfer_request_status_chk CHECK (status IN ('draft', 'pending_approval', 'approved', 'posted', 'cancelled'))
);

CREATE TABLE IF NOT EXISTS transfer_request_line (
    id text PRIMARY KEY,
    request_id text NOT NULL REFERENCES transfer_request(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    qty numeric(20,6) NOT NULL CHECK (qty > 0),
    notes text,
    UNIQUE (request_id, line_no)
);

ALTER TABLE stock_transfer ADD COLUMN IF NOT EXISTS transfer_request_id text REFERENCES transfer_request(id) ON DELETE SET NULL;
ALTER TABLE stock_transfer_line ADD COLUMN IF NOT EXISTS transfer_request_line_id text;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE stock_transfer_line DROP COLUMN IF EXISTS transfer_request_line_id;
ALTER TABLE stock_transfer DROP COLUMN IF EXISTS transfer_request_id;
DROP TABLE IF EXISTS transfer_request_line;
DROP TABLE IF EXISTS transfer_request;
DROP TABLE IF EXISTS payment_deduction;
DROP TABLE IF EXISTS payment_allocation;
DROP TABLE IF EXISTS payment;
DROP TABLE IF EXISTS cash_transaction;
DROP TABLE IF EXISTS cash_transfer;
DROP TABLE IF EXISTS bank_account;
DROP TABLE IF EXISTS debit_note_line;
DROP TABLE IF EXISTS debit_note;
DROP TABLE IF EXISTS purchase_return_line;
DROP TABLE IF EXISTS purchase_return;
DROP TABLE IF EXISTS vendor_bill_charge;
DROP TABLE IF EXISTS vendor_bill_line;
DROP TABLE IF EXISTS vendor_bill;
DROP TABLE IF EXISTS withholding_tax;
DROP TABLE IF EXISTS goods_receipt_line;
DROP TABLE IF EXISTS goods_receipt;
DROP TABLE IF EXISTS purchase_order_charge;
DROP TABLE IF EXISTS purchase_order_line;
DROP TABLE IF EXISTS purchase_order;
DROP TABLE IF EXISTS purchase_request_line;
DROP TABLE IF EXISTS purchase_request;
DROP TABLE IF EXISTS terms_template;
DROP TABLE IF EXISTS supplier_setting;
DROP TABLE IF EXISTS party_bank_account;
DROP TABLE IF EXISTS approval_request;
DROP TABLE IF EXISTS approval_rule;
-- +goose StatementEnd
