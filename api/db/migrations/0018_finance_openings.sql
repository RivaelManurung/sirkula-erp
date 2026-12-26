-- +goose Up

CREATE TABLE IF NOT EXISTS finance_opening (
    id text PRIMARY KEY,
    number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    period_id text REFERENCES accounting_period(id) ON DELETE RESTRICT,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    notes text,
    cancel_reason text,
    journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    created_by text NOT NULL,
    posted_by text,
    posted_at timestamptz,
    cancelled_by text,
    cancelled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT finance_opening_status_chk CHECK (status IN ('draft', 'posted', 'cancelled'))
);

CREATE TABLE IF NOT EXISTS finance_opening_line (
    id text PRIMARY KEY,
    opening_id text NOT NULL REFERENCES finance_opening(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    kind text NOT NULL,
    party_id text REFERENCES party(id) ON DELETE RESTRICT,
    account_id text NOT NULL REFERENCES account(id) ON DELETE RESTRICT,
    ref_number text,
    original_date date,
    due_date date,
    debit numeric(20,2) NOT NULL DEFAULT 0.00,
    credit numeric(20,2) NOT NULL DEFAULT 0.00,
    memo text,
    UNIQUE (opening_id, line_no),
    CONSTRAINT finance_opening_kind_chk CHECK (kind IN ('receivable', 'payable', 'advance', 'gl')),
    CONSTRAINT finance_opening_dc_chk CHECK (debit >= 0 AND credit >= 0 AND (debit = 0) <> (credit = 0))
);

-- +goose Down
SELECT 1;
