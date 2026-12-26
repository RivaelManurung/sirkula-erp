-- +goose Up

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

-- +goose Down
SELECT 1;
