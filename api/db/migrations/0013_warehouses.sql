-- +goose Up

-- =========================================================================
-- 3. Master Dagang (MD-02..06, MD-14, MD-15)
-- =========================================================================
CREATE TABLE IF NOT EXISTS warehouse (
    id text PRIMARY KEY,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    type text NOT NULL DEFAULT 'regular',
    stock_account_id text REFERENCES account(id) ON DELETE RESTRICT,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT warehouse_type_chk CHECK (type IN ('regular', 'transit', 'quarantine'))
);

CREATE INDEX IF NOT EXISTS warehouse_branch_idx ON warehouse(branch_id);

CREATE UNIQUE INDEX IF NOT EXISTS idx_warehouse_one_transit_per_branch
    ON warehouse (branch_id)
    WHERE type = 'transit' AND active = true;

-- +goose Down
SELECT 1;
