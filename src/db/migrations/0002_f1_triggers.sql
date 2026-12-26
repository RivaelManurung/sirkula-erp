-- F1 Append-only triggers on ledger tables (INV-T10)
DROP TRIGGER IF EXISTS trg_journal_entry_append_only ON "journal_entry";
CREATE TRIGGER trg_journal_entry_append_only
  BEFORE UPDATE OR DELETE ON "journal_entry"
  FOR EACH ROW
  EXECUTE FUNCTION sirkula_forbid_mutation();

DROP TRIGGER IF EXISTS trg_journal_line_append_only ON "journal_line";
CREATE TRIGGER trg_journal_line_append_only
  BEFORE UPDATE OR DELETE ON "journal_line"
  FOR EACH ROW
  EXECUTE FUNCTION sirkula_forbid_mutation();

DROP TRIGGER IF EXISTS trg_stock_ledger_append_only ON "stock_ledger";
CREATE TRIGGER trg_stock_ledger_append_only
  BEFORE UPDATE OR DELETE ON "stock_ledger"
  FOR EACH ROW
  EXECUTE FUNCTION sirkula_forbid_mutation();

-- INV-T01: DEFERRABLE INITIALLY DEFERRED trigger verifying SUM(debit) = SUM(credit) per journal_entry
CREATE OR REPLACE FUNCTION sirkula_check_journal_balanced()
RETURNS trigger AS $$
DECLARE
  v_debit numeric(20,2);
  v_credit numeric(20,2);
  v_count integer;
BEGIN
  SELECT COALESCE(SUM(debit), 0), COALESCE(SUM(credit), 0), COUNT(*)
    INTO v_debit, v_credit, v_count
    FROM "journal_line"
   WHERE entry_id = NEW.entry_id;

  IF v_count < 2 THEN
    RAISE EXCEPTION 'Jurnal % harus memiliki minimal 2 baris (saat ini %)', NEW.entry_id, v_count
      USING ERRCODE = '23514';
  END IF;

  IF v_debit <> v_credit THEN
    RAISE EXCEPTION 'Jurnal % tidak seimbang: debit % <> kredit %', NEW.entry_id, v_debit, v_credit
      USING ERRCODE = '23514';
  END IF;

  RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_journal_line_balanced ON "journal_line";
CREATE CONSTRAINT TRIGGER trg_journal_line_balanced
  AFTER INSERT ON "journal_line"
  DEFERRABLE INITIALLY DEFERRED
  FOR EACH ROW
  EXECUTE FUNCTION sirkula_check_journal_balanced();
