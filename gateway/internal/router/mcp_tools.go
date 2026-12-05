package router

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
	"github.com/vincenttisseront/uniflot/gateway/internal/mcp"
)

const mcpToolMaxRounds = 3

// MCPToolsBridge exposes fleet MCP tools to the OpenAI chat path (lot 19).
type MCPToolsBridge interface {
	FleetCatalogue(ctx context.Context, info *auth.ClientKeyInfo) ([]mcp.CatalogueTool, int, error)
	CallFleetTool(ctx context.Context, info *auth.ClientKeyInfo, name string, args map[string]any) (mcp.CallToolResult, error)
}

// WantMCPTools reports whether the client asked to inject fleet MCP tools.
func WantMCPTools(r *http.Request) bool {
	if r == nil {
		return false
	}
	v := strings.TrimSpace(strings.ToLower(r.Header.Get("X-Uniflot-MCP-Tools")))
	switch v {
	case "1", "true", "yes", "on", "inject", "auto":
		return true
	default:
		return false
	}
}

func mergeOpenAITools(clientTools []json.RawMessage, mcpTools []json.RawMessage) []json.RawMessage {
	if len(mcpTools) == 0 {
		return clientTools
	}
	seen := map[string]struct{}{}
	out := make([]json.RawMessage, 0, len(clientTools)+len(mcpTools))
	for _, t := range clientTools {
		name := toolNameFromOpenAITool(t)
		if name != "" {
			seen[name] = struct{}{}
		}
		out = append(out, t)
	}
	for _, t := range mcpTools {
		name := toolNameFromOpenAITool(t)
		if name != "" {
			if _, ok := seen[name]; ok {
				continue
			}
			seen[name] = struct{}{}
		}
		out = append(out, t)
	}
	return out
}

func toolNameFromOpenAITool(raw json.RawMessage) string {
	var t struct {
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(raw, &t); err != nil {
		return ""
	}
	if t.Function.Name != "" {
		return t.Function.Name
	}
	return t.Name
}

func allToolCallsAreMCP(calls []OllamaToolCall, mcpNames map[string]struct{}) bool {
	if len(calls) == 0 || len(mcpNames) == 0 {
		return false
	}
	for _, c := range calls {
		if _, ok := mcpNames[c.Function.Name]; !ok {
			return false
		}
	}
	return true
}

func appendMCPToolResults(msgs []ChatMessage, calls []OllamaToolCall, results []mcp.CallToolResult) []ChatMessage {
	out := append([]ChatMessage(nil), msgs...)
	// Assistant turn with tool_calls
	assistant := ChatMessage{Role: "assistant", Content: ""}
	oaCalls := make([]map[string]any, 0, len(calls))
	for i, c := range calls {
		id := c.ID
		if id == "" {
			id = syntheticToolCallID(i)
		}
		oaCalls = append(oaCalls, map[string]any{
			"id":   id,
			"type": "function",
			"function": map[string]any{
				"name":      c.Function.Name,
				"arguments": toolArgumentsToOpenAIString(c.Function.Arguments),
			},
		})
	}
	assistant.Extra = map[string]any{"tool_calls": oaCalls}
	out = append(out, assistant)
	for i, c := range calls {
		id := c.ID
		if id == "" {
			id = syntheticToolCallID(i)
		}
		content := "{}"
		if i < len(results) {
			content = results[i].Text
			if content == "" {
				content = "{}"
			}
		}
		out = append(out, ChatMessage{
			Role:    "tool",
			Content: content,
			Extra: map[string]any{
				"tool_call_id": id,
				"name":         c.Function.Name,
			},
		})
	}
	return out
}

func parseToolCallArgsMap(raw json.RawMessage) map[string]any {
	v := parseToolArguments(raw)
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return map[string]any{}
}
