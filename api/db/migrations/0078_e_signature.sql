-- +goose Up
-- Tanda tangan elektronik. Rahasia authenticator disimpan terenkripsi (kuncinya di luar database);
-- gambar tanda tangan tidak pernah disimpan.
CREATE TABLE IF NOT EXISTS user_signing_key (
    user_id         TEXT PRIMARY KEY REFERENCES app_user(id),
    secret_enc      BYTEA,
    confirmed_at    TIMESTAMPTZ,
    last_step       BIGINT NOT NULL DEFAULT 0,
    failed_attempts INT NOT NULL DEFAULT 0,
    locked_until    TIMESTAMPTZ,
    reset_at        TIMESTAMPTZ,
    reset_by        TEXT REFERENCES app_user(id)
);

CREATE TABLE IF NOT EXISTS document_signature (
    id           TEXT PRIMARY KEY,
    token        TEXT NOT NULL UNIQUE,
    doc_type     TEXT NOT NULL,
    entity_id    TEXT NOT NULL,
    doc_number   TEXT NOT NULL,
    branch_id    TEXT NOT NULL REFERENCES branch(id),
    signer_id    TEXT NOT NULL REFERENCES app_user(id),
    signer_name  TEXT NOT NULL,
    signer_title TEXT NOT NULL DEFAULT '',
    signed_at    TIMESTAMPTZ NOT NULL,
    content_hash TEXT NOT NULL,
    mac          TEXT NOT NULL,
    UNIQUE (doc_type, entity_id, signer_id, content_hash)
);

DROP TRIGGER IF EXISTS trg_document_signature_append_only ON document_signature;
CREATE TRIGGER trg_document_signature_append_only
    BEFORE UPDATE OR DELETE ON document_signature
    FOR EACH ROW EXECUTE FUNCTION sirkula_forbid_mutation();

-- Sengaja tidak ada peran yang otomatis boleh menandatangani: berikan lewat pengaturan peran.

-- +goose Down
DROP TABLE IF EXISTS document_signature;
DROP TABLE IF EXISTS user_signing_key;
