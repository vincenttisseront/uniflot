-- Lot 12: warm pool models (#3) + context truncation (#4).

ALTER TABLE fleet_settings ADD COLUMN IF NOT EXISTS warm_pool_enabled BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE fleet_settings ADD COLUMN IF NOT EXISTS warm_pool_size INT NOT NULL DEFAULT 2;
ALTER TABLE fleet_settings ADD COLUMN IF NOT EXISTS warm_keep_alive TEXT NOT NULL DEFAULT '30m';
ALTER TABLE fleet_settings ADD COLUMN IF NOT EXISTS context_mode TEXT NOT NULL DEFAULT 'off';
ALTER TABLE fleet_settings ADD COLUMN IF NOT EXISTS context_max_tokens INT NOT NULL DEFAULT 8192;

CREATE TABLE IF NOT EXISTS warm_pins (
    id TEXT PRIMARY KEY,
    service_id TEXT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
    upstream_name TEXT NOT NULL,
    pinned_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (service_id, upstream_name)
);

CREATE INDEX IF NOT EXISTS idx_warm_pins_service ON warm_pins (service_id);
