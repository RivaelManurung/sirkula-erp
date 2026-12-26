-- +goose Up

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

-- +goose Down
SELECT 1;
