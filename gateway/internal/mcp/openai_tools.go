package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
	"github.com/vincenttisseront/uniflot/gateway/internal/trace"
)

// CatalogueTool is one fleet MCP tool exposed to OpenAI clients (lot 19).
type CatalogueTool struct {
	DisplayName    string
	BackendService string
	BackendTool    string
	Description    string
	InputSchema    map[string]any
	Raw            map[string]any
}

// FleetCatalogue returns the ACL-filtered MCP fleet catalogue for a client key.
func (p *Proxy) FleetCatalogue(ctx context.Context, info *auth.ClientKeyInfo) ([]CatalogueTool, int, error) {
	raw, degraded, err := p.buildCatalogue(ctx, info)
	if err != nil {
		return nil, degraded, err
	}
	out := make([]CatalogueTool, 0, len(raw))
	for _, t := range raw {
		desc, _ := t.Raw["description"].(string)
		var schema map[string]any
		if s, ok := t.Raw["inputSchema"].(map[string]any); ok {
			schema = s
		} else if s, ok := t.Raw["input_schema"].(map[string]any); ok {
			schema = s
		}
		if schema == nil {
			schema = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		out = append(out, CatalogueTool{
			DisplayName:    t.DisplayName,
			BackendService: t.BackendService,
			BackendTool:    t.BackendTool,
			Description:    desc,
			InputSchema:    schema,
			Raw:            t.Raw,
		})
	}
	return out, degraded, nil
}

// ToOpenAITools converts MCP catalogue tools into OpenAI chat.completions tools[].
func ToOpenAITools(tools []CatalogueTool) []json.RawMessage {
	out := make([]json.RawMessage, 0, len(tools))
	for _, t := range tools {
		desc := t.Description
		if desc == "" {
			desc = "MCP tool " + t.DisplayName
		} else if t.BackendService != "" && !strings.HasPrefix(desc, "[") {
			desc = fmt.Sprintf("[%s] %s", t.BackendService, desc)
		}
		schema := t.InputSchema
		if schema == nil {
			schema = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		payload := map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        t.DisplayName,
				"description": desc,
				"parameters":   schema,
			},
		}
		b, err := json.Marshal(payload)
		if err != nil {
			continue
		}
		out = append(out, b)
	}
	return out
}

// ToolNameSet returns a set of display names for MCP tools.
func ToolNameSet(tools []CatalogueTool) map[string]struct{} {
	out := make(map[string]struct{}, len(tools))
	for _, t := range tools {
		out[t.DisplayName] = struct{}{}
		out[t.BackendService+"."+t.BackendTool] = struct{}{}
		out[t.BackendTool] = struct{}{}
	}
	return out
}

// CallToolResult is the text content returned from an MCP tools/call.
type CallToolResult struct {
	Text           string
	IsError        bool
	BackendService string
	BackendTool    string
	DurationMs     int
}

