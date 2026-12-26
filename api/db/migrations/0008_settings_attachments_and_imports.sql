-- +goose Up

-- =========================================================================
-- 1. System / Platform extensions (ADM-23, ADM-24, DOC-01, ADM-11)
-- =========================================================================
CREATE TABLE IF NOT EXISTS user_default (
    user_id text PRIMARY KEY REFERENCES app_user(id) ON DELETE CASCADE,
    default_branch_id text REFERENCES branch(id) ON DELETE SET NULL,
    default_warehouse_id text,
    updated_by text,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS system_setting (
    key text PRIMARY KEY,
    value jsonb NOT NULL,
    description text,
    updated_by text,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS attachment (
    id text PRIMARY KEY,
    entity text NOT NULL,
    entity_id text NOT NULL,
    branch_id text REFERENCES branch(id) ON DELETE RESTRICT,
    file_name text NOT NULL,
    stored_name text NOT NULL UNIQUE,
    mime_type text NOT NULL,
    size_bytes bigint NOT NULL CHECK (size_bytes > 0),
    sha256 text NOT NULL,
    deleted_at timestamptz,
    deleted_by text,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS attachment_entity_idx ON attachment(entity, entity_id);

CREATE INDEX IF NOT EXISTS attachment_branch_idx ON attachment(branch_id);

CREATE TABLE IF NOT EXISTS import_batch (
    id text PRIMARY KEY,
    kind text NOT NULL,
    file_name text NOT NULL,
    file_sha256 text NOT NULL,
    status text NOT NULL DEFAULT 'preview',
    total_rows integer NOT NULL DEFAULT 0,
    valid_rows integer NOT NULL DEFAULT 0,
    error_rows integer NOT NULL DEFAULT 0,
    preview_data jsonb NOT NULL DEFAULT '[]'::jsonb,
    error_data jsonb NOT NULL DEFAULT '[]'::jsonb,
    committed_ids jsonb NOT NULL DEFAULT '[]'::jsonb,
    created_by text NOT NULL,
    committed_by text,
    committed_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT import_batch_status_chk CHECK (status IN ('preview', 'committed', 'failed'))
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_import_batch_committed_hash
    ON import_batch (kind, file_sha256)
    WHERE status = 'committed';

-- +goose Down
SELECT 1;
