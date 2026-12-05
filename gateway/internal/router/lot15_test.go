package router_test

import (
	"context"
	"encoding/json"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
	"github.com/vincenttisseront/uniflot/gateway/internal/metrics"
	"github.com/vincenttisseront/uniflot/gateway/internal/router"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestDualPathCanaryRecordsGap(t *testing.T) {
	var canaryHits atomic.Int64
	mux := http.NewServeMux()
	mux.HandleFunc("/api/chat", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var meta struct {
			Model string `json:"model"`
		}
		_ = json.Unmarshal(body, &meta)
		if meta.Model == "code:canary" {
			canaryHits.Add(1)
			time.Sleep(25 * time.Millisecond)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":"ok"},"done":true,"eval_count":10,"eval_duration":100000000}`))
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
			{ServiceID: "svc-a", PublicName: "code", UpstreamName: "code:latest", Engine: "ollama"},
			{ServiceID: "svc-b", PublicName: "code", UpstreamName: "code:canary", Engine: "ollama"},
		},
	)
	inv.SetCanaryRoute(store.CanaryRoute{
		PublicModel: "code", Enabled: false, Percent: 0,
		CanaryServiceID: "svc-b", CanaryUpstreamName: "code:canary",
		DualPathEnabled: true, DualPathPercent: 100,
	})

	fleet := router.NewFleet()
	fleet.EnsureService("svc-a", store.DesiredAdmitting)
	fleet.EnsureService("svc-b", store.DesiredAdmitting)
	sel := &router.Selector{Store: inv, Fleet: fleet, Policy: inv}
	proxy := router.NewProxy(sel)
	tr := router.NewTraffic(inv)
	tr.SetRand(rand.New(rand.NewSource(1)))
	proxy.Traffic = tr
	reg := metrics.New(64)
	proxy.Metrics = reg

	authMw := &auth.DemoAuth{ClientAPIKey: "k"}
	authMw.ForceKey("k", auth.ClientKeyInfo{ID: "key-1", Label: "test-app", Status: store.KeyActive, Scope: store.ScopeFleet})

	body := `{"model":"code","stream":false,"messages":[{"role":"user","content":"ping"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer k")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	authMw.RequireClientKey(proxy.HandleOpenAIChatCompletions)(rec, req)
	if rec.Code != 200 {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if canaryHits.Load() >= 1 && len(inv.CanaryPerfOutcomes()) >= 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if canaryHits.Load() < 1 {
		t.Fatal("expected dual-path canary probe")
	}
	outs := inv.CanaryPerfOutcomes()
	if len(outs) < 1 {
		t.Fatal("expected canary perf outcome")
	}
	if outs[0].CanaryUpstreamName != "code:canary" {
		t.Fatalf("upstream %q", outs[0].CanaryUpstreamName)
	}
	if outs[0].GapMs < 0 {
		// canary slept 25ms; gap should typically be positive
		t.Logf("gap_ms=%d (canary may be faster under race)", outs[0].GapMs)
	}

	snaps := reg.Snapshot()
	if len(snaps) != 1 || snaps[0].KeyID != "key-1" {
		t.Fatalf("metrics snaps %#v", snaps)
	}
	if snaps[0].TTFTMsP50 <= 0 {
		t.Fatalf("expected TTFT sample, got %#v", snaps[0])
	}
	if snaps[0].TokensPerSecP50 <= 0 {
		t.Fatalf("expected tokens/s from eval_*, got %#v", snaps[0])
	}
}

func TestDualPathSkippedWhenLiveCanaryHit(t *testing.T) {
	var dualHits atomic.Int64
	mux := http.NewServeMux()
	mux.HandleFunc("/api/chat", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var meta struct {
			Model string `json:"model"`
		}
		_ = json.Unmarshal(body, &meta)
		if meta.Model == "code:canary" {
			dualHits.Add(1)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":"ok"},"done":true}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	svcA := store.Service{
		ID: "svc-a", Name: "ollama", BaseURL: srv.URL, Capacity: 4,
		DesiredState: store.DesiredAdmitting, Health: store.HealthHealthy,
	}
	svcB := store.Service{
		ID: "svc-b", Name: "ollama", BaseURL: srv.URL, Capacity: 4,
		DesiredState: store.DesiredAdmitting, Health: store.HealthHealthy,
	}
	inv := router.NewMemoryInventory([]store.Service{svcA, svcB}, nil)
	inv.SetCanaryRoute(store.CanaryRoute{
		PublicModel: "code", Enabled: true, Percent: 100,
		CanaryServiceID: "svc-b", CanaryUpstreamName: "code:canary",
		DualPathEnabled: true, DualPathPercent: 100,
	})
	tr := router.NewTraffic(inv)
	tr.SetRand(rand.New(rand.NewSource(7)))
	tr.MaybeDualPathCanary(context.Background(), srv.Client(), "code", "/api/chat",
		[]byte(`{"model":"code"}`), svcA, 200, 10, "corr", true)
	time.Sleep(50 * time.Millisecond)
	if dualHits.Load() != 0 || len(inv.CanaryPerfOutcomes()) != 0 {
		t.Fatal("dual-path must skip when request already on live canary")
	}
}

func TestParseTokensPerSec(t *testing.T) {
	raw := []byte(`{"done":true,"eval_count":20,"eval_duration":500000000}`)
	tps := metrics.ParseTokensPerSec(raw)
	if tps < 39 || tps > 41 {
		t.Fatalf("tps=%v want ~40", tps)
	}
}
