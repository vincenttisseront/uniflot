package router

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

// OpenAI → Ollama relay matrix (lots 16 + 19). Keep docs/compatibility.md in sync.
//
// Relayed:
//   - messages[].role/content (string; multimodal array → text + images[])
//   - messages[].image_url / image parts → Ollama messages[].images (base64)
//   - messages[].tool_calls (OpenAI id/type/function.arguments string → Ollama function.arguments object)
//   - messages[].tool_call_id / name (tool role → Ollama tool message)
//   - tools[] (OpenAI function tools → Ollama tools; same shape)
//   - tool_choice ("auto"|"none"|function object) → Ollama tool_choice when present
//   - response_format.type=json_object → format:"json"
//   - response_format.type=json_schema → format:<schema object>
//   - stream, model (public name remapped to upstream)
//   - MCP fleet catalogue as OpenAI tools when X-Uniflot-MCP-Tools is set (lot 19)
//
// Not relayed / stripped:
//   - temperature, top_p, presence_penalty, frequency_penalty, n, logit_bias, user, seed, stop, max_tokens
//   - response_format.type=text (no Ollama format field)
//   - parallel_tool_calls, functions (legacy), function_call (legacy)

// OpenAIChatRequest is the subset of chat.completions we parse for relay.
type OpenAIChatRequest struct {
	Model          string            `json:"model"`
	Stream         bool              `json:"stream"`
	Messages       []OpenAIMessage   `json:"messages"`
	Tools          []json.RawMessage `json:"tools"`
	ToolChoice     json.RawMessage   `json:"tool_choice"`
	ResponseFormat json.RawMessage   `json:"response_format"`
}

// OpenAIMessage mirrors OpenAI chat message fields used by Uniflot.
type OpenAIMessage struct {
	Role       string          `json:"role"`
	Content    json.RawMessage `json:"content"`
	Name       string          `json:"name,omitempty"`
	ToolCallID string          `json:"tool_call_id,omitempty"`
	ToolCalls  json.RawMessage `json:"tool_calls,omitempty"`
}

// ParseOpenAIChatRequest unmarshals a chat.completions body.
func ParseOpenAIChatRequest(body []byte) (OpenAIChatRequest, error) {
	var req OpenAIChatRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return req, err
	}
	if strings.TrimSpace(req.Model) == "" {
		return req, fmt.Errorf("model required")
	}
	return req, nil
}

// ContentString normalizes message content to a plain string for truncation/routing.
func (m OpenAIMessage) ContentString() string {
	return stringifyContentRaw(m.Content)
}

func stringifyContentRaw(raw json.RawMessage) string {
	if len(bytesTrimSpace(raw)) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	return stringifyContent(raw)
}

func bytesTrimSpace(b []byte) []byte {
	return []byte(strings.TrimSpace(string(b)))
}

// ToChatMessages converts OpenAI messages for context truncation, preserving tool metadata in Extra.
// Multimodal image parts are resolved into Images (base64). On resolve error, err is returned.
func (req OpenAIChatRequest) ToChatMessages() ([]ChatMessage, bool, error) {
	out := make([]ChatMessage, 0, len(req.Messages))
	hasVision := false
	for _, m := range req.Messages {
		parsed, imgs, err := ExtractOpenAIImages(m.Content)
		if err != nil {
			return nil, imgs, err
		}
		cm := ChatMessage{Role: m.Role, Content: parsed.Text}
		if len(parsed.Images) > 0 {
			hasVision = true
			cm.Images = make([]string, 0, len(parsed.Images))
			for _, img := range parsed.Images {
				cm.Images = append(cm.Images, img.Base64)
			}
		} else if !imgs {
			// Non-multimodal / unknown content: keep string form.
			if cm.Content == "" {
				cm.Content = m.ContentString()
			}
		}
		extra := map[string]any{}
		if m.Name != "" {
			extra["name"] = m.Name
		}
		if m.ToolCallID != "" {
			extra["tool_call_id"] = m.ToolCallID
		}
		if len(m.ToolCalls) > 0 && string(m.ToolCalls) != "null" {
			var tc any
			if err := json.Unmarshal(m.ToolCalls, &tc); err == nil {
				extra["tool_calls"] = tc
			}
		}
		if len(extra) > 0 {
			cm.Extra = extra
		}
		out = append(out, cm)
	}
	return out, hasVision, nil
}

