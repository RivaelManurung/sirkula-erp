-- +goose Up

-- =========================================================================
-- 3. Work Order (MFG-02, MFG-04, MFG-05)
-- =========================================================================
CREATE TABLE IF NOT EXISTS mfg_work_order (
    id text PRIMARY KEY,
    doc_no text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    bom_id text NOT NULL REFERENCES mfg_bom(id) ON DELETE RESTRICT,
    bom_version integer NOT NULL,
    routing_id text REFERENCES mfg_routing(id) ON DELETE RESTRICT,
    source_warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    target_warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    consumption_mode text NOT NULL DEFAULT 'manual' CHECK (consumption_mode IN ('manual', 'backflush')),
    planned_qty numeric(20,6) NOT NULL CHECK (planned_qty > 0),
    produced_qty numeric(20,6) NOT NULL DEFAULT 0.000000 CHECK (produced_qty >= 0),
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    posting_date date NOT NULL,
    planned_start_date date,
    planned_end_date date,
    status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'released', 'in_progress', 'partial', 'completed', 'closed', 'cancelled')),
    std_material_cost numeric(20,2) NOT NULL DEFAULT 0.00,
    std_labor_cost numeric(20,2) NOT NULL DEFAULT 0.00,
    std_overhead_cost numeric(20,2) NOT NULL DEFAULT 0.00,
    std_total_cost numeric(20,2) NOT NULL DEFAULT 0.00,
    std_unit_cost numeric(20,2) NOT NULL DEFAULT 0.00,
    actual_material_cost numeric(20,2) NOT NULL DEFAULT 0.00,
    actual_labor_cost numeric(20,2) NOT NULL DEFAULT 0.00,
    actual_overhead_cost numeric(20,2) NOT NULL DEFAULT 0.00,
    actual_total_cost numeric(20,2) NOT NULL DEFAULT 0.00,
    finished_goods_cost numeric(20,2) NOT NULL DEFAULT 0.00,
    wip_balance numeric(20,2) NOT NULL DEFAULT 0.00,
    variance_cost numeric(20,2) NOT NULL DEFAULT 0.00,
    close_journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    notes text NOT NULL DEFAULT '',
    version integer NOT NULL DEFAULT 1,
    created_by text NOT NULL DEFAULT '',
    released_at timestamptz,
    closed_at timestamptz,
    cancelled_at timestamptz,
    cancel_reason text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS mfg_wo_branch_idx ON mfg_work_order(branch_id, status);

CREATE INDEX IF NOT EXISTS mfg_wo_item_idx ON mfg_work_order(item_id);

CREATE TABLE IF NOT EXISTS mfg_wo_material (
    id text PRIMARY KEY,
    work_order_id text NOT NULL REFERENCES mfg_work_order(id) ON DELETE CASCADE,
    line_no integer NOT NULL CHECK (line_no > 0),
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    bom_qty numeric(20,6) NOT NULL CHECK (bom_qty > 0),
    scrap_percent numeric(8,4) NOT NULL DEFAULT 0.0000,
    required_qty numeric(20,6) NOT NULL CHECK (required_qty > 0),
    issued_qty numeric(20,6) NOT NULL DEFAULT 0.000000 CHECK (issued_qty >= 0),
    std_unit_cost numeric(20,2) NOT NULL DEFAULT 0.00,
    UNIQUE (work_order_id, line_no)
);

CREATE TABLE IF NOT EXISTS mfg_wo_operation (
    id text PRIMARY KEY,
    work_order_id text NOT NULL REFERENCES mfg_work_order(id) ON DELETE CASCADE,
    sequence integer NOT NULL CHECK (sequence > 0),
    work_center_id text NOT NULL REFERENCES mfg_work_center(id) ON DELETE RESTRICT,
    operation_name text NOT NULL,
    std_hours numeric(20,6) NOT NULL DEFAULT 0.000000,
    actual_hours numeric(20,6) NOT NULL DEFAULT 0.000000,
    completed_qty numeric(20,6) NOT NULL DEFAULT 0.000000,
    scrap_qty numeric(20,6) NOT NULL DEFAULT 0.000000,
    pending_qty numeric(20,6) NOT NULL DEFAULT 0.000000,
    labor_rate_per_hour numeric(20,2) NOT NULL DEFAULT 0.00,
    overhead_rate_per_hour numeric(20,2) NOT NULL DEFAULT 0.00,
    UNIQUE (work_order_id, sequence)
);

