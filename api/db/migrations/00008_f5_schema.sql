-- +goose Up
-- +goose StatementBegin

-- =========================================================================
-- Phase F5: Distribusi Lanjutan
-- INV-09, PUR-09, PUR-10, PUR-12
-- MD-12, MD-17, MD-18, MD-19, SAL-13, MFG-07
-- SAL-16, SAL-17, SAL-18, INV-13, INV-14
-- POS-01..POS-07
-- SAL-19, ADM-15, DOC-07
-- =========================================================================

-- 1. Item extensions for variants (MD-12), bundles (MD-17), restock max (INV-09), volume (PUR-12)
ALTER TABLE item
    ADD COLUMN IF NOT EXISTS max_stock_qty numeric(20,6) NOT NULL DEFAULT 0.000000,
    ADD COLUMN IF NOT EXISTS volume numeric(20,6),
    ADD COLUMN IF NOT EXISTS is_template boolean NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS parent_item_id text REFERENCES item(id) ON DELETE RESTRICT,
    ADD COLUMN IF NOT EXISTS variant_attributes jsonb NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN IF NOT EXISTS is_bundle boolean NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS default_sales_price numeric(20,2) NOT NULL DEFAULT 0.00;
CREATE INDEX IF NOT EXISTS item_parent_idx ON item(parent_item_id);

-- 2. RFQ & perbandingan pemasok (PUR-09)
CREATE TABLE IF NOT EXISTS rfq (
    id text PRIMARY KEY,
    number text,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    due_date date,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    notes text,
    awarded_vendor_id text REFERENCES party(id) ON DELETE RESTRICT,
    awarded_po_id text REFERENCES purchase_order(id) ON DELETE RESTRICT,
    cancel_reason text,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT rfq_status_chk CHECK (status IN ('draft', 'sent', 'awarded', 'cancelled'))
);
CREATE INDEX IF NOT EXISTS rfq_branch_status_idx ON rfq(branch_id, status);

