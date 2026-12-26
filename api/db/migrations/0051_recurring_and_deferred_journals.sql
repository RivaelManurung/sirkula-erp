-- +goose Up

-- =============================================================================
-- F6.2 Keuangan Lanjutan (FIN-15, FIN-27, FIN-16, FIN-19, FIN-20)
-- =============================================================================

CREATE TABLE IF NOT EXISTS recurring_journal_template (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    kind text NOT NULL DEFAULT 'recurring' CHECK (kind IN ('recurring', 'accrual')),
    branch_id text NOT NULL REFERENCES branch(id),
    frequency text NOT NULL CHECK (frequency IN ('monthly', 'quarterly', 'yearly')),
    next_run_date date NOT NULL,
    end_date date,
    description text NOT NULL DEFAULT '',
    lines jsonb NOT NULL DEFAULT '[]'::jsonb,
    active boolean NOT NULL DEFAULT true,
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS recurring_journal_run (
    id text PRIMARY KEY,
    template_id text NOT NULL REFERENCES recurring_journal_template(id),
    period text NOT NULL CHECK (period ~ '^\d{4}-\d{2}$'),
    run_date date NOT NULL,
    journal_id text NOT NULL REFERENCES journal_entry(id),
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (template_id, period)
);

CREATE TABLE IF NOT EXISTS deferred_schedule (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    kind text NOT NULL CHECK (kind IN ('revenue', 'expense')),
    source_type text NOT NULL DEFAULT '',
    source_id text NOT NULL DEFAULT '',
    branch_id text NOT NULL REFERENCES branch(id),
    total_amount numeric(20,2) NOT NULL CHECK (total_amount > 0),
    recognized_amount numeric(20,2) NOT NULL DEFAULT 0 CHECK (recognized_amount >= 0 AND recognized_amount <= total_amount),
    start_date date NOT NULL,
    end_date date NOT NULL,
    total_periods integer NOT NULL CHECK (total_periods >= 1),
    deferred_account_id text NOT NULL REFERENCES account(id),
    target_account_id text NOT NULL REFERENCES account(id),
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'completed', 'cancelled')),
    notes text NOT NULL DEFAULT '',
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (end_date >= start_date)
);

CREATE TABLE IF NOT EXISTS deferred_schedule_run (
    id text PRIMARY KEY,
    schedule_id text NOT NULL REFERENCES deferred_schedule(id),
    period text NOT NULL CHECK (period ~ '^\d{4}-\d{2}$'),
    posting_date date NOT NULL,
    amount numeric(20,2) NOT NULL CHECK (amount > 0),
    journal_id text NOT NULL REFERENCES journal_entry(id),
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (schedule_id, period)
);

-- FIN-15/FIN-27 menghasilkan journal_draft (belum masuk ledger), bukan journal_entry.
ALTER TABLE recurring_journal_run ALTER COLUMN journal_id DROP NOT NULL;

ALTER TABLE recurring_journal_run ADD COLUMN IF NOT EXISTS draft_id text REFERENCES journal_draft(id);

ALTER TABLE deferred_schedule_run ALTER COLUMN journal_id DROP NOT NULL;

ALTER TABLE deferred_schedule_run ADD COLUMN IF NOT EXISTS draft_id text REFERENCES journal_draft(id);

-- +goose Down
SELECT 1;
