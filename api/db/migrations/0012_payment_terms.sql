-- +goose Up

CREATE TABLE IF NOT EXISTS payment_term (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS payment_term_line (
    id text PRIMARY KEY,
    payment_term_id text NOT NULL REFERENCES payment_term(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    portion_percent numeric(7,4) NOT NULL CHECK (portion_percent > 0 AND portion_percent <= 100),
    days integer NOT NULL DEFAULT 0 CHECK (days >= 0),
    base text NOT NULL DEFAULT 'invoice_date',
    UNIQUE (payment_term_id, line_no),
    CONSTRAINT payment_term_line_base_chk CHECK (base IN ('invoice_date', 'end_of_month'))
);

-- +goose Down
SELECT 1;
