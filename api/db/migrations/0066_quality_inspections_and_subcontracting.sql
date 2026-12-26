-- +goose Up

-- =========================================================================
-- 6. Quality Inspection (MFG-09, INV-16)
-- =========================================================================
CREATE TABLE IF NOT EXISTS quality_inspection (
    id text PRIMARY KEY,
    doc_no text NOT NULL UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    source_type text NOT NULL CHECK (source_type IN ('goods_receipt', 'production_output')),
    source_id text NOT NULL,
    source_doc_no text NOT NULL DEFAULT '',
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    batch_id text REFERENCES batch(id) ON DELETE RESTRICT,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    target_warehouse_id text REFERENCES warehouse(id) ON DELETE RESTRICT,
    qty numeric(20,6) NOT NULL CHECK (qty > 0),
    unit_cost numeric(20,6) NOT NULL DEFAULT 0.000000,
    status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'passed', 'failed', 'returned')),
    inspector_name text NOT NULL DEFAULT '',
    inspection_date date NOT NULL,
    parameters jsonb NOT NULL DEFAULT '[]'::jsonb,
    notes text NOT NULL DEFAULT '',
    decision_reason text NOT NULL DEFAULT '',
    journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    version integer NOT NULL DEFAULT 1,
    created_by text NOT NULL DEFAULT '',
    decided_at timestamptz,
    returned_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS qi_branch_idx ON quality_inspection(branch_id, status);

CREATE INDEX IF NOT EXISTS qi_source_idx ON quality_inspection(source_type, source_id);

CREATE INDEX IF NOT EXISTS qi_batch_idx ON quality_inspection(batch_id);

-- =========================================================================
-- 7. Subcontract Order (MFG-08)
-- =========================================================================
CREATE TABLE IF NOT EXISTS mfg_subcontract_order (
    id text PRIMARY KEY,
    doc_no text NOT NULL UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    vendor_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    output_item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    output_uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    planned_output_qty numeric(20,6) NOT NULL CHECK (planned_output_qty > 0),
    received_output_qty numeric(20,6) NOT NULL DEFAULT 0.000000 CHECK (received_output_qty >= 0),
    source_warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    vendor_warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    target_warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    service_fee numeric(20,2) NOT NULL DEFAULT 0.00 CHECK (service_fee >= 0),
    material_cost_sent numeric(20,2) NOT NULL DEFAULT 0.00,
    total_received_cost numeric(20,2) NOT NULL DEFAULT 0.00,
    status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'sent', 'partial', 'received', 'closed', 'cancelled')),
    posting_date date NOT NULL,
    notes text NOT NULL DEFAULT '',
    cancel_reason text NOT NULL DEFAULT '',
    version integer NOT NULL DEFAULT 1,
    created_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS mfg_sub_branch_idx ON mfg_subcontract_order(branch_id, status);

CREATE TABLE IF NOT EXISTS mfg_subcontract_material (
    id text PRIMARY KEY,
    subcontract_order_id text NOT NULL REFERENCES mfg_subcontract_order(id) ON DELETE CASCADE,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    planned_qty numeric(20,6) NOT NULL CHECK (planned_qty > 0),
    sent_qty numeric(20,6) NOT NULL DEFAULT 0.000000 CHECK (sent_qty >= 0),
    consumed_qty numeric(20,6) NOT NULL DEFAULT 0.000000 CHECK (consumed_qty >= 0),
    sent_cost numeric(20,2) NOT NULL DEFAULT 0.00
);

-- +goose Down
SELECT 1;
