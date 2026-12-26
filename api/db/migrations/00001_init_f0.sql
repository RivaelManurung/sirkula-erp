-- +goose Up
-- +goose StatementBegin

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

CREATE TABLE IF NOT EXISTS role (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    description text,
    is_system boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS role_permission (
    id text PRIMARY KEY,
    role_id text NOT NULL REFERENCES role(id) ON DELETE CASCADE,
    resource text NOT NULL,
    action text NOT NULL,
    UNIQUE (role_id, resource, action)
);
CREATE INDEX IF NOT EXISTS role_permission_role_idx ON role_permission(role_id);

CREATE TABLE IF NOT EXISTS app_user (
    id text PRIMARY KEY,
    name text NOT NULL,
    email text NOT NULL UNIQUE,
    password_hash text NOT NULL,
    active boolean NOT NULL DEFAULT true,
    failed_login_attempts integer NOT NULL DEFAULT 0,
    locked_until timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS user_role (
    user_id text NOT NULL REFERENCES app_user(id) ON DELETE CASCADE,
    role_id text NOT NULL REFERENCES role(id) ON DELETE CASCADE,
    assigned_by text,
    assigned_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, role_id)
);

CREATE TABLE IF NOT EXISTS user_branch (
    user_id text NOT NULL REFERENCES app_user(id) ON DELETE CASCADE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE CASCADE,
    assigned_by text,
    assigned_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, branch_id)
);

CREATE TABLE IF NOT EXISTS session (
    id text PRIMARY KEY,
    user_id text NOT NULL REFERENCES app_user(id) ON DELETE CASCADE,
    token_hash text NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL,
    ip_address text,
    user_agent text,
    revoked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS session_user_id_idx ON session(user_id);

CREATE TABLE IF NOT EXISTS accounting_period (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    start_date date NOT NULL,
    end_date date NOT NULL,
    status text NOT NULL DEFAULT 'open',
    locked_at timestamptz,
    locked_by text,
    reopened_at timestamptz,
    reopened_by text,
    reopen_reason text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT accounting_period_dates_chk CHECK (end_date >= start_date),
    CONSTRAINT accounting_period_status_chk CHECK (status IN ('open', 'locked'))
);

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

CREATE TABLE IF NOT EXISTS audit_log (
    id text PRIMARY KEY,
    at timestamptz NOT NULL DEFAULT now(),
    actor_id text,
    actor_email text,
    action text NOT NULL,
    entity text NOT NULL,
    entity_id text,
    branch_id text,
    before jsonb,
    after jsonb,
    reason text,
    request_id text,
    ip text
);
CREATE INDEX IF NOT EXISTS audit_log_at_idx ON audit_log(at DESC);
CREATE INDEX IF NOT EXISTS audit_log_entity_idx ON audit_log(entity, entity_id);
CREATE INDEX IF NOT EXISTS audit_log_branch_idx ON audit_log(branch_id);
CREATE INDEX IF NOT EXISTS audit_log_actor_idx ON audit_log(actor_id);

CREATE TABLE IF NOT EXISTS backup_log (
    id text PRIMARY KEY,
    file_name text NOT NULL,
    size_bytes numeric(20,0) NOT NULL DEFAULT 0,
    sha256 text,
    encrypted boolean NOT NULL DEFAULT true,
    offsite_status text NOT NULL DEFAULT 'belum_dikonfigurasi',
    restore_tested_at timestamptz,
    restore_test_ok boolean,
    status text NOT NULL DEFAULT 'success',
    error text,
    created_by text,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS job_record (
    id text PRIMARY KEY,
    queue text NOT NULL,
    river_job_id bigint,
    payload jsonb NOT NULL DEFAULT '{}'::jsonb,
    status text NOT NULL DEFAULT 'queued',
    attempts integer NOT NULL DEFAULT 0,
    max_attempts integer NOT NULL DEFAULT 3,
    last_error text,
    created_by text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS job_record_status_idx ON job_record(status);
CREATE INDEX IF NOT EXISTS job_record_queue_idx ON job_record(queue);

CREATE TABLE IF NOT EXISTS app_config (
    id text PRIMARY KEY,
    category text NOT NULL,
    key text NOT NULL,
    label text NOT NULL,
    value jsonb NOT NULL,
    effective_from date NOT NULL,
    effective_to date,
    legal_basis text,
    verified boolean NOT NULL DEFAULT false,
    note text,
    updated_by text,
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (category, key, effective_from)
);
CREATE INDEX IF NOT EXISTS app_config_category_idx ON app_config(category);

-- Append-only enforcement for audit_log and doc_ledger_event (INV-T10)
CREATE OR REPLACE FUNCTION sirkula_forbid_mutation()
RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'Tabel % bersifat append-only: operasi % ditolak', TG_TABLE_NAME, TG_OP
        USING ERRCODE = '55000';
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_audit_log_append_only ON audit_log;
CREATE TRIGGER trg_audit_log_append_only
    BEFORE UPDATE OR DELETE ON audit_log
    FOR EACH ROW
    EXECUTE FUNCTION sirkula_forbid_mutation();

DROP TRIGGER IF EXISTS trg_doc_ledger_event_append_only ON doc_ledger_event;
CREATE TRIGGER trg_doc_ledger_event_append_only
    BEFORE UPDATE OR DELETE ON doc_ledger_event
    FOR EACH ROW
    EXECUTE FUNCTION sirkula_forbid_mutation();

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TRIGGER IF EXISTS trg_doc_ledger_event_append_only ON doc_ledger_event;
DROP TRIGGER IF EXISTS trg_audit_log_append_only ON audit_log;
DROP FUNCTION IF EXISTS sirkula_forbid_mutation();
DROP TABLE IF EXISTS app_config;
DROP TABLE IF EXISTS job_record;
DROP TABLE IF EXISTS backup_log;
DROP TABLE IF EXISTS audit_log;
DROP TABLE IF EXISTS idempotency_key;
DROP TABLE IF EXISTS doc_ledger_event;
DROP TABLE IF EXISTS doc_record;
DROP TABLE IF EXISTS doc_counter;
DROP TABLE IF EXISTS accounting_period;
DROP TABLE IF EXISTS session;
DROP TABLE IF EXISTS user_branch;
DROP TABLE IF EXISTS user_role;
DROP TABLE IF EXISTS app_user;
DROP TABLE IF EXISTS role_permission;
DROP TABLE IF EXISTS role;
DROP TABLE IF EXISTS branch;
DROP TABLE IF EXISTS company;
-- +goose StatementEnd
