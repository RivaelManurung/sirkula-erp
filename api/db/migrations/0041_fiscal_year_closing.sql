-- +goose Up

-- 4. Tutup tahun buku (FIN-13)
CREATE TABLE IF NOT EXISTS fiscal_year_closing (
    id text PRIMARY KEY,
    fiscal_year_id text NOT NULL REFERENCES fiscal_year(id) ON DELETE RESTRICT,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    closing_date date NOT NULL,
    net_income numeric(20,2) NOT NULL DEFAULT 0.00,
    journal_entry_id text REFERENCES journal_entry(id) ON DELETE SET NULL,
    reversal_journal_entry_id text REFERENCES journal_entry(id) ON DELETE SET NULL,
    status text NOT NULL DEFAULT 'closed',
    closed_by text NOT NULL,
    closed_at timestamptz NOT NULL DEFAULT now(),
    reopened_by text,
    reopened_at timestamptz,
    reopen_reason text,
    CONSTRAINT fiscal_year_closing_status_chk CHECK (status IN ('closed', 'reopened'))
);

CREATE UNIQUE INDEX IF NOT EXISTS fiscal_year_closing_active_uq ON fiscal_year_closing(fiscal_year_id, branch_id) WHERE status = 'closed';

-- +goose Down
SELECT 1;
