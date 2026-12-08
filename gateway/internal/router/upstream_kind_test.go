package router

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestUpstreamKindHelpers(t *testing.T) {
	if !IsOpenAICompatKind("openai") || !IsOpenAICompatKind("vllm") || !IsOpenAICompatKind("llama-cpp") {
		t.Fatal("expected openai-compat kinds")
	}
	if IsOpenAICompatKind("ollama") || IsOpenAICompatKind("") {
		t.Fatal("ollama must not be openai-compat")
	}
	if UpstreamListPath("openai") != "/v1/models" || UpstreamChatPath("openai") != "/v1/chat/completions" {
		t.Fatal("openai paths")
	}
	if UpstreamListPath("ollama") != "/api/tags" || UpstreamEmbedPath("ollama") != "/api/embed" {
		t.Fatal("ollama paths")
	}
	if EngineForKind("vllm") != "openai" || EngineForKind("") != "ollama" {
		t.Fatal("engine tags")
	}
}

func TestProbeUpstreamOpenAI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"object": "list",
			"data":   []map[string]any{{"id": "Qwen2.5-7B", "object": "model"}},
		})
	}))
	defer srv.Close()

	svc := store.Service{ID: "svc-oa", Kind: "openai", BaseURL: srv.URL}
	res := ProbeUpstreamDetailed(context.Background(), srv.Client(), svc)
	if res.Health != store.HealthHealthy {
		t.Fatalf("health=%s detail=%s", res.Health, res.Detail)
	}
	if len(res.Models) != 1 || res.Models[0].UpstreamName != "Qwen2.5-7B" || res.Models[0].Engine != "openai" {
		t.Fatalf("models=%+v", res.Models)
	}
}

func TestOpenAIUpstreamChatPassthrough(t *testing.T) {
	var sawPath string
	var sawBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawPath = r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &sawBody)
		if r.URL.Path == "/v1/chat/completions" {
			stream, _ := sawBody["stream"].(bool)
			if stream {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = w.Write([]byte("data: {\"id\":\"x\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n"))
				_, _ = w.Write([]byte("data: [DONE]\n\n"))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":      "chatcmpl-up",
				"object":  "chat.completion",
				"created": time.Now().Unix(),
				"model":   sawBody["model"],
				"choices": []map[string]any{{
					"index": 0,
					"message": map[string]any{
						"role":    "assistant",
						"content": "bonjour depuis llama",
					},
					"finish_reason": "stop",
				}},
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	svc := store.Service{
		ID: "svc-llama", Name: "llama-cpp", Kind: "openai", BaseURL: srv.URL,
		Capacity: 2, Health: store.HealthHealthy, DesiredState: store.DesiredAdmitting,
		Weight: 1, Priority: 100,
	}
	inv := NewMemoryInventory(
		[]store.Service{svc},
		[]store.ModelReplica{{ServiceID: "svc-llama", PublicName: "qwen", UpstreamName: "Qwen2.5-7B", Engine: "openai"}},
	)
	fleet := NewFleet()
	fleet.EnsureService("svc-llama", store.DesiredAdmitting)
	sel := &Selector{Store: inv, Fleet: fleet, Policy: inv}
	proxy := NewProxy(sel)

	authMw := &auth.DemoAuth{ClientAPIKey: "k"}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/chat/completions", authMw.RequireClientKey(proxy.HandleOpenAIChatCompletions))

	body, _ := json.Marshal(map[string]any{
		"model":  "qwen",
		"stream": false,
		"messages": []map[string]string{
			{"role": "user", "content": "salut"},
		},
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(string(body)))
	req.Header.Set("Authorization", "Bearer k")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Uniflot-Role", "administrateur") // operator session keeps topology headers
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("chat: %d %s", rec.Code, rec.Body.String())
	}
	if sawPath != "/v1/chat/completions" {
		t.Fatalf("upstream path=%s", sawPath)
	}
	if sawBody["model"] != "Qwen2.5-7B" {
		t.Fatalf("upstream model=%v", sawBody["model"])
	}
	if !strings.Contains(rec.Body.String(), "bonjour depuis llama") {
		t.Fatalf("body=%s", rec.Body.String())
	}
	if rec.Header().Get("X-Uniflot-Upstream-Kind") != "openai" {
		t.Fatalf("kind header=%q", rec.Header().Get("X-Uniflot-Upstream-Kind"))
	}
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out["model"] != "qwen" {
		t.Fatalf("public model rewrite=%v", out["model"])
	}

	// Streaming passthrough
	bodyS, _ := json.Marshal(map[string]any{
		"model":  "qwen",
		"stream": true,
		"messages": []map[string]string{
			{"role": "user", "content": "hi"},
		},
	})
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(string(bodyS)))
	req2.Header.Set("Authorization", "Bearer k")
	req2.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec2, req2)
	if rec2.Code != 200 {
		t.Fatalf("sse: %d %s", rec2.Code, rec2.Body.String())
	}
	if !strings.Contains(rec2.Body.String(), "data:") || !strings.Contains(rec2.Body.String(), "[DONE]") {
		t.Fatalf("expected SSE passthrough, got %s", rec2.Body.String())
	}
}

func TestBuildOpenAIChatPayloadVision(t *testing.T) {
	payload := BuildOpenAIChatPayload("m", []ChatMessage{{
		Role: "user", Content: "describe", Images: []string{"abc123"},
	}}, false, nil, nil, nil)
	msgs, _ := payload["messages"].([]map[string]any)
	if len(msgs) != 1 {
		t.Fatalf("msgs=%v", payload["messages"])
	}
	content, ok := msgs[0]["content"].([]map[string]any)
	if !ok || len(content) < 2 {
		t.Fatalf("content=%T %#v", msgs[0]["content"], msgs[0]["content"])
	}
}
