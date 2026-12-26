-- +goose Up
-- +goose StatementBegin

-- =========================================================================
-- 1. Item & Sales Settings Extensions (INV-26, SAL-03, SAL-04, SAL-10, SAL-23, SAL-26, SAL-27, SAL-29)
-- =========================================================================
ALTER TABLE item
    ADD COLUMN IF NOT EXISTS min_shelf_life_days integer NOT NULL DEFAULT 0 CHECK (min_shelf_life_days >= 0);

CREATE TABLE IF NOT EXISTS sales_setting (
    id text PRIMARY KEY DEFAULT 'default',
    require_so_before_invoice boolean NOT NULL DEFAULT true,
    require_delivery_before_invoice boolean NOT NULL DEFAULT true,
    default_credit_limit numeric(20,2) NOT NULL DEFAULT 0.00 CHECK (default_credit_limit >= 0),
    overdue_days_block integer NOT NULL DEFAULT 0 CHECK (overdue_days_block >= 0),
    below_cost_policy text NOT NULL DEFAULT 'warn' CHECK (below_cost_policy IN ('allow', 'warn', 'block')),
    price_change_policy text NOT NULL DEFAULT 'warn' CHECK (price_change_policy IN ('allow', 'warn', 'block')),
    role_discount_limits jsonb NOT NULL DEFAULT '{}'::jsonb,
    updated_by text,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS customer_setting (
    party_id text PRIMARY KEY REFERENCES party(id) ON DELETE CASCADE,
    require_so boolean,
    require_delivery boolean,
    credit_limit_override numeric(20,2) CHECK (credit_limit_override IS NULL OR credit_limit_override >= 0),
    overdue_days_block integer CHECK (overdue_days_block IS NULL OR overdue_days_block >= 0),
    min_shelf_life_days integer CHECK (min_shelf_life_days IS NULL OR min_shelf_life_days >= 0),
    frozen boolean NOT NULL DEFAULT false,
    frozen_reason text,
    salesperson_id text REFERENCES app_user(id) ON DELETE SET NULL,
    updated_by text,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS price_list (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    party_id text REFERENCES party(id) ON DELETE RESTRICT,
    party_group_id text REFERENCES party_group(id) ON DELETE RESTRICT,
    currency text NOT NULL DEFAULT 'IDR',
    effective_from date NOT NULL,
    effective_to date,
    priority integer NOT NULL DEFAULT 100,
    active boolean NOT NULL DEFAULT true,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT price_list_dates_chk CHECK (effective_to IS NULL OR effective_to >= effective_from)
);

CREATE TABLE IF NOT EXISTS price_list_item (
    id text PRIMARY KEY,
    price_list_id text NOT NULL REFERENCES price_list(id) ON DELETE CASCADE,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    min_qty numeric(20,6) NOT NULL DEFAULT 1.000000 CHECK (min_qty > 0),
    unit_price numeric(20,6) NOT NULL CHECK (unit_price >= 0),
    UNIQUE (price_list_id, item_id, uom_id, min_qty)
);
CREATE INDEX IF NOT EXISTS price_list_item_lookup_idx ON price_list_item(item_id, uom_id);

-- =========================================================================
-- 2. Quotations (SAL-01)
-- =========================================================================
CREATE TABLE IF NOT EXISTS quotation (
    id text PRIMARY KEY,
    doc_number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    customer_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    valid_until date,
    outcome text NOT NULL DEFAULT 'terbuka' CHECK (outcome IN ('terbuka', 'menang', 'kalah', 'kedaluwarsa')),
    loss_reason text,
    revision_no integer NOT NULL DEFAULT 1,
    revised_from_id text REFERENCES quotation(id) ON DELETE RESTRICT,
    converted_order_id text,
    billing_address_id text REFERENCES party_address(id) ON DELETE SET NULL,
    shipping_address_id text REFERENCES party_address(id) ON DELETE SET NULL,
    salesperson_id text REFERENCES app_user(id) ON DELETE SET NULL,
    owner_id text REFERENCES app_user(id) ON DELETE SET NULL,
    payment_term_id text REFERENCES payment_term(id) ON DELETE SET NULL,
    price_list_id text REFERENCES price_list(id) ON DELETE SET NULL,
    terms_template_id text REFERENCES terms_template(id) ON DELETE SET NULL,
    terms_snapshot text,
    currency text NOT NULL DEFAULT 'IDR',
    subtotal numeric(20,2) NOT NULL DEFAULT 0.00,
    doc_discount_percent numeric(10,4) NOT NULL DEFAULT 0.0000,
    doc_discount_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    discount_total numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_total numeric(20,2) NOT NULL DEFAULT 0.00,
    grand_total numeric(20,2) NOT NULL DEFAULT 0.00,
    status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'pending_approval', 'approved', 'posted', 'cancelled')),
    version integer NOT NULL DEFAULT 1,
    print_count integer NOT NULL DEFAULT 0,
    notes text,
    cancel_reason text,
    created_by text NOT NULL,
    posted_by text,
    posted_at timestamptz,
    cancelled_by text,
    cancelled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS quotation_branch_idx ON quotation(branch_id, doc_date);
CREATE INDEX IF NOT EXISTS quotation_customer_idx ON quotation(customer_id);

CREATE TABLE IF NOT EXISTS quotation_line (
    id text PRIMARY KEY,
    quotation_id text NOT NULL REFERENCES quotation(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    warehouse_id text REFERENCES warehouse(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    conversion_factor numeric(20,9) NOT NULL DEFAULT 1.000000000,
    qty numeric(20,6) NOT NULL CHECK (qty > 0),
    base_qty numeric(20,6) NOT NULL CHECK (base_qty > 0),
    unit_price numeric(20,6) NOT NULL CHECK (unit_price >= 0),
    discount_percent numeric(10,4) NOT NULL DEFAULT 0.0000,
    discount_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    line_subtotal numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_code_id text REFERENCES tax_code(id) ON DELETE SET NULL,
    tax_rate_id text REFERENCES tax_rate(id) ON DELETE SET NULL,
    tax_rate_percent numeric(10,4) NOT NULL DEFAULT 0.0000,
    tax_dpp_numerator integer NOT NULL DEFAULT 1,
    tax_dpp_denominator integer NOT NULL DEFAULT 1,
    tax_price_inclusive boolean NOT NULL DEFAULT false,
    tax_base numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    line_total numeric(20,2) NOT NULL DEFAULT 0.00,
    delivery_date date,
    notes text,
    UNIQUE (quotation_id, line_no)
);

-- =========================================================================
-- 3. Sales Orders (SAL-02, SAL-04, SAL-05, SAL-10, SAL-11, SAL-12, SAL-22, SAL-26..29)
-- =========================================================================
CREATE TABLE IF NOT EXISTS sales_order (
    id text PRIMARY KEY,
    doc_number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    customer_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    quotation_id text REFERENCES quotation(id) ON DELETE SET NULL,
    amended_from_id text REFERENCES sales_order(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date,
    delivery_date date,
    billing_address_id text REFERENCES party_address(id) ON DELETE SET NULL,
    shipping_address_id text REFERENCES party_address(id) ON DELETE SET NULL,
    salesperson_id text REFERENCES app_user(id) ON DELETE SET NULL,
    owner_id text REFERENCES app_user(id) ON DELETE SET NULL,
    payment_term_id text REFERENCES payment_term(id) ON DELETE SET NULL,
    price_list_id text REFERENCES price_list(id) ON DELETE SET NULL,
    terms_template_id text REFERENCES terms_template(id) ON DELETE SET NULL,
    terms_snapshot text,
    currency text NOT NULL DEFAULT 'IDR',
    subtotal numeric(20,2) NOT NULL DEFAULT 0.00,
    doc_discount_percent numeric(10,4) NOT NULL DEFAULT 0.0000,
    doc_discount_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    discount_total numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_total numeric(20,2) NOT NULL DEFAULT 0.00,
    grand_total numeric(20,2) NOT NULL DEFAULT 0.00,
    is_held boolean NOT NULL DEFAULT false,
    hold_reason text,
    is_short_closed boolean NOT NULL DEFAULT false,
    short_close_reason text,
    credit_override_by text,
    credit_override_reason text,
    discount_override_by text,
    discount_override_reason text,
    price_override_by text,
    price_override_reason text,
    status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'pending_approval', 'approved', 'posted', 'cancelled')),
    version integer NOT NULL DEFAULT 1,
    print_count integer NOT NULL DEFAULT 0,
    notes text,
    cancel_reason text,
    created_by text NOT NULL,
    posted_by text,
    posted_at timestamptz,
    cancelled_by text,
    cancelled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS sales_order_branch_idx ON sales_order(branch_id, doc_date);
CREATE INDEX IF NOT EXISTS sales_order_customer_idx ON sales_order(customer_id);
CREATE INDEX IF NOT EXISTS sales_order_owner_idx ON sales_order(owner_id);

CREATE TABLE IF NOT EXISTS sales_order_line (
    id text PRIMARY KEY,
    sales_order_id text NOT NULL REFERENCES sales_order(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    warehouse_id text REFERENCES warehouse(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    conversion_factor numeric(20,9) NOT NULL DEFAULT 1.000000000,
    qty numeric(20,6) NOT NULL CHECK (qty > 0),
    base_qty numeric(20,6) NOT NULL CHECK (base_qty > 0),
    qty_delivered_base numeric(20,6) NOT NULL DEFAULT 0.000000 CHECK (qty_delivered_base >= 0),
    qty_invoiced_base numeric(20,6) NOT NULL DEFAULT 0.000000 CHECK (qty_invoiced_base >= 0),
    qty_short_closed_base numeric(20,6) NOT NULL DEFAULT 0.000000 CHECK (qty_short_closed_base >= 0),
    shortage_base_qty numeric(20,6) NOT NULL DEFAULT 0.000000 CHECK (shortage_base_qty >= 0),
    unit_price numeric(20,6) NOT NULL CHECK (unit_price >= 0),
    discount_percent numeric(10,4) NOT NULL DEFAULT 0.0000,
    discount_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    line_subtotal numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_code_id text REFERENCES tax_code(id) ON DELETE SET NULL,
    tax_rate_id text REFERENCES tax_rate(id) ON DELETE SET NULL,
    tax_rate_percent numeric(10,4) NOT NULL DEFAULT 0.0000,
    tax_dpp_numerator integer NOT NULL DEFAULT 1,
    tax_dpp_denominator integer NOT NULL DEFAULT 1,
    tax_price_inclusive boolean NOT NULL DEFAULT false,
    tax_base numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    line_total numeric(20,2) NOT NULL DEFAULT 0.00,
    delivery_date date,
    notes text,
    UNIQUE (sales_order_id, line_no)
);

-- =========================================================================
-- 4. Delivery Notes (SAL-06, INV-26)
-- =========================================================================
CREATE TABLE IF NOT EXISTS delivery_note (
    id text PRIMARY KEY,
    doc_number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    customer_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    sales_order_id text REFERENCES sales_order(id) ON DELETE SET NULL,
    amended_from_id text REFERENCES delivery_note(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    billing_address_id text REFERENCES party_address(id) ON DELETE SET NULL,
    shipping_address_id text REFERENCES party_address(id) ON DELETE SET NULL,
    salesperson_id text REFERENCES app_user(id) ON DELETE SET NULL,
    owner_id text REFERENCES app_user(id) ON DELETE SET NULL,
    terms_template_id text REFERENCES terms_template(id) ON DELETE SET NULL,
    terms_snapshot text,
    credit_override_by text,
    credit_override_reason text,
    journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    reversal_journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    received_at timestamptz,
    receiver_name text,
    received_notes text,
    status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'pending_approval', 'approved', 'posted', 'cancelled')),
    version integer NOT NULL DEFAULT 1,
    print_count integer NOT NULL DEFAULT 0,
    notes text,
    cancel_reason text,
    created_by text NOT NULL,
    posted_by text,
    posted_at timestamptz,
    cancelled_by text,
    cancelled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS delivery_note_branch_idx ON delivery_note(branch_id, posting_date);
CREATE INDEX IF NOT EXISTS delivery_note_customer_idx ON delivery_note(customer_id);
CREATE INDEX IF NOT EXISTS delivery_note_so_idx ON delivery_note(sales_order_id);

CREATE TABLE IF NOT EXISTS delivery_note_line (
    id text PRIMARY KEY,
    delivery_note_id text NOT NULL REFERENCES delivery_note(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    sales_order_line_id text REFERENCES sales_order_line(id) ON DELETE SET NULL,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    conversion_factor numeric(20,9) NOT NULL DEFAULT 1.000000000,
    qty numeric(20,6) NOT NULL CHECK (qty > 0),
    base_qty numeric(20,6) NOT NULL CHECK (base_qty > 0),
    qty_returned_base numeric(20,6) NOT NULL DEFAULT 0.000000 CHECK (qty_returned_base >= 0),
    qty_invoiced_base numeric(20,6) NOT NULL DEFAULT 0.000000 CHECK (qty_invoiced_base >= 0),
    unit_cost_out numeric(20,6) NOT NULL DEFAULT 0.000000,
    total_cost_out numeric(20,2) NOT NULL DEFAULT 0.00,
    notes text,
    UNIQUE (delivery_note_id, line_no)
);

-- =========================================================================
-- 5. Sales Invoices (SAL-07, SAL-24)
-- =========================================================================
CREATE TABLE IF NOT EXISTS sales_invoice (
    id text PRIMARY KEY,
    doc_number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    customer_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    sales_order_id text REFERENCES sales_order(id) ON DELETE SET NULL,
    delivery_note_id text REFERENCES delivery_note(id) ON DELETE SET NULL,
    amended_from_id text REFERENCES sales_invoice(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    due_date date,
    update_stock boolean NOT NULL DEFAULT false,
    billing_address_id text REFERENCES party_address(id) ON DELETE SET NULL,
    shipping_address_id text REFERENCES party_address(id) ON DELETE SET NULL,
    salesperson_id text REFERENCES app_user(id) ON DELETE SET NULL,
    owner_id text REFERENCES app_user(id) ON DELETE SET NULL,
    payment_term_id text REFERENCES payment_term(id) ON DELETE SET NULL,
    terms_template_id text REFERENCES terms_template(id) ON DELETE SET NULL,
    terms_snapshot text,
    withholding_type_id text REFERENCES withholding_tax(id) ON DELETE SET NULL,
    withholding_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    currency text NOT NULL DEFAULT 'IDR',
    subtotal numeric(20,2) NOT NULL DEFAULT 0.00,
    doc_discount_percent numeric(10,4) NOT NULL DEFAULT 0.0000,
    doc_discount_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    discount_total numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_total numeric(20,2) NOT NULL DEFAULT 0.00,
    grand_total numeric(20,2) NOT NULL DEFAULT 0.00,
    amount_receivable numeric(20,2) NOT NULL DEFAULT 0.00,
    payment_hold boolean NOT NULL DEFAULT false,
    payment_hold_reason text,
    price_override_by text,
    price_override_reason text,
    journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    reversal_journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'pending_approval', 'approved', 'posted', 'cancelled')),
    version integer NOT NULL DEFAULT 1,
    print_count integer NOT NULL DEFAULT 0,
    notes text,
    cancel_reason text,
    created_by text NOT NULL,
    posted_by text,
    posted_at timestamptz,
    cancelled_by text,
    cancelled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS sales_invoice_branch_idx ON sales_invoice(branch_id, posting_date);
CREATE INDEX IF NOT EXISTS sales_invoice_customer_idx ON sales_invoice(customer_id);
CREATE INDEX IF NOT EXISTS sales_invoice_owner_idx ON sales_invoice(owner_id);

CREATE TABLE IF NOT EXISTS sales_invoice_line (
    id text PRIMARY KEY,
    sales_invoice_id text NOT NULL REFERENCES sales_invoice(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    sales_order_line_id text REFERENCES sales_order_line(id) ON DELETE SET NULL,
    delivery_note_line_id text REFERENCES delivery_note_line(id) ON DELETE SET NULL,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    warehouse_id text REFERENCES warehouse(id) ON DELETE RESTRICT,
    revenue_account_id text REFERENCES account(id) ON DELETE SET NULL,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    conversion_factor numeric(20,9) NOT NULL DEFAULT 1.000000000,
    qty numeric(20,6) NOT NULL CHECK (qty > 0),
    base_qty numeric(20,6) NOT NULL CHECK (base_qty > 0),
    qty_returned_base numeric(20,6) NOT NULL DEFAULT 0.000000 CHECK (qty_returned_base >= 0),
    unit_price numeric(20,6) NOT NULL CHECK (unit_price >= 0),
    discount_percent numeric(10,4) NOT NULL DEFAULT 0.0000,
    discount_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    line_subtotal numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_code_id text REFERENCES tax_code(id) ON DELETE SET NULL,
    tax_rate_id text REFERENCES tax_rate(id) ON DELETE SET NULL,
    tax_rate_percent numeric(10,4) NOT NULL DEFAULT 0.0000,
    tax_dpp_numerator integer NOT NULL DEFAULT 1,
    tax_dpp_denominator integer NOT NULL DEFAULT 1,
    tax_price_inclusive boolean NOT NULL DEFAULT false,
    tax_base numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    line_total numeric(20,2) NOT NULL DEFAULT 0.00,
    unit_cost_out numeric(20,6) NOT NULL DEFAULT 0.000000,
    total_cost_out numeric(20,2) NOT NULL DEFAULT 0.00,
    service_period_start date,
    service_period_end date,
    notes text,
    UNIQUE (sales_invoice_id, line_no)
);

CREATE TABLE IF NOT EXISTS sales_invoice_schedule (
    id text PRIMARY KEY,
    sales_invoice_id text NOT NULL REFERENCES sales_invoice(id) ON DELETE CASCADE,
    seq integer NOT NULL,
    due_date date NOT NULL,
    portion_percent numeric(10,4) NOT NULL,
    amount numeric(20,2) NOT NULL,
    UNIQUE (sales_invoice_id, seq)
);

-- =========================================================================
-- 6. Customer Receipts, Allocations, Deductions, Tax Slips (SAL-08, TAX-04, FIN-06)
-- =========================================================================
CREATE TABLE IF NOT EXISTS customer_receipt (
    id text PRIMARY KEY,
    doc_number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    customer_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    kind text NOT NULL DEFAULT 'receipt' CHECK (kind IN ('receipt', 'advance')),
    bank_account_id text NOT NULL REFERENCES bank_account(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    reference_no text,
    currency text NOT NULL DEFAULT 'IDR',
    amount numeric(20,2) NOT NULL CHECK (amount > 0),
    deduction_total numeric(20,2) NOT NULL DEFAULT 0.00,
    bank_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    reversal_journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'pending_approval', 'approved', 'posted', 'cancelled')),
    version integer NOT NULL DEFAULT 1,
    print_count integer NOT NULL DEFAULT 0,
    notes text,
    cancel_reason text,
    created_by text NOT NULL,
    posted_by text,
    posted_at timestamptz,
    cancelled_by text,
    cancelled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS customer_receipt_branch_idx ON customer_receipt(branch_id, posting_date);
CREATE INDEX IF NOT EXISTS customer_receipt_customer_idx ON customer_receipt(customer_id);

CREATE TABLE IF NOT EXISTS customer_receipt_deduction (
    id text PRIMARY KEY,
    receipt_id text NOT NULL REFERENCES customer_receipt(id) ON DELETE CASCADE,
    type text NOT NULL CHECK (type IN ('pph', 'bank_fee', 'rounding', 'other')),
    amount numeric(20,2) NOT NULL CHECK (amount > 0),
    withholding_type_id text REFERENCES withholding_tax(id) ON DELETE SET NULL,
    account_id text REFERENCES account(id) ON DELETE RESTRICT,
    slip_no text,
    slip_date date,
    notes text
);

CREATE TABLE IF NOT EXISTS customer_receipt_allocation (
    id text PRIMARY KEY,
    receipt_id text NOT NULL REFERENCES customer_receipt(id) ON DELETE RESTRICT,
    invoice_id text NOT NULL REFERENCES sales_invoice(id) ON DELETE RESTRICT,
    amount numeric(20,2) NOT NULL CHECK (amount > 0),
    status text NOT NULL DEFAULT 'aktif' CHECK (status IN ('aktif', 'dilepas')),
    journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    release_journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    release_reason text,
    released_by text,
    released_at timestamptz,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS customer_receipt_alloc_receipt_idx ON customer_receipt_allocation(receipt_id);
CREATE INDEX IF NOT EXISTS customer_receipt_alloc_invoice_idx ON customer_receipt_allocation(invoice_id);

CREATE TABLE IF NOT EXISTS tax_withholding_slip (
    id text PRIMARY KEY,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    party_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    invoice_id text REFERENCES sales_invoice(id) ON DELETE SET NULL,
    receipt_id text REFERENCES customer_receipt(id) ON DELETE SET NULL,
    withholding_type_id text REFERENCES withholding_tax(id) ON DELETE SET NULL,
    slip_number text NOT NULL,
    slip_date date NOT NULL,
    base_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_amount numeric(20,2) NOT NULL CHECK (tax_amount > 0),
    notes text,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (party_id, slip_number)
);

-- =========================================================================
-- 7. Sales Returns (SAL-09)
-- =========================================================================
CREATE TABLE IF NOT EXISTS sales_return (
    id text PRIMARY KEY,
    doc_number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    customer_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    delivery_note_id text NOT NULL REFERENCES delivery_note(id) ON DELETE RESTRICT,
    sales_invoice_id text REFERENCES sales_invoice(id) ON DELETE SET NULL,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    reopen_order boolean NOT NULL DEFAULT false,
    reason text NOT NULL,
    total_cost_in numeric(20,2) NOT NULL DEFAULT 0.00,
    journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    reversal_journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'pending_approval', 'approved', 'posted', 'cancelled')),
    version integer NOT NULL DEFAULT 1,
    print_count integer NOT NULL DEFAULT 0,
    notes text,
    cancel_reason text,
    created_by text NOT NULL,
    posted_by text,
    posted_at timestamptz,
    cancelled_by text,
    cancelled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS sales_return_branch_idx ON sales_return(branch_id, posting_date);

CREATE TABLE IF NOT EXISTS sales_return_line (
    id text PRIMARY KEY,
    sales_return_id text NOT NULL REFERENCES sales_return(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    delivery_note_line_id text NOT NULL REFERENCES delivery_note_line(id) ON DELETE RESTRICT,
    sales_invoice_line_id text REFERENCES sales_invoice_line(id) ON DELETE SET NULL,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    conversion_factor numeric(20,9) NOT NULL DEFAULT 1.000000000,
    qty numeric(20,6) NOT NULL CHECK (qty > 0),
    base_qty numeric(20,6) NOT NULL CHECK (base_qty > 0),
    unit_cost_in numeric(20,6) NOT NULL DEFAULT 0.000000,
    total_cost_in numeric(20,2) NOT NULL DEFAULT 0.00,
    notes text,
    UNIQUE (sales_return_id, line_no)
);

-- =========================================================================
-- 8. Credit / Debit Notes (SAL-09, SAL-25)
-- =========================================================================
CREATE TABLE IF NOT EXISTS credit_note (
    id text PRIMARY KEY,
    doc_number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    customer_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    direction text NOT NULL DEFAULT 'credit' CHECK (direction IN ('credit', 'debit')),
    kind text NOT NULL DEFAULT 'return' CHECK (kind IN ('return', 'price_adjustment')),
    sales_invoice_id text REFERENCES sales_invoice(id) ON DELETE SET NULL,
    sales_return_id text REFERENCES sales_return(id) ON DELETE SET NULL,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    reason text NOT NULL,
    subtotal numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_total numeric(20,2) NOT NULL DEFAULT 0.00,
    grand_total numeric(20,2) NOT NULL DEFAULT 0.00,
    refunded_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    reversal_journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'pending_approval', 'approved', 'posted', 'cancelled')),
    version integer NOT NULL DEFAULT 1,
    print_count integer NOT NULL DEFAULT 0,
    notes text,
    cancel_reason text,
    created_by text NOT NULL,
    posted_by text,
    posted_at timestamptz,
    cancelled_by text,
    cancelled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS credit_note_branch_idx ON credit_note(branch_id, posting_date);
CREATE INDEX IF NOT EXISTS credit_note_customer_idx ON credit_note(customer_id);

CREATE TABLE IF NOT EXISTS credit_note_line (
    id text PRIMARY KEY,
    credit_note_id text NOT NULL REFERENCES credit_note(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    item_id text REFERENCES item(id) ON DELETE RESTRICT,
    description text NOT NULL,
    qty numeric(20,6) NOT NULL CHECK (qty > 0),
    unit_price numeric(20,6) NOT NULL CHECK (unit_price >= 0),
    line_subtotal numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_code_id text REFERENCES tax_code(id) ON DELETE SET NULL,
    tax_rate_id text REFERENCES tax_rate(id) ON DELETE SET NULL,
    tax_rate_percent numeric(10,4) NOT NULL DEFAULT 0.0000,
    tax_dpp_numerator integer NOT NULL DEFAULT 1,
    tax_dpp_denominator integer NOT NULL DEFAULT 1,
    tax_price_inclusive boolean NOT NULL DEFAULT false,
    tax_base numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    line_total numeric(20,2) NOT NULL DEFAULT 0.00,
    UNIQUE (credit_note_id, line_no)
);

CREATE TABLE IF NOT EXISTS credit_note_allocation (
    id text PRIMARY KEY,
    credit_note_id text NOT NULL REFERENCES credit_note(id) ON DELETE RESTRICT,
    invoice_id text NOT NULL REFERENCES sales_invoice(id) ON DELETE RESTRICT,
    amount numeric(20,2) NOT NULL CHECK (amount > 0),
    status text NOT NULL DEFAULT 'aktif' CHECK (status IN ('aktif', 'dilepas')),
    release_reason text,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- =========================================================================
-- 9. AR/AP Offset & Small Difference Write-off (FIN-24)
-- =========================================================================
CREATE TABLE IF NOT EXISTS ar_ap_offset (
    id text PRIMARY KEY,
    doc_number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    party_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    kind text NOT NULL CHECK (kind IN ('offset', 'small_diff')),
    posting_date date NOT NULL,
    ar_doc_type text,
    ar_doc_id text,
    ap_doc_type text,
    ap_doc_id text,
    amount numeric(20,2) NOT NULL CHECK (amount > 0),
    write_off_account_id text REFERENCES account(id) ON DELETE RESTRICT,
    reason text NOT NULL,
    journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    reversal_journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'pending_approval', 'approved', 'posted', 'cancelled')),
    version integer NOT NULL DEFAULT 1,
    cancel_reason text,
    created_by text NOT NULL,
    posted_by text,
    posted_at timestamptz,
    cancelled_by text,
    cancelled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- =========================================================================
-- 10. Stock Disposals (INV-25)
-- =========================================================================
CREATE TABLE IF NOT EXISTS stock_disposal (
    id text PRIMARY KEY,
    doc_number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    posting_date date NOT NULL,
    expense_account_id text REFERENCES account(id) ON DELETE RESTRICT,
    reason text NOT NULL,
    total_value numeric(20,2) NOT NULL DEFAULT 0.00,
    journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    reversal_journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'pending_approval', 'approved', 'posted', 'cancelled')),
    version integer NOT NULL DEFAULT 1,
    notes text,
    cancel_reason text,
    created_by text NOT NULL,
    posted_by text,
    posted_at timestamptz,
    cancelled_by text,
    cancelled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS stock_disposal_line (
    id text PRIMARY KEY,
    stock_disposal_id text NOT NULL REFERENCES stock_disposal(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    conversion_factor numeric(20,9) NOT NULL DEFAULT 1.000000000,
    qty numeric(20,6) NOT NULL CHECK (qty > 0),
    base_qty numeric(20,6) NOT NULL CHECK (base_qty > 0),
    unit_cost_out numeric(20,6) NOT NULL DEFAULT 0.000000,
    total_cost_out numeric(20,2) NOT NULL DEFAULT 0.00,
    reason text,
    UNIQUE (stock_disposal_id, line_no)
);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS stock_disposal_line;
DROP TABLE IF EXISTS stock_disposal;
DROP TABLE IF EXISTS ar_ap_offset;
DROP TABLE IF EXISTS credit_note_allocation;
DROP TABLE IF EXISTS credit_note_line;
DROP TABLE IF EXISTS credit_note;
DROP TABLE IF EXISTS sales_return_line;
DROP TABLE IF EXISTS sales_return;
DROP TABLE IF EXISTS tax_withholding_slip;
DROP TABLE IF EXISTS customer_receipt_allocation;
DROP TABLE IF EXISTS customer_receipt_deduction;
DROP TABLE IF EXISTS customer_receipt;
DROP TABLE IF EXISTS sales_invoice_schedule;
DROP TABLE IF EXISTS sales_invoice_line;
DROP TABLE IF EXISTS sales_invoice;
DROP TABLE IF EXISTS delivery_note_line;
DROP TABLE IF EXISTS delivery_note;
DROP TABLE IF EXISTS sales_order_line;
DROP TABLE IF EXISTS sales_order;
DROP TABLE IF EXISTS quotation_line;
DROP TABLE IF EXISTS quotation;
DROP TABLE IF EXISTS price_list_item;
DROP TABLE IF EXISTS price_list;
DROP TABLE IF EXISTS customer_setting;
DROP TABLE IF EXISTS sales_setting;
ALTER TABLE item DROP COLUMN IF EXISTS min_shelf_life_days;
-- +goose StatementEnd
