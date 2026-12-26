-- +goose Up

-- 10. Permintaan transfer antar cabang (INV-23)
CREATE TABLE IF NOT EXISTS transfer_request (
    id text PRIMARY KEY,
    number text UNIQUE,
    requester_branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    source_branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    from_warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    to_warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    needed_date date,
    requester_id text NOT NULL,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    notes text,
    cancel_reason text,
    created_by text NOT NULL,
    approved_by text,
    approved_at timestamptz,
    posted_by text,
    posted_at timestamptz,
    cancelled_by text,
    cancelled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT transfer_request_status_chk CHECK (status IN ('draft', 'pending_approval', 'approved', 'posted', 'cancelled'))
);

CREATE TABLE IF NOT EXISTS transfer_request_line (
    id text PRIMARY KEY,
    request_id text NOT NULL REFERENCES transfer_request(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    qty numeric(20,6) NOT NULL CHECK (qty > 0),
    notes text,
    UNIQUE (request_id, line_no)
);

ALTER TABLE stock_transfer ADD COLUMN IF NOT EXISTS transfer_request_id text REFERENCES transfer_request(id) ON DELETE SET NULL;

ALTER TABLE stock_transfer_line ADD COLUMN IF NOT EXISTS transfer_request_line_id text;

-- +goose Down
SELECT 1;
