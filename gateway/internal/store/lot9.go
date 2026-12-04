package store

import (
	"context"
	"time"

	"github.com/google/uuid"
)

func (s *Store) AddMCPToolCall(ctx context.Context, call MCPToolCall) (MCPToolCall, error) {
	if call.ID == "" {
		call.ID = uuid.NewString()
	}
	if call.CreatedAt.IsZero() {
		call.CreatedAt = time.Now().UTC()
	}
	if call.ArgsRedacted == "" {
		call.ArgsRedacted = "{}"
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO mcp_tool_calls (
			id, key_id, key_label, tool_name, backend_service, backend_tool, result, duration_ms, args_redacted, correlation_id
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		RETURNING id, created_at, key_id, key_label, tool_name, backend_service, backend_tool, result, duration_ms, args_redacted, correlation_id
	`, call.ID, call.KeyID, call.KeyLabel, call.ToolName, call.BackendService, call.BackendTool, call.Result, call.DurationMs, call.ArgsRedacted, call.CorrelationID).Scan(
		&call.ID, &call.CreatedAt, &call.KeyID, &call.KeyLabel, &call.ToolName, &call.BackendService, &call.BackendTool, &call.Result, &call.DurationMs, &call.ArgsRedacted, &call.CorrelationID,
	)
	return call, err
}

func (s *Store) ListMCPToolCalls(ctx context.Context, limit int) ([]MCPToolCall, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, created_at, key_id, key_label, tool_name, backend_service, backend_tool, result, duration_ms, args_redacted, correlation_id
		FROM mcp_tool_calls
		ORDER BY created_at DESC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MCPToolCall
	for rows.Next() {
		var call MCPToolCall
		if err := rows.Scan(
			&call.ID, &call.CreatedAt, &call.KeyID, &call.KeyLabel, &call.ToolName, &call.BackendService, &call.BackendTool, &call.Result, &call.DurationMs, &call.ArgsRedacted, &call.CorrelationID,
		); err != nil {
			return nil, err
		}
		out = append(out, call)
	}
	return out, rows.Err()
}
