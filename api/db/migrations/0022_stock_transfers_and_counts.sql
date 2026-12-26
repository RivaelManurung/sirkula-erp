-- +goose Up

CREATE TABLE IF NOT EXISTS stock_transfer (
    id text PRIMARY KEY,
    number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    to_branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    source_warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    transit_warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    dest_warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    period_id text REFERENCES accounting_period(id) ON DELETE RESTRICT,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    notes text,
    cancel_reason text,
    created_by text NOT NULL,
    dispatched_by text,
    dispatched_at timestamptz,
    received_by text,
    received_at timestamptz,
    cancelled_by text,
    cancelled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT stock_transfer_status_chk CHECK (status IN ('draft', 'dispatched', 'partially_received', 'received', 'cancelled'))
);

CREATE TABLE IF NOT EXISTS stock_transfer_line (
    id text PRIMARY KEY,
    transfer_id text NOT NULL REFERENCES stock_transfer(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    qty numeric(20,6) NOT NULL CHECK (qty > 0),
    conversion_factor numeric(20,9) NOT NULL DEFAULT 1.000000000,
    base_qty numeric(20,6) NOT NULL CHECK (base_qty > 0),
    dispatched_value numeric(20,2) NOT NULL DEFAULT 0.00,
    received_base_qty numeric(20,6) NOT NULL DEFAULT 0.000000,
    resolved_base_qty numeric(20,6) NOT NULL DEFAULT 0.000000,
    received_value numeric(20,2) NOT NULL DEFAULT 0.00,
    resolved_value numeric(20,2) NOT NULL DEFAULT 0.00,
    UNIQUE (transfer_id, line_no)
);

CREATE TABLE IF NOT EXISTS stock_count (
    id text PRIMARY KEY,
    number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    period_id text REFERENCES accounting_period(id) ON DELETE RESTRICT,
    is_blind boolean NOT NULL DEFAULT false,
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
    CONSTRAINT stock_count_status_chk CHECK (status IN ('draft', 'counting', 'reviewed', 'posted', 'cancelled'))
);

CREATE TABLE IF NOT EXISTS stock_count_line (
    id text PRIMARY KEY,
    count_id text NOT NULL REFERENCES stock_count(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    batch_id text REFERENCES batch(id) ON DELETE RESTRICT,
    batch_no text,
    expiry_date date,
    serial_no text,
    counted_at timestamptz,
    system_base_qty numeric(20,6),
    counted_base_qty numeric(20,6),
    diff_base_qty numeric(20,6),
    unit_cost numeric(20,6),
    UNIQUE (count_id, line_no)
);

-- +goose Down
SELECT 1;
