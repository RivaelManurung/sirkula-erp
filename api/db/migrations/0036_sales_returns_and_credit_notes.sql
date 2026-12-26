-- +goose Up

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

-- +goose Down
SELECT 1;