// MapResponseFormat converts OpenAI response_format into an Ollama `format` value.
// Returns (value, ok). ok=false means omit format (text / absent / unsupported).
func MapResponseFormat(raw json.RawMessage) (any, bool) {
	if len(bytesTrimSpace(raw)) == 0 || string(raw) == "null" {
		return nil, false
	}
	var rf struct {
		Type       string          `json:"type"`
		JSONSchema json.RawMessage `json:"json_schema"`
	}
	if err := json.Unmarshal(raw, &rf); err != nil {
		return nil, false
	}
	switch strings.ToLower(strings.TrimSpace(rf.Type)) {
	case "json_object":
		return "json", true
	case "json_schema":
		if len(bytesTrimSpace(rf.JSONSchema)) == 0 {
			return "json", true
		}
		var wrapper struct {
			Name   string          `json:"name"`
			Schema json.RawMessage `json:"schema"`
			Strict *bool           `json:"strict"`
		}
		if err := json.Unmarshal(rf.JSONSchema, &wrapper); err == nil && len(wrapper.Schema) > 0 {
			var schema any
			if err := json.Unmarshal(wrapper.Schema, &schema); err == nil {
				return schema, true
			}
		}
		var asObj any
		if err := json.Unmarshal(rf.JSONSchema, &asObj); err == nil {
			return asObj, true
		}
		return "json", true
	default:
		return nil, false
	}
}

// BuildOllamaChatPayload maps OpenAI chat fields onto Ollama /api/chat.
func BuildOllamaChatPayload(upstreamModel string, msgs []ChatMessage, stream bool, tools []json.RawMessage, toolChoice json.RawMessage, responseFormat json.RawMessage) map[string]any {
	ollamaMsgs := make([]map[string]any, 0, len(msgs))
	for _, m := range msgs {
		ollamaMsgs = append(ollamaMsgs, chatMessageToOllama(m))
	}
	payload := map[string]any{
		"model":    upstreamModel,
		"messages": ollamaMsgs,
		"stream":   stream,
	}
	if len(tools) > 0 {
		converted := make([]any, 0, len(tools))
		for _, t := range tools {
			var obj any
			if err := json.Unmarshal(t, &obj); err == nil {
				converted = append(converted, obj)
			}
		}
		if len(converted) > 0 {
			payload["tools"] = converted
		}
	}
	if len(bytesTrimSpace(toolChoice)) > 0 && string(toolChoice) != "null" {
		var tc any
		if err := json.Unmarshal(toolChoice, &tc); err == nil {
			payload["tool_choice"] = tc
		}
	}
	if format, ok := MapResponseFormat(responseFormat); ok {
		payload["format"] = format
	}
	return payload
}

func chatMessageToOllama(m ChatMessage) map[string]any {
	out := map[string]any{
		"role":    m.Role,
		"content": m.Content,
	}
	if len(m.Images) > 0 {
		out["images"] = append([]string(nil), m.Images...)
	}
	if m.Extra == nil {
		return out
	}
	if name, ok := m.Extra["name"].(string); ok && name != "" {
		out["name"] = name
	}
	if id, ok := m.Extra["tool_call_id"].(string); ok && id != "" {
		// Ollama accepts tool role with content; keep id for round-trip clarity when models echo it.
		out["tool_call_id"] = id
	}
	if tc, ok := m.Extra["tool_calls"]; ok {
		out["tool_calls"] = openAIToolCallsToOllama(tc)
	}
	return out
}

func openAIToolCallsToOllama(v any) []map[string]any {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var calls []struct {
		ID       string `json:"id"`
		Type     string `json:"type"`
		Function struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		} `json:"function"`
	}
	if err := json.Unmarshal(raw, &calls); err != nil {
		return nil
	}
	out := make([]map[string]any, 0, len(calls))
	for _, c := range calls {
		args := parseToolArguments(c.Function.Arguments)
		entry := map[string]any{
			"function": map[string]any{
				"name":      c.Function.Name,
				"arguments": args,
			},
		}
		if c.ID != "" {
			entry["id"] = c.ID
		}
		if c.Type != "" {
			entry["type"] = c.Type
		}
		out = append(out, entry)
	}
	return out
}

func parseToolArguments(raw json.RawMessage) any {
	if len(bytesTrimSpace(raw)) == 0 || string(raw) == "null" {
		return map[string]any{}
	}
	var asObj map[string]any
	if err := json.Unmarshal(raw, &asObj); err == nil {
		return asObj
	}
	var asStr string
	if err := json.Unmarshal(raw, &asStr); err == nil {
		var nested map[string]any
		if err := json.Unmarshal([]byte(asStr), &nested); err == nil {
			return nested
		}
		return map[string]any{"_raw": asStr}
	}
	var anyVal any
	_ = json.Unmarshal(raw, &anyVal)
	return anyVal
}

