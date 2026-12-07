package router_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
	"github.com/vincenttisseront/uniflot/gateway/internal/router"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestClientOpacityStripsServiceHeader(t *testing.T) {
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
	mux.HandleFunc("/v1/chat/completions", authMw.RequireClientKey(proxy.HandleOpenAIChatCompletions))

	body, _ := json.Marshal(map[string]any{
		"model": "code", "stream": false,
		"messages": []map[string]string{{"role": "user", "content": "hi"}},
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer k")
	req.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("status=%d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Uniflot-Service") != "" {
		t.Fatalf("service header leaked to client")
	}
	if rec.Header().Get("X-Uniflot-Request") == "" {
		t.Fatalf("expected request id for clients")
	}
}
