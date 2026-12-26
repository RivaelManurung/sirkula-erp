-- +goose Up
-- +goose StatementBegin
CREATE EXTENSION IF NOT EXISTS btree_gist;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM pg_constraint
        WHERE conname = 'accounting_period_no_overlap'
          AND conrelid = 'accounting_period'::regclass
    ) THEN
        ALTER TABLE accounting_period
            ADD CONSTRAINT accounting_period_no_overlap
            EXCLUDE USING gist (daterange(start_date, end_date, '[]') WITH &&);
    END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE accounting_period
    DROP CONSTRAINT IF EXISTS accounting_period_no_overlap;
-- +goose StatementEnd
