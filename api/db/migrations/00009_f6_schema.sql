-- +goose Up
-- +goose StatementBegin

-- =============================================================================
-- F6.1 Aset Tetap (AST-01..AST-06, INV-T11)
-- =============================================================================

CREATE TABLE IF NOT EXISTS asset_category (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    asset_account_id text NOT NULL REFERENCES account(id),
    accum_dep_account_id text NOT NULL REFERENCES account(id),
    dep_expense_account_id text NOT NULL REFERENCES account(id),
    default_useful_life_months integer NOT NULL CHECK (default_useful_life_months >= 0),
    default_method text NOT NULL CHECK (default_method IN ('straight_line', 'declining_balance')),
    fiscal_group text NOT NULL CHECK (fiscal_group IN (
        'kelompok_1', 'kelompok_2', 'kelompok_3', 'kelompok_4',
        'bangunan_permanen', 'bangunan_non_permanen', 'non_depreciable'
    )),
    active boolean NOT NULL DEFAULT true,
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS fixed_asset (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    category_id text NOT NULL REFERENCES asset_category(id),
    branch_id text NOT NULL REFERENCES branch(id),
    department_id text REFERENCES dimension(id),
    location text NOT NULL DEFAULT '',
    custodian_name text NOT NULL DEFAULT '',
    acquisition_date date NOT NULL,
    acquisition_cost numeric(20,2) NOT NULL CHECK (acquisition_cost >= 0),
    residual_value numeric(20,2) NOT NULL DEFAULT 0 CHECK (residual_value >= 0 AND residual_value <= acquisition_cost),
    useful_life_months integer NOT NULL CHECK (useful_life_months >= 0),
    method text NOT NULL CHECK (method IN ('straight_line', 'declining_balance')),
    fiscal_group text NOT NULL CHECK (fiscal_group IN (
        'kelompok_1', 'kelompok_2', 'kelompok_3', 'kelompok_4',
        'bangunan_permanen', 'bangunan_non_permanen', 'non_depreciable'
    )),
    fiscal_method text NOT NULL CHECK (fiscal_method IN ('straight_line', 'declining_balance')),
    status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'active', 'disposed')),
    capitalized_at timestamptz,
    capitalization_source_type text,
    capitalization_source_id text,
    capitalization_journal_id text REFERENCES journal_entry(id),
    accum_depreciation_commercial numeric(20,2) NOT NULL DEFAULT 0 CHECK (accum_depreciation_commercial >= 0),
    accum_depreciation_fiscal numeric(20,2) NOT NULL DEFAULT 0 CHECK (accum_depreciation_fiscal >= 0),
    disposed_at date,
    disposal_type text CHECK (disposal_type IS NULL OR disposal_type IN ('sale', 'scrap')),
    disposal_proceeds numeric(20,2) NOT NULL DEFAULT 0,
    disposal_gain_loss numeric(20,2) NOT NULL DEFAULT 0,
    disposal_journal_id text REFERENCES journal_entry(id),
    notes text NOT NULL DEFAULT '',
    version integer NOT NULL DEFAULT 1,
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS asset_depreciation_entry (
    id text PRIMARY KEY,
    asset_id text NOT NULL REFERENCES fixed_asset(id),
    branch_id text NOT NULL REFERENCES branch(id),
    period text NOT NULL CHECK (period ~ '^\d{4}-\d{2}$'),
    posting_date date NOT NULL,
    book text NOT NULL CHECK (book IN ('commercial', 'fiscal')),
    amount numeric(20,2) NOT NULL CHECK (amount >= 0),
    book_value_after numeric(20,2) NOT NULL CHECK (book_value_after >= 0),
    journal_id text REFERENCES journal_entry(id),
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (asset_id, period, book)
);

CREATE TABLE IF NOT EXISTS asset_transfer (
    id text PRIMARY KEY,
    asset_id text NOT NULL REFERENCES fixed_asset(id),
    transfer_date date NOT NULL,
    from_branch_id text NOT NULL REFERENCES branch(id),
    to_branch_id text NOT NULL REFERENCES branch(id),
    from_department_id text REFERENCES dimension(id),
    to_department_id text REFERENCES dimension(id),
    from_location text NOT NULL DEFAULT '',
    to_location text NOT NULL DEFAULT '',
    from_custodian text NOT NULL DEFAULT '',
    to_custodian text NOT NULL DEFAULT '',
    reason text NOT NULL,
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now()
);

