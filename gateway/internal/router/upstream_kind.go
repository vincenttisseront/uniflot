package router

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

// IsOpenAICompatKind reports whether the service speaks OpenAI-compatible HTTP
// (llama.cpp server, vLLM, TGI, …) rather than native Ollama.
func IsOpenAICompatKind(kind string) bool {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "openai", "vllm", "llama-cpp", "llamacpp", "tgi", "text-generation-inference":
		return true
	default:
		return false
	}
}

// EngineForKind returns the catalogue engine tag for a service kind.
func EngineForKind(kind string) string {
	if IsOpenAICompatKind(kind) {
		return "openai"
	}
	if strings.EqualFold(strings.TrimSpace(kind), "mcp") {
		return "mcp"
	}
	return "ollama"
}

// UpstreamListPath is the inventory/health endpoint for a service kind.
func UpstreamListPath(kind string) string {
	if IsOpenAICompatKind(kind) {
		return "/v1/models"
	}
	return "/api/tags"
}

// UpstreamChatPath is the chat completion endpoint for a service kind.
func UpstreamChatPath(kind string) string {
	if IsOpenAICompatKind(kind) {
		return "/v1/chat/completions"
	}
	return "/api/chat"
}

// UpstreamEmbedPath is the embeddings endpoint for a service kind.
func UpstreamEmbedPath(kind string) string {
	if IsOpenAICompatKind(kind) {
		return "/v1/embeddings"
	}
	return "/api/embed"
}

// BuildOpenAIChatPayload rebuilds an OpenAI chat.completions body from truncated messages.
func BuildOpenAIChatPayload(
	upstreamModel string,
	msgs []ChatMessage,
	stream bool,
	tools []json.RawMessage,
	toolChoice json.RawMessage,
	responseFormat json.RawMessage,
) map[string]any {
	oaMsgs := make([]map[string]any, 0, len(msgs))
	for _, m := range msgs {
		oaMsgs = append(oaMsgs, chatMessageToOpenAI(m))
	}
	payload := map[string]any{
		"model":    upstreamModel,
		"messages": oaMsgs,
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
	if len(bytesTrimSpace(responseFormat)) > 0 && string(responseFormat) != "null" {
		var rf any
		if err := json.Unmarshal(responseFormat, &rf); err == nil {
			payload["response_format"] = rf
		}
	}
	return payload
}

func chatMessageToOpenAI(m ChatMessage) map[string]any {
	out := map[string]any{"role": m.Role}
	if len(m.Images) > 0 {
		parts := make([]map[string]any, 0, 1+len(m.Images))
		if strings.TrimSpace(m.Content) != "" {
			parts = append(parts, map[string]any{"type": "text", "text": m.Content})
		}
		for _, img := range m.Images {
			url := img
			if !strings.HasPrefix(url, "data:") {
				url = "data:image/jpeg;base64," + img
			}
			parts = append(parts, map[string]any{
				"type": "image_url",
				"image_url": map[string]any{
					"url": url,
				},
			})
		}
		out["content"] = parts
	} else {
		out["content"] = m.Content
	}
	if m.Extra == nil {
		return out
	}
	if name, ok := m.Extra["name"].(string); ok && name != "" {
		out["name"] = name
	}
	if id, ok := m.Extra["tool_call_id"].(string); ok && id != "" {
		out["tool_call_id"] = id
	}
	if tc, ok := m.Extra["tool_calls"]; ok {
		out["tool_calls"] = tc
	}
	return out
}

// parseOpenAIModelsListBody turns a GET /v1/models JSON body into replicas.
func parseOpenAIModelsListBody(body []byte, svcID, engine string, now time.Time) ([]store.ModelReplica, error) {
	var parsed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	out := make([]store.ModelReplica, 0, len(parsed.Data))
	for _, m := range parsed.Data {
		name := strings.TrimSpace(m.ID)
		if name == "" {
			continue
		}
		out = append(out, store.ModelReplica{
			ServiceID:    svcID,
			PublicName:   name,
			UpstreamName: name,
			Engine:       engine,
			LastSeenAt:   now,
		})
	}
	return out, nil
}

// parseOpenAIAssistant extracts assistant content/tool_calls from a chat.completion body.
func parseOpenAIAssistant(raw []byte) OllamaMessage {
	var resp struct {
		Choices []struct {
			Message struct {
				Role      string `json:"role"`
				Content   any    `json:"content"`
				ToolCalls []struct {
					ID       string `json:"id"`
					Type     string `json:"type"`
					Function struct {
						Name      string          `json:"name"`
						Arguments json.RawMessage `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil || len(resp.Choices) == 0 {
		return OllamaMessage{}
	}
	m := resp.Choices[0].Message
	msg := OllamaMessage{Role: m.Role}
	switch c := m.Content.(type) {
	case string:
		msg.Content = c
	case nil:
		msg.Content = ""
	default:
		b, _ := json.Marshal(c)
		msg.Content = string(b)
	}
	for _, tc := range m.ToolCalls {
		entry := OllamaToolCall{ID: tc.ID, Type: tc.Type}
		entry.Function.Name = tc.Function.Name
		entry.Function.Arguments = tc.Function.Arguments
		msg.ToolCalls = append(msg.ToolCalls, entry)
	}
	return msg
}

// rewriteOpenAIResponseModel sets choices payload model id to the public name.
func rewriteOpenAIResponseModel(raw []byte, publicModel string) []byte {
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return raw
	}
	obj["model"] = publicModel
	out, err := json.Marshal(obj)
	if err != nil {
		return raw
	}
	return out
}
