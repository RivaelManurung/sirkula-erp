-- +goose Up

CREATE TABLE IF NOT EXISTS doc_counter (
    id text PRIMARY KEY,
    doc_type text NOT NULL,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    period text NOT NULL,
    prefix text NOT NULL,
    next_seq integer NOT NULL DEFAULT 1,
    padding integer NOT NULL DEFAULT 4,
    format text NOT NULL DEFAULT '{PREFIX}-{SERIES}-{PERIOD}-{SEQ}',
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (doc_type, branch_id, period),
    CONSTRAINT doc_counter_seq_positive_chk CHECK (next_seq >= 1)
);

CREATE TABLE IF NOT EXISTS doc_record (
    id text PRIMARY KEY,
    doc_type text NOT NULL,
    number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    period_id text REFERENCES accounting_period(id) ON DELETE RESTRICT,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    currency text NOT NULL DEFAULT 'IDR',
    exchange_rate numeric(20,8) NOT NULL DEFAULT 1.00000000,
    total_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    notes text,
    cancel_reason text,
    amended_from_id text,
    created_by text NOT NULL,
    approved_by text,
    approved_at timestamptz,
    posted_by text,
    posted_at timestamptz,
    cancelled_by text,
    cancelled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT doc_record_status_chk CHECK (status IN ('draft', 'pending_approval', 'approved', 'posted', 'cancelled')),
    CONSTRAINT doc_record_version_chk CHECK (version >= 1)
);

CREATE INDEX IF NOT EXISTS doc_record_branch_idx ON doc_record(branch_id);

CREATE INDEX IF NOT EXISTS doc_record_status_idx ON doc_record(status);

CREATE TABLE IF NOT EXISTS doc_ledger_event (
    id text PRIMARY KEY,
    doc_id text NOT NULL REFERENCES doc_record(id) ON DELETE RESTRICT,
    doc_type text NOT NULL,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    posting_date date NOT NULL,
    period_id text NOT NULL REFERENCES accounting_period(id) ON DELETE RESTRICT,
    purpose text NOT NULL,
    debit numeric(20,2) NOT NULL,
    credit numeric(20,2) NOT NULL,
    reverses_id text,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (doc_id, purpose),
    CONSTRAINT doc_ledger_event_non_negative_chk CHECK (debit >= 0 AND credit >= 0),
    CONSTRAINT doc_ledger_event_balanced_chk CHECK (debit = credit),
    CONSTRAINT doc_ledger_event_purpose_chk CHECK (purpose IN ('post', 'reverse'))
);

CREATE INDEX IF NOT EXISTS doc_ledger_event_branch_idx ON doc_ledger_event(branch_id);

CREATE TABLE IF NOT EXISTS idempotency_key (
    key text PRIMARY KEY,
    scope text NOT NULL,
    actor_id text,
    request_hash text NOT NULL,
    status text NOT NULL DEFAULT 'processing',
    response_code integer,
    response_body jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz
);

CREATE INDEX IF NOT EXISTS idempotency_key_scope_idx ON idempotency_key(scope);

DROP TRIGGER IF EXISTS trg_doc_ledger_event_append_only ON doc_ledger_event;

CREATE TRIGGER trg_doc_ledger_event_append_only
    BEFORE UPDATE OR DELETE ON doc_ledger_event
    FOR EACH ROW
    EXECUTE FUNCTION sirkula_forbid_mutation();

-- +goose Down
SELECT 1;
