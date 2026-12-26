-- +goose Up

CREATE TABLE IF NOT EXISTS company (
    id text PRIMARY KEY,
    name text NOT NULL,
    legal_name text NOT NULL,
    npwp text,
    is_pkp boolean NOT NULL DEFAULT true,
    tax_regime text NOT NULL DEFAULT 'umum',
    address text,
    phone text,
    email text,
    logo_url text,
    letterhead text,
    base_currency text NOT NULL DEFAULT 'IDR',
    fiscal_year_start_month integer NOT NULL DEFAULT 1,
    updated_by text,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT company_fiscal_month_chk CHECK (fiscal_year_start_month BETWEEN 1 AND 12)
);

CREATE TABLE IF NOT EXISTS branch (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    address text,
    phone text,
    nitku text,
    doc_series text NOT NULL,
    default_warehouse_id text,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_branch_doc_series_lower ON branch (lower(doc_series));

-- +goose Down
SELECT 1;
