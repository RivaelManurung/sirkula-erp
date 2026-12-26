-- +goose Up

-- =========================================================================
-- 4. Core Ledger (PRD §7.3 — Append-Only, DEFERRABLE Balance Trigger)
-- =========================================================================
CREATE TABLE IF NOT EXISTS journal_entry (
    id text PRIMARY KEY,
    number text NOT NULL,
    posting_date date NOT NULL,
    period_id text NOT NULL REFERENCES accounting_period(id) ON DELETE RESTRICT,
    source_type text NOT NULL,
    source_id text NOT NULL,
    purpose text NOT NULL DEFAULT 'post',
    is_opening boolean NOT NULL DEFAULT false,
    is_closing boolean NOT NULL DEFAULT false,
    reverses_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    memo text,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (source_type, source_id, purpose)
);

CREATE INDEX IF NOT EXISTS journal_entry_posting_date_idx ON journal_entry(posting_date);

CREATE INDEX IF NOT EXISTS journal_entry_period_idx ON journal_entry(period_id);

CREATE INDEX IF NOT EXISTS journal_entry_source_idx ON journal_entry(source_type, source_id);

CREATE TABLE IF NOT EXISTS journal_line (
    id text PRIMARY KEY,
    entry_id text NOT NULL REFERENCES journal_entry(id) ON DELETE RESTRICT,
    line_no integer NOT NULL,
    account_id text NOT NULL REFERENCES account(id) ON DELETE RESTRICT,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    party_id text REFERENCES party(id) ON DELETE RESTRICT,
    department_id text REFERENCES dimension(id) ON DELETE RESTRICT,
    project_id text REFERENCES dimension(id) ON DELETE RESTRICT,
    currency text NOT NULL DEFAULT 'IDR',
    exchange_rate numeric(20,8) NOT NULL DEFAULT 1.00000000,
    amount_currency numeric(20,2) NOT NULL DEFAULT 0.00,
    debit numeric(20,2) NOT NULL DEFAULT 0.00,
    credit numeric(20,2) NOT NULL DEFAULT 0.00,
    memo text,
    UNIQUE (entry_id, line_no),
    CONSTRAINT journal_line_dc_chk CHECK (debit >= 0 AND credit >= 0 AND (debit = 0) <> (credit = 0))
);

CREATE INDEX IF NOT EXISTS journal_line_entry_idx ON journal_line(entry_id);

CREATE INDEX IF NOT EXISTS journal_line_account_idx ON journal_line(account_id);

CREATE INDEX IF NOT EXISTS journal_line_branch_idx ON journal_line(branch_id);

CREATE INDEX IF NOT EXISTS journal_line_party_idx ON journal_line(party_id);

-- +goose StatementBegin
-- DEFERRABLE INITIALLY DEFERRED trigger: INV-T01 & INV-T13
CREATE OR REPLACE FUNCTION sirkula_check_journal_balance()
RETURNS trigger AS $$
DECLARE
    v_entry_id text;
    v_debit numeric(20,2);
    v_credit numeric(20,2);
    v_line_count integer;
    v_unbalanced_branch text;
BEGIN
    v_entry_id := COALESCE(NEW.entry_id, OLD.entry_id);
    SELECT count(*), COALESCE(sum(debit), 0), COALESCE(sum(credit), 0)
    INTO v_line_count, v_debit, v_credit
    FROM journal_line
    WHERE entry_id = v_entry_id;

    IF v_line_count < 2 THEN
        RAISE EXCEPTION 'Jurnal % harus memiliki minimal 2 baris (saat ini %)', v_entry_id, v_line_count
            USING ERRCODE = '23514';
    END IF;
    IF v_debit <> v_credit THEN
        RAISE EXCEPTION 'Jurnal % tidak seimbang: debit % <> kredit % (INV-T01)', v_entry_id, v_debit, v_credit
            USING ERRCODE = '23514';
    END IF;

    SELECT branch_id INTO v_unbalanced_branch
    FROM journal_line
    WHERE entry_id = v_entry_id
    GROUP BY branch_id
    HAVING sum(debit) <> sum(credit)
    LIMIT 1;

    IF v_unbalanced_branch IS NOT NULL THEN
        RAISE EXCEPTION 'Jurnal % tidak seimbang pada cabang % (INV-T13)', v_entry_id, v_unbalanced_branch
            USING ERRCODE = '23514';
    END IF;

    RETURN NULL;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

DROP TRIGGER IF EXISTS trg_journal_line_balance ON journal_line;

CREATE CONSTRAINT TRIGGER trg_journal_line_balance
    AFTER INSERT ON journal_line
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW
    EXECUTE FUNCTION sirkula_check_journal_balance();

-- Append-only triggers on core ledger tables (INV-T10)
DROP TRIGGER IF EXISTS trg_journal_entry_append_only ON journal_entry;

CREATE TRIGGER trg_journal_entry_append_only
    BEFORE UPDATE OR DELETE ON journal_entry
    FOR EACH ROW EXECUTE FUNCTION sirkula_forbid_mutation();

DROP TRIGGER IF EXISTS trg_journal_line_append_only ON journal_line;

CREATE TRIGGER trg_journal_line_append_only
    BEFORE UPDATE OR DELETE ON journal_line
    FOR EACH ROW EXECUTE FUNCTION sirkula_forbid_mutation();

-- +goose Down
SELECT 1;