// CallFleetTool executes tools/call against the fleet catalogue (server-side, lot 19).
func (p *Proxy) CallFleetTool(ctx context.Context, info *auth.ClientKeyInfo, name string, args map[string]any) (CallToolResult, error) {
	var empty CallToolResult
	if info == nil {
		return empty, fmt.Errorf("clé cliente requise")
	}
	tools, _, err := p.buildCatalogue(ctx, info)
	if err != nil {
		return empty, err
	}
	catalogue := map[string]catalogTool{}
	for _, t := range tools {
		catalogue[t.DisplayName] = t
		catalogue[t.BackendService+"."+t.BackendTool] = t
		catalogue[t.BackendTool] = t
	}
	selected, ok := catalogue[name]
	if !ok {
		return empty, fmt.Errorf("outil MCP inconnu ou non autorisé: %s", name)
	}
	svc, err := p.Store.GetMCPServiceByName(ctx, selected.BackendService)
	if err != nil {
		return empty, fmt.Errorf("service MCP introuvable: %s", selected.BackendService)
	}
	if until, open := breakerOpen(svc); open {
		msg := "circuit breaker MCP ouvert"
		if until != nil {
			msg += " jusqu’à " + until.UTC().Format(time.RFC3339)
		}
		p.recordToolCall(ctx, info, store.MCPToolCall{
			KeyID: info.ID, KeyLabel: info.Label,
			ToolName: selected.DisplayName, BackendService: selected.BackendService, BackendTool: selected.BackendTool,
			Result: "breaker_open", ArgsRedacted: redactArgsString(args),
			CorrelationID: trace.FromContext(ctx).RequestID,
		})
		return empty, fmt.Errorf("%s", msg)
	}
	if args == nil {
		args = map[string]any{}
	}
	env := rpcEnvelope{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "tools/call",
	}
	env.Params, _ = json.Marshal(toolCallParams{Name: selected.BackendTool, Arguments: args})
	body, _ := json.Marshal(env)

	client, err := p.httpClientFor(svc)
	if err != nil {
		return empty, err
	}
	upReq, err := http.NewRequestWithContext(ctx, http.MethodPost, upstreamURL(svc), bytes.NewReader(body))
	if err != nil {
		return empty, err
	}
	upReq.Header.Set("Content-Type", "application/json")
	upReq.Header.Set("Accept", "application/json, text/event-stream")
	upReq.Header.Set("MCP-Protocol-Version", ProtocolVersion)
	if svc.UpstreamToken != "" {
		upReq.Header.Set(svc.AuthHeaderName, authHeaderValue(svc))
	}
	trace.ApplyUpstreamFromContext(ctx, upReq.Header)

	started := time.Now()
	resp, err := client.Do(upReq)
	if err != nil {
		p.markServiceResult(ctx, svc, 0, err)
		p.recordToolCall(ctx, info, store.MCPToolCall{
			KeyID: info.ID, KeyLabel: info.Label,
			ToolName: selected.DisplayName, BackendService: selected.BackendService, BackendTool: selected.BackendTool,
			Result: "upstream_error", DurationMs: int(time.Since(started).Milliseconds()),
			ArgsRedacted: redactArgsString(args), CorrelationID: trace.FromContext(ctx).RequestID,
		})
		return empty, fmt.Errorf("service MCP injoignable: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	p.markServiceResult(ctx, svc, resp.StatusCode, nil)
	dur := int(time.Since(started).Milliseconds())

	result := CallToolResult{
		BackendService: selected.BackendService,
		BackendTool:    selected.BackendTool,
		DurationMs:     dur,
	}
	if resp.StatusCode >= 300 {
		result.IsError = true
		result.Text = fmt.Sprintf("MCP HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
		p.recordToolCall(ctx, info, store.MCPToolCall{
			KeyID: info.ID, KeyLabel: info.Label,
			ToolName: selected.DisplayName, BackendService: selected.BackendService, BackendTool: selected.BackendTool,
			Result: fmt.Sprintf("http_%d", resp.StatusCode), DurationMs: dur,
			ArgsRedacted: redactArgsString(args), CorrelationID: trace.FromContext(ctx).RequestID,
		})
		return result, fmt.Errorf("%s", result.Text)
	}

	text, isErr := extractToolCallText(raw)
	result.Text = text
	result.IsError = isErr
	status := "ok"
	if isErr {
		status = "tool_error"
	}
	p.recordToolCall(ctx, info, store.MCPToolCall{
		KeyID: info.ID, KeyLabel: info.Label,
		ToolName: selected.DisplayName, BackendService: selected.BackendService, BackendTool: selected.BackendTool,
		Result: status, DurationMs: dur,
		ArgsRedacted: redactArgsString(args), CorrelationID: trace.FromContext(ctx).RequestID,
	})
	return result, nil
}

func extractToolCallText(raw []byte) (string, bool) {
	// JSON-RPC result
	var rpc struct {
		Result struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		} `json:"result"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &rpc); err == nil {
		if rpc.Error != nil && rpc.Error.Message != "" {
			return rpc.Error.Message, true
		}
		var parts []string
		for _, c := range rpc.Result.Content {
			if c.Text != "" {
				parts = append(parts, c.Text)
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, "\n"), rpc.Result.IsError
		}
		if b, err := json.Marshal(rpc.Result); err == nil && string(b) != "{}" {
			return string(b), rpc.Result.IsError
		}
	}
	// SSE: take last data: JSON line
	lines := strings.Split(string(raw), "\n")
	var last string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "data:") {
			last = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		}
	}
	if last != "" {
		return extractToolCallText([]byte(last))
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return "{}", false
	}
	return trimmed, false
}

// HandleOpenAIToolsList serves GET /v1/mcp/tools — OpenAI tools[] from the fleet catalogue.
func (p *Proxy) HandleOpenAIToolsList(w http.ResponseWriter, r *http.Request) {
	info := auth.ClientKeyFromContext(r.Context())
	if info == nil {
		http.Error(w, `{"error":{"message":"unauthorized","type":"invalid_request_error"}}`, http.StatusUnauthorized)
		return
	}
	tools, degraded, err := p.FleetCatalogue(r.Context(), info)
	if err != nil {
		http.Error(w, `{"error":{"message":"mcp catalogue unavailable","type":"server_error"}}`, http.StatusBadGateway)
		return
	}
	openaiTools := ToOpenAITools(tools)
	parsed := make([]any, 0, len(openaiTools))
	for _, raw := range openaiTools {
		var obj any
		if err := json.Unmarshal(raw, &obj); err == nil {
			parsed = append(parsed, obj)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Uniflot-MCP-Tools", fmt.Sprintf("count=%d", len(parsed)))
	w.Header().Set("X-Uniflot-MCP-Degraded", fmt.Sprintf("%d", degraded))
	_ = json.NewEncoder(w).Encode(map[string]any{
		"object":   "list",
		"data":     parsed,
		"degraded": degraded,
	})
}
