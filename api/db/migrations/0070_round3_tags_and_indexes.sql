-- +goose Up

-- Putaran 3: Tag dokumen & master serta indeks pendukung untuk riwayat, komentar, dan lampiran.

CREATE TABLE IF NOT EXISTS doc_tag (
    id text PRIMARY KEY,
    name text NOT NULL,
    color text,
    created_by text REFERENCES app_user(id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS doc_tag_name_lower_uq ON doc_tag (lower(name));

CREATE TABLE IF NOT EXISTS doc_tag_link (
    id text PRIMARY KEY,
    tag_id text NOT NULL REFERENCES doc_tag(id) ON DELETE CASCADE,
    entity text NOT NULL,
    entity_id text NOT NULL,
    branch_id text REFERENCES branch(id) ON DELETE SET NULL,
    created_by text REFERENCES app_user(id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT doc_tag_link_unique UNIQUE (tag_id, entity, entity_id)
);

CREATE INDEX IF NOT EXISTS doc_tag_link_entity_idx ON doc_tag_link (entity, entity_id);
CREATE INDEX IF NOT EXISTS doc_tag_link_tag_idx ON doc_tag_link (tag_id);

-- Indeks untuk query ringkasan jumlah dan riwayat per dokumen.
CREATE INDEX IF NOT EXISTS audit_log_entity_id_at_idx ON audit_log (entity, entity_id, at DESC);
CREATE INDEX IF NOT EXISTS doc_comment_entity_count_idx ON doc_comment (entity, entity_id);
CREATE INDEX IF NOT EXISTS doc_assignment_entity_count_idx ON doc_assignment (entity, entity_id);
CREATE INDEX IF NOT EXISTS attachment_entity_count_idx ON attachment (entity, entity_id);

-- +goose Down
DROP TABLE IF EXISTS doc_tag_link;
DROP TABLE IF EXISTS doc_tag;
