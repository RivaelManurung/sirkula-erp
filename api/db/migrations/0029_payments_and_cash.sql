-- +goose Up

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

-- +goose Down
SELECT 1;
