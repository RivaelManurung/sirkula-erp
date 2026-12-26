-- +goose Up

-- +goose StatementBegin
-- Append-only enforcement for audit_log and doc_ledger_event (INV-T10)
CREATE OR REPLACE FUNCTION sirkula_forbid_mutation()
RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'Tabel % bersifat append-only: operasi % ditolak', TG_TABLE_NAME, TG_OP
        USING ERRCODE = '55000';
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE EXTENSION IF NOT EXISTS btree_gist;

-- +goose Down
SELECT 1;
