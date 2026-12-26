-- +goose Up

-- 2. Rekonsiliasi bank (FIN-10)
CREATE TABLE IF NOT EXISTS bank_statement (
    id text PRIMARY KEY,
    bank_account_id text NOT NULL REFERENCES bank_account(id) ON DELETE RESTRICT,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    period_start date NOT NULL,
    period_end date NOT NULL,
    opening_balance numeric(20,2) NOT NULL DEFAULT 0.00,
    closing_balance numeric(20,2) NOT NULL DEFAULT 0.00,
    file_name text,
    content_hash text NOT NULL UNIQUE,
    status text NOT NULL DEFAULT 'draft',
    finalized_by text,
    finalized_at timestamptz,
    finalize_reason text,
    version integer NOT NULL DEFAULT 1,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT bank_statement_status_chk CHECK (status IN ('draft', 'reconciling', 'finalized'))
);

CREATE INDEX IF NOT EXISTS bank_statement_acct_idx ON bank_statement(bank_account_id, period_end);

CREATE TABLE IF NOT EXISTS bank_statement_line (
    id text PRIMARY KEY,
    statement_id text NOT NULL REFERENCES bank_statement(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    tx_date date NOT NULL,
    description text NOT NULL DEFAULT '',
    reference text,
    debit numeric(20,2) NOT NULL DEFAULT 0.00 CHECK (debit >= 0),
    credit numeric(20,2) NOT NULL DEFAULT 0.00 CHECK (credit >= 0),
    signed_amount numeric(20,2) NOT NULL,
    running_balance numeric(20,2),
    line_hash text NOT NULL,
    matched_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    match_status text NOT NULL DEFAULT 'unmatched',
    UNIQUE (statement_id, line_no),
    CONSTRAINT bank_statement_line_status_chk CHECK (match_status IN ('unmatched', 'partial', 'matched'))
);

CREATE INDEX IF NOT EXISTS bank_statement_line_stmt_idx ON bank_statement_line(statement_id);

CREATE TABLE IF NOT EXISTS bank_reconciliation_match (
    id text PRIMARY KEY,
    statement_id text NOT NULL REFERENCES bank_statement(id) ON DELETE CASCADE,
    statement_line_id text NOT NULL REFERENCES bank_statement_line(id) ON DELETE CASCADE,
    journal_line_id text NOT NULL REFERENCES journal_line(id) ON DELETE RESTRICT,
    matched_amount numeric(20,2) NOT NULL CHECK (matched_amount > 0),
    matched_by text NOT NULL,
    matched_at timestamptz NOT NULL DEFAULT now(),
    unmatched_by text,
    unmatched_at timestamptz,
    unmatch_reason text,
    active boolean NOT NULL DEFAULT true
);

CREATE INDEX IF NOT EXISTS bank_rec_match_stmt_idx ON bank_reconciliation_match(statement_line_id) WHERE active = true;

CREATE INDEX IF NOT EXISTS bank_rec_match_jl_idx ON bank_reconciliation_match(journal_line_id) WHERE active = true;

-- +goose Down
SELECT 1;
