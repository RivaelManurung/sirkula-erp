-- +goose Up

-- =========================================================================
-- 2. Quotations (SAL-01)
-- =========================================================================
CREATE TABLE IF NOT EXISTS quotation (
    id text PRIMARY KEY,
    doc_number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    customer_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    valid_until date,
    outcome text NOT NULL DEFAULT 'terbuka' CHECK (outcome IN ('terbuka', 'menang', 'kalah', 'kedaluwarsa')),
    loss_reason text,
    revision_no integer NOT NULL DEFAULT 1,
    revised_from_id text REFERENCES quotation(id) ON DELETE RESTRICT,
    converted_order_id text,
    billing_address_id text REFERENCES party_address(id) ON DELETE SET NULL,
    shipping_address_id text REFERENCES party_address(id) ON DELETE SET NULL,
    salesperson_id text REFERENCES app_user(id) ON DELETE SET NULL,
    owner_id text REFERENCES app_user(id) ON DELETE SET NULL,
    payment_term_id text REFERENCES payment_term(id) ON DELETE SET NULL,
    price_list_id text REFERENCES price_list(id) ON DELETE SET NULL,
    terms_template_id text REFERENCES terms_template(id) ON DELETE SET NULL,
    terms_snapshot text,
    currency text NOT NULL DEFAULT 'IDR',
    subtotal numeric(20,2) NOT NULL DEFAULT 0.00,
    doc_discount_percent numeric(10,4) NOT NULL DEFAULT 0.0000,
    doc_discount_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    discount_total numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_total numeric(20,2) NOT NULL DEFAULT 0.00,
    grand_total numeric(20,2) NOT NULL DEFAULT 0.00,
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

CREATE INDEX IF NOT EXISTS quotation_branch_idx ON quotation(branch_id, doc_date);

CREATE INDEX IF NOT EXISTS quotation_customer_idx ON quotation(customer_id);

CREATE TABLE IF NOT EXISTS quotation_line (
    id text PRIMARY KEY,
    quotation_id text NOT NULL REFERENCES quotation(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    warehouse_id text REFERENCES warehouse(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    conversion_factor numeric(20,9) NOT NULL DEFAULT 1.000000000,
    qty numeric(20,6) NOT NULL CHECK (qty > 0),
    base_qty numeric(20,6) NOT NULL CHECK (base_qty > 0),
    unit_price numeric(20,6) NOT NULL CHECK (unit_price >= 0),
    discount_percent numeric(10,4) NOT NULL DEFAULT 0.0000,
    discount_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    line_subtotal numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_code_id text REFERENCES tax_code(id) ON DELETE SET NULL,
    tax_rate_id text REFERENCES tax_rate(id) ON DELETE SET NULL,
    tax_rate_percent numeric(10,4) NOT NULL DEFAULT 0.0000,
    tax_dpp_numerator integer NOT NULL DEFAULT 1,
    tax_dpp_denominator integer NOT NULL DEFAULT 1,
    tax_price_inclusive boolean NOT NULL DEFAULT false,
    tax_base numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    line_total numeric(20,2) NOT NULL DEFAULT 0.00,
    delivery_date date,
    notes text,
    UNIQUE (quotation_id, line_no)
);

-- =========================================================================
-- 3. Sales Orders (SAL-02, SAL-04, SAL-05, SAL-10, SAL-11, SAL-12, SAL-22, SAL-26..29)
-- =========================================================================
CREATE TABLE IF NOT EXISTS sales_order (
    id text PRIMARY KEY,
    doc_number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    customer_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    quotation_id text REFERENCES quotation(id) ON DELETE SET NULL,
    amended_from_id text REFERENCES sales_order(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date,
    delivery_date date,
    billing_address_id text REFERENCES party_address(id) ON DELETE SET NULL,
    shipping_address_id text REFERENCES party_address(id) ON DELETE SET NULL,
    salesperson_id text REFERENCES app_user(id) ON DELETE SET NULL,
    owner_id text REFERENCES app_user(id) ON DELETE SET NULL,
    payment_term_id text REFERENCES payment_term(id) ON DELETE SET NULL,
    price_list_id text REFERENCES price_list(id) ON DELETE SET NULL,
    terms_template_id text REFERENCES terms_template(id) ON DELETE SET NULL,
    terms_snapshot text,
    currency text NOT NULL DEFAULT 'IDR',
    subtotal numeric(20,2) NOT NULL DEFAULT 0.00,
    doc_discount_percent numeric(10,4) NOT NULL DEFAULT 0.0000,
    doc_discount_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    discount_total numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_total numeric(20,2) NOT NULL DEFAULT 0.00,
    grand_total numeric(20,2) NOT NULL DEFAULT 0.00,
    is_held boolean NOT NULL DEFAULT false,
    hold_reason text,
    is_short_closed boolean NOT NULL DEFAULT false,
    short_close_reason text,
    credit_override_by text,
    credit_override_reason text,
    discount_override_by text,
    discount_override_reason text,
    price_override_by text,
    price_override_reason text,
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

CREATE INDEX IF NOT EXISTS sales_order_branch_idx ON sales_order(branch_id, doc_date);

CREATE INDEX IF NOT EXISTS sales_order_customer_idx ON sales_order(customer_id);

CREATE INDEX IF NOT EXISTS sales_order_owner_idx ON sales_order(owner_id);

CREATE TABLE IF NOT EXISTS sales_order_line (
    id text PRIMARY KEY,
    sales_order_id text NOT NULL REFERENCES sales_order(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    warehouse_id text REFERENCES warehouse(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    conversion_factor numeric(20,9) NOT NULL DEFAULT 1.000000000,
    qty numeric(20,6) NOT NULL CHECK (qty > 0),
    base_qty numeric(20,6) NOT NULL CHECK (base_qty > 0),
    qty_delivered_base numeric(20,6) NOT NULL DEFAULT 0.000000 CHECK (qty_delivered_base >= 0),
    qty_invoiced_base numeric(20,6) NOT NULL DEFAULT 0.000000 CHECK (qty_invoiced_base >= 0),
    qty_short_closed_base numeric(20,6) NOT NULL DEFAULT 0.000000 CHECK (qty_short_closed_base >= 0),
    shortage_base_qty numeric(20,6) NOT NULL DEFAULT 0.000000 CHECK (shortage_base_qty >= 0),
    unit_price numeric(20,6) NOT NULL CHECK (unit_price >= 0),
    discount_percent numeric(10,4) NOT NULL DEFAULT 0.0000,
    discount_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    line_subtotal numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_code_id text REFERENCES tax_code(id) ON DELETE SET NULL,
    tax_rate_id text REFERENCES tax_rate(id) ON DELETE SET NULL,
    tax_rate_percent numeric(10,4) NOT NULL DEFAULT 0.0000,
    tax_dpp_numerator integer NOT NULL DEFAULT 1,
    tax_dpp_denominator integer NOT NULL DEFAULT 1,
    tax_price_inclusive boolean NOT NULL DEFAULT false,
    tax_base numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    line_total numeric(20,2) NOT NULL DEFAULT 0.00,
    delivery_date date,
    notes text,
    UNIQUE (sales_order_id, line_no)
);

ALTER TABLE sales_order ADD COLUMN IF NOT EXISTS custom jsonb NOT NULL DEFAULT '{}'::jsonb;

ALTER TABLE sales_order DROP CONSTRAINT IF EXISTS sales_order_custom_is_object;

ALTER TABLE sales_order ADD CONSTRAINT sales_order_custom_is_object CHECK (jsonb_typeof(custom) = 'object');

ALTER TABLE sales_order DROP CONSTRAINT IF EXISTS sales_order_custom_max_size;

ALTER TABLE sales_order ADD CONSTRAINT sales_order_custom_max_size CHECK (pg_column_size(custom) <= 65536);

-- +goose Down
SELECT 1;
