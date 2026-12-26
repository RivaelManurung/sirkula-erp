-- +goose Up

CREATE TABLE IF NOT EXISTS warehouse_bin (
    id text PRIMARY KEY,
    warehouse_id text NOT NULL REFERENCES warehouse(id),
    branch_id text NOT NULL REFERENCES branch(id),
    code text NOT NULL,
    zone text NOT NULL DEFAULT '',
    aisle text NOT NULL DEFAULT '',
    rack text NOT NULL DEFAULT '',
    level text NOT NULL DEFAULT '',
    capacity_qty numeric(20,6) NOT NULL DEFAULT 0,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (warehouse_id, code)
);

CREATE TABLE IF NOT EXISTS bin_stock (
    id text PRIMARY KEY,
    bin_id text NOT NULL REFERENCES warehouse_bin(id),
    warehouse_id text NOT NULL REFERENCES warehouse(id),
    item_id text NOT NULL REFERENCES item(id),
    batch_id text,
    qty numeric(20,6) NOT NULL DEFAULT 0 CHECK (qty >= 0),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (bin_id, item_id)
);

CREATE TABLE IF NOT EXISTS bin_movement (
    id text PRIMARY KEY,
    bin_id text NOT NULL REFERENCES warehouse_bin(id),
    warehouse_id text NOT NULL REFERENCES warehouse(id),
    branch_id text NOT NULL REFERENCES branch(id),
    item_id text NOT NULL REFERENCES item(id),
    direction text NOT NULL CHECK (direction IN ('putaway', 'pick')),
    qty numeric(20,6) NOT NULL CHECK (qty > 0),
    reference text NOT NULL DEFAULT '',
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
SELECT 1;
