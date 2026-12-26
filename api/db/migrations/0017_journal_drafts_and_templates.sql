-- +goose Up

-- =========================================================================
-- 6. Dokumen Keuangan F1 (FIN-02, FIN-23, FIN-14, FIN-04)
-- =========================================================================
CREATE TABLE IF NOT EXISTS journal_draft (
    id text PRIMARY KEY,
    number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    period_id text REFERENCES accounting_period(id) ON DELETE RESTRICT,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    memo text,
    journal_entry_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    reverses_journal_id text REFERENCES journal_draft(id) ON DELETE RESTRICT,
    reversed_by_journal_id text REFERENCES journal_draft(id) ON DELETE RESTRICT,
    created_by text NOT NULL,
    posted_by text,
    posted_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT journal_draft_status_chk CHECK (status IN ('draft', 'posted', 'reversed'))
);

CREATE TABLE IF NOT EXISTS journal_draft_line (
    id text PRIMARY KEY,
    draft_id text NOT NULL REFERENCES journal_draft(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    account_id text NOT NULL REFERENCES account(id) ON DELETE RESTRICT,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    party_id text REFERENCES party(id) ON DELETE RESTRICT,
    department_id text REFERENCES dimension(id) ON DELETE RESTRICT,
    project_id text REFERENCES dimension(id) ON DELETE RESTRICT,
    debit numeric(20,2) NOT NULL DEFAULT 0.00,
    credit numeric(20,2) NOT NULL DEFAULT 0.00,
    memo text,
    UNIQUE (draft_id, line_no),
    CONSTRAINT journal_draft_line_dc_chk CHECK (debit >= 0 AND credit >= 0 AND (debit = 0) <> (credit = 0))
);

CREATE TABLE IF NOT EXISTS journal_template (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    memo text,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS journal_template_line (
    id text PRIMARY KEY,
    template_id text NOT NULL REFERENCES journal_template(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    account_id text NOT NULL REFERENCES account(id) ON DELETE RESTRICT,
    side text NOT NULL,
    memo text,
    UNIQUE (template_id, line_no),
    CONSTRAINT journal_template_side_chk CHECK (side IN ('debit', 'credit'))
);

-- +goose Down
SELECT 1;