-- =============================================================================
-- F6.2 Keuangan Lanjutan (FIN-15, FIN-27, FIN-16, FIN-19, FIN-20)
-- =============================================================================

CREATE TABLE IF NOT EXISTS recurring_journal_template (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    kind text NOT NULL DEFAULT 'recurring' CHECK (kind IN ('recurring', 'accrual')),
    branch_id text NOT NULL REFERENCES branch(id),
    frequency text NOT NULL CHECK (frequency IN ('monthly', 'quarterly', 'yearly')),
    next_run_date date NOT NULL,
    end_date date,
    description text NOT NULL DEFAULT '',
    lines jsonb NOT NULL DEFAULT '[]'::jsonb,
    active boolean NOT NULL DEFAULT true,
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS recurring_journal_run (
    id text PRIMARY KEY,
    template_id text NOT NULL REFERENCES recurring_journal_template(id),
    period text NOT NULL CHECK (period ~ '^\d{4}-\d{2}$'),
    run_date date NOT NULL,
    journal_id text NOT NULL REFERENCES journal_entry(id),
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (template_id, period)
);

CREATE TABLE IF NOT EXISTS deferred_schedule (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    kind text NOT NULL CHECK (kind IN ('revenue', 'expense')),
    source_type text NOT NULL DEFAULT '',
    source_id text NOT NULL DEFAULT '',
    branch_id text NOT NULL REFERENCES branch(id),
    total_amount numeric(20,2) NOT NULL CHECK (total_amount > 0),
    recognized_amount numeric(20,2) NOT NULL DEFAULT 0 CHECK (recognized_amount >= 0 AND recognized_amount <= total_amount),
    start_date date NOT NULL,
    end_date date NOT NULL,
    total_periods integer NOT NULL CHECK (total_periods >= 1),
    deferred_account_id text NOT NULL REFERENCES account(id),
    target_account_id text NOT NULL REFERENCES account(id),
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'completed', 'cancelled')),
    notes text NOT NULL DEFAULT '',
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (end_date >= start_date)
);

CREATE TABLE IF NOT EXISTS deferred_schedule_run (
    id text PRIMARY KEY,
    schedule_id text NOT NULL REFERENCES deferred_schedule(id),
    period text NOT NULL CHECK (period ~ '^\d{4}-\d{2}$'),
    posting_date date NOT NULL,
    amount numeric(20,2) NOT NULL CHECK (amount > 0),
    journal_id text NOT NULL REFERENCES journal_entry(id),
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (schedule_id, period)
);

