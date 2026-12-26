-- +goose Up

-- =============================================================================
-- F6.4 Drop-Ship, Settlement Marketplace, PPh 22 & Bin/Rak (SAL-15, SAL-20, TAX-12, INV-12)
-- =============================================================================

CREATE TABLE IF NOT EXISTS drop_ship_order (
    id text PRIMARY KEY,
    number text,
    branch_id text NOT NULL REFERENCES branch(id),
    sales_order_id text,
    purchase_order_id text,
    vendor_id text NOT NULL REFERENCES party(id),
    customer_id text NOT NULL REFERENCES party(id),
    doc_date date NOT NULL,
    status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'dispatched', 'delivered', 'cancelled')),
    tracking_no text NOT NULL DEFAULT '',
    receiver_name text NOT NULL DEFAULT '',
    delivered_at date,
    cancel_reason text,
    notes text NOT NULL DEFAULT '',
    version integer NOT NULL DEFAULT 1,
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS drop_ship_line (
    id text PRIMARY KEY,
    drop_ship_id text NOT NULL REFERENCES drop_ship_order(id) ON DELETE CASCADE,
    item_id text NOT NULL REFERENCES item(id),
    qty numeric(20,6) NOT NULL CHECK (qty > 0),
    unit_cost numeric(20,6) NOT NULL DEFAULT 0,
    unit_price numeric(20,6) NOT NULL DEFAULT 0,
    notes text NOT NULL DEFAULT ''
);

-- +goose Down
SELECT 1;