-- =========================================================================
-- 4. Material Issue, Production Output, Batch Link (MFG-04, AC-F8-08)
-- =========================================================================
CREATE TABLE IF NOT EXISTS mfg_material_issue (
    id text PRIMARY KEY,
    doc_no text NOT NULL UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    work_order_id text NOT NULL REFERENCES mfg_work_order(id) ON DELETE RESTRICT,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    posting_date date NOT NULL,
    is_backflush boolean NOT NULL DEFAULT false,
    total_cost numeric(20,2) NOT NULL DEFAULT 0.00,
    journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    reversal_journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    status text NOT NULL DEFAULT 'posted' CHECK (status IN ('posted', 'cancelled')),
    notes text NOT NULL DEFAULT '',
    cancel_reason text NOT NULL DEFAULT '',
    cancelled_at timestamptz,
    created_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS mfg_issue_wo_idx ON mfg_material_issue(work_order_id);

CREATE TABLE IF NOT EXISTS mfg_material_issue_line (
    id text PRIMARY KEY,
    issue_id text NOT NULL REFERENCES mfg_material_issue(id) ON DELETE CASCADE,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    qty numeric(20,6) NOT NULL CHECK (qty > 0),
    unit_cost numeric(20,6) NOT NULL DEFAULT 0.000000,
    total_cost numeric(20,2) NOT NULL DEFAULT 0.00,
    batch_id text REFERENCES batch(id) ON DELETE RESTRICT,
    batch_no text
);

CREATE TABLE IF NOT EXISTS mfg_production_output (
    id text PRIMARY KEY,
    doc_no text NOT NULL UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    work_order_id text NOT NULL REFERENCES mfg_work_order(id) ON DELETE RESTRICT,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    qty numeric(20,6) NOT NULL CHECK (qty > 0),
    std_unit_cost numeric(20,2) NOT NULL DEFAULT 0.00,
    total_cost numeric(20,2) NOT NULL DEFAULT 0.00,
    batch_id text REFERENCES batch(id) ON DELETE RESTRICT,
    batch_no text,
    backflush_issue_id text REFERENCES mfg_material_issue(id) ON DELETE RESTRICT,
    journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    reversal_journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    posting_date date NOT NULL,
    require_qc boolean NOT NULL DEFAULT false,
    status text NOT NULL DEFAULT 'posted' CHECK (status IN ('posted', 'cancelled')),
    notes text NOT NULL DEFAULT '',
    cancel_reason text NOT NULL DEFAULT '',
    cancelled_at timestamptz,
    created_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS mfg_output_wo_idx ON mfg_production_output(work_order_id);

CREATE TABLE IF NOT EXISTS mfg_batch_link (
    id text PRIMARY KEY,
    work_order_id text NOT NULL REFERENCES mfg_work_order(id) ON DELETE RESTRICT,
    issue_id text REFERENCES mfg_material_issue(id) ON DELETE RESTRICT,
    output_id text REFERENCES mfg_production_output(id) ON DELETE RESTRICT,
    input_item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    input_batch_id text NOT NULL REFERENCES batch(id) ON DELETE RESTRICT,
    output_item_id text REFERENCES item(id) ON DELETE RESTRICT,
    output_batch_id text REFERENCES batch(id) ON DELETE RESTRICT,
    qty numeric(20,6) NOT NULL DEFAULT 0.000000,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS mfg_batch_link_input_idx ON mfg_batch_link(input_batch_id);

CREATE INDEX IF NOT EXISTS mfg_batch_link_output_idx ON mfg_batch_link(output_batch_id);

CREATE INDEX IF NOT EXISTS mfg_batch_link_wo_idx ON mfg_batch_link(work_order_id);

-- =========================================================================
-- 5. Job Card per Operasi (MFG-11)
-- =========================================================================
CREATE TABLE IF NOT EXISTS mfg_job_card (
    id text PRIMARY KEY,
    doc_no text NOT NULL UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    work_order_id text NOT NULL REFERENCES mfg_work_order(id) ON DELETE RESTRICT,
    operation_id text NOT NULL REFERENCES mfg_wo_operation(id) ON DELETE RESTRICT,
    work_center_id text NOT NULL REFERENCES mfg_work_center(id) ON DELETE RESTRICT,
    employee_name text NOT NULL DEFAULT '',
    operation_qty numeric(20,6) NOT NULL CHECK (operation_qty > 0),
    completed_qty numeric(20,6) NOT NULL DEFAULT 0.000000 CHECK (completed_qty >= 0),
    scrap_qty numeric(20,6) NOT NULL DEFAULT 0.000000 CHECK (scrap_qty >= 0),
    pending_qty numeric(20,6) NOT NULL DEFAULT 0.000000 CHECK (pending_qty >= 0),
    hours numeric(20,6) NOT NULL DEFAULT 0.000000 CHECK (hours >= 0),
    labor_rate_per_hour numeric(20,2) NOT NULL DEFAULT 0.00,
    overhead_rate_per_hour numeric(20,2) NOT NULL DEFAULT 0.00,
    labor_cost numeric(20,2) NOT NULL DEFAULT 0.00,
    overhead_cost numeric(20,2) NOT NULL DEFAULT 0.00,
    journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    reversal_journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    posting_date date NOT NULL,
    status text NOT NULL DEFAULT 'completed' CHECK (status IN ('open', 'in_progress', 'completed', 'cancelled')),
    notes text NOT NULL DEFAULT '',
    cancel_reason text NOT NULL DEFAULT '',
    cancelled_at timestamptz,
    version integer NOT NULL DEFAULT 1,
    created_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS mfg_jc_wo_idx ON mfg_job_card(work_order_id, operation_id);

-- +goose Down
SELECT 1;
