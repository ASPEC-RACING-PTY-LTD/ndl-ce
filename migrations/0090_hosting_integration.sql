-- Hosting provider integration: external platforms provision game servers
-- through their own scoped API keys, inside resource pools with hard limits.
-- Nothing here touches existing workloads or game servers.

CREATE TABLE IF NOT EXISTS hosting_settings (
    cluster_id uuid PRIMARY KEY REFERENCES clusters (id) ON DELETE CASCADE,
    spec jsonb NOT NULL DEFAULT '{}'::jsonb,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS hosting_integrations (
    id text PRIMARY KEY,
    cluster_id uuid NOT NULL REFERENCES clusters (id) ON DELETE CASCADE,
    name text NOT NULL,
    status text NOT NULL DEFAULT 'active',
    spec jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (cluster_id, name)
);

-- Only a hash of each key is kept. prefix is the public half used to find it.
CREATE TABLE IF NOT EXISTS hosting_credentials (
    id text PRIMARY KEY,
    cluster_id uuid NOT NULL REFERENCES clusters (id) ON DELETE CASCADE,
    integration_id text NOT NULL REFERENCES hosting_integrations (id) ON DELETE CASCADE,
    name text NOT NULL DEFAULT '',
    prefix text NOT NULL UNIQUE,
    secret_hash text NOT NULL,
    scopes jsonb NOT NULL DEFAULT '[]'::jsonb,
    expires_at timestamptz,
    revoked_at timestamptz,
    last_used_at timestamptz,
    last_used_ip text NOT NULL DEFAULT '',
    created_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS hosting_credentials_integration ON hosting_credentials (integration_id);

CREATE TABLE IF NOT EXISTS hosting_pools (
    id text PRIMARY KEY,
    cluster_id uuid NOT NULL REFERENCES clusters (id) ON DELETE CASCADE,
    name text NOT NULL,
    spec jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (cluster_id, name)
);

-- A managed server row is also its capacity reservation: while released_at
-- is NULL its vcpu, memory_mb and storage_gb are committed in its pool.
CREATE TABLE IF NOT EXISTS hosting_servers (
    id text PRIMARY KEY,
    cluster_id uuid NOT NULL REFERENCES clusters (id) ON DELETE CASCADE,
    integration_id text NOT NULL REFERENCES hosting_integrations (id),
    pool_id text NOT NULL REFERENCES hosting_pools (id),
    external_service_id text NOT NULL,
    node_id text NOT NULL DEFAULT '',
    game_server_id text NOT NULL DEFAULT '',
    template_id text NOT NULL DEFAULT '',
    status text NOT NULL,
    vcpu integer NOT NULL,
    memory_mb bigint NOT NULL,
    storage_gb bigint NOT NULL,
    spec jsonb NOT NULL DEFAULT '{}'::jsonb,
    last_error text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    released_at timestamptz
);
CREATE UNIQUE INDEX IF NOT EXISTS hosting_servers_external
    ON hosting_servers (integration_id, external_service_id) WHERE released_at IS NULL;
CREATE INDEX IF NOT EXISTS hosting_servers_pool ON hosting_servers (pool_id) WHERE released_at IS NULL;

CREATE TABLE IF NOT EXISTS hosting_tasks (
    id text PRIMARY KEY,
    cluster_id uuid NOT NULL REFERENCES clusters (id) ON DELETE CASCADE,
    integration_id text NOT NULL DEFAULT '',
    server_id text NOT NULL DEFAULT '',
    kind text NOT NULL,
    status text NOT NULL,
    idempotency_key text NOT NULL DEFAULT '',
    request jsonb NOT NULL DEFAULT '{}'::jsonb,
    result jsonb NOT NULL DEFAULT '{}'::jsonb,
    error_code text NOT NULL DEFAULT '',
    error text NOT NULL DEFAULT '',
    attempts integer NOT NULL DEFAULT 0,
    decided_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    started_at timestamptz,
    finished_at timestamptz
);
CREATE UNIQUE INDEX IF NOT EXISTS hosting_tasks_idempotency
    ON hosting_tasks (integration_id, idempotency_key) WHERE idempotency_key <> '';
CREATE INDEX IF NOT EXISTS hosting_tasks_status ON hosting_tasks (cluster_id, status, created_at);
CREATE INDEX IF NOT EXISTS hosting_tasks_server ON hosting_tasks (server_id, created_at);

-- The signing secret is sealed with the control plane's key.
CREATE TABLE IF NOT EXISTS hosting_webhooks (
    id text PRIMARY KEY,
    cluster_id uuid NOT NULL REFERENCES clusters (id) ON DELETE CASCADE,
    integration_id text NOT NULL REFERENCES hosting_integrations (id) ON DELETE CASCADE,
    url text NOT NULL,
    events jsonb NOT NULL DEFAULT '[]'::jsonb,
    secret_sealed text NOT NULL,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS hosting_webhook_deliveries (
    id text PRIMARY KEY,
    cluster_id uuid NOT NULL REFERENCES clusters (id) ON DELETE CASCADE,
    integration_id text NOT NULL,
    webhook_id text NOT NULL REFERENCES hosting_webhooks (id) ON DELETE CASCADE,
    event_id text NOT NULL,
    event text NOT NULL,
    payload jsonb NOT NULL,
    status text NOT NULL,
    attempts integer NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    last_status integer NOT NULL DEFAULT 0,
    last_error text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    delivered_at timestamptz,
    UNIQUE (webhook_id, event_id)
);
CREATE INDEX IF NOT EXISTS hosting_webhook_deliveries_due
    ON hosting_webhook_deliveries (status, next_attempt_at);

CREATE TABLE IF NOT EXISTS hosting_events (
    id bigserial PRIMARY KEY,
    cluster_id uuid NOT NULL REFERENCES clusters (id) ON DELETE CASCADE,
    integration_id text NOT NULL DEFAULT '',
    server_id text NOT NULL DEFAULT '',
    actor text NOT NULL DEFAULT '',
    kind text NOT NULL,
    detail text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS hosting_events_recent ON hosting_events (cluster_id, created_at DESC);
CREATE INDEX IF NOT EXISTS hosting_events_integration ON hosting_events (integration_id, created_at DESC);
