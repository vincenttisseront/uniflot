-- Lot 11: sticky KV-cache sessions + VRAM/load routing (perf items #1–#2).

ALTER TABLE fleet_settings ADD COLUMN IF NOT EXISTS sticky_enabled BOOLEAN NOT NULL DEFAULT true;
ALTER TABLE fleet_settings ADD COLUMN IF NOT EXISTS sticky_ttl_seconds INT NOT NULL DEFAULT 1800;

ALTER TABLE hosts ADD COLUMN IF NOT EXISTS gpu_vram_free_mb INT NOT NULL DEFAULT 0;
