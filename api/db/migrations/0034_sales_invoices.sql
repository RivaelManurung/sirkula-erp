-- +goose Up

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

-- 5. Pajak: e-Faktur, Kunci Masa PPN, Pencocokan Masukan & Hari Libur (TAX-05–TAX-10, TAX-13)
ALTER TABLE sales_invoice
    ADD COLUMN IF NOT EXISTS efaktur_status text NOT NULL DEFAULT 'belum',
    ADD COLUMN IF NOT EXISTS efaktur_number text,
    ADD COLUMN IF NOT EXISTS tax_transaction_code text DEFAULT '04',
    ADD COLUMN IF NOT EXISTS efaktur_exported_at timestamptz,
    ADD COLUMN IF NOT EXISTS efaktur_approved_at timestamptz,
    ADD COLUMN IF NOT EXISTS efaktur_replacement_of text,
    ADD COLUMN IF NOT EXISTS efaktur_reason text,
    ADD COLUMN IF NOT EXISTS stamp_duty_required boolean NOT NULL DEFAULT false;

-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'sales_invoice_efaktur_status_chk'
    ) THEN
        ALTER TABLE sales_invoice
            ADD CONSTRAINT sales_invoice_efaktur_status_chk
            CHECK (efaktur_status IN ('belum', 'diekspor', 'disetujui_djp', 'pengganti', 'batal'));
    END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
SELECT 1;
