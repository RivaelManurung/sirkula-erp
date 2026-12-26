-- +goose Up

-- 13. Penagihan piutang & janji bayar (SAL-19)
CREATE TABLE IF NOT EXISTS ar_collection_reminder (
    id text PRIMARY KEY,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    invoice_id text NOT NULL REFERENCES sales_invoice(id) ON DELETE RESTRICT,
    customer_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    stage integer NOT NULL DEFAULT 1,
    channel text NOT NULL DEFAULT 'manual',
    notes text,
    sent_at timestamptz NOT NULL DEFAULT now(),
    created_by text NOT NULL,
    CONSTRAINT ar_rem_stage_chk CHECK (stage IN (1, 2, 3)),
    CONSTRAINT ar_rem_channel_chk CHECK (channel IN ('manual', 'email', 'whatsapp'))
);

CREATE TABLE IF NOT EXISTS ar_payment_promise (
    id text PRIMARY KEY,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    invoice_id text NOT NULL REFERENCES sales_invoice(id) ON DELETE RESTRICT,
    customer_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    promised_date date NOT NULL,
    promised_amount numeric(20,2) NOT NULL,
    status text NOT NULL DEFAULT 'open',
    notes text,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ar_promise_status_chk CHECK (status IN ('open', 'kept', 'broken')),
    CONSTRAINT ar_promise_amt_chk CHECK (promised_amount > 0)
);

-- 14. Konfigurasi SMTP & Outbox Email (ADM-15, DOC-07)
CREATE TABLE IF NOT EXISTS email_setting (
    id text PRIMARY KEY,
    enabled boolean NOT NULL DEFAULT false,
    host text NOT NULL DEFAULT '',
    port integer NOT NULL DEFAULT 587,
    username text NOT NULL DEFAULT '',
    password_encrypted text NOT NULL DEFAULT '',
    from_email text NOT NULL DEFAULT '',
    from_name text NOT NULL DEFAULT 'Sirkula ERP',
    use_tls boolean NOT NULL DEFAULT true,
    updated_by text,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS email_outbox (
    id text PRIMARY KEY,
    branch_id text REFERENCES branch(id) ON DELETE RESTRICT,
    entity text,
    entity_id text,
    recipients jsonb NOT NULL DEFAULT '[]'::jsonb,
    subject text NOT NULL,
    body text NOT NULL DEFAULT '',
    attachment_name text,
    status text NOT NULL DEFAULT 'queued',
    error_message text,
    created_by text NOT NULL,
    sent_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT email_outbox_status_chk CHECK (status IN ('queued', 'sent', 'skipped_smtp_disabled', 'failed'))
);

CREATE INDEX IF NOT EXISTS email_outbox_entity_idx ON email_outbox(entity, entity_id);

-- +goose Down
SELECT 1;
