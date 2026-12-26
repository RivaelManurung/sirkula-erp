-- +goose Up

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

DROP TRIGGER IF EXISTS trg_audit_log_append_only ON audit_log;

CREATE TRIGGER trg_audit_log_append_only
    BEFORE UPDATE OR DELETE ON audit_log
    FOR EACH ROW
    EXECUTE FUNCTION sirkula_forbid_mutation();

-- +goose Down
SELECT 1;
