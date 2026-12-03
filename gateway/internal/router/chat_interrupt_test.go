package router_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
	"github.com/vincenttisseront/uniflot/gateway/internal/router"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestChatStreamingInterruptReleasesSeat(t *testing.T) {
	fakeBin := buildFakeOllama(t)
	aURL, _ := startFake(t, fakeBin, "A", "token-a", "code:latest", "80")

	svc := store.Service{
		ID: "svc-a", Name: "ollama", BaseURL: aURL,
		AuthHeaderName: "Authorization", AuthHeaderType: "Bearer",
		UpstreamToken: "token-a", Capacity: 2, Health: store.HealthHealthy,
		DesiredState: store.DesiredAdmitting, Weight: 1, Priority: 100,
	}
	inv := router.NewMemoryInventory(
		[]store.Service{svc},
		[]store.ModelReplica{{ServiceID: "svc-a", PublicName: "code:latest", UpstreamName: "code:latest"}},
	)
	fleet := router.NewFleet()
	fleet.EnsureService("svc-a", store.DesiredAdmitting)
	sel := &router.Selector{Store: inv, Fleet: fleet, Policy: inv}
	proxy := router.NewProxy(sel)
	authMw := &auth.DemoAuth{ClientAPIKey: "k"}
	authMw.SetKeys([]store.ClientKey{{KeyValue: "k", Scope: store.ScopeFleet}})

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/chat/completions", authMw.RequireClientKey(proxy.HandleOpenAIChatCompletions))

	ctx, cancel := context.WithCancel(context.Background())
	body, _ := json.Marshal(map[string]any{
		"model":  "code",
		"stream": true,
		"messages": []map[string]string{
			{"role": "user", "content": "bonjour"},
		},
	})
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body)).WithContext(ctx)
	req.Header.Set("Authorization", "Bearer k")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	done := make(chan struct{})
	go func() {
		defer close(done)
		mux.ServeHTTP(rec, req)
	}()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if fleet.ActiveCount("svc-a") == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if fleet.ActiveCount("svc-a") != 1 {
		cancel()
		<-done
		t.Fatal("expected active seat during stream")
	}

	// Interrupt (client abort) — same mechanism as the web « Interrompre » button.
	cancel()
	<-done

	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if fleet.ActiveCount("svc-a") == 0 {
			// Partial SSE fragments may have been written before interrupt.
			if rec.Body.Len() > 0 && !strings.Contains(rec.Body.String(), "data:") {
				t.Logf("body without SSE prefix (ok on early cancel): %q", rec.Body.String()[:min(80, rec.Body.Len())])
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("seat not released after interrupt, active=%d", fleet.ActiveCount("svc-a"))
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
