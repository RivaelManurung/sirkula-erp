-- +goose Up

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

-- +goose Down
SELECT 1;
