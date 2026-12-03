-- Lot 3: MCP services metadata + client key service scopes.

ALTER TABLE services ADD COLUMN IF NOT EXISTS mcp_protocol_version TEXT NOT NULL DEFAULT '';

ALTER TABLE client_keys ADD COLUMN IF NOT EXISTS allowed_services TEXT[] NOT NULL DEFAULT '{}';

-- Unique service name among MCP kind for /mcp/{service} routing.
CREATE UNIQUE INDEX IF NOT EXISTS idx_services_mcp_name
    ON services (name)
    WHERE kind = 'mcp';
