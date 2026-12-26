-- +goose Up

-- =========================================================================
-- 4. Delivery Notes (SAL-06, INV-26)
-- =========================================================================
CREATE TABLE IF NOT EXISTS delivery_note (
    id text PRIMARY KEY,
    doc_number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    customer_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    sales_order_id text REFERENCES sales_order(id) ON DELETE SET NULL,
    amended_from_id text REFERENCES delivery_note(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    billing_address_id text REFERENCES party_address(id) ON DELETE SET NULL,
    shipping_address_id text REFERENCES party_address(id) ON DELETE SET NULL,
    salesperson_id text REFERENCES app_user(id) ON DELETE SET NULL,
    owner_id text REFERENCES app_user(id) ON DELETE SET NULL,
    terms_template_id text REFERENCES terms_template(id) ON DELETE SET NULL,
    terms_snapshot text,
    credit_override_by text,
    credit_override_reason text,
    journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    reversal_journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    received_at timestamptz,
    receiver_name text,
    received_notes text,
    status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'pending_approval', 'approved', 'posted', 'cancelled')),
    version integer NOT NULL DEFAULT 1,
    print_count integer NOT NULL DEFAULT 0,
    notes text,
    cancel_reason text,
    created_by text NOT NULL,
    posted_by text,
    posted_at timestamptz,
    cancelled_by text,
    cancelled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS delivery_note_branch_idx ON delivery_note(branch_id, posting_date);

CREATE INDEX IF NOT EXISTS delivery_note_customer_idx ON delivery_note(customer_id);

CREATE INDEX IF NOT EXISTS delivery_note_so_idx ON delivery_note(sales_order_id);

CREATE TABLE IF NOT EXISTS delivery_note_line (
    id text PRIMARY KEY,
    delivery_note_id text NOT NULL REFERENCES delivery_note(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    sales_order_line_id text REFERENCES sales_order_line(id) ON DELETE SET NULL,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    conversion_factor numeric(20,9) NOT NULL DEFAULT 1.000000000,
    qty numeric(20,6) NOT NULL CHECK (qty > 0),
    base_qty numeric(20,6) NOT NULL CHECK (base_qty > 0),
    qty_returned_base numeric(20,6) NOT NULL DEFAULT 0.000000 CHECK (qty_returned_base >= 0),
    qty_invoiced_base numeric(20,6) NOT NULL DEFAULT 0.000000 CHECK (qty_invoiced_base >= 0),
    unit_cost_out numeric(20,6) NOT NULL DEFAULT 0.000000,
    total_cost_out numeric(20,2) NOT NULL DEFAULT 0.00,
    notes text,
    UNIQUE (delivery_note_id, line_no)
);

-- +goose Down
SELECT 1;
