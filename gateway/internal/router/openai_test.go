package router_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
	"github.com/vincenttisseront/uniflot/gateway/internal/router"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestOpenAIModelsAndChatCompletions(t *testing.T) {
	fakeBin := buildFakeOllama(t)
	aURL, _ := startFake(t, fakeBin, "A", "token-a", "code:latest", "20")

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
	mux.HandleFunc("/v1/models", authMw.RequireClientKey(proxy.HandleOpenAIModels))
	mux.HandleFunc("/v1/chat/completions", authMw.RequireClientKey(proxy.HandleOpenAIChatCompletions))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	req.Header.Set("Authorization", "Bearer k")
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("models: %d %s", rec.Code, rec.Body.String())
	}
	var list struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list.Data) != 1 || list.Data[0].ID != "code:latest" {
		t.Fatalf("unexpected models %#v", list.Data)
	}

	// Non-streaming chat
	body, _ := json.Marshal(map[string]any{
		"model":  "code",
		"stream": false,
		"messages": []map[string]string{
			{"role": "user", "content": "bonjour"},
		},
	})
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
	req2.Header.Set("Authorization", "Bearer k")
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("X-Uniflot-Role", "administrateur")
	mux.ServeHTTP(rec2, req2)
	if rec2.Code != 200 {
		t.Fatalf("chat: %d %s", rec2.Code, rec2.Body.String())
	}
	if !strings.Contains(rec2.Body.String(), "choices") {
		t.Fatalf("expected choices in response: %s", rec2.Body.String())
	}
	if rec2.Header().Get("X-Uniflot-Service") != "svc-a" {
		t.Fatalf("expected routed to svc-a")
	}

	// Streaming SSE
	bodyS, _ := json.Marshal(map[string]any{
		"model":  "code",
		"stream": true,
		"messages": []map[string]string{
			{"role": "user", "content": "hi"},
		},
	})
	rec3 := httptest.NewRecorder()
	req3 := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(bodyS))
	req3.Header.Set("Authorization", "Bearer k")
	req3.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec3, req3)
	if rec3.Code != 200 {
		t.Fatalf("sse: %d %s", rec3.Code, rec3.Body.String())
	}
	out, _ := io.ReadAll(rec3.Body)
	if !strings.Contains(string(out), "data:") || !strings.Contains(string(out), "[DONE]") {
		t.Fatalf("expected SSE stream, got %s", out)
	}
}

func TestProbeAuthRefusedVsNetwork(t *testing.T) {
	fakeBin := buildFakeOllama(t)
	aURL, _ := startFake(t, fakeBin, "A", "token-a", "code:latest", "20")

	svc := store.Service{
		ID: "svc-a", BaseURL: aURL,
		AuthHeaderName: "Authorization", AuthHeaderType: "Bearer",
		UpstreamToken: "wrong-token",
	}
	res := router.ProbeUpstreamDetailed(context.Background(), http.DefaultClient, svc)
	if res.Health != store.HealthAuthRefused {
		t.Fatalf("expected auth_refused, got %s (%s)", res.Health, res.Detail)
	}
	if res.NetworkFail {
		t.Fatal("auth refusal must not be classified as network failure")
	}

	svcDown := store.Service{
		ID: "svc-down", BaseURL: "http://127.0.0.1:1",
		AuthHeaderName: "Authorization", AuthHeaderType: "Bearer",
		UpstreamToken: "x",
	}
	res2 := router.ProbeUpstreamDetailed(context.Background(), &http.Client{}, svcDown)
	if res2.Health != store.HealthUnhealthy || !res2.NetworkFail {
		t.Fatalf("expected network unhealthy, got health=%s net=%v detail=%s", res2.Health, res2.NetworkFail, res2.Detail)
	}
}
