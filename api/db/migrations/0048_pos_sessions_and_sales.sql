-- +goose Up

-- 12. Kasir / Point of Sale (POS-01..POS-07)
CREATE TABLE IF NOT EXISTS pos_session (
    id text PRIMARY KEY,
    number text,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    cash_account_id text NOT NULL REFERENCES account(id) ON DELETE RESTRICT,
    cashier_id text NOT NULL REFERENCES app_user(id) ON DELETE RESTRICT,
    status text NOT NULL DEFAULT 'open',
    version integer NOT NULL DEFAULT 1,
    opened_at timestamptz NOT NULL DEFAULT now(),
    opening_float numeric(20,2) NOT NULL DEFAULT 0.00,
    closed_at timestamptz,
    closed_by text,
    expected_cash numeric(20,2) NOT NULL DEFAULT 0.00,
    counted_cash numeric(20,2),
    variance_amount numeric(20,2),
    variance_journal_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    notes text,
    CONSTRAINT pos_session_status_chk CHECK (status IN ('open', 'closed'))
);

CREATE INDEX IF NOT EXISTS pos_session_branch_status_idx ON pos_session(branch_id, status);

CREATE TABLE IF NOT EXISTS pos_cash_movement (
    id text PRIMARY KEY,
    session_id text NOT NULL REFERENCES pos_session(id) ON DELETE CASCADE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    direction text NOT NULL,
    amount numeric(20,2) NOT NULL,
    reason text NOT NULL,
    journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT pos_cash_mv_dir_chk CHECK (direction IN ('in', 'out')),
    CONSTRAINT pos_cash_mv_amt_chk CHECK (amount > 0)
);

CREATE TABLE IF NOT EXISTS pos_sale (
    id text PRIMARY KEY,
    number text,
    session_id text NOT NULL REFERENCES pos_session(id) ON DELETE RESTRICT,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    customer_id text REFERENCES party(id) ON DELETE RESTRICT,
    kind text NOT NULL DEFAULT 'sale',
    original_sale_id text REFERENCES pos_sale(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    subtotal numeric(20,2) NOT NULL DEFAULT 0.00,
    discount_total numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_total numeric(20,2) NOT NULL DEFAULT 0.00,
    grand_total numeric(20,2) NOT NULL DEFAULT 0.00,
    mdr_total numeric(20,2) NOT NULL DEFAULT 0.00,
    change_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    cogs_total numeric(20,2) NOT NULL DEFAULT 0.00,
    journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    reversal_journal_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    void_reason text,
    voided_by text,
    voided_at timestamptz,
    notes text,
    created_by text NOT NULL,
    posted_by text,
    posted_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT pos_sale_kind_chk CHECK (kind IN ('sale', 'return')),
    CONSTRAINT pos_sale_status_chk CHECK (status IN ('draft', 'posted', 'voided'))
);

CREATE INDEX IF NOT EXISTS pos_sale_session_idx ON pos_sale(session_id, status);

CREATE TABLE IF NOT EXISTS pos_sale_line (
    id text PRIMARY KEY,
    sale_id text NOT NULL REFERENCES pos_sale(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    qty numeric(20,6) NOT NULL,
    base_qty numeric(20,6) NOT NULL,
    unit_price numeric(20,6) NOT NULL,
    discount_percent numeric(10,4) NOT NULL DEFAULT 0.0000,
    discount_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_code_id text REFERENCES tax_code(id) ON DELETE RESTRICT,
    tax_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    line_total numeric(20,2) NOT NULL DEFAULT 0.00,
    unit_cost numeric(20,6) NOT NULL DEFAULT 0.000000,
    cogs_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    batch_no text,
    serial_no text,
    UNIQUE (sale_id, line_no),
    CONSTRAINT pos_sale_line_qty_chk CHECK (qty > 0 AND base_qty > 0)
);

CREATE TABLE IF NOT EXISTS pos_payment (
    id text PRIMARY KEY,
    sale_id text NOT NULL REFERENCES pos_sale(id) ON DELETE CASCADE,
    method text NOT NULL,
    bank_account_id text REFERENCES bank_account(id) ON DELETE RESTRICT,
    amount numeric(20,2) NOT NULL,
    mdr_percent numeric(10,4) NOT NULL DEFAULT 0.0000,
    mdr_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    reference text,
    CONSTRAINT pos_payment_method_chk CHECK (method IN ('cash', 'transfer', 'qris', 'edc')),
    CONSTRAINT pos_payment_amt_chk CHECK (amount > 0)
);

-- +goose Down
SELECT 1;
