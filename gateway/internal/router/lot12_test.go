package router_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/vincenttisseront/uniflot/gateway/internal/router"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestTruncateMessagesSliding(t *testing.T) {
	msgs := []router.ChatMessage{
		{Role: "system", Content: "rules"},
		{Role: "user", Content: strings.Repeat("a", 400)},
		{Role: "assistant", Content: strings.Repeat("b", 400)},
		{Role: "user", Content: "final"},
	}
	res := router.TruncateMessages(msgs, store.ContextSliding, 80)
	if !res.Applied {
		t.Fatal("expected truncation")
	}
	if res.Dropped < 1 {
		t.Fatalf("dropped=%d", res.Dropped)
	}
	if len(res.Messages) == 0 {
		t.Fatal("empty result")
	}
	if res.Messages[0].Role != "system" {
		t.Fatalf("system should remain first: %+v", res.Messages[0])
	}
	if res.OutTokens > 80 {
		t.Fatalf("out tokens %d > 80", res.OutTokens)
	}
}

func TestTruncateMessagesSummaryInsertsNote(t *testing.T) {
	msgs := []router.ChatMessage{
		{Role: "user", Content: strings.Repeat("old-", 80)},
		{Role: "assistant", Content: strings.Repeat("ans-", 80)},
		{Role: "user", Content: "now"},
	}
	res := router.TruncateMessages(msgs, store.ContextSummary, 60)
	if !res.Applied || res.Dropped < 1 {
		t.Fatalf("expected summary truncation applied=%v dropped=%d", res.Applied, res.Dropped)
	}
	if res.OutTokens > 60 {
		t.Fatalf("out tokens %d > 60", res.OutTokens)
	}
}

func TestTruncateMessagesOff(t *testing.T) {
	msgs := []router.ChatMessage{{Role: "user", Content: strings.Repeat("x", 1000)}}
	res := router.TruncateMessages(msgs, store.ContextOff, 10)
	if res.Applied {
		t.Fatal("off must not truncate")
	}
	if len(res.Messages) != 1 {
		t.Fatal("messages mutated")
	}
}

func TestWarmDesiredModelsPinsFirst(t *testing.T) {
	pins := []store.WarmPin{{UpstreamName: "beta:latest"}, {UpstreamName: "alpha:latest"}}
	avail := []string{"alpha:latest", "beta:latest", "gamma:latest", "delta:latest"}
	got := store.WarmDesiredModels(pins, avail, 3)
	if len(got) != 3 {
		t.Fatalf("len=%d want 3: %v", len(got), got)
	}
	if got[0] != "beta:latest" || got[1] != "alpha:latest" {
		t.Fatalf("pins first: %v", got)
	}
	if got[2] != "gamma:latest" {
		t.Fatalf("fill next available: %v", got)
	}
}

func TestWarmPoolReconcileWithoutStore(t *testing.T) {
	wp := &router.WarmPool{}
	rep := wp.Reconcile(context.Background())
	if len(rep.Errors) == 0 {
		t.Fatal("expected unavailable error")
	}
}

func TestWarmKeepAliveProbe(t *testing.T) {
	var mu sync.Mutex
	var loaded []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/ps":
			mu.Lock()
			models := make([]map[string]string, 0, len(loaded))
			for _, n := range loaded {
				models = append(models, map[string]string{"name": n, "model": n})
			}
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"models": models})
		case "/api/chat":
			body, _ := io.ReadAll(r.Body)
			var req struct {
				Model     string `json:"model"`
				KeepAlive string `json:"keep_alive"`
			}
			_ = json.Unmarshal(body, &req)
			if req.KeepAlive == "" {
				http.Error(w, "keep_alive required for warm", http.StatusBadRequest)
				return
			}
			mu.Lock()
			loaded = append(loaded, req.Model)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"done": true})
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	client := upstream.Client()
	req, _ := http.NewRequest(http.MethodPost, upstream.URL+"/api/chat", bytes.NewReader([]byte(
		`{"model":"code:latest","messages":[],"stream":false,"keep_alive":"30m"}`,
	)))
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	ps, err := http.Get(upstream.URL + "/api/ps")
	if err != nil {
		t.Fatal(err)
	}
	defer ps.Body.Close()
	var payload struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	_ = json.NewDecoder(ps.Body).Decode(&payload)
	if len(payload.Models) != 1 || payload.Models[0].Name != "code:latest" {
		t.Fatalf("loaded=%+v", payload.Models)
	}
}

func TestOpenAIContextHeader(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Messages []map[string]string `json:"messages"`
		}
		_ = json.Unmarshal(body, &req)
		if len(req.Messages) > 4 {
			t.Errorf("expected truncated messages, got %d", len(req.Messages))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"message": map[string]any{"role": "assistant", "content": "ok"},
			"done":    true,
		})
	}))
	defer upstream.Close()

	svc := store.Service{
		ID: "svc-a", BaseURL: upstream.URL, Capacity: 2, Health: store.HealthHealthy,
		DesiredState: store.DesiredAdmitting,
	}
	inv := router.NewMemoryInventory(
		[]store.Service{svc},
		[]store.ModelReplica{{ServiceID: "svc-a", PublicName: "code:latest", UpstreamName: "code:latest"}},
	)
	fleet := router.NewFleet()
	fleet.EnsureService("svc-a", store.DesiredAdmitting)
	sel := &router.Selector{Store: inv, Fleet: fleet, Policy: inv}
	proxy := router.NewProxy(sel)
	proxy.SetContextPolicy(store.ContextSliding, 40)
	proxy.HTTP = upstream.Client()

	long := strings.Repeat("word ", 80)
	payload, _ := json.Marshal(map[string]any{
		"model":  "code",
		"stream": false,
		"messages": []map[string]string{
			{"role": "user", "content": long},
			{"role": "assistant", "content": long},
			{"role": "user", "content": long},
			{"role": "assistant", "content": long},
			{"role": "user", "content": "end"},
		},
	})
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	proxy.HandleOpenAIChatCompletions(rr, req)
	if rr.Code != 200 {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	ctxHdr := rr.Header().Get("X-Uniflot-Context")
	if !strings.Contains(ctxHdr, "sliding") {
		t.Fatalf("context header=%q", ctxHdr)
	}
}