CREATE TABLE IF NOT EXISTS rfq_line (
    id text PRIMARY KEY,
    rfq_id text NOT NULL REFERENCES rfq(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    warehouse_id text REFERENCES warehouse(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    qty numeric(20,6) NOT NULL,
    notes text,
    UNIQUE (rfq_id, line_no),
    CONSTRAINT rfq_line_qty_chk CHECK (qty > 0)
);

CREATE TABLE IF NOT EXISTS rfq_vendor (
    id text PRIMARY KEY,
    rfq_id text NOT NULL REFERENCES rfq(id) ON DELETE CASCADE,
    vendor_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    sent_at timestamptz,
    UNIQUE (rfq_id, vendor_id)
);

CREATE TABLE IF NOT EXISTS rfq_quote (
    id text PRIMARY KEY,
    rfq_id text NOT NULL REFERENCES rfq(id) ON DELETE CASCADE,
    vendor_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    quote_date date NOT NULL,
    lead_time_days integer NOT NULL DEFAULT 0,
    payment_terms text,
    total_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    notes text,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (rfq_id, vendor_id)
);

CREATE TABLE IF NOT EXISTS rfq_quote_line (
    id text PRIMARY KEY,
    quote_id text NOT NULL REFERENCES rfq_quote(id) ON DELETE CASCADE,
    rfq_line_id text NOT NULL REFERENCES rfq_line(id) ON DELETE CASCADE,
    unit_price numeric(20,6) NOT NULL DEFAULT 0.000000,
    line_total numeric(20,2) NOT NULL DEFAULT 0.00,
    lead_time_days integer NOT NULL DEFAULT 0,
    notes text,
    UNIQUE (quote_id, rfq_line_id),
    CONSTRAINT rfq_quote_line_price_chk CHECK (unit_price >= 0)
);

-- 3. Daftar harga pemasok (PUR-10)
CREATE TABLE IF NOT EXISTS vendor_price_list (
    id text PRIMARY KEY,
    vendor_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    code text NOT NULL,
    name text NOT NULL,
    currency text NOT NULL DEFAULT 'IDR',
    effective_from date NOT NULL,
    effective_to date,
    active boolean NOT NULL DEFAULT true,
    notes text,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (vendor_id, code)
);

CREATE TABLE IF NOT EXISTS vendor_price_list_line (
    id text PRIMARY KEY,
    price_list_id text NOT NULL REFERENCES vendor_price_list(id) ON DELETE CASCADE,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    min_qty numeric(20,6) NOT NULL DEFAULT 1.000000,
    unit_price numeric(20,6) NOT NULL DEFAULT 0.000000,
    lead_time_days integer NOT NULL DEFAULT 0,
    UNIQUE (price_list_id, item_id, uom_id, min_qty),
    CONSTRAINT vpl_line_price_chk CHECK (unit_price >= 0),
    CONSTRAINT vpl_line_qty_chk CHECK (min_qty > 0)
);

-- 4. Landed cost (PUR-12)
CREATE TABLE IF NOT EXISTS landed_cost (
    id text PRIMARY KEY,
    number text,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    allocation_method text NOT NULL DEFAULT 'value',
    total_charges numeric(20,2) NOT NULL DEFAULT 0.00,
    journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    reversal_journal_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    notes text,
    cancel_reason text,
    created_by text NOT NULL,
    posted_by text,
    posted_at timestamptz,
    cancelled_by text,
    cancelled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT landed_cost_method_chk CHECK (allocation_method IN ('value', 'qty', 'weight', 'volume')),
    CONSTRAINT landed_cost_status_chk CHECK (status IN ('draft', 'posted', 'cancelled'))
);
CREATE INDEX IF NOT EXISTS landed_cost_branch_status_idx ON landed_cost(branch_id, status);

CREATE TABLE IF NOT EXISTS landed_cost_receipt (
    id text PRIMARY KEY,
    landed_cost_id text NOT NULL REFERENCES landed_cost(id) ON DELETE CASCADE,
    receipt_id text NOT NULL REFERENCES goods_receipt(id) ON DELETE RESTRICT,
    UNIQUE (landed_cost_id, receipt_id)
);

CREATE TABLE IF NOT EXISTS landed_cost_charge (
    id text PRIMARY KEY,
    landed_cost_id text NOT NULL REFERENCES landed_cost(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    description text NOT NULL,
    expense_account_id text NOT NULL REFERENCES account(id) ON DELETE RESTRICT,
    amount numeric(20,2) NOT NULL,
    UNIQUE (landed_cost_id, line_no),
    CONSTRAINT landed_cost_charge_amt_chk CHECK (amount > 0)
);

CREATE TABLE IF NOT EXISTS landed_cost_allocation (
    id text PRIMARY KEY,
    landed_cost_id text NOT NULL REFERENCES landed_cost(id) ON DELETE CASCADE,
    receipt_id text NOT NULL REFERENCES goods_receipt(id) ON DELETE RESTRICT,
    receipt_line_id text NOT NULL REFERENCES goods_receipt_line(id) ON DELETE RESTRICT,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    basis_value numeric(20,6) NOT NULL DEFAULT 0.000000,
    allocated_amount numeric(20,2) NOT NULL DEFAULT 0.00
);

-- 5. Paket jual / bundle (MD-17)
CREATE TABLE IF NOT EXISTS item_bundle (
    id text PRIMARY KEY,
    item_id text NOT NULL UNIQUE REFERENCES item(id) ON DELETE RESTRICT,
    name text NOT NULL,
    active boolean NOT NULL DEFAULT true,
    notes text,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS item_bundle_component (
    id text PRIMARY KEY,
    bundle_id text NOT NULL REFERENCES item_bundle(id) ON DELETE CASCADE,
    component_item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    qty numeric(20,6) NOT NULL,
    UNIQUE (bundle_id, component_item_id),
    CONSTRAINT bundle_comp_qty_chk CHECK (qty > 0)
);

-- 6. Barang pengganti (MD-18)
CREATE TABLE IF NOT EXISTS item_substitute (
    id text PRIMARY KEY,
    item_id text NOT NULL REFERENCES item(id) ON DELETE CASCADE,
    substitute_item_id text NOT NULL REFERENCES item(id) ON DELETE CASCADE,
    is_bidirectional boolean NOT NULL DEFAULT false,
    priority integer NOT NULL DEFAULT 1,
    notes text,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (item_id, substitute_item_id),
    CONSTRAINT item_sub_self_chk CHECK (item_id <> substitute_item_id)
);

-- 7. Kode barang pemasok/pelanggan (MD-19)
CREATE TABLE IF NOT EXISTS partner_item_code (
    id text PRIMARY KEY,
    party_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    kind text NOT NULL DEFAULT 'customer',
    partner_sku text NOT NULL,
    partner_name text,
    notes text,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (party_id, item_id, kind),
    CONSTRAINT partner_item_kind_chk CHECK (kind IN ('customer', 'supplier'))
);

-- 8. Aturan promo (SAL-13)
CREATE TABLE IF NOT EXISTS promo_rule (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    promo_type text NOT NULL,
    branch_id text REFERENCES branch(id) ON DELETE RESTRICT,
    item_id text REFERENCES item(id) ON DELETE RESTRICT,
    min_qty numeric(20,6) NOT NULL DEFAULT 0.000000,
    min_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    discount_percent numeric(10,4) NOT NULL DEFAULT 0.0000,
    discount_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    free_item_id text REFERENCES item(id) ON DELETE RESTRICT,
    free_qty numeric(20,6) NOT NULL DEFAULT 0.000000,
    priority integer NOT NULL DEFAULT 10,
    stackable boolean NOT NULL DEFAULT false,
    start_date date NOT NULL,
    end_date date,
    active boolean NOT NULL DEFAULT true,
    notes text,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT promo_type_chk CHECK (promo_type IN ('percent_discount', 'fixed_discount', 'free_item'))
);

-- 9. Rakit / pecah / repack (MFG-07)
CREATE TABLE IF NOT EXISTS repack_order (
    id text PRIMARY KEY,
    number text,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    total_in_value numeric(20,2) NOT NULL DEFAULT 0.00,
    total_out_value numeric(20,2) NOT NULL DEFAULT 0.00,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    notes text,
    cancel_reason text,
    created_by text NOT NULL,
    posted_by text,
    posted_at timestamptz,
    cancelled_by text,
    cancelled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT repack_status_chk CHECK (status IN ('draft', 'posted', 'cancelled'))
);
CREATE INDEX IF NOT EXISTS repack_branch_status_idx ON repack_order(branch_id, status);

CREATE TABLE IF NOT EXISTS repack_line (
    id text PRIMARY KEY,
    repack_id text NOT NULL REFERENCES repack_order(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    direction text NOT NULL,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    qty numeric(20,6) NOT NULL,
    base_qty numeric(20,6) NOT NULL,
    unit_cost numeric(20,6) NOT NULL DEFAULT 0.000000,
    value_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    batch_no text,
    expiry_date date,
    serial_no text,
    UNIQUE (repack_id, line_no),
    CONSTRAINT repack_line_dir_chk CHECK (direction IN ('in', 'out')),
    CONSTRAINT repack_line_qty_chk CHECK (qty > 0 AND base_qty > 0)
);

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

-- 12. Kasir / Point of Sale (POS-01..POS-07)
CREATE TABLE IF NOT EXISTS pos_session (
    id text PRIMARY KEY,
    number text,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    cash_account_id text NOT NULL REFERENCES account(id) ON DELETE RESTRICT,
    cashier_id text NOT NULL REFERENCES app_user(id) ON DELETE RESTRICT,
    status text NOT NULL DEFAULT 'open',
    version integer NOT NULL DEFAULT 1,
    opened_at timestamptz NOT NULL DEFAULT now(),
    opening_float numeric(20,2) NOT NULL DEFAULT 0.00,
    closed_at timestamptz,
    closed_by text,
    expected_cash numeric(20,2) NOT NULL DEFAULT 0.00,
    counted_cash numeric(20,2),
    variance_amount numeric(20,2),
    variance_journal_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    notes text,
    CONSTRAINT pos_session_status_chk CHECK (status IN ('open', 'closed'))
);
CREATE INDEX IF NOT EXISTS pos_session_branch_status_idx ON pos_session(branch_id, status);

CREATE TABLE IF NOT EXISTS pos_cash_movement (
    id text PRIMARY KEY,
    session_id text NOT NULL REFERENCES pos_session(id) ON DELETE CASCADE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    direction text NOT NULL,
    amount numeric(20,2) NOT NULL,
    reason text NOT NULL,
    journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT pos_cash_mv_dir_chk CHECK (direction IN ('in', 'out')),
    CONSTRAINT pos_cash_mv_amt_chk CHECK (amount > 0)
);

CREATE TABLE IF NOT EXISTS pos_sale (
    id text PRIMARY KEY,
    number text,
    session_id text NOT NULL REFERENCES pos_session(id) ON DELETE RESTRICT,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    customer_id text REFERENCES party(id) ON DELETE RESTRICT,
    kind text NOT NULL DEFAULT 'sale',
    original_sale_id text REFERENCES pos_sale(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    subtotal numeric(20,2) NOT NULL DEFAULT 0.00,
    discount_total numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_total numeric(20,2) NOT NULL DEFAULT 0.00,
    grand_total numeric(20,2) NOT NULL DEFAULT 0.00,
    mdr_total numeric(20,2) NOT NULL DEFAULT 0.00,
    change_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    cogs_total numeric(20,2) NOT NULL DEFAULT 0.00,
    journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    reversal_journal_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    void_reason text,
    voided_by text,
    voided_at timestamptz,
    notes text,
    created_by text NOT NULL,
    posted_by text,
    posted_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT pos_sale_kind_chk CHECK (kind IN ('sale', 'return')),
    CONSTRAINT pos_sale_status_chk CHECK (status IN ('draft', 'posted', 'voided'))
);
CREATE INDEX IF NOT EXISTS pos_sale_session_idx ON pos_sale(session_id, status);

CREATE TABLE IF NOT EXISTS pos_sale_line (
    id text PRIMARY KEY,
    sale_id text NOT NULL REFERENCES pos_sale(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    qty numeric(20,6) NOT NULL,
    base_qty numeric(20,6) NOT NULL,
    unit_price numeric(20,6) NOT NULL,
    discount_percent numeric(10,4) NOT NULL DEFAULT 0.0000,
    discount_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_code_id text REFERENCES tax_code(id) ON DELETE RESTRICT,
    tax_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    line_total numeric(20,2) NOT NULL DEFAULT 0.00,
    unit_cost numeric(20,6) NOT NULL DEFAULT 0.000000,
    cogs_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    batch_no text,
    serial_no text,
    UNIQUE (sale_id, line_no),
    CONSTRAINT pos_sale_line_qty_chk CHECK (qty > 0 AND base_qty > 0)
);

CREATE TABLE IF NOT EXISTS pos_payment (
    id text PRIMARY KEY,
    sale_id text NOT NULL REFERENCES pos_sale(id) ON DELETE CASCADE,
    method text NOT NULL,
    bank_account_id text REFERENCES bank_account(id) ON DELETE RESTRICT,
    amount numeric(20,2) NOT NULL,
    mdr_percent numeric(10,4) NOT NULL DEFAULT 0.0000,
    mdr_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    reference text,
    CONSTRAINT pos_payment_method_chk CHECK (method IN ('cash', 'transfer', 'qris', 'edc')),
    CONSTRAINT pos_payment_amt_chk CHECK (amount > 0)
);

-- 13. Penagihan piutang & janji bayar (SAL-19)
CREATE TABLE IF NOT EXISTS ar_collection_reminder (
    id text PRIMARY KEY,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    invoice_id text NOT NULL REFERENCES sales_invoice(id) ON DELETE RESTRICT,
    customer_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    stage integer NOT NULL DEFAULT 1,
    channel text NOT NULL DEFAULT 'manual',
    notes text,
    sent_at timestamptz NOT NULL DEFAULT now(),
    created_by text NOT NULL,
    CONSTRAINT ar_rem_stage_chk CHECK (stage IN (1, 2, 3)),
    CONSTRAINT ar_rem_channel_chk CHECK (channel IN ('manual', 'email', 'whatsapp'))
);

CREATE TABLE IF NOT EXISTS ar_payment_promise (
    id text PRIMARY KEY,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    invoice_id text NOT NULL REFERENCES sales_invoice(id) ON DELETE RESTRICT,
    customer_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    promised_date date NOT NULL,
    promised_amount numeric(20,2) NOT NULL,
    status text NOT NULL DEFAULT 'open',
    notes text,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ar_promise_status_chk CHECK (status IN ('open', 'kept', 'broken')),
    CONSTRAINT ar_promise_amt_chk CHECK (promised_amount > 0)
);

-- 14. Konfigurasi SMTP & Outbox Email (ADM-15, DOC-07)
CREATE TABLE IF NOT EXISTS email_setting (
    id text PRIMARY KEY,
    enabled boolean NOT NULL DEFAULT false,
    host text NOT NULL DEFAULT '',
    port integer NOT NULL DEFAULT 587,
    username text NOT NULL DEFAULT '',
    password_encrypted text NOT NULL DEFAULT '',
    from_email text NOT NULL DEFAULT '',
    from_name text NOT NULL DEFAULT 'Sirkula ERP',
    use_tls boolean NOT NULL DEFAULT true,
    updated_by text,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS email_outbox (
    id text PRIMARY KEY,
    branch_id text REFERENCES branch(id) ON DELETE RESTRICT,
    entity text,
    entity_id text,
    recipients jsonb NOT NULL DEFAULT '[]'::jsonb,
    subject text NOT NULL,
    body text NOT NULL DEFAULT '',
    attachment_name text,
    status text NOT NULL DEFAULT 'queued',
    error_message text,
    created_by text NOT NULL,
    sent_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT email_outbox_status_chk CHECK (status IN ('queued', 'sent', 'skipped_smtp_disabled', 'failed'))
);
CREATE INDEX IF NOT EXISTS email_outbox_entity_idx ON email_outbox(entity, entity_id);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS email_outbox;
DROP TABLE IF EXISTS email_setting;
DROP TABLE IF EXISTS ar_payment_promise;
DROP TABLE IF EXISTS ar_collection_reminder;
DROP TABLE IF EXISTS pos_payment;
DROP TABLE IF EXISTS pos_sale_line;
DROP TABLE IF EXISTS pos_sale;
DROP TABLE IF EXISTS pos_cash_movement;
DROP TABLE IF EXISTS pos_session;
DROP TABLE IF EXISTS shipment_event;
DROP TABLE IF EXISTS shipment;
DROP TABLE IF EXISTS packing_package;
DROP TABLE IF EXISTS pick_list_line;
DROP TABLE IF EXISTS pick_list;
DROP TABLE IF EXISTS repack_line;
DROP TABLE IF EXISTS repack_order;
DROP TABLE IF EXISTS promo_rule;
DROP TABLE IF EXISTS partner_item_code;
DROP TABLE IF EXISTS item_substitute;
DROP TABLE IF EXISTS item_bundle_component;
DROP TABLE IF EXISTS item_bundle;
DROP TABLE IF EXISTS landed_cost_allocation;
DROP TABLE IF EXISTS landed_cost_charge;
DROP TABLE IF EXISTS landed_cost_receipt;
DROP TABLE IF EXISTS landed_cost;
DROP TABLE IF EXISTS vendor_price_list_line;
DROP TABLE IF EXISTS vendor_price_list;
DROP TABLE IF EXISTS rfq_quote_line;
DROP TABLE IF EXISTS rfq_quote;
DROP TABLE IF EXISTS rfq_vendor;
DROP TABLE IF EXISTS rfq_line;
DROP TABLE IF EXISTS rfq;
-- +goose StatementEnd
