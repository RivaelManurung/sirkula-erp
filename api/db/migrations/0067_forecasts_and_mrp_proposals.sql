-- +goose Up

-- =========================================================================
-- 8. Demand Forecast & MRP (INV-17, MFG-06)
-- =========================================================================
CREATE TABLE IF NOT EXISTS demand_forecast (
    id text PRIMARY KEY,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    period text NOT NULL,
    forecast_qty numeric(20,6) NOT NULL CHECK (forecast_qty >= 0),
    source text NOT NULL DEFAULT 'manual' CHECK (source IN ('manual', 'import')),
    notes text NOT NULL DEFAULT '',
    created_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (branch_id, item_id, period)
);

CREATE INDEX IF NOT EXISTS demand_forecast_branch_period_idx ON demand_forecast(branch_id, period);

CREATE TABLE IF NOT EXISTS mfg_mrp_proposal (
    id text PRIMARY KEY,
    run_id text NOT NULL,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    period text NOT NULL,
    proposal_type text NOT NULL CHECK (proposal_type IN ('work_order', 'purchase_order')),
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    bom_id text REFERENCES mfg_bom(id) ON DELETE SET NULL,
    gross_demand numeric(20,6) NOT NULL DEFAULT 0.000000,
    on_hand_qty numeric(20,6) NOT NULL DEFAULT 0.000000,
    open_supply_qty numeric(20,6) NOT NULL DEFAULT 0.000000,
    net_qty numeric(20,6) NOT NULL CHECK (net_qty >= 0),
    status text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'converted', 'dismissed')),
    created_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (branch_id, period, proposal_type, item_id)
);

CREATE INDEX IF NOT EXISTS mfg_mrp_proposal_branch_idx ON mfg_mrp_proposal(branch_id, period, status);

-- +goose Down
SELECT 1;
