-- +goose Up
-- FIN-15/FIN-27 menghasilkan journal_draft (belum masuk ledger), bukan journal_entry.
ALTER TABLE recurring_journal_run ALTER COLUMN journal_id DROP NOT NULL;
ALTER TABLE recurring_journal_run ADD COLUMN IF NOT EXISTS draft_id text REFERENCES journal_draft(id);
ALTER TABLE deferred_schedule_run ALTER COLUMN journal_id DROP NOT NULL;
ALTER TABLE deferred_schedule_run ADD COLUMN IF NOT EXISTS draft_id text REFERENCES journal_draft(id);

-- +goose Down
ALTER TABLE recurring_journal_run DROP COLUMN IF EXISTS draft_id;
ALTER TABLE deferred_schedule_run DROP COLUMN IF EXISTS draft_id;
