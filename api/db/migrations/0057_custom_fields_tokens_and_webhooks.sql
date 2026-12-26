-- +goose Up

CREATE TABLE IF NOT EXISTS custom_field_definition (
    id text PRIMARY KEY,
    entity text NOT NULL CHECK (entity IN ('item', 'party', 'sales_order', 'purchase_order')),
    key text NOT NULL CHECK (key ~ '^[a-z][a-z0-9_]{1,48}$'),
    label text NOT NULL,
    type text NOT NULL CHECK (type IN ('text', 'textarea', 'number', 'date', 'boolean', 'select', 'multiselect', 'link')),
    required boolean NOT NULL DEFAULT false,
    options jsonb NOT NULL DEFAULT '[]'::jsonb,
    link_entity text NOT NULL DEFAULT '',
    sort_order integer NOT NULL DEFAULT 0,
    show_in_list boolean NOT NULL DEFAULT false,
    filterable boolean NOT NULL DEFAULT false,
    active boolean NOT NULL DEFAULT true,
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (entity, key)
);

CREATE TABLE IF NOT EXISTS api_token (
    id text PRIMARY KEY,
    name text NOT NULL,
    prefix text NOT NULL,
    token_hash text NOT NULL UNIQUE,
    user_id text NOT NULL,
    scopes jsonb NOT NULL DEFAULT '[]'::jsonb,
    branch_ids jsonb NOT NULL DEFAULT '[]'::jsonb,
    expires_at timestamptz,
    revoked_at timestamptz,
    last_used_at timestamptz,
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS webhook_subscription (
    id text PRIMARY KEY,
    name text NOT NULL,
    url text NOT NULL,
    secret_hash text NOT NULL DEFAULT '',
    secret_enc text NOT NULL DEFAULT '',
    events jsonb NOT NULL DEFAULT '[]'::jsonb,
    active boolean NOT NULL DEFAULT true,
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS webhook_delivery (
    id text PRIMARY KEY,
    subscription_id text NOT NULL REFERENCES webhook_subscription(id) ON DELETE CASCADE,
    event_type text NOT NULL,
    payload jsonb NOT NULL,
    signature text NOT NULL,
    status text NOT NULL CHECK (status IN ('pending', 'delivered', 'failed', 'skipped')),
    attempts integer NOT NULL DEFAULT 1,
    http_status integer,
    last_error text NOT NULL DEFAULT '',
    next_retry_at timestamptz,
    delivered_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
SELECT 1;
