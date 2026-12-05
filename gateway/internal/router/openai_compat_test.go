package router_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
	"github.com/vincenttisseront/uniflot/gateway/internal/router"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestMapResponseFormat(t *testing.T) {
	v, ok := router.MapResponseFormat(json.RawMessage(`{"type":"json_object"}`))
	if !ok || v != "json" {
		t.Fatalf("json_object: %#v %v", v, ok)
	}
	schema := json.RawMessage(`{"type":"json_schema","json_schema":{"name":"out","schema":{"type":"object","properties":{"a":{"type":"string"}}}}}`)
	v, ok = router.MapResponseFormat(schema)
	if !ok {
		t.Fatal("expected schema format")
	}
	m, ok := v.(map[string]any)
	if !ok || m["type"] != "object" {
		t.Fatalf("schema payload %#v", v)
	}
	_, ok = router.MapResponseFormat(json.RawMessage(`{"type":"text"}`))
	if ok {
		t.Fatal("text must omit format")
	}
}

func TestBuildOllamaChatPayloadToolsAndFormat(t *testing.T) {
	tools := []json.RawMessage{json.RawMessage(`{"type":"function","function":{"name":"lookup","parameters":{"type":"object"}}}`)}
	msgs := []router.ChatMessage{
		{Role: "user", Content: "find x"},
		{
			Role:    "assistant",
			Content: "",
			Extra: map[string]any{
				"tool_calls": []map[string]any{{
					"id":   "call_1",
					"type": "function",
					"function": map[string]any{
						"name":      "lookup",
						"arguments": `{"q":"x"}`,
					},
				}},
			},
		},
		{Role: "tool", Content: `{"ok":true}`, Extra: map[string]any{"tool_call_id": "call_1", "name": "lookup"}},
	}
	payload := router.BuildOllamaChatPayload(
		"code:latest",
		msgs,
		false,
		tools,
		json.RawMessage(`"auto"`),
		json.RawMessage(`{"type":"json_object"}`),
	)
	if payload["format"] != "json" {
		t.Fatalf("format %#v", payload["format"])
	}
	if payload["tool_choice"] != "auto" {
		t.Fatalf("tool_choice %#v", payload["tool_choice"])
	}
	rawMsgs, _ := json.Marshal(payload["messages"])
	if !strings.Contains(string(rawMsgs), `"tool_calls"`) {
		t.Fatalf("expected tool_calls in messages: %s", rawMsgs)
	}
	if !strings.Contains(string(rawMsgs), `"tool_call_id":"call_1"`) {
		t.Fatalf("expected tool_call_id: %s", rawMsgs)
	}
	// Ollama arguments must be an object, not a JSON string.
	var parsed []map[string]any
	_ = json.Unmarshal(rawMsgs, &parsed)
	tc := parsed[1]["tool_calls"].([]any)[0].(map[string]any)
	fn := tc["function"].(map[string]any)
	args, ok := fn["arguments"].(map[string]any)
	if !ok || args["q"] != "x" {
		t.Fatalf("arguments %#v", fn["arguments"])
	}
}

func TestMapOllamaAssistantToOpenAIToolCalls(t *testing.T) {
	tc := router.OllamaToolCall{}
	tc.Function.Name = "lookup"
	tc.Function.Arguments = json.RawMessage(`{"city":"Paris"}`)
	msg := router.OllamaMessage{
		Role:      "assistant",
		Content:   "",
		ToolCalls: []router.OllamaToolCall{tc},
	}

	out, finish := router.MapOllamaAssistantToOpenAI(msg, "")
	if finish != "tool_calls" {
		t.Fatalf("finish %q", finish)
	}
	calls, ok := out["tool_calls"].([]map[string]any)
	if !ok || len(calls) != 1 {
		t.Fatalf("tool_calls %#v", out["tool_calls"])
	}
	fn := calls[0]["function"].(map[string]any)
	if fn["arguments"] != `{"city":"Paris"}` {
		t.Fatalf("arguments %#v", fn["arguments"])
	}
	if calls[0]["id"] == "" || calls[0]["type"] != "function" {
		t.Fatalf("id/type %#v", calls[0])
	}
}

func TestOpenAIChatToolsAndJSONFormat(t *testing.T) {
	fakeBin := buildFakeOllama(t)
	aURL, _ := startFake(t, fakeBin, "A", "token-a", "code:latest", "5")

	svc := store.Service{
		ID: "svc-a", Name: "ollama", BaseURL: aURL,
		AuthHeaderName: "Authorization", AuthHeaderType: "Bearer",
		UpstreamToken: "token-a", Capacity: 4, Health: store.HealthHealthy,
		DesiredState: store.DesiredAdmitting, Weight: 1, Priority: 100,
	}
	inv := router.NewMemoryInventory(
		[]store.Service{svc},
		[]store.ModelReplica{{ServiceID: "svc-a", PublicName: "code:latest", UpstreamName: "code:latest", Digest: "sha256:x"}},
	)
	fleet := router.NewFleet()
	fleet.EnsureService("svc-a", store.DesiredAdmitting)
	sel := &router.Selector{Store: inv, Fleet: fleet, Policy: inv}
	proxy := router.NewProxy(sel)

	authMw := &auth.DemoAuth{ClientAPIKey: "k"}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/chat/completions", authMw.RequireClientKey(proxy.HandleOpenAIChatCompletions))

	body, _ := json.Marshal(map[string]any{
		"model":  "code",
		"stream": false,
		"messages": []map[string]string{
			{"role": "user", "content": "lookup weather"},
		},
		"tools": []map[string]any{{
			"type": "function",
			"function": map[string]any{
				"name":       "get_weather",
				"description": "weather",
				"parameters": map[string]any{"type": "object"},
			},
		}},
		"tool_choice": "auto",
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer k")
	req.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("tools chat: %d %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("X-Uniflot-OpenAI-Compat"); !strings.Contains(got, "tools") {
		t.Fatalf("compat header %q", got)
	}
	var out struct {
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				ToolCalls []struct {
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Choices) != 1 || out.Choices[0].FinishReason != "tool_calls" {
		t.Fatalf("unexpected %#v", out)
	}
	if len(out.Choices[0].Message.ToolCalls) != 1 || out.Choices[0].Message.ToolCalls[0].Function.Name != "get_weather" {
		t.Fatalf("tool_calls %#v", out.Choices[0].Message.ToolCalls)
	}
	if !json.Valid([]byte(out.Choices[0].Message.ToolCalls[0].Function.Arguments)) {
		t.Fatalf("arguments not JSON string: %q", out.Choices[0].Message.ToolCalls[0].Function.Arguments)
	}

	bodyJSON, _ := json.Marshal(map[string]any{
		"model":  "code",
		"stream": false,
		"messages": []map[string]string{
			{"role": "user", "content": "return json"},
		},
		"response_format": map[string]string{"type": "json_object"},
	})
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(bodyJSON))
	req2.Header.Set("Authorization", "Bearer k")
	req2.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec2, req2)
	if rec2.Code != 200 {
		t.Fatalf("json chat: %d %s", rec2.Code, rec2.Body.String())
	}
	if got := rec2.Header().Get("X-Uniflot-OpenAI-Compat"); !strings.Contains(got, "json") {
		t.Fatalf("compat header %q", got)
	}
	var out2 struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	_ = json.Unmarshal(rec2.Body.Bytes(), &out2)
	if len(out2.Choices) != 1 || !json.Valid([]byte(out2.Choices[0].Message.Content)) {
		t.Fatalf("expected JSON content, got %#v", out2)
	}
}