CREATE TABLE IF NOT EXISTS budget (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    fiscal_year_id text NOT NULL REFERENCES fiscal_year(id),
    branch_id text REFERENCES branch(id),
    account_id text NOT NULL REFERENCES account(id),
    department_id text REFERENCES dimension(id),
    project_id text REFERENCES dimension(id),
    control_mode text NOT NULL DEFAULT 'warn' CHECK (control_mode IN ('warn', 'block')),
    annual_amount numeric(20,2) NOT NULL CHECK (annual_amount >= 0),
    monthly_amounts jsonb NOT NULL DEFAULT '{}'::jsonb,
    notes text NOT NULL DEFAULT '',
    active boolean NOT NULL DEFAULT true,
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS bad_debt_writeoff (
    id text PRIMARY KEY,
    number text,
    branch_id text NOT NULL REFERENCES branch(id),
    customer_id text NOT NULL REFERENCES party(id),
    sales_invoice_id text NOT NULL,
    posting_date date NOT NULL,
    amount numeric(20,2) NOT NULL CHECK (amount > 0),
    expense_account_id text NOT NULL REFERENCES account(id),
    reason text NOT NULL,
    status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'approved', 'posted', 'cancelled')),
    approved_by text,
    approved_at timestamptz,
    journal_id text REFERENCES journal_entry(id),
    cancel_reason text,
    version integer NOT NULL DEFAULT 1,
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS post_dated_cheque (
    id text PRIMARY KEY,
    number text NOT NULL,
    branch_id text NOT NULL REFERENCES branch(id),
    direction text NOT NULL CHECK (direction IN ('incoming', 'outgoing')),
    party_id text NOT NULL REFERENCES party(id),
    bank_account_id text REFERENCES bank_account(id),
    bank_name text NOT NULL DEFAULT '',
    cheque_date date NOT NULL,
    due_date date NOT NULL,
    amount numeric(20,2) NOT NULL CHECK (amount > 0),
    status text NOT NULL DEFAULT 'received' CHECK (status IN ('received', 'deposited', 'cleared', 'bounced')),
    deposited_at date,
    cleared_at date,
    bounced_at date,
    bounce_reason text,
    journal_id text REFERENCES journal_entry(id),
    notes text NOT NULL DEFAULT '',
    version integer NOT NULL DEFAULT 1,
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- =============================================================================
-- F6.3 Multi-Mata-Uang & Revaluasi Kurs (FIN-17, FIN-18)
-- =============================================================================

CREATE TABLE IF NOT EXISTS currency (
    code text PRIMARY KEY,
    name text NOT NULL,
    symbol text NOT NULL DEFAULT '',
    decimal_places integer NOT NULL DEFAULT 2,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS exchange_rate (
    id text PRIMARY KEY,
    currency_code text NOT NULL REFERENCES currency(code),
    rate_date date NOT NULL,
    rate numeric(20,8) NOT NULL CHECK (rate > 0),
    source text NOT NULL DEFAULT 'manual',
    note text NOT NULL DEFAULT '',
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (currency_code, rate_date, source)
);

CREATE TABLE IF NOT EXISTS fx_revaluation (
    id text PRIMARY KEY,
    branch_id text NOT NULL REFERENCES branch(id),
    period text NOT NULL CHECK (period ~ '^\d{4}-\d{2}$'),
    posting_date date NOT NULL,
    currency_code text NOT NULL REFERENCES currency(code),
    closing_rate numeric(20,8) NOT NULL CHECK (closing_rate > 0),
    total_fx_diff numeric(20,2) NOT NULL DEFAULT 0,
    details jsonb NOT NULL DEFAULT '[]'::jsonb,
    journal_id text REFERENCES journal_entry(id),
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (branch_id, period, currency_code)
);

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

CREATE TABLE IF NOT EXISTS marketplace_settlement (
    id text PRIMARY KEY,
    number text,
    branch_id text NOT NULL REFERENCES branch(id),
    platform text NOT NULL,
    period text NOT NULL CHECK (period ~ '^\d{4}-\d{2}$'),
    payout_date date NOT NULL,
    bank_account_id text NOT NULL REFERENCES bank_account(id),
    gross_amount numeric(20,2) NOT NULL CHECK (gross_amount >= 0),
    fee_amount numeric(20,2) NOT NULL DEFAULT 0 CHECK (fee_amount >= 0),
    shipping_amount numeric(20,2) NOT NULL DEFAULT 0 CHECK (shipping_amount >= 0),
    tax_amount numeric(20,2) NOT NULL DEFAULT 0 CHECK (tax_amount >= 0),
    pph22_amount numeric(20,2) NOT NULL DEFAULT 0 CHECK (pph22_amount >= 0),
    net_payout numeric(20,2) NOT NULL,
    content_hash text,
    status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'reconciled')),
    journal_id text REFERENCES journal_entry(id),
    notes text NOT NULL DEFAULT '',
    version integer NOT NULL DEFAULT 1,
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS marketplace_settlement_line (
    id text PRIMARY KEY,
    settlement_id text NOT NULL REFERENCES marketplace_settlement(id) ON DELETE CASCADE,
    order_ref text NOT NULL,
    order_date date,
    gross_amount numeric(20,2) NOT NULL DEFAULT 0,
    fee_amount numeric(20,2) NOT NULL DEFAULT 0,
    shipping_amount numeric(20,2) NOT NULL DEFAULT 0,
    tax_amount numeric(20,2) NOT NULL DEFAULT 0,
    pph22_amount numeric(20,2) NOT NULL DEFAULT 0,
    net_amount numeric(20,2) NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS pph22_withholding_record (
    id text PRIMARY KEY,
    settlement_id text NOT NULL REFERENCES marketplace_settlement(id),
    branch_id text NOT NULL REFERENCES branch(id),
    platform text NOT NULL,
    period text NOT NULL CHECK (period ~ '^\d{4}-\d{2}$'),
    base_amount numeric(20,2) NOT NULL,
    rate_percent numeric(10,4) NOT NULL,
    tax_amount numeric(20,2) NOT NULL,
    verified boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (settlement_id)
);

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

-- =============================================================================
-- F6.5 Custom Field JSONB, API Token & Webhook (ADM-16..ADM-18, AC-20..AC-27)
-- =============================================================================

ALTER TABLE item ADD COLUMN IF NOT EXISTS custom jsonb NOT NULL DEFAULT '{}'::jsonb;
ALTER TABLE item DROP CONSTRAINT IF EXISTS item_custom_is_object;
ALTER TABLE item ADD CONSTRAINT item_custom_is_object CHECK (jsonb_typeof(custom) = 'object');
ALTER TABLE item DROP CONSTRAINT IF EXISTS item_custom_max_size;
ALTER TABLE item ADD CONSTRAINT item_custom_max_size CHECK (pg_column_size(custom) <= 65536);

ALTER TABLE party ADD COLUMN IF NOT EXISTS custom jsonb NOT NULL DEFAULT '{}'::jsonb;
ALTER TABLE party DROP CONSTRAINT IF EXISTS party_custom_is_object;
ALTER TABLE party ADD CONSTRAINT party_custom_is_object CHECK (jsonb_typeof(custom) = 'object');
ALTER TABLE party DROP CONSTRAINT IF EXISTS party_custom_max_size;
ALTER TABLE party ADD CONSTRAINT party_custom_max_size CHECK (pg_column_size(custom) <= 65536);

ALTER TABLE sales_order ADD COLUMN IF NOT EXISTS custom jsonb NOT NULL DEFAULT '{}'::jsonb;
ALTER TABLE sales_order DROP CONSTRAINT IF EXISTS sales_order_custom_is_object;
ALTER TABLE sales_order ADD CONSTRAINT sales_order_custom_is_object CHECK (jsonb_typeof(custom) = 'object');
ALTER TABLE sales_order DROP CONSTRAINT IF EXISTS sales_order_custom_max_size;
ALTER TABLE sales_order ADD CONSTRAINT sales_order_custom_max_size CHECK (pg_column_size(custom) <= 65536);

ALTER TABLE purchase_order ADD COLUMN IF NOT EXISTS custom jsonb NOT NULL DEFAULT '{}'::jsonb;
ALTER TABLE purchase_order DROP CONSTRAINT IF EXISTS purchase_order_custom_is_object;
ALTER TABLE purchase_order ADD CONSTRAINT purchase_order_custom_is_object CHECK (jsonb_typeof(custom) = 'object');
ALTER TABLE purchase_order DROP CONSTRAINT IF EXISTS purchase_order_custom_max_size;
ALTER TABLE purchase_order ADD CONSTRAINT purchase_order_custom_max_size CHECK (pg_column_size(custom) <= 65536);

CREATE TABLE IF NOT EXISTS custom_field_definition (
    id text PRIMARY KEY,
    entity text NOT NULL CHECK (entity IN ('item', 'party', 'sales_order', 'purchase_order')),
    key text NOT NULL CHECK (key ~ '^[a-z][a-z0-9_]{1,48}$'),
    label text NOT NULL,
    type text NOT NULL CHECK (type IN ('text', 'textarea', 'number', 'date', 'boolean', 'select', 'multiselect', 'link')),
    required boolean NOT NULL DEFAULT false,
    options jsonb NOT NULL DEFAULT '[]'::jsonb,
    link_entity text NOT NULL DEFAULT '',
    sort_order integer NOT NULL DEFAULT 0,
    show_in_list boolean NOT NULL DEFAULT false,
    filterable boolean NOT NULL DEFAULT false,
    active boolean NOT NULL DEFAULT true,
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (entity, key)
);

CREATE TABLE IF NOT EXISTS api_token (
    id text PRIMARY KEY,
    name text NOT NULL,
    prefix text NOT NULL,
    token_hash text NOT NULL UNIQUE,
    user_id text NOT NULL,
    scopes jsonb NOT NULL DEFAULT '[]'::jsonb,
    branch_ids jsonb NOT NULL DEFAULT '[]'::jsonb,
    expires_at timestamptz,
    revoked_at timestamptz,
    last_used_at timestamptz,
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS webhook_subscription (
    id text PRIMARY KEY,
    name text NOT NULL,
    url text NOT NULL,
    secret_hash text NOT NULL DEFAULT '',
    secret_enc text NOT NULL DEFAULT '',
    events jsonb NOT NULL DEFAULT '[]'::jsonb,
    active boolean NOT NULL DEFAULT true,
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS webhook_delivery (
    id text PRIMARY KEY,
    subscription_id text NOT NULL REFERENCES webhook_subscription(id) ON DELETE CASCADE,
    event_type text NOT NULL,
    payload jsonb NOT NULL,
    signature text NOT NULL,
    status text NOT NULL CHECK (status IN ('pending', 'delivered', 'failed', 'skipped')),
    attempts integer NOT NULL DEFAULT 1,
    http_status integer,
    last_error text NOT NULL DEFAULT '',
    next_retry_at timestamptz,
    delivered_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- =============================================================================
-- F6.6 Delegasi Approval, Template Cetak (APR-05..APR-07, DOC-05..DOC-06)
-- =============================================================================

CREATE TABLE IF NOT EXISTS approval_delegation (
    id text PRIMARY KEY,
    delegator_id text NOT NULL,
    delegate_id text NOT NULL,
    start_date date NOT NULL,
    end_date date NOT NULL,
    reason text NOT NULL DEFAULT '',
    active boolean NOT NULL DEFAULT true,
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (end_date >= start_date),
    CHECK (delegator_id <> delegate_id)
);

CREATE TABLE IF NOT EXISTS print_template (
    id text PRIMARY KEY,
    doc_type text NOT NULL,
    name text NOT NULL,
    header_html text NOT NULL DEFAULT '',
    columns_json jsonb NOT NULL DEFAULT '[]'::jsonb,
    footer_notes text NOT NULL DEFAULT '',
    is_default boolean NOT NULL DEFAULT false,
    active boolean NOT NULL DEFAULT true,
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (doc_type, name)
);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS print_template;
DROP TABLE IF EXISTS approval_delegation;
DROP TABLE IF EXISTS webhook_delivery;
DROP TABLE IF EXISTS webhook_subscription;
DROP TABLE IF EXISTS api_token;
DROP TABLE IF EXISTS custom_field_definition;
DROP TABLE IF EXISTS bin_movement;
DROP TABLE IF EXISTS bin_stock;
DROP TABLE IF EXISTS warehouse_bin;
DROP TABLE IF EXISTS pph22_withholding_record;
DROP TABLE IF EXISTS marketplace_settlement_line;
DROP TABLE IF EXISTS marketplace_settlement;
DROP TABLE IF EXISTS drop_ship_line;
DROP TABLE IF EXISTS drop_ship_order;
DROP TABLE IF EXISTS fx_revaluation;
DROP TABLE IF EXISTS exchange_rate;
DROP TABLE IF EXISTS currency;
DROP TABLE IF EXISTS post_dated_cheque;
DROP TABLE IF EXISTS bad_debt_writeoff;
DROP TABLE IF EXISTS budget;
DROP TABLE IF EXISTS deferred_schedule_run;
DROP TABLE IF EXISTS deferred_schedule;
DROP TABLE IF EXISTS recurring_journal_run;
DROP TABLE IF EXISTS recurring_journal_template;
DROP TABLE IF EXISTS asset_transfer;
DROP TABLE IF EXISTS asset_depreciation_entry;
DROP TABLE IF EXISTS fixed_asset;
DROP TABLE IF EXISTS asset_category;
-- +goose StatementEnd
