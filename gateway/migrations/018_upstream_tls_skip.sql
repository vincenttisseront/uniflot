-- Per-service TLS skip-verify for Ollama/MCP upstreams (lab / self-signed, curl -k equivalent).
-- Gated at runtime by DEMO_MODE or ALLOW_INSECURE_UPSTREAM_TLS.
ALTER TABLE services ADD COLUMN IF NOT EXISTS tls_skip_verify BOOLEAN NOT NULL DEFAULT FALSE;
