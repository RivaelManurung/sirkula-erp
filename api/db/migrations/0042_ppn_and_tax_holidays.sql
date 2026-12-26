-- +goose Up

CREATE TABLE IF NOT EXISTS ppn_tax_period (
    period text PRIMARY KEY, -- YYYY-MM
    status text NOT NULL DEFAULT 'open',
    output_vat numeric(20,2) NOT NULL DEFAULT 0.00,
    input_vat numeric(20,2) NOT NULL DEFAULT 0.00,
    net_vat numeric(20,2) NOT NULL DEFAULT 0.00,
    notes text,
    locked_by text,
    locked_at timestamptz,
    reopened_by text,
    reopened_at timestamptz,
    reopen_reason text,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ppn_tax_period_status_chk CHECK (status IN ('open', 'locked'))
);

CREATE TABLE IF NOT EXISTS input_vat_match (
    id text PRIMARY KEY,
    period text NOT NULL,
    vendor_bill_id text REFERENCES vendor_bill(id) ON DELETE SET NULL,
    vendor_npwp text,
    invoice_number text NOT NULL,
    invoice_date date,
    erp_dpp numeric(20,2) NOT NULL DEFAULT 0.00,
    erp_vat numeric(20,2) NOT NULL DEFAULT 0.00,
    coretax_dpp numeric(20,2) NOT NULL DEFAULT 0.00,
    coretax_vat numeric(20,2) NOT NULL DEFAULT 0.00,
    match_status text NOT NULL,
    notes text,
    updated_by text,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT input_vat_match_status_chk CHECK (match_status IN ('cocok', 'beda', 'hanya_erp', 'hanya_coretax'))
);

CREATE INDEX IF NOT EXISTS input_vat_match_period_idx ON input_vat_match(period, match_status);

CREATE TABLE IF NOT EXISTS tax_holiday (
    id text PRIMARY KEY,
    holiday_date date NOT NULL UNIQUE,
    name text NOT NULL,
    created_by text,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
SELECT 1;
