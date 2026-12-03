-- Lot 2: routing policy, capacity groups, client keys, inventory TTL, service routing knobs.

CREATE TABLE IF NOT EXISTS capacity_groups (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    capacity INT NOT NULL DEFAULT 8,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE services ADD COLUMN IF NOT EXISTS capacity_group_id TEXT REFERENCES capacity_groups(id) ON DELETE SET NULL;
ALTER TABLE services ADD COLUMN IF NOT EXISTS weight INT NOT NULL DEFAULT 1;
ALTER TABLE services ADD COLUMN IF NOT EXISTS priority INT NOT NULL DEFAULT 100;
ALTER TABLE services ADD COLUMN IF NOT EXISTS suspended_until TIMESTAMPTZ;
ALTER TABLE services ADD COLUMN IF NOT EXISTS consecutive_failures INT NOT NULL DEFAULT 0;

ALTER TABLE model_replicas ADD COLUMN IF NOT EXISTS engine TEXT NOT NULL DEFAULT 'ollama';
ALTER TABLE model_replicas ADD COLUMN IF NOT EXISTS identity_key TEXT NOT NULL DEFAULT '';
ALTER TABLE model_replicas ADD COLUMN IF NOT EXISTS stale_after TIMESTAMPTZ;

CREATE TABLE IF NOT EXISTS fleet_settings (
    id TEXT PRIMARY KEY DEFAULT 'default',
    routing_policy TEXT NOT NULL DEFAULT 'min_load',
    inventory_ttl_seconds INT NOT NULL DEFAULT 300,
    queue_wait_ms INT NOT NULL DEFAULT 0,
    queue_max INT NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO fleet_settings (id) VALUES ('default')
ON CONFLICT (id) DO NOTHING;

CREATE TABLE IF NOT EXISTS model_routing_overrides (
    public_name TEXT PRIMARY KEY,
    routing_policy TEXT NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS client_keys (
    id TEXT PRIMARY KEY,
    label TEXT NOT NULL,
    key_value TEXT NOT NULL UNIQUE,
    scope TEXT NOT NULL DEFAULT 'fleet',
    allowed_models TEXT[] NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_services_capacity_group ON services(capacity_group_id);
CREATE INDEX IF NOT EXISTS idx_model_replicas_identity ON model_replicas(identity_key);
