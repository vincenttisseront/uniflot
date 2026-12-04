package router_test

import (
	"context"
	"encoding/json"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/router"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestTrafficSamplePercents(t *testing.T) {
	inv := router.NewMemoryInventory(
		[]store.Service{{ID: "svc-b", Name: "ollama", BaseURL: "http://127.0.0.1:9", Capacity: 4, DesiredState: store.DesiredAdmitting, Health: store.HealthHealthy}},
		nil,
	)
	inv.SetCanaryRoute(store.CanaryRoute{
		PublicModel: "code", Enabled: true, Percent: 0,
		CanaryServiceID: "svc-b", CanaryUpstreamName: "code:canary",
	})
	tr := router.NewTraffic(inv)
	tr.SetRand(rand.New(rand.NewSource(42)))
	_, hit, _, err := tr.MaybeCanary(context.Background(), "code")
	if err != nil || hit {
		t.Fatalf("0%% must not hit, hit=%v err=%v", hit, err)
	}
	inv.SetCanaryRoute(store.CanaryRoute{
		PublicModel: "code", Enabled: true, Percent: 100,
		CanaryServiceID: "svc-b", CanaryUpstreamName: "code:canary",
	})
	cand, hit, _, err := tr.MaybeCanary(context.Background(), "code")
	if err != nil || !hit {
		t.Fatalf("100%% must hit, hit=%v err=%v", hit, err)
	}
	if cand.UpstreamName != "code:canary" || cand.Service.ID != "svc-b" {
		t.Fatalf("canary cand %#v", cand)
	}
}