// OllamaToolCall is one tool invocation as returned by Ollama /api/chat.
type OllamaToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	} `json:"function"`
}

// OllamaMessage is the assistant message subset we map back to OpenAI.
type OllamaMessage struct {
	Role      string          `json:"role"`
	Content   string          `json:"content"`
	ToolCalls []OllamaToolCall `json:"tool_calls"`
}

// MapOllamaAssistantToOpenAI builds the OpenAI message object and finish_reason.
func MapOllamaAssistantToOpenAI(msg OllamaMessage, fallbackContent string) (message map[string]any, finishReason string) {
	content := msg.Content
	if content == "" {
		content = fallbackContent
	}
	message = map[string]any{
		"role":    "assistant",
		"content": content,
	}
	finishReason = "stop"
	if len(msg.ToolCalls) == 0 {
		return message, finishReason
	}
	calls := make([]map[string]any, 0, len(msg.ToolCalls))
	for i, tc := range msg.ToolCalls {
		id := tc.ID
		if id == "" {
			id = syntheticToolCallID(i)
		}
		typ := tc.Type
		if typ == "" {
			typ = "function"
		}
		argsStr := toolArgumentsToOpenAIString(tc.Function.Arguments)
		calls = append(calls, map[string]any{
			"id":   id,
			"type": typ,
			"function": map[string]any{
				"name":      tc.Function.Name,
				"arguments": argsStr,
			},
		})
	}
	message["tool_calls"] = calls
	// OpenAI sets content null when only tool_calls; keep empty string for simpler clients.
	if strings.TrimSpace(content) == "" {
		message["content"] = nil
	}
	return message, "tool_calls"
}

func toolArgumentsToOpenAIString(raw json.RawMessage) string {
	if len(bytesTrimSpace(raw)) == 0 || string(raw) == "null" {
		return "{}"
	}
	var asStr string
	if err := json.Unmarshal(raw, &asStr); err == nil {
		if strings.TrimSpace(asStr) == "" {
			return "{}"
		}
		// Already a JSON string payload.
		if json.Valid([]byte(asStr)) {
			return asStr
		}
		b, _ := json.Marshal(asStr)
		return string(b)
	}
	compact := json.RawMessage(raw)
	var anyVal any
	if err := json.Unmarshal(compact, &anyVal); err == nil {
		b, err := json.Marshal(anyVal)
		if err == nil {
			return string(b)
		}
	}
	return string(raw)
}

func syntheticToolCallID(i int) string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("call_%s_%d", hex.EncodeToString(b[:]), i)
}

// CompatFlags summarizes which extended OpenAI features were present on the request.
type CompatFlags struct {
	Tools          bool
	ToolChoice     bool
	ResponseFormat bool
	HasToolMsgs    bool
	Vision         bool
	MCPTools       bool
}

// DetectCompatFlags inspects a parsed OpenAI chat request.
func DetectCompatFlags(req OpenAIChatRequest) CompatFlags {
	f := CompatFlags{
		Tools:          len(req.Tools) > 0,
		ToolChoice:     len(bytesTrimSpace(req.ToolChoice)) > 0 && string(req.ToolChoice) != "null",
		ResponseFormat: false,
	}
	if _, ok := MapResponseFormat(req.ResponseFormat); ok {
		f.ResponseFormat = true
	}
	for _, m := range req.Messages {
		if strings.EqualFold(m.Role, "tool") || (len(m.ToolCalls) > 0 && string(m.ToolCalls) != "null") {
			f.HasToolMsgs = true
		}
		if _, has, _ := ExtractOpenAIImages(m.Content); has {
			f.Vision = true
		}
	}
	return f
}

func compatHeaderValue(f CompatFlags) string {
	parts := make([]string, 0, 6)
	if f.Tools || f.HasToolMsgs {
		parts = append(parts, "tools")
	}
	if f.ResponseFormat {
		parts = append(parts, "json")
	}
	if f.ToolChoice {
		parts = append(parts, "tool_choice")
	}
	if f.Vision {
		parts = append(parts, "vision")
	}
	if f.MCPTools {
		parts = append(parts, "mcp_tools")
	}
	if len(parts) == 0 {
		return "basic"
	}
	return strings.Join(parts, ",")
}
