-- +goose Up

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

-- +goose Down
SELECT 1;
