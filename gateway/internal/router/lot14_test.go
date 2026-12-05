package router_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
	"github.com/vincenttisseront/uniflot/gateway/internal/router"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestPromptCacheKeyStable(t *testing.T) {
	a := router.PromptCacheKey("code", []byte(`{"model":"code","messages":[{"role":"user","content":"hi"}],"stream":false}`))
	b := router.PromptCacheKey("code", []byte(`{"stream":true,"model":"code","messages":[{"role":"user","content":"hi"}]}`))
	if a == "" || a != b {
		t.Fatalf("expected stable key across stream flag, got %q vs %q", a, b)
	}
	c := router.PromptCacheKey("other", []byte(`{"model":"other","messages":[{"role":"user","content":"hi"}]}`))
	if a == c {
		t.Fatal("model must affect cache key")
	}
}

func TestResponseCacheHitMiss(t *testing.T) {
	fakeBin := buildFakeOllama(t)
	aURL, _ := startFake(t, fakeBin, "A", "token-a", "code:latest", "1")

	svc := store.Service{
		ID: "svc-a", BaseURL: aURL,
		AuthHeaderName: "Authorization", AuthHeaderType: "Bearer",
		UpstreamToken: "token-a", Capacity: 4, Health: store.HealthHealthy,
		DesiredState: store.DesiredAdmitting, Weight: 1, Priority: 100,
	}
	inv := router.NewMemoryInventory(
		[]store.Service{svc},
		[]store.ModelReplica{{ServiceID: "svc-a", PublicName: "code:latest", UpstreamName: "code:latest"}},
	)
	fleet := router.NewFleet()
	fleet.EnsureService("svc-a", store.DesiredAdmitting)
	proxy := router.NewProxy(&router.Selector{Store: inv, Fleet: fleet, Policy: inv})
	proxy.SetCachePolicy(router.CachePolicy{Enabled: true, TTLSeconds: 60, MaxEntries: 32})

	authMw := &auth.DemoAuth{ClientAPIKey: "k"}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/chat/completions", authMw.RequireClientKey(proxy.HandleOpenAIChatCompletions))

	body, _ := json.Marshal(map[string]any{
		"model":  "code",
		"stream": false,
		"messages": []map[string]string{
			{"role": "user", "content": "cache-me-please"},
		},
	})

	rec1 := httptest.NewRecorder()
	req1 := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
	req1.Header.Set("Authorization", "Bearer k")
	req1.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec1, req1)
	if rec1.Code != 200 {
		t.Fatalf("miss: %d %s", rec1.Code, rec1.Body.String())
	}
	if got := rec1.Header().Get("X-Uniflot-Cache"); got != router.CacheMiss {
		t.Fatalf("cache header miss want miss got %q", got)
	}
	payload := rec1.Body.String()

	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
	req2.Header.Set("Authorization", "Bearer k")
	req2.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec2, req2)
	if rec2.Code != 200 {
		t.Fatalf("hit: %d %s", rec2.Code, rec2.Body.String())
	}
	if got := rec2.Header().Get("X-Uniflot-Cache"); got != router.CacheHit {
		t.Fatalf("cache header hit want hit got %q", got)
	}
	if rec2.Body.String() != payload {
		t.Fatalf("cached body mismatch")
	}
	if fleet.ActiveCount("svc-a") != 0 {
		t.Fatalf("cache hit must not hold seats")
	}
}

func TestVIPBeatsBatchInQueue(t *testing.T) {
	fleet := router.NewFleetWithOptions(router.FleetOptions{
		Policy:               store.PolicyMinLoad,
		QueueWait:            2 * time.Second,
		QueueMax:             8,
		PriorityQueueEnabled: true,
	})
	fleet.EnsureService("a", store.DesiredAdmitting)
	cands := []router.Candidate{
		{Service: store.Service{ID: "a", Capacity: 1, Health: store.HealthHealthy}, Capacity: 1},
	}
	held, err := fleet.Acquire("m", cands)
	if err != nil {
		t.Fatal(err)
	}

	var batchDone, vipDone atomic.Int64
	var orderMu sync.Mutex
	var order []string

	go func() {
		_, err := fleet.AcquireWaitPreferClass(context.Background(), "m", cands, store.PolicyMinLoad, "", router.PriorityBatch)
		if err != nil {
			t.Errorf("batch acquire: %v", err)
			return
		}
		orderMu.Lock()
		order = append(order, "batch")
		orderMu.Unlock()
		batchDone.Store(1)
	}()
	time.Sleep(30 * time.Millisecond)
	go func() {
		_, err := fleet.AcquireWaitPreferClass(context.Background(), "m", cands, store.PolicyMinLoad, "", router.PriorityVIP)
		if err != nil {
			t.Errorf("vip acquire: %v", err)
			return
		}
		orderMu.Lock()
		order = append(order, "vip")
		orderMu.Unlock()
		vipDone.Store(1)
	}()
	time.Sleep(40 * time.Millisecond)
	fleet.Release(held.ServiceID, held.ID)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if vipDone.Load() == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if vipDone.Load() != 1 {
		t.Fatal("VIP should acquire first after release")
	}
	// Give batch a brief chance; VIP still holds the only seat so batch must wait.
	time.Sleep(50 * time.Millisecond)
	if batchDone.Load() == 1 {
		t.Fatal("batch must not leap ahead of VIP")
	}
	orderMu.Lock()
	got := append([]string{}, order...)
	orderMu.Unlock()
	if len(got) == 0 || got[0] != "vip" {
		t.Fatalf("expected VIP first, got %v", got)
	}
	// Free the VIP seat so the batch waiter can finish cleanly.
	vip, batch := fleet.QueueDepthByClass()
	_ = vip
	_ = batch
	active := fleet.AllActive()
	for _, r := range active {
		fleet.Release(r.ServiceID, r.ID)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if batchDone.Load() == 1 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("batch should acquire after VIP release")
}

func TestParsePriorityClass(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	if router.ParsePriorityClass(req) != router.PriorityVIP {
		t.Fatal("default VIP")
	}
	req.Header.Set("X-Uniflot-Priority", "batch")
	if router.ParsePriorityClass(req) != router.PriorityBatch {
		t.Fatal("batch")
	}
	req.Header.Set("X-Uniflot-Priority", "interactive")
	if router.ParsePriorityClass(req) != router.PriorityVIP {
		t.Fatal("interactive → vip")
	}
}
