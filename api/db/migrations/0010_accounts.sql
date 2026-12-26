-- +goose Up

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

-- B-25: akun khusus Selisih Harga Pembelian dan pemetaan purchase_variance.
INSERT INTO account (id, code, name, root_type, account_type, is_group, currency, active, frozen)
SELECT 'acc-51110', '5-1110', 'Selisih Harga Pembelian', 'expense', 'expense', false, 'IDR', true, false
WHERE NOT EXISTS (SELECT 1 FROM account WHERE code = '5-1110');

INSERT INTO account_mapping (id, scope_type, scope_key, mapping_key, account_id)
SELECT 'am-purchase-variance', 'transaction', 'default', 'purchase_variance', a.id
FROM account a WHERE a.code = '5-1110'
ON CONFLICT (scope_type, scope_key, mapping_key) DO NOTHING;

-- +goose Down
SELECT 1;
