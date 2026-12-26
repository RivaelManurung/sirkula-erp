-- +goose Up

-- =============================================================================
-- F6.6 Delegasi Approval, Template Cetak (APR-05..APR-07, DOC-05..DOC-06)
-- =============================================================================

CREATE TABLE IF NOT EXISTS approval_delegation (
    id text PRIMARY KEY,
    delegator_id text NOT NULL,
    delegate_id text NOT NULL,
    start_date date NOT NULL,
    end_date date NOT NULL,
    reason text NOT NULL DEFAULT '',
    active boolean NOT NULL DEFAULT true,
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (end_date >= start_date),
    CHECK (delegator_id <> delegate_id)
);

CREATE TABLE IF NOT EXISTS print_template (
    id text PRIMARY KEY,
    doc_type text NOT NULL,
    name text NOT NULL,
    header_html text NOT NULL DEFAULT '',
    columns_json jsonb NOT NULL DEFAULT '[]'::jsonb,
    footer_notes text NOT NULL DEFAULT '',
    is_default boolean NOT NULL DEFAULT false,
    active boolean NOT NULL DEFAULT true,
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (doc_type, name)
);

-- +goose Down
SELECT 1;
