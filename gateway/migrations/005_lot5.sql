-- Lot 5: host agent connector (channel independent of Ollama API)
ALTER TABLE hosts ADD COLUMN IF NOT EXISTS agent_base_url TEXT NOT NULL DEFAULT '';
ALTER TABLE hosts ADD COLUMN IF NOT EXISTS agent_token TEXT NOT NULL DEFAULT '';
ALTER TABLE hosts ADD COLUMN IF NOT EXISTS agent_tls_skip_verify BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE services ADD COLUMN IF NOT EXISTS agent_service_name TEXT NOT NULL DEFAULT '';
