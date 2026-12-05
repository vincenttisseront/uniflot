-- Lot 13: streaming backpressure/coalesce (#5) + batch embeddings (#6).

ALTER TABLE fleet_settings ADD COLUMN IF NOT EXISTS stream_coalesce_ms INT NOT NULL DEFAULT 25;
ALTER TABLE fleet_settings ADD COLUMN IF NOT EXISTS stream_coalesce_max_bytes INT NOT NULL DEFAULT 4096;
ALTER TABLE fleet_settings ADD COLUMN IF NOT EXISTS stream_write_timeout_ms INT NOT NULL DEFAULT 5000;
ALTER TABLE fleet_settings ADD COLUMN IF NOT EXISTS embed_batch_max INT NOT NULL DEFAULT 32;
ALTER TABLE fleet_settings ADD COLUMN IF NOT EXISTS embed_batch_concurrency INT NOT NULL DEFAULT 4;
