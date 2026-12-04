-- Lot 9: unified MCP catalogue, tool-call audit, and circuit breaker metadata (innovations 21, 23, 24).

CREATE TABLE IF NOT EXISTS mcp_tool_calls (
    id TEXT PRIMARY KEY,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    key_id TEXT NOT NULL DEFAULT '',
    key_label TEXT NOT NULL DEFAULT '',
    tool_name TEXT NOT NULL,
    backend_service TEXT NOT NULL,
    backend_tool TEXT NOT NULL DEFAULT '',
    result TEXT NOT NULL DEFAULT '',
    duration_ms INT NOT NULL DEFAULT 0,
    args_redacted TEXT NOT NULL DEFAULT '{}',
    correlation_id TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_mcp_tool_calls_created_at ON mcp_tool_calls (created_at DESC);
CREATE INDEX IF NOT EXISTS idx_mcp_tool_calls_key_id ON mcp_tool_calls (key_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_mcp_tool_calls_backend_service ON mcp_tool_calls (backend_service, created_at DESC);