func TestCanaryRoutesToRevision(t *testing.T) {
	var primaryHits, canaryHits atomic.Int64
	mux := http.NewServeMux()
	mux.HandleFunc("/api/chat", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var meta struct {
			Model string `json:"model"`
		}
		_ = json.Unmarshal(body, &meta)
		if meta.Model == "code:canary" {
			canaryHits.Add(1)
			w.Header().Set("X-Upstream", "canary")
		} else {
			primaryHits.Add(1)
			w.Header().Set("X-Upstream", "primary")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":"ok"},"done":true}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	svcA := store.Service{
		ID: "svc-a", Name: "ollama", Kind: "ollama", BaseURL: srv.URL,
		Capacity: 8, DesiredState: store.DesiredAdmitting, Health: store.HealthHealthy,
		AuthHeaderName: "Authorization", AuthHeaderType: "Bearer", UpstreamToken: "t",
	}
	svcB := store.Service{
		ID: "svc-b", Name: "ollama", Kind: "ollama", BaseURL: srv.URL,
		Capacity: 8, DesiredState: store.DesiredAdmitting, Health: store.HealthHealthy,
		AuthHeaderName: "Authorization", AuthHeaderType: "Bearer", UpstreamToken: "t",
	}
	inv := router.NewMemoryInventory(
		[]store.Service{svcA, svcB},
		[]store.ModelReplica{
			{ServiceID: "svc-a", PublicName: "code:latest", UpstreamName: "code:latest"},
			{ServiceID: "svc-b", PublicName: "code:latest", UpstreamName: "code:latest"},
			{ServiceID: "svc-b", PublicName: "code:canary", UpstreamName: "code:canary"},
		},
	)
	inv.SetCanaryRoute(store.CanaryRoute{
		PublicModel: "code", Enabled: true, Percent: 100,
		CanaryServiceID: "svc-b", CanaryUpstreamName: "code:canary",
	})

	fleet := router.NewFleet()
	fleet.EnsureService("svc-a", store.DesiredAdmitting)
	fleet.EnsureService("svc-b", store.DesiredAdmitting)
	sel := &router.Selector{Store: inv, Fleet: fleet}
	proxy := router.NewProxy(sel)
	tr := router.NewTraffic(inv)
	tr.SetRand(rand.New(rand.NewSource(1)))
	var events []store.AuditEvent
	var mu sync.Mutex
	tr.OnFleetEvent = func(ev store.AuditEvent) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	}
	proxy.Traffic = tr

	req := httptest.NewRequest(http.MethodPost, "/api/chat", strings.NewReader(`{"model":"code","stream":false,"messages":[{"role":"user","content":"hi"}]}`))
	rr := httptest.NewRecorder()
	proxy.HandleChat(rr, req)
	if rr.Code != 200 {
		t.Fatalf("status %d body %s", rr.Code, rr.Body.String())
	}
	if rr.Header().Get("X-Uniflot-Canary") != "1" {
		t.Fatalf("expected canary header")
	}
	if canaryHits.Load() != 1 || primaryHits.Load() != 0 {
		t.Fatalf("hits canary=%d primary=%d", canaryHits.Load(), primaryHits.Load())
	}
	outs := inv.CanaryOutcomes()
	if len(outs) != 1 || !outs[0].Canary {
		t.Fatalf("outcomes %#v", outs)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(events)
		mu.Unlock()
		if n >= 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(events) < 1 || events[0].Action != "fleet_canary" {
		t.Fatalf("events %#v", events)
	}
}

func TestShadowDoesNotAffectClientResponse(t *testing.T) {
	var primaryN, shadowN atomic.Int64
	mux := http.NewServeMux()
	mux.HandleFunc("/api/chat", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = body
		name := r.Header.Get("Authorization")
		if strings.Contains(name, "shadow") {
			shadowN.Add(1)
			// Slow shadow should not delay client.
			time.Sleep(80 * time.Millisecond)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"message":{"content":"shadow"},"done":true}`))
			return
		}
		primaryN.Add(1)
		w.Header().Set("X-Primary", "1")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":"primary-only"},"done":true}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	svcA := store.Service{
		ID: "svc-a", Name: "ollama", Kind: "ollama", BaseURL: srv.URL,
		Capacity: 8, DesiredState: store.DesiredAdmitting, Health: store.HealthHealthy,
		AuthHeaderName: "Authorization", AuthHeaderType: "Bearer", UpstreamToken: "primary",
	}
	svcB := store.Service{
		ID: "svc-b", Name: "ollama", Kind: "ollama", BaseURL: srv.URL,
		Capacity: 8, DesiredState: store.DesiredAdmitting, Health: store.HealthHealthy,
		AuthHeaderName: "Authorization", AuthHeaderType: "Bearer", UpstreamToken: "shadow",
	}
	inv := router.NewMemoryInventory(
		[]store.Service{svcA, svcB},
		[]store.ModelReplica{
			{ServiceID: "svc-a", PublicName: "code:latest", UpstreamName: "code:latest"},
			{ServiceID: "svc-b", PublicName: "code:latest", UpstreamName: "code:latest"},
		},
	)
	inv.SetShadowRoute(store.ShadowRoute{
		PublicModel: "code", Enabled: true, Percent: 100, CandidateServiceID: "svc-b",
	})

	fleet := router.NewFleet()
	fleet.EnsureService("svc-a", store.DesiredAdmitting)
	fleet.EnsureService("svc-b", store.DesiredAdmitting)
	// Force primary onto A by draining B for normal selection — but shadow still targets B.
	fleet.Drain("svc-b")

	sel := &router.Selector{Store: inv, Fleet: fleet}
	proxy := router.NewProxy(sel)
	tr := router.NewTraffic(inv)
	tr.SetRand(rand.New(rand.NewSource(7)))
	var events []store.AuditEvent
	var mu sync.Mutex
	tr.OnFleetEvent = func(ev store.AuditEvent) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	}
	proxy.Traffic = tr
	proxy.HTTP = srv.Client()

	started := time.Now()
	req := httptest.NewRequest(http.MethodPost, "/api/chat", strings.NewReader(`{"model":"code","stream":false,"messages":[{"role":"user","content":"hi"}]}`))
	rr := httptest.NewRecorder()
	proxy.HandleChat(rr, req)
	elapsed := time.Since(started)

	if rr.Code != 200 {
		t.Fatalf("status %d body %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "primary-only") {
		t.Fatalf("client must see primary body, got %s", rr.Body.String())
	}
	if elapsed > 60*time.Millisecond {
		t.Fatalf("client blocked on shadow? elapsed=%s", elapsed)
	}
	if primaryN.Load() != 1 {
		t.Fatalf("primary hits %d", primaryN.Load())
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if shadowN.Load() >= 1 && len(inv.ShadowOutcomes()) >= 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if shadowN.Load() < 1 {
		t.Fatalf("shadow never fired")
	}
	outs := inv.ShadowOutcomes()
	if len(outs) < 1 {
		t.Fatalf("no shadow outcomes")
	}
	mu.Lock()
	defer mu.Unlock()
	found := false
	for _, ev := range events {
		if ev.Action == "fleet_shadow" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected fleet_shadow event, got %#v", events)
	}
}

func TestAcquireCandidateSeat(t *testing.T) {
	svc := store.Service{
		ID: "svc-c", Name: "ollama", Capacity: 1, DesiredState: store.DesiredAdmitting, Health: store.HealthHealthy,
	}
	inv := router.NewMemoryInventory([]store.Service{svc}, nil)
	fleet := router.NewFleet()
	fleet.EnsureService("svc-c", store.DesiredAdmitting)
	sel := &router.Selector{Store: inv, Fleet: fleet}
	req, err := sel.AcquireCandidate(context.Background(), "code", router.Candidate{Service: svc, UpstreamName: "code:canary", Capacity: 1})
	if err != nil {
		t.Fatal(err)
	}
	if req.ServiceID != "svc-c" {
		t.Fatalf("service %s", req.ServiceID)
	}
	_, err = sel.AcquireCandidate(context.Background(), "code", router.Candidate{Service: svc, UpstreamName: "code:canary", Capacity: 1})
	if err == nil {
		t.Fatal("expected saturation")
	}
	fleet.Release("svc-c", req.ID)
}
