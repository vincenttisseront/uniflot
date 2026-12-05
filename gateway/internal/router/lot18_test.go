package router_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
	"github.com/vincenttisseront/uniflot/gateway/internal/router"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
	"github.com/vincenttisseront/uniflot/gateway/internal/trace"
)

func TestInferencePropagatesRequestIDAndTraceparent(t *testing.T) {
	var sawReqID, sawTP string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawReqID = r.Header.Get("X-Request-Id")
		sawTP = r.Header.Get("traceparent")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"code","message":{"role":"assistant","content":"ok"},"done":true}`))
	}))
	defer up.Close()

	svc := store.Service{
		ID: "svc-a", Name: "ollama", BaseURL: up.URL,
		Capacity: 4, Health: store.HealthHealthy,
		DesiredState: store.DesiredAdmitting, Weight: 1, Priority: 100,
	}
	inv := router.NewMemoryInventory(
		[]store.Service{svc},
		[]store.ModelReplica{{ServiceID: "svc-a", PublicName: "code", UpstreamName: "code"}},
	)
	fleet := router.NewFleet()
	fleet.EnsureService("svc-a", store.DesiredAdmitting)
	sel := &router.Selector{Store: inv, Fleet: fleet, Policy: inv}
	proxy := router.NewProxy(sel)

	authMw := &auth.DemoAuth{ClientAPIKey: "k"}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/chat", authMw.RequireClientKey(proxy.HandleChat))
	handler := trace.Middleware(mux)

	body, _ := json.Marshal(map[string]any{
		"model": "code", "stream": false,
		"messages": []map[string]string{{"role": "user", "content": "hi"}},
	})
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/chat", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer k")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Request-Id", "client-req-42")
	req.Header.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	handler.ServeHTTP(rr, req)

	if rr.Code != 200 {
		t.Fatalf("status %d body %s", rr.Code, rr.Body.String())
	}
	if rr.Header().Get("X-Request-Id") != "client-req-42" {
		t.Fatalf("echo X-Request-Id %q", rr.Header().Get("X-Request-Id"))
	}
	if rr.Header().Get("X-Uniflot-Request") == "" {
		t.Fatal("expected X-Uniflot-Request seat id")
	}
	if sawReqID != "client-req-42" {
		t.Fatalf("upstream X-Request-Id %q", sawReqID)
	}
	if sawTP != "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01" {
		t.Fatalf("upstream traceparent %q", sawTP)
	}
}

func TestOpenAIPropagatesTraceHeaders(t *testing.T) {
	var sawReqID string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawReqID = r.Header.Get("X-Request-Id")
		_ = r.Body.Close()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"model":"code","message":{"role":"assistant","content":"hi"},"done":true}`)
	}))
	defer up.Close()

	svc := store.Service{
		ID: "svc-a", BaseURL: up.URL, Capacity: 2, Health: store.HealthHealthy,
		DesiredState: store.DesiredAdmitting, Weight: 1, Priority: 100,
	}
	inv := router.NewMemoryInventory(
		[]store.Service{svc},
		[]store.ModelReplica{{ServiceID: "svc-a", PublicName: "code", UpstreamName: "code"}},
	)
	fleet := router.NewFleet()
	fleet.EnsureService("svc-a", store.DesiredAdmitting)
	proxy := router.NewProxy(&router.Selector{Store: inv, Fleet: fleet, Policy: inv})

	authMw := &auth.DemoAuth{ClientAPIKey: "k"}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/chat/completions", authMw.RequireClientKey(proxy.HandleOpenAIChatCompletions))
	handler := trace.Middleware(mux)

	body, _ := json.Marshal(map[string]any{
		"model": "code", "stream": false,
		"messages": []map[string]string{{"role": "user", "content": "x"}},
	})
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer k")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Request-Id", "oa-99")
	handler.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("status %d %s", rr.Code, rr.Body.String())
	}
	if sawReqID != "oa-99" {
		t.Fatalf("upstream id %q", sawReqID)
	}
}
