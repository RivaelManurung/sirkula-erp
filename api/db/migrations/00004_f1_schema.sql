-- +goose Up
-- +goose StatementBegin

-- =========================================================================
-- 1. System / Platform extensions (ADM-23, ADM-24, DOC-01, ADM-11)
-- =========================================================================
CREATE TABLE IF NOT EXISTS user_default (
    user_id text PRIMARY KEY REFERENCES app_user(id) ON DELETE CASCADE,
    default_branch_id text REFERENCES branch(id) ON DELETE SET NULL,
    default_warehouse_id text,
    updated_by text,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS system_setting (
    key text PRIMARY KEY,
    value jsonb NOT NULL,
    description text,
    updated_by text,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS attachment (
    id text PRIMARY KEY,
    entity text NOT NULL,
    entity_id text NOT NULL,
    branch_id text REFERENCES branch(id) ON DELETE RESTRICT,
    file_name text NOT NULL,
    stored_name text NOT NULL UNIQUE,
    mime_type text NOT NULL,
    size_bytes bigint NOT NULL CHECK (size_bytes > 0),
    sha256 text NOT NULL,
    deleted_at timestamptz,
    deleted_by text,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS attachment_entity_idx ON attachment(entity, entity_id);
CREATE INDEX IF NOT EXISTS attachment_branch_idx ON attachment(branch_id);

CREATE TABLE IF NOT EXISTS import_batch (
    id text PRIMARY KEY,
    kind text NOT NULL,
    file_name text NOT NULL,
    file_sha256 text NOT NULL,
    status text NOT NULL DEFAULT 'preview',
    total_rows integer NOT NULL DEFAULT 0,
    valid_rows integer NOT NULL DEFAULT 0,
    error_rows integer NOT NULL DEFAULT 0,
    preview_data jsonb NOT NULL DEFAULT '[]'::jsonb,
    error_data jsonb NOT NULL DEFAULT '[]'::jsonb,
    committed_ids jsonb NOT NULL DEFAULT '[]'::jsonb,
    created_by text NOT NULL,
    committed_by text,
    committed_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT import_batch_status_chk CHECK (status IN ('preview', 'committed', 'failed'))
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_import_batch_committed_hash
    ON import_batch (kind, file_sha256)
    WHERE status = 'committed';

-- =========================================================================
-- 2. Master Akuntansi & Pajak (MD-13, MD-08, MD-11, MD-09, MD-10, MD-07)
-- =========================================================================
CREATE TABLE IF NOT EXISTS fiscal_year (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    start_date date NOT NULL,
    end_date date NOT NULL,
    status text NOT NULL DEFAULT 'open',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT fiscal_year_dates_chk CHECK (end_date >= start_date),
    CONSTRAINT fiscal_year_status_chk CHECK (status IN ('open', 'closed'))
);
ALTER TABLE fiscal_year
    ADD CONSTRAINT fiscal_year_no_overlap
    EXCLUDE USING gist (daterange(start_date, end_date, '[]') WITH &&);

ALTER TABLE accounting_period
    ADD COLUMN IF NOT EXISTS fiscal_year_id text REFERENCES fiscal_year(id) ON DELETE RESTRICT;

CREATE TABLE IF NOT EXISTS account (
    id text PRIMARY KEY,
    parent_id text REFERENCES account(id) ON DELETE RESTRICT,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    root_type text NOT NULL,
    account_type text NOT NULL,
    is_group boolean NOT NULL DEFAULT false,
    currency text NOT NULL DEFAULT 'IDR',
    cash_flow_category text,
    active boolean NOT NULL DEFAULT true,
    frozen boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT account_root_type_chk CHECK (root_type IN ('asset', 'liability', 'equity', 'income', 'expense')),
    CONSTRAINT account_type_chk CHECK (account_type IN (
        'cash', 'bank', 'receivable', 'payable', 'advance_customer', 'advance_supplier',
        'stock', 'stock_transit', 'grni', 'tax_input', 'tax_output', 'tax_payable', 'tax_prepaid',
        'fixed_asset', 'accumulated_depreciation', 'revenue', 'cogs', 'expense', 'equity',
        'retained_earnings', 'opening_clearing', 'interbranch', 'rounding', 'other'
    )),
    CONSTRAINT account_cash_flow_chk CHECK (cash_flow_category IS NULL OR cash_flow_category IN ('operating', 'investing', 'financing'))
);
CREATE INDEX IF NOT EXISTS account_parent_idx ON account(parent_id);
CREATE INDEX IF NOT EXISTS account_type_idx ON account(account_type);

CREATE TABLE IF NOT EXISTS dimension (
    id text PRIMARY KEY,
    kind text NOT NULL,
    code text NOT NULL,
    name text NOT NULL,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (kind, code),
    CONSTRAINT dimension_kind_chk CHECK (kind IN ('department', 'project'))
);

CREATE TABLE IF NOT EXISTS account_mapping (
    id text PRIMARY KEY,
    scope_type text NOT NULL,
    scope_key text NOT NULL,
    mapping_key text NOT NULL,
    account_id text NOT NULL REFERENCES account(id) ON DELETE RESTRICT,
    updated_by text,
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (scope_type, scope_key, mapping_key),
    CONSTRAINT account_mapping_scope_chk CHECK (scope_type IN ('transaction', 'item_category', 'party'))
);

CREATE TABLE IF NOT EXISTS tax_code (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    tax_kind text NOT NULL DEFAULT 'ppn',
    treatment text NOT NULL DEFAULT 'taxable',
    price_inclusive boolean NOT NULL DEFAULT false,
    account_id text REFERENCES account(id) ON DELETE RESTRICT,
    party_category text,
    item_category text,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT tax_code_treatment_chk CHECK (treatment IN ('taxable', 'zero_rated', 'exempt', 'non_object'))
);

CREATE TABLE IF NOT EXISTS tax_rate (
    id text PRIMARY KEY,
    tax_code_id text NOT NULL REFERENCES tax_code(id) ON DELETE CASCADE,
    rate_percent numeric(10,4) NOT NULL CHECK (rate_percent >= 0),
    dpp_numerator integer NOT NULL DEFAULT 1 CHECK (dpp_numerator > 0),
    dpp_denominator integer NOT NULL DEFAULT 1 CHECK (dpp_denominator > 0),
    effective_from date NOT NULL,
    effective_to date,
    legal_basis text,
    verified boolean NOT NULL DEFAULT false,
    note text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tax_code_id, effective_from),
    CONSTRAINT tax_rate_dates_chk CHECK (effective_to IS NULL OR effective_to >= effective_from)
);

CREATE TABLE IF NOT EXISTS payment_term (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS payment_term_line (
    id text PRIMARY KEY,
    payment_term_id text NOT NULL REFERENCES payment_term(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    portion_percent numeric(7,4) NOT NULL CHECK (portion_percent > 0 AND portion_percent <= 100),
    days integer NOT NULL DEFAULT 0 CHECK (days >= 0),
    base text NOT NULL DEFAULT 'invoice_date',
    UNIQUE (payment_term_id, line_no),
    CONSTRAINT payment_term_line_base_chk CHECK (base IN ('invoice_date', 'end_of_month'))
);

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

CREATE TABLE IF NOT EXISTS item_category (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    parent_id text REFERENCES item_category(id) ON DELETE RESTRICT,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS uom (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    is_integer_only boolean NOT NULL DEFAULT false,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS item (
    id text PRIMARY KEY,
    sku text NOT NULL UNIQUE,
    name text NOT NULL,
    category_id text REFERENCES item_category(id) ON DELETE RESTRICT,
    item_type text NOT NULL DEFAULT 'stock',
    base_uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    purchase_uom_id text REFERENCES uom(id) ON DELETE RESTRICT,
    sales_uom_id text REFERENCES uom(id) ON DELETE RESTRICT,
    has_batch boolean NOT NULL DEFAULT false,
    has_serial boolean NOT NULL DEFAULT false,
    has_expiry boolean NOT NULL DEFAULT false,
    brand text,
    manufacturer text,
    part_number text,
    weight numeric(20,6),
    shelf_life_days integer,
    lead_time_days integer,
    warranty_days integer,
    tax_category text,
    min_shelf_life_days integer NOT NULL DEFAULT 0,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT item_type_chk CHECK (item_type IN ('stock', 'service')),
    CONSTRAINT item_expiry_requires_batch_chk CHECK (NOT has_expiry OR has_batch),
    CONSTRAINT item_service_no_tracking_chk CHECK (item_type = 'stock' OR (NOT has_batch AND NOT has_serial AND NOT has_expiry))
);
CREATE INDEX IF NOT EXISTS item_category_idx ON item(category_id);

CREATE TABLE IF NOT EXISTS item_uom (
    id text PRIMARY KEY,
    item_id text NOT NULL REFERENCES item(id) ON DELETE CASCADE,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    conversion_factor numeric(20,9) NOT NULL CHECK (conversion_factor > 0),
    UNIQUE (item_id, uom_id)
);

CREATE TABLE IF NOT EXISTS item_barcode (
    id text PRIMARY KEY,
    item_id text NOT NULL REFERENCES item(id) ON DELETE CASCADE,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    barcode text NOT NULL UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS item_barcode_item_idx ON item_barcode(item_id);

CREATE TABLE IF NOT EXISTS party_group (
    id text PRIMARY KEY,
    kind text NOT NULL DEFAULT 'both',
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    parent_id text REFERENCES party_group(id) ON DELETE RESTRICT,
    default_payment_term_id text REFERENCES payment_term(id) ON DELETE SET NULL,
    default_price_list_id text,
    default_credit_limit numeric(20,2) NOT NULL DEFAULT 0.00,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT party_group_kind_chk CHECK (kind IN ('customer', 'supplier', 'both'))
);

CREATE TABLE IF NOT EXISTS territory (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    parent_id text REFERENCES territory(id) ON DELETE RESTRICT,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS party (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    is_customer boolean NOT NULL DEFAULT false,
    is_supplier boolean NOT NULL DEFAULT false,
    group_id text REFERENCES party_group(id) ON DELETE SET NULL,
    territory_id text REFERENCES territory(id) ON DELETE SET NULL,
    payment_term_id text REFERENCES payment_term(id) ON DELETE SET NULL,
    npwp text,
    nik text,
    nitku text,
    tax_category text,
    credit_limit numeric(20,2) NOT NULL DEFAULT 0.00,
    owner_id text REFERENCES app_user(id) ON DELETE SET NULL,
    branch_id text REFERENCES branch(id) ON DELETE RESTRICT,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT party_role_chk CHECK (is_customer OR is_supplier)
);
CREATE INDEX IF NOT EXISTS party_owner_idx ON party(owner_id);
CREATE INDEX IF NOT EXISTS party_group_idx ON party(group_id);

CREATE TABLE IF NOT EXISTS party_address (
    id text PRIMARY KEY,
    party_id text NOT NULL REFERENCES party(id) ON DELETE CASCADE,
    label text NOT NULL,
    address_type text NOT NULL DEFAULT 'billing',
    address text NOT NULL,
    city text,
    postal_code text,
    is_default boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT party_address_type_chk CHECK (address_type IN ('billing', 'shipping', 'tax', 'other'))
);
CREATE INDEX IF NOT EXISTS party_address_party_idx ON party_address(party_id);

CREATE TABLE IF NOT EXISTS party_contact (
    id text PRIMARY KEY,
    party_id text NOT NULL REFERENCES party(id) ON DELETE CASCADE,
    name text NOT NULL,
    role_title text,
    phone text,
    email text,
    is_primary boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS party_contact_party_idx ON party_contact(party_id);

-- =========================================================================
-- 4. Core Ledger (PRD §7.3 — Append-Only, DEFERRABLE Balance Trigger)
-- =========================================================================
CREATE TABLE IF NOT EXISTS journal_entry (
    id text PRIMARY KEY,
    number text NOT NULL,
    posting_date date NOT NULL,
    period_id text NOT NULL REFERENCES accounting_period(id) ON DELETE RESTRICT,
    source_type text NOT NULL,
    source_id text NOT NULL,
    purpose text NOT NULL DEFAULT 'post',
    is_opening boolean NOT NULL DEFAULT false,
    is_closing boolean NOT NULL DEFAULT false,
    reverses_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    memo text,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (source_type, source_id, purpose)
);
CREATE INDEX IF NOT EXISTS journal_entry_posting_date_idx ON journal_entry(posting_date);
CREATE INDEX IF NOT EXISTS journal_entry_period_idx ON journal_entry(period_id);
CREATE INDEX IF NOT EXISTS journal_entry_source_idx ON journal_entry(source_type, source_id);

CREATE TABLE IF NOT EXISTS journal_line (
    id text PRIMARY KEY,
    entry_id text NOT NULL REFERENCES journal_entry(id) ON DELETE RESTRICT,
    line_no integer NOT NULL,
    account_id text NOT NULL REFERENCES account(id) ON DELETE RESTRICT,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    party_id text REFERENCES party(id) ON DELETE RESTRICT,
    department_id text REFERENCES dimension(id) ON DELETE RESTRICT,
    project_id text REFERENCES dimension(id) ON DELETE RESTRICT,
    currency text NOT NULL DEFAULT 'IDR',
    exchange_rate numeric(20,8) NOT NULL DEFAULT 1.00000000,
    amount_currency numeric(20,2) NOT NULL DEFAULT 0.00,
    debit numeric(20,2) NOT NULL DEFAULT 0.00,
    credit numeric(20,2) NOT NULL DEFAULT 0.00,
    memo text,
    UNIQUE (entry_id, line_no),
    CONSTRAINT journal_line_dc_chk CHECK (debit >= 0 AND credit >= 0 AND (debit = 0) <> (credit = 0))
);
CREATE INDEX IF NOT EXISTS journal_line_entry_idx ON journal_line(entry_id);
CREATE INDEX IF NOT EXISTS journal_line_account_idx ON journal_line(account_id);
CREATE INDEX IF NOT EXISTS journal_line_branch_idx ON journal_line(branch_id);
CREATE INDEX IF NOT EXISTS journal_line_party_idx ON journal_line(party_id);

-- DEFERRABLE INITIALLY DEFERRED trigger: INV-T01 & INV-T13
CREATE OR REPLACE FUNCTION sirkula_check_journal_balance()
RETURNS trigger AS $$
DECLARE
    v_entry_id text;
    v_debit numeric(20,2);
    v_credit numeric(20,2);
    v_line_count integer;
    v_unbalanced_branch text;
BEGIN
    v_entry_id := COALESCE(NEW.entry_id, OLD.entry_id);
    SELECT count(*), COALESCE(sum(debit), 0), COALESCE(sum(credit), 0)
    INTO v_line_count, v_debit, v_credit
    FROM journal_line
    WHERE entry_id = v_entry_id;

    IF v_line_count < 2 THEN
        RAISE EXCEPTION 'Jurnal % harus memiliki minimal 2 baris (saat ini %)', v_entry_id, v_line_count
            USING ERRCODE = '23514';
    END IF;
    IF v_debit <> v_credit THEN
        RAISE EXCEPTION 'Jurnal % tidak seimbang: debit % <> kredit % (INV-T01)', v_entry_id, v_debit, v_credit
            USING ERRCODE = '23514';
    END IF;

    SELECT branch_id INTO v_unbalanced_branch
    FROM journal_line
    WHERE entry_id = v_entry_id
    GROUP BY branch_id
    HAVING sum(debit) <> sum(credit)
    LIMIT 1;

    IF v_unbalanced_branch IS NOT NULL THEN
        RAISE EXCEPTION 'Jurnal % tidak seimbang pada cabang % (INV-T13)', v_entry_id, v_unbalanced_branch
            USING ERRCODE = '23514';
    END IF;

    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_journal_line_balance ON journal_line;
CREATE CONSTRAINT TRIGGER trg_journal_line_balance
    AFTER INSERT ON journal_line
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW
    EXECUTE FUNCTION sirkula_check_journal_balance();

CREATE TABLE IF NOT EXISTS batch (
    id text PRIMARY KEY,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    batch_no text NOT NULL,
    mfg_date date,
    expiry_date date,
    supplier_id text REFERENCES party(id) ON DELETE SET NULL,
    source_receipt_id text,
    quality_status text NOT NULL DEFAULT 'tersedia',
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (item_id, batch_no),
    CONSTRAINT batch_quality_chk CHECK (quality_status IN ('tersedia', 'ditahan', 'ditolak'))
);
CREATE INDEX IF NOT EXISTS batch_item_expiry_idx ON batch(item_id, expiry_date);

CREATE TABLE IF NOT EXISTS serial (
    id text PRIMARY KEY,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    serial_no text NOT NULL,
    batch_id text REFERENCES batch(id) ON DELETE RESTRICT,
    warehouse_id text REFERENCES warehouse(id) ON DELETE RESTRICT,
    status text NOT NULL DEFAULT 'di_gudang',
    quality_status text NOT NULL DEFAULT 'tersedia',
    unit_cost_in numeric(20,6) NOT NULL DEFAULT 0.000000,
    supplier_id text REFERENCES party(id) ON DELETE SET NULL,
    customer_id text REFERENCES party(id) ON DELETE SET NULL,
    warranty_until date,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (item_id, serial_no),
    CONSTRAINT serial_status_chk CHECK (status IN ('di_gudang', 'dalam_perjalanan', 'terkirim', 'terpakai', 'dimusnahkan')),
    CONSTRAINT serial_quality_chk CHECK (quality_status IN ('tersedia', 'ditahan', 'ditolak'))
);
CREATE INDEX IF NOT EXISTS serial_item_wh_idx ON serial(item_id, warehouse_id);

CREATE TABLE IF NOT EXISTS doc_line_allocation (
    id text PRIMARY KEY,
    doc_type text NOT NULL,
    doc_line_id text NOT NULL,
    batch_id text REFERENCES batch(id) ON DELETE RESTRICT,
    serial_id text REFERENCES serial(id) ON DELETE RESTRICT,
    batch_no text,
    serial_no text,
    mfg_date date,
    expiry_date date,
    base_qty numeric(20,6) NOT NULL CHECK (base_qty > 0),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS doc_line_alloc_line_idx ON doc_line_allocation(doc_type, doc_line_id);

CREATE TABLE IF NOT EXISTS stock_ledger (
    id text PRIMARY KEY,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    posting_at timestamptz NOT NULL,
    posting_date date NOT NULL,
    seq bigserial NOT NULL,
    source_type text NOT NULL,
    source_id text NOT NULL,
    source_line_id text NOT NULL,
    qty_delta numeric(20,6) NOT NULL,
    unit_cost numeric(20,6) NOT NULL DEFAULT 0.000000,
    value_delta numeric(20,2) NOT NULL DEFAULT 0.00,
    batch_id text REFERENCES batch(id) ON DELETE RESTRICT,
    serial_id text REFERENCES serial(id) ON DELETE RESTRICT,
    is_bonus_sample boolean NOT NULL DEFAULT false,
    reverses_id text REFERENCES stock_ledger(id) ON DELETE RESTRICT,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS stock_ledger_item_wh_idx ON stock_ledger(item_id, warehouse_id, posting_at, seq);
CREATE INDEX IF NOT EXISTS stock_ledger_source_idx ON stock_ledger(source_type, source_id);
CREATE INDEX IF NOT EXISTS stock_ledger_batch_idx ON stock_ledger(batch_id);
CREATE INDEX IF NOT EXISTS stock_ledger_serial_idx ON stock_ledger(serial_id);

CREATE TABLE IF NOT EXISTS stock_balance (
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    qty numeric(20,6) NOT NULL DEFAULT 0.000000,
    value numeric(20,2) NOT NULL DEFAULT 0.00,
    reserved_qty numeric(20,6) NOT NULL DEFAULT 0.000000,
    last_posting_at timestamptz,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (item_id, warehouse_id),
    CONSTRAINT stock_balance_qty_chk CHECK (qty >= 0 AND reserved_qty >= 0 AND reserved_qty <= qty),
    CONSTRAINT stock_balance_zero_qty_zero_val_chk CHECK (qty > 0 OR value = 0)
);

CREATE TABLE IF NOT EXISTS stock_batch_balance (
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    batch_id text NOT NULL REFERENCES batch(id) ON DELETE RESTRICT,
    qty numeric(20,6) NOT NULL DEFAULT 0.000000,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (item_id, warehouse_id, batch_id),
    CONSTRAINT stock_batch_balance_qty_chk CHECK (qty >= 0)
);

CREATE TABLE IF NOT EXISTS stock_reservation (
    id text PRIMARY KEY,
    sales_order_line_id text,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    batch_id text REFERENCES batch(id) ON DELETE RESTRICT,
    serial_id text REFERENCES serial(id) ON DELETE RESTRICT,
    qty numeric(20,6) NOT NULL CHECK (qty > 0),
    qty_delivered numeric(20,6) NOT NULL DEFAULT 0.000000 CHECK (qty_delivered >= 0),
    status text NOT NULL DEFAULT 'aktif',
    release_reason text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT stock_reservation_status_chk CHECK (status IN ('aktif', 'terpenuhi', 'dilepas'))
);

CREATE TABLE IF NOT EXISTS open_item_entry (
    id text PRIMARY KEY,
    kind text NOT NULL,
    party_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    account_id text NOT NULL REFERENCES account(id) ON DELETE RESTRICT,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    source_type text NOT NULL,
    source_id text NOT NULL,
    target_type text NOT NULL,
    target_id text NOT NULL,
    schedule_id text,
    currency text NOT NULL DEFAULT 'IDR',
    exchange_rate numeric(20,8) NOT NULL DEFAULT 1.00000000,
    amount_currency numeric(20,2) NOT NULL,
    amount numeric(20,2) NOT NULL,
    posting_date date NOT NULL,
    due_date date,
    journal_entry_id text NOT NULL REFERENCES journal_entry(id) ON DELETE RESTRICT,
    reverses_id text REFERENCES open_item_entry(id) ON DELETE RESTRICT,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT open_item_kind_chk CHECK (kind IN ('receivable', 'payable', 'advance'))
);
CREATE INDEX IF NOT EXISTS open_item_target_idx ON open_item_entry(target_type, target_id);
CREATE INDEX IF NOT EXISTS open_item_party_idx ON open_item_entry(party_id, account_id);

-- Append-only triggers on core ledger tables (INV-T10)
DROP TRIGGER IF EXISTS trg_journal_entry_append_only ON journal_entry;
CREATE TRIGGER trg_journal_entry_append_only
    BEFORE UPDATE OR DELETE ON journal_entry
    FOR EACH ROW EXECUTE FUNCTION sirkula_forbid_mutation();

DROP TRIGGER IF EXISTS trg_journal_line_append_only ON journal_line;
CREATE TRIGGER trg_journal_line_append_only
    BEFORE UPDATE OR DELETE ON journal_line
    FOR EACH ROW EXECUTE FUNCTION sirkula_forbid_mutation();

DROP TRIGGER IF EXISTS trg_stock_ledger_append_only ON stock_ledger;
CREATE TRIGGER trg_stock_ledger_append_only
    BEFORE UPDATE OR DELETE ON stock_ledger
    FOR EACH ROW EXECUTE FUNCTION sirkula_forbid_mutation();

DROP TRIGGER IF EXISTS trg_open_item_entry_append_only ON open_item_entry;
CREATE TRIGGER trg_open_item_entry_append_only
    BEFORE UPDATE OR DELETE ON open_item_entry
    FOR EACH ROW EXECUTE FUNCTION sirkula_forbid_mutation();

-- =========================================================================
-- 5. Dokumen Stok F1 (INV-03, INV-04, INV-21, INV-05, INV-22, INV-06)
-- =========================================================================
CREATE TABLE IF NOT EXISTS stock_opening (
    id text PRIMARY KEY,
    number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    period_id text REFERENCES accounting_period(id) ON DELETE RESTRICT,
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
    CONSTRAINT stock_opening_status_chk CHECK (status IN ('draft', 'posted', 'cancelled'))
);
CREATE TABLE IF NOT EXISTS stock_opening_line (
    id text PRIMARY KEY,
    opening_id text NOT NULL REFERENCES stock_opening(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    qty numeric(20,6) NOT NULL CHECK (qty > 0),
    conversion_factor numeric(20,9) NOT NULL DEFAULT 1.000000000,
    base_qty numeric(20,6) NOT NULL CHECK (base_qty > 0),
    unit_cost numeric(20,6) NOT NULL CHECK (unit_cost >= 0),
    total_value numeric(20,2) NOT NULL CHECK (total_value >= 0),
    UNIQUE (opening_id, line_no)
);

CREATE TABLE IF NOT EXISTS stock_adjustment (
    id text PRIMARY KEY,
    number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    period_id text REFERENCES accounting_period(id) ON DELETE RESTRICT,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    reason text NOT NULL,
    notes text,
    cancel_reason text,
    created_by text NOT NULL,
    posted_by text,
    posted_at timestamptz,
    cancelled_by text,
    cancelled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT stock_adjustment_status_chk CHECK (status IN ('draft', 'posted', 'cancelled'))
);
CREATE TABLE IF NOT EXISTS stock_adjustment_line (
    id text PRIMARY KEY,
    adjustment_id text NOT NULL REFERENCES stock_adjustment(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    qty_delta numeric(20,6) NOT NULL CHECK (qty_delta <> 0),
    conversion_factor numeric(20,9) NOT NULL DEFAULT 1.000000000,
    base_qty_delta numeric(20,6) NOT NULL CHECK (base_qty_delta <> 0),
    unit_cost numeric(20,6),
    is_bonus_sample boolean NOT NULL DEFAULT false,
    line_reason text,
    UNIQUE (adjustment_id, line_no)
);

CREATE TABLE IF NOT EXISTS stock_value_adjustment (
    id text PRIMARY KEY,
    number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    period_id text REFERENCES accounting_period(id) ON DELETE RESTRICT,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    reason text NOT NULL,
    notes text,
    cancel_reason text,
    created_by text NOT NULL,
    posted_by text,
    posted_at timestamptz,
    cancelled_by text,
    cancelled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT stock_value_adj_status_chk CHECK (status IN ('draft', 'posted', 'cancelled'))
);
CREATE TABLE IF NOT EXISTS stock_value_adjustment_line (
    id text PRIMARY KEY,
    adjustment_id text NOT NULL REFERENCES stock_value_adjustment(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    value_delta numeric(20,2) NOT NULL CHECK (value_delta <> 0),
    UNIQUE (adjustment_id, line_no)
);

CREATE TABLE IF NOT EXISTS stock_transfer (
    id text PRIMARY KEY,
    number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    to_branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    source_warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    transit_warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    dest_warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    period_id text REFERENCES accounting_period(id) ON DELETE RESTRICT,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    notes text,
    cancel_reason text,
    created_by text NOT NULL,
    dispatched_by text,
    dispatched_at timestamptz,
    received_by text,
    received_at timestamptz,
    cancelled_by text,
    cancelled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT stock_transfer_status_chk CHECK (status IN ('draft', 'dispatched', 'partially_received', 'received', 'cancelled'))
);
CREATE TABLE IF NOT EXISTS stock_transfer_line (
    id text PRIMARY KEY,
    transfer_id text NOT NULL REFERENCES stock_transfer(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    qty numeric(20,6) NOT NULL CHECK (qty > 0),
    conversion_factor numeric(20,9) NOT NULL DEFAULT 1.000000000,
    base_qty numeric(20,6) NOT NULL CHECK (base_qty > 0),
    dispatched_value numeric(20,2) NOT NULL DEFAULT 0.00,
    received_base_qty numeric(20,6) NOT NULL DEFAULT 0.000000,
    resolved_base_qty numeric(20,6) NOT NULL DEFAULT 0.000000,
    received_value numeric(20,2) NOT NULL DEFAULT 0.00,
    resolved_value numeric(20,2) NOT NULL DEFAULT 0.00,
    UNIQUE (transfer_id, line_no)
);

CREATE TABLE IF NOT EXISTS stock_count (
    id text PRIMARY KEY,
    number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    warehouse_id text NOT NULL REFERENCES warehouse(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    period_id text REFERENCES accounting_period(id) ON DELETE RESTRICT,
    is_blind boolean NOT NULL DEFAULT false,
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
    CONSTRAINT stock_count_status_chk CHECK (status IN ('draft', 'counting', 'reviewed', 'posted', 'cancelled'))
);
CREATE TABLE IF NOT EXISTS stock_count_line (
    id text PRIMARY KEY,
    count_id text NOT NULL REFERENCES stock_count(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    batch_id text REFERENCES batch(id) ON DELETE RESTRICT,
    batch_no text,
    expiry_date date,
    serial_no text,
    counted_at timestamptz,
    system_base_qty numeric(20,6),
    counted_base_qty numeric(20,6),
    diff_base_qty numeric(20,6),
    unit_cost numeric(20,6),
    UNIQUE (count_id, line_no)
);

-- =========================================================================
-- 6. Dokumen Keuangan F1 (FIN-02, FIN-23, FIN-14, FIN-04)
-- =========================================================================
CREATE TABLE IF NOT EXISTS journal_draft (
    id text PRIMARY KEY,
    number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    period_id text REFERENCES accounting_period(id) ON DELETE RESTRICT,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    memo text,
    journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    reverses_journal_id text REFERENCES journal_draft(id) ON DELETE RESTRICT,
    reversed_by_journal_id text REFERENCES journal_draft(id) ON DELETE RESTRICT,
    created_by text NOT NULL,
    posted_by text,
    posted_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT journal_draft_status_chk CHECK (status IN ('draft', 'posted', 'reversed'))
);
CREATE TABLE IF NOT EXISTS journal_draft_line (
    id text PRIMARY KEY,
    draft_id text NOT NULL REFERENCES journal_draft(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    account_id text NOT NULL REFERENCES account(id) ON DELETE RESTRICT,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    party_id text REFERENCES party(id) ON DELETE RESTRICT,
    department_id text REFERENCES dimension(id) ON DELETE RESTRICT,
    project_id text REFERENCES dimension(id) ON DELETE RESTRICT,
    debit numeric(20,2) NOT NULL DEFAULT 0.00,
    credit numeric(20,2) NOT NULL DEFAULT 0.00,
    memo text,
    UNIQUE (draft_id, line_no),
    CONSTRAINT journal_draft_line_dc_chk CHECK (debit >= 0 AND credit >= 0 AND (debit = 0) <> (credit = 0))
);

CREATE TABLE IF NOT EXISTS journal_template (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    memo text,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS journal_template_line (
    id text PRIMARY KEY,
    template_id text NOT NULL REFERENCES journal_template(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    account_id text NOT NULL REFERENCES account(id) ON DELETE RESTRICT,
    side text NOT NULL,
    memo text,
    UNIQUE (template_id, line_no),
    CONSTRAINT journal_template_side_chk CHECK (side IN ('debit', 'credit'))
);

CREATE TABLE IF NOT EXISTS finance_opening (
    id text PRIMARY KEY,
    number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    period_id text REFERENCES accounting_period(id) ON DELETE RESTRICT,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    notes text,
    cancel_reason text,
    journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    created_by text NOT NULL,
    posted_by text,
    posted_at timestamptz,
    cancelled_by text,
    cancelled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT finance_opening_status_chk CHECK (status IN ('draft', 'posted', 'cancelled'))
);
CREATE TABLE IF NOT EXISTS finance_opening_line (
    id text PRIMARY KEY,
    opening_id text NOT NULL REFERENCES finance_opening(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    kind text NOT NULL,
    party_id text REFERENCES party(id) ON DELETE RESTRICT,
    account_id text NOT NULL REFERENCES account(id) ON DELETE RESTRICT,
    ref_number text,
    original_date date,
    due_date date,
    debit numeric(20,2) NOT NULL DEFAULT 0.00,
    credit numeric(20,2) NOT NULL DEFAULT 0.00,
    memo text,
    UNIQUE (opening_id, line_no),
    CONSTRAINT finance_opening_kind_chk CHECK (kind IN ('receivable', 'payable', 'advance', 'gl')),
    CONSTRAINT finance_opening_dc_chk CHECK (debit >= 0 AND credit >= 0 AND (debit = 0) <> (credit = 0))
);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS finance_opening_line;
DROP TABLE IF EXISTS finance_opening;
DROP TABLE IF EXISTS journal_template_line;
DROP TABLE IF EXISTS journal_template;
DROP TABLE IF EXISTS journal_draft_line;
DROP TABLE IF EXISTS journal_draft;
DROP TABLE IF EXISTS stock_count_line;
DROP TABLE IF EXISTS stock_count;
DROP TABLE IF EXISTS stock_transfer_line;
DROP TABLE IF EXISTS stock_transfer;
DROP TABLE IF EXISTS stock_value_adjustment_line;
DROP TABLE IF EXISTS stock_value_adjustment;
DROP TABLE IF EXISTS stock_adjustment_line;
DROP TABLE IF EXISTS stock_adjustment;
DROP TABLE IF EXISTS stock_opening_line;
DROP TABLE IF EXISTS stock_opening;
DROP TRIGGER IF EXISTS trg_open_item_entry_append_only ON open_item_entry;
DROP TRIGGER IF EXISTS trg_stock_ledger_append_only ON stock_ledger;
DROP TRIGGER IF EXISTS trg_journal_line_append_only ON journal_line;
DROP TRIGGER IF EXISTS trg_journal_entry_append_only ON journal_entry;
DROP TABLE IF EXISTS open_item_entry;
DROP TABLE IF EXISTS stock_reservation;
DROP TABLE IF EXISTS stock_batch_balance;
DROP TABLE IF EXISTS stock_balance;
DROP TABLE IF EXISTS stock_ledger;
DROP TABLE IF EXISTS doc_line_allocation;
DROP TABLE IF EXISTS serial;
DROP TABLE IF EXISTS batch;
DROP TRIGGER IF EXISTS trg_journal_line_balance ON journal_line;
DROP FUNCTION IF EXISTS sirkula_check_journal_balance();
DROP TABLE IF EXISTS journal_line;
DROP TABLE IF EXISTS journal_entry;
DROP TABLE IF EXISTS party_contact;
DROP TABLE IF EXISTS party_address;
DROP TABLE IF EXISTS party;
DROP TABLE IF EXISTS territory;
DROP TABLE IF EXISTS party_group;
DROP TABLE IF EXISTS item_barcode;
DROP TABLE IF EXISTS item_uom;
DROP TABLE IF EXISTS item;
DROP TABLE IF EXISTS uom;
DROP TABLE IF EXISTS item_category;
DROP TABLE IF EXISTS warehouse;
DROP TABLE IF EXISTS payment_term_line;
DROP TABLE IF EXISTS payment_term;
DROP TABLE IF EXISTS tax_rate;
DROP TABLE IF EXISTS tax_code;
DROP TABLE IF EXISTS account_mapping;
DROP TABLE IF EXISTS dimension;
DROP TABLE IF EXISTS account;
ALTER TABLE accounting_period DROP COLUMN IF EXISTS fiscal_year_id;
DROP TABLE IF EXISTS fiscal_year;
DROP TABLE IF EXISTS import_batch;
DROP TABLE IF EXISTS attachment;
DROP TABLE IF EXISTS system_setting;
DROP TABLE IF EXISTS user_default;
-- +goose StatementEnd
