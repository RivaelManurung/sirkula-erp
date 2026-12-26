-- +goose Up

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

-- +goose Down
SELECT 1;
