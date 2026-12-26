-- +goose Up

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

-- +goose Down
SELECT 1;
