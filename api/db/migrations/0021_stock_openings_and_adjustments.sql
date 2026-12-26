-- +goose Up

-- =========================================================================
-- 5. Dokumen Stok F1 (INV-03, INV-04, INV-21, INV-05, INV-22, INV-06)
-- =========================================================================
CREATE TABLE IF NOT EXISTS stock_opening (
    id text PRIMARY KEY,
    number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    period_id text REFERENCES accounting_period(id) ON DELETE RESTRICT,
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
    CONSTRAINT stock_opening_status_chk CHECK (status IN ('draft', 'posted', 'cancelled'))
);

CREATE TABLE IF NOT EXISTS stock_opening_line (
    id text PRIMARY KEY,
    opening_id text NOT NULL REFERENCES stock_opening(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    qty numeric(20,6) NOT NULL CHECK (qty > 0),
    conversion_factor numeric(20,9) NOT NULL DEFAULT 1.000000000,
    base_qty numeric(20,6) NOT NULL CHECK (base_qty > 0),
    unit_cost numeric(20,6) NOT NULL CHECK (unit_cost >= 0),
    total_value numeric(20,2) NOT NULL CHECK (total_value >= 0),
    UNIQUE (opening_id, line_no)
);

CREATE TABLE IF NOT EXISTS stock_adjustment (
    id text PRIMARY KEY,
    number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    period_id text REFERENCES accounting_period(id) ON DELETE RESTRICT,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    reason text NOT NULL,
    notes text,
    cancel_reason text,
    created_by text NOT NULL,
    posted_by text,
    posted_at timestamptz,
    cancelled_by text,
    cancelled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT stock_adjustment_status_chk CHECK (status IN ('draft', 'posted', 'cancelled'))
);

CREATE TABLE IF NOT EXISTS stock_adjustment_line (
    id text PRIMARY KEY,
    adjustment_id text NOT NULL REFERENCES stock_adjustment(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    qty_delta numeric(20,6) NOT NULL CHECK (qty_delta <> 0),
    conversion_factor numeric(20,9) NOT NULL DEFAULT 1.000000000,
    base_qty_delta numeric(20,6) NOT NULL CHECK (base_qty_delta <> 0),
    unit_cost numeric(20,6),
    is_bonus_sample boolean NOT NULL DEFAULT false,
    line_reason text,
    UNIQUE (adjustment_id, line_no)
);

CREATE TABLE IF NOT EXISTS stock_value_adjustment (
    id text PRIMARY KEY,
    number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    period_id text REFERENCES accounting_period(id) ON DELETE RESTRICT,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    reason text NOT NULL,
    notes text,
    cancel_reason text,
    created_by text NOT NULL,
    posted_by text,
    posted_at timestamptz,
    cancelled_by text,
    cancelled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT stock_value_adj_status_chk CHECK (status IN ('draft', 'posted', 'cancelled'))
);

CREATE TABLE IF NOT EXISTS stock_value_adjustment_line (
    id text PRIMARY KEY,
    adjustment_id text NOT NULL REFERENCES stock_value_adjustment(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    value_delta numeric(20,2) NOT NULL CHECK (value_delta <> 0),
    UNIQUE (adjustment_id, line_no)
);

-- +goose Down
SELECT 1;
