-- +goose Up

-- 4. Landed cost (PUR-12)
CREATE TABLE IF NOT EXISTS landed_cost (
    id text PRIMARY KEY,
    number text,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    allocation_method text NOT NULL DEFAULT 'value',
    total_charges numeric(20,2) NOT NULL DEFAULT 0.00,
    journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    reversal_journal_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    notes text,
    cancel_reason text,
    created_by text NOT NULL,
    posted_by text,
    posted_at timestamptz,
    cancelled_by text,
    cancelled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT landed_cost_method_chk CHECK (allocation_method IN ('value', 'qty', 'weight', 'volume')),
    CONSTRAINT landed_cost_status_chk CHECK (status IN ('draft', 'posted', 'cancelled'))
);

CREATE INDEX IF NOT EXISTS landed_cost_branch_status_idx ON landed_cost(branch_id, status);

CREATE TABLE IF NOT EXISTS landed_cost_receipt (
    id text PRIMARY KEY,
    landed_cost_id text NOT NULL REFERENCES landed_cost(id) ON DELETE CASCADE,
    receipt_id text NOT NULL REFERENCES goods_receipt(id) ON DELETE RESTRICT,
    UNIQUE (landed_cost_id, receipt_id)
);

CREATE TABLE IF NOT EXISTS landed_cost_charge (
    id text PRIMARY KEY,
    landed_cost_id text NOT NULL REFERENCES landed_cost(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    description text NOT NULL,
    expense_account_id text NOT NULL REFERENCES account(id) ON DELETE RESTRICT,
    amount numeric(20,2) NOT NULL,
    UNIQUE (landed_cost_id, line_no),
    CONSTRAINT landed_cost_charge_amt_chk CHECK (amount > 0)
);

CREATE TABLE IF NOT EXISTS landed_cost_allocation (
    id text PRIMARY KEY,
    landed_cost_id text NOT NULL REFERENCES landed_cost(id) ON DELETE CASCADE,
    receipt_id text NOT NULL REFERENCES goods_receipt(id) ON DELETE RESTRICT,
    receipt_line_id text NOT NULL REFERENCES goods_receipt_line(id) ON DELETE RESTRICT,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    basis_value numeric(20,6) NOT NULL DEFAULT 0.000000,
    allocated_amount numeric(20,2) NOT NULL DEFAULT 0.00
);

-- +goose Down
SELECT 1;
