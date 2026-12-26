-- +goose Up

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

DROP TRIGGER IF EXISTS trg_stock_ledger_append_only ON stock_ledger;

CREATE TRIGGER trg_stock_ledger_append_only
    BEFORE UPDATE OR DELETE ON stock_ledger
    FOR EACH ROW EXECUTE FUNCTION sirkula_forbid_mutation();

DROP TRIGGER IF EXISTS trg_open_item_entry_append_only ON open_item_entry;

CREATE TRIGGER trg_open_item_entry_append_only
    BEFORE UPDATE OR DELETE ON open_item_entry
    FOR EACH ROW EXECUTE FUNCTION sirkula_forbid_mutation();

-- +goose Down
SELECT 1;
