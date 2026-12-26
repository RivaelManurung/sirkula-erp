-- Append-only enforcement for audit_log and doc_ledger_event (INV-T10)
CREATE OR REPLACE FUNCTION sirkula_forbid_mutation()
RETURNS trigger AS $$
BEGIN
  RAISE EXCEPTION 'Tabel % bersifat append-only: operasi % ditolak', TG_TABLE_NAME, TG_OP
    USING ERRCODE = '55000';
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_audit_log_append_only ON "audit_log";
CREATE TRIGGER trg_audit_log_append_only
  BEFORE UPDATE OR DELETE ON "audit_log"
  FOR EACH ROW
  EXECUTE FUNCTION sirkula_forbid_mutation();

DROP TRIGGER IF EXISTS trg_doc_ledger_event_append_only ON "doc_ledger_event";
CREATE TRIGGER trg_doc_ledger_event_append_only
  BEFORE UPDATE OR DELETE ON "doc_ledger_event"
  FOR EACH ROW
  EXECUTE FUNCTION sirkula_forbid_mutation();
