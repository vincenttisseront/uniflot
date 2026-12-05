-- Lot 14: semantic response cache (#7) + soft limits / VIP priority queue (#8).

ALTER TABLE fleet_settings ADD COLUMN IF NOT EXISTS response_cache_enabled BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE fleet_settings ADD COLUMN IF NOT EXISTS response_cache_ttl_seconds INT NOT NULL DEFAULT 300;
ALTER TABLE fleet_settings ADD COLUMN IF NOT EXISTS response_cache_max_entries INT NOT NULL DEFAULT 1024;
ALTER TABLE fleet_settings ADD COLUMN IF NOT EXISTS soft_limits_enabled BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE fleet_settings ADD COLUMN IF NOT EXISTS soft_rpm_wait_ms INT NOT NULL DEFAULT 60000;
ALTER TABLE fleet_settings ADD COLUMN IF NOT EXISTS priority_queue_enabled BOOLEAN NOT NULL DEFAULT true;
ALTER TABLE fleet_settings ADD COLUMN IF NOT EXISTS queue_wait_vip_ms INT NOT NULL DEFAULT 0;
ALTER TABLE fleet_settings ADD COLUMN IF NOT EXISTS queue_wait_batch_ms INT NOT NULL DEFAULT 0;
