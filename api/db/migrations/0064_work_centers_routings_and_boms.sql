-- +goose Up

-- F8 Produksi: MFG-01..06, MFG-08, MFG-09, MFG-11, INV-16, INV-17.

-- =========================================================================
-- 1. Work Center & Routing (MFG-03)
-- =========================================================================
CREATE TABLE IF NOT EXISTS mfg_work_center (
    id text PRIMARY KEY,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    labor_rate_per_hour numeric(20,2) NOT NULL DEFAULT 0.00 CHECK (labor_rate_per_hour >= 0),
    overhead_rate_per_hour numeric(20,2) NOT NULL DEFAULT 0.00 CHECK (overhead_rate_per_hour >= 0),
    description text NOT NULL DEFAULT '',
    active boolean NOT NULL DEFAULT true,
    version integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS mfg_work_center_branch_idx ON mfg_work_center(branch_id);

CREATE TABLE IF NOT EXISTS mfg_routing (
    id text PRIMARY KEY,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    active boolean NOT NULL DEFAULT true,
    version integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS mfg_routing_branch_idx ON mfg_routing(branch_id);

CREATE TABLE IF NOT EXISTS mfg_routing_op (
    id text PRIMARY KEY,
    routing_id text NOT NULL REFERENCES mfg_routing(id) ON DELETE CASCADE,
    sequence integer NOT NULL CHECK (sequence > 0),
    work_center_id text NOT NULL REFERENCES mfg_work_center(id) ON DELETE RESTRICT,
    operation_name text NOT NULL,
    std_hours numeric(20,6) NOT NULL DEFAULT 0.000000 CHECK (std_hours >= 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (routing_id, sequence)
);

-- =========================================================================
-- 2. Bill of Materials / BOM (MFG-01)
-- =========================================================================
CREATE TABLE IF NOT EXISTS mfg_bom (
    id text PRIMARY KEY,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    code text NOT NULL UNIQUE,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    bom_version integer NOT NULL CHECK (bom_version > 0),
    output_qty numeric(20,6) NOT NULL CHECK (output_qty > 0),
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    routing_id text REFERENCES mfg_routing(id) ON DELETE RESTRICT,
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('draft', 'active', 'inactive')),
    is_default boolean NOT NULL DEFAULT false,
    notes text NOT NULL DEFAULT '',
    std_material_cost numeric(20,2) NOT NULL DEFAULT 0.00,
    std_labor_cost numeric(20,2) NOT NULL DEFAULT 0.00,
    std_overhead_cost numeric(20,2) NOT NULL DEFAULT 0.00,
    std_total_cost numeric(20,2) NOT NULL DEFAULT 0.00,
    std_unit_cost numeric(20,2) NOT NULL DEFAULT 0.00,
    version integer NOT NULL DEFAULT 1,
    created_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (item_id, bom_version)
);

CREATE INDEX IF NOT EXISTS mfg_bom_branch_idx ON mfg_bom(branch_id);

CREATE INDEX IF NOT EXISTS mfg_bom_item_idx ON mfg_bom(item_id, status);

CREATE TABLE IF NOT EXISTS mfg_bom_line (
    id text PRIMARY KEY,
    bom_id text NOT NULL REFERENCES mfg_bom(id) ON DELETE CASCADE,
    line_no integer NOT NULL CHECK (line_no > 0),
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    qty numeric(20,6) NOT NULL CHECK (qty > 0),
    scrap_percent numeric(8,4) NOT NULL DEFAULT 0.0000 CHECK (scrap_percent >= 0 AND scrap_percent < 100),
    std_unit_cost numeric(20,2) NOT NULL DEFAULT 0.00 CHECK (std_unit_cost >= 0),
    UNIQUE (bom_id, line_no)
);

-- +goose Down
SELECT 1;
