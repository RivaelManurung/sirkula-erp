-- +goose Up

-- 10. Picking & packing (SAL-17)
CREATE TABLE IF NOT EXISTS pick_list (
    id text PRIMARY KEY,
    number text,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    sales_order_id text REFERENCES sales_order(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    picker_name text,
    notes text,
    created_by text NOT NULL,
    confirmed_by text,
    confirmed_at timestamptz,
    packed_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT pick_list_status_chk CHECK (status IN ('draft', 'picked', 'packed', 'cancelled'))
);

CREATE TABLE IF NOT EXISTS pick_list_line (
    id text PRIMARY KEY,
    pick_list_id text NOT NULL REFERENCES pick_list(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    sales_order_line_id text REFERENCES sales_order_line(id) ON DELETE RESTRICT,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    requested_qty numeric(20,6) NOT NULL,
    picked_qty numeric(20,6) NOT NULL DEFAULT 0.000000,
    batch_no text,
    serial_no text,
    location_code text,
    UNIQUE (pick_list_id, line_no)
);

CREATE TABLE IF NOT EXISTS packing_package (
    id text PRIMARY KEY,
    pick_list_id text NOT NULL REFERENCES pick_list(id) ON DELETE CASCADE,
    package_no text NOT NULL,
    weight_kg numeric(20,6) NOT NULL DEFAULT 0.000000,
    dimensions text,
    notes text,
    UNIQUE (pick_list_id, package_no)
);

-- 11. Pengiriman dan ekspedisi (SAL-18)
CREATE TABLE IF NOT EXISTS shipment (
    id text PRIMARY KEY,
    number text,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    delivery_note_id text REFERENCES delivery_note(id) ON DELETE RESTRICT,
    pick_list_id text REFERENCES pick_list(id) ON DELETE RESTRICT,
    courier_name text,
    driver_name text,
    vehicle_no text,
    tracking_no text,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    dispatched_at timestamptz,
    delivered_at timestamptz,
    receiver_name text,
    pod_notes text,
    notes text,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT shipment_status_chk CHECK (status IN ('draft', 'dispatched', 'in_transit', 'delivered', 'cancelled'))
);

CREATE INDEX IF NOT EXISTS shipment_branch_status_idx ON shipment(branch_id, status);

CREATE TABLE IF NOT EXISTS shipment_event (
    id text PRIMARY KEY,
    shipment_id text NOT NULL REFERENCES shipment(id) ON DELETE CASCADE,
    event_at timestamptz NOT NULL DEFAULT now(),
    status text NOT NULL,
    location text,
    notes text,
    created_by text NOT NULL
);

-- +goose Down
SELECT 1;
