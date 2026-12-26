-- +goose Up

-- 6. Penerimaan barang (PUR-03, INV-27)
CREATE TABLE IF NOT EXISTS goods_receipt (
    id text PRIMARY KEY,
    number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    vendor_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    po_id text REFERENCES purchase_order(id) ON DELETE RESTRICT,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    inspection_warehouse_id text REFERENCES warehouse(id) ON DELETE RESTRICT,
    inspection_required boolean NOT NULL DEFAULT false,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    notes text,
    cancel_reason text,
    period_id text REFERENCES accounting_period(id) ON DELETE RESTRICT,
    print_count integer NOT NULL DEFAULT 0,
    created_by text NOT NULL,
    approved_by text,
    approved_at timestamptz,
    posted_by text,
    posted_at timestamptz,
    cancelled_by text,
    cancelled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT goods_receipt_status_chk CHECK (status IN ('draft', 'pending_approval', 'approved', 'posted', 'cancelled'))
);

CREATE INDEX IF NOT EXISTS goods_receipt_po_idx ON goods_receipt(po_id);

CREATE INDEX IF NOT EXISTS goods_receipt_vendor_idx ON goods_receipt(vendor_id);

CREATE TABLE IF NOT EXISTS goods_receipt_line (
    id text PRIMARY KEY,
    receipt_id text NOT NULL REFERENCES goods_receipt(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    po_line_id text REFERENCES purchase_order_line(id) ON DELETE RESTRICT,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    description text,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    conversion_factor numeric(20,9) NOT NULL DEFAULT 1.000000000,
    qty_received numeric(20,6) NOT NULL DEFAULT 0.000000,
    qty_rejected numeric(20,6) NOT NULL DEFAULT 0.000000,
    base_qty numeric(20,6) NOT NULL DEFAULT 0.000000,
    unit_cost numeric(20,6) NOT NULL DEFAULT 0.000000,
    line_value numeric(20,2) NOT NULL DEFAULT 0.00,
    qty_billed numeric(20,6) NOT NULL DEFAULT 0.000000,
    qty_returned numeric(20,6) NOT NULL DEFAULT 0.000000,
    qty_inspected_rejected numeric(20,6) NOT NULL DEFAULT 0.000000,
    inspection_status text NOT NULL DEFAULT 'lulus',
    stock_warehouse_id text REFERENCES warehouse(id) ON DELETE RESTRICT,
    tax_code_id text REFERENCES tax_code(id) ON DELETE RESTRICT,
    tax_rate_id text,
    tax_treatment text,
    price_inclusive boolean NOT NULL DEFAULT false,
    tax_rate_percent numeric(10,4) NOT NULL DEFAULT 0.0000,
    dpp_numerator integer NOT NULL DEFAULT 1,
    dpp_denominator integer NOT NULL DEFAULT 1,
    tax_base numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    notes text,
    UNIQUE (receipt_id, line_no),
    CONSTRAINT goods_receipt_line_insp_chk CHECK (inspection_status IN ('lulus', 'menunggu', 'ditolak'))
);

-- +goose Down
SELECT 1;
