-- +goose Up

CREATE TABLE IF NOT EXISTS accounting_period (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    start_date date NOT NULL,
    end_date date NOT NULL,
    status text NOT NULL DEFAULT 'open',
    locked_at timestamptz,
    locked_by text,
    reopened_at timestamptz,
    reopened_by text,
    reopen_reason text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT accounting_period_dates_chk CHECK (end_date >= start_date),
    CONSTRAINT accounting_period_status_chk CHECK (status IN ('open', 'locked'))
);

-- +goose StatementBegin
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
SELECT 1;
