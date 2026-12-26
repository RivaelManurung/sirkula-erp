-- +goose Up

-- 7. Notifikasi in-app (ADM-14)
CREATE TABLE IF NOT EXISTS app_notification (
    id text PRIMARY KEY,
    user_id text NOT NULL REFERENCES app_user(id) ON DELETE CASCADE,
    branch_id text REFERENCES branch(id) ON DELETE SET NULL,
    kind text NOT NULL,
    title text NOT NULL,
    body text NOT NULL DEFAULT '',
    entity text,
    entity_id text,
    dedup_key text,
    read_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS app_notification_user_idx ON app_notification(user_id, read_at, created_at DESC);

CREATE UNIQUE INDEX IF NOT EXISTS app_notification_dedup_uq ON app_notification(user_id, dedup_key) WHERE dedup_key IS NOT NULL;

-- 8. Penugasan dokumen (ADM-28)
CREATE TABLE IF NOT EXISTS doc_assignment (
    id text PRIMARY KEY,
    entity text NOT NULL,
    entity_id text NOT NULL,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    assignee_id text NOT NULL REFERENCES app_user(id) ON DELETE RESTRICT,
    assigned_by text NOT NULL REFERENCES app_user(id) ON DELETE RESTRICT,
    due_date date,
    status text NOT NULL DEFAULT 'open',
    notes text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT doc_assignment_status_chk CHECK (status IN ('open', 'in_progress', 'done', 'cancelled'))
);

CREATE INDEX IF NOT EXISTS doc_assignment_assignee_idx ON doc_assignment(assignee_id, status);

CREATE INDEX IF NOT EXISTS doc_assignment_entity_idx ON doc_assignment(entity, entity_id);

-- 10. Komentar dokumen (DOC-04)
CREATE TABLE IF NOT EXISTS doc_comment (
    id text PRIMARY KEY,
    entity text NOT NULL,
    entity_id text NOT NULL,
    branch_id text REFERENCES branch(id) ON DELETE SET NULL,
    author_id text NOT NULL REFERENCES app_user(id) ON DELETE RESTRICT,
    body text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS doc_comment_entity_idx ON doc_comment(entity, entity_id, created_at);

-- 11. Tampilan tersimpan (RPT-06)
CREATE TABLE IF NOT EXISTS saved_view (
    id text PRIMARY KEY,
    entity text NOT NULL,
    name text NOT NULL,
    owner_id text NOT NULL REFERENCES app_user(id) ON DELETE CASCADE,
    filters jsonb NOT NULL DEFAULT '{}'::jsonb,
    columns jsonb NOT NULL DEFAULT '[]'::jsonb,
    sort_by text,
    sort_dir text NOT NULL DEFAULT 'asc',
    is_shared boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT saved_view_sort_dir_chk CHECK (sort_dir IN ('asc', 'desc'))
);

CREATE INDEX IF NOT EXISTS saved_view_entity_idx ON saved_view(entity, owner_id);

-- +goose Down
SELECT 1;
