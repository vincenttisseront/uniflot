package router_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/router"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestDrainLeavesInFlightAndFailsOver(t *testing.T) {
	fakeBin := buildFakeOllama(t)
	aURL, aStats := startFake(t, fakeBin, "A", "token-a", "code:latest", "80")
	bURL, bStats := startFake(t, fakeBin, "B", "token-b", "code:latest", "80")

	svcA := store.Service{
		ID: "svc-a", Name: "ollama", Kind: "ollama", BaseURL: aURL,
		AuthHeaderName: "Authorization", AuthHeaderType: "Bearer",
		UpstreamToken: "token-a", Capacity: 4, DesiredState: store.DesiredAdmitting, Health: store.HealthHealthy,
	}
	svcB := store.Service{
		ID: "svc-b", Name: "ollama", Kind: "ollama", BaseURL: bURL,
		AuthHeaderName: "Authorization", AuthHeaderType: "Bearer",
		UpstreamToken: "token-b", Capacity: 4, DesiredState: store.DesiredAdmitting, Health: store.HealthHealthy,
	}
	inv := router.NewMemoryInventory(
		[]store.Service{svcA, svcB},
		[]store.ModelReplica{
			{ServiceID: "svc-a", PublicName: "code:latest", UpstreamName: "code:latest"},
			{ServiceID: "svc-b", PublicName: "code:latest", UpstreamName: "code:latest"},
		},
	)
	fleet := router.NewFleet()
	fleet.EnsureService("svc-a", store.DesiredAdmitting)
	fleet.EnsureService("svc-b", store.DesiredAdmitting)
	sel := &router.Selector{Store: inv, Fleet: fleet}
	proxy := router.NewProxy(sel)

	// Start a long streaming generate on whichever server is chosen (should be A or B — empty equal).
	body := []byte(`{"model":"code","prompt":"hello","stream":true}`)
	req := httptest.NewRequest(http.MethodPost, "/api/generate", bytes.NewReader(body))
	rec := httptest.NewRecorder()

	done := make(chan struct{})
	go func() {
		defer close(done)
		proxy.HandleGenerate(rec, req)
	}()

	// Wait until a seat is held.
	deadline := time.Now().Add(3 * time.Second)
	var firstService string
	for time.Now().Before(deadline) {
		if fleet.ActiveCount("svc-a") == 1 {
			firstService = "svc-a"
			break
		}
		if fleet.ActiveCount("svc-b") == 1 {
			firstService = "svc-b"
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if firstService == "" {
		t.Fatal("expected an in-flight request on A or B")
	}

	other := "svc-b"
	if firstService == "svc-b" {
		other = "svc-a"
	}

	// Drain the busy service mid-flight.
	adm := fleet.Drain(firstService)
	if adm != store.AdmissionDraining {
		t.Fatalf("expected draining, got %s", adm)
	}
	if fleet.ActiveCount(firstService) != 1 {
		t.Fatalf("in-flight must remain until stream ends, got %d", fleet.ActiveCount(firstService))
	}

	// Next request for code must go to the other service.
	req2, cand, err := sel.AcquireForModel(context.Background(), "code")
	if err != nil {
		t.Fatalf("second acquire: %v", err)
	}
	if req2.ServiceID != other {
		t.Fatalf("expected failover to %s, got %s", other, req2.ServiceID)
	}
	if cand.Service.ID != other {
		t.Fatalf("candidate mismatch: %s", cand.Service.ID)
	}
	fleet.Release(req2.ServiceID, req2.ID)

	<-done
	if fleet.ActiveCount(firstService) != 0 {
		t.Fatalf("after stream, active should be 0, got %d", fleet.ActiveCount(firstService))
	}
	if fleet.Admission(firstService) != store.AdmissionClosed {
		t.Fatalf("expected closed after drain complete, got %s", fleet.Admission(firstService))
	}

	// Verify upstream counters: drained host served the long one; other may have served the short seat acquire only (no HTTP).
	// Fire a real proxied request that must hit the other host.
	body2 := []byte(`{"model":"code","prompt":"next","stream":false}`)
	req3 := httptest.NewRequest(http.MethodPost, "/api/generate", bytes.NewReader(body2))
	rec3 := httptest.NewRecorder()
	proxy.HandleGenerate(rec3, req3)
	if rec3.Code != 200 {
		t.Fatalf("failover generate status %d body %s", rec3.Code, rec3.Body.String())
	}
	routed := rec3.Header().Get("X-Uniflot-Service")
	if routed != other {
		t.Fatalf("proxied request expected on %s, header=%s", other, routed)
	}

	sa := fetchStats(t, aStats)
	sb := fetchStats(t, bStats)
	total := sa.Total + sb.Total
	if total < 2 {
		t.Fatalf("expected at least 2 upstream requests, A=%d B=%d", sa.Total, sb.Total)
	}
	if firstService == "svc-a" {
		if sa.Total < 1 || sb.Total < 1 {
			t.Fatalf("after drain A→B expected both sides hit, A=%d B=%d", sa.Total, sb.Total)
		}
	} else {
		if sb.Total < 1 || sa.Total < 1 {
			t.Fatalf("after drain B→A expected both sides hit, A=%d B=%d", sa.Total, sb.Total)
		}
	}
}

func TestAcquirePrefersLowerLoad(t *testing.T) {
	fleet := router.NewFleet()
	fleet.EnsureService("a", store.DesiredAdmitting)
	fleet.EnsureService("b", store.DesiredAdmitting)
	inv := router.NewMemoryInventory(
		[]store.Service{
			{ID: "a", Capacity: 4, Health: store.HealthHealthy},
			{ID: "b", Capacity: 4, Health: store.HealthHealthy},
		},
		[]store.ModelReplica{
			{ServiceID: "a", PublicName: "code:latest", UpstreamName: "code:latest"},
			{ServiceID: "b", PublicName: "code:latest", UpstreamName: "code:latest"},
		},
	)
	sel := &router.Selector{Store: inv, Fleet: fleet}

	// Occupy 3 seats on A.
	for i := 0; i < 3; i++ {
		req, _, err := sel.AcquireForModel(context.Background(), "code")
		if err != nil {
			t.Fatal(err)
		}
		if req.ServiceID != "a" && i == 0 {
			// First may be either; pin load on whichever got first then fill it.
		}
	}
	// Force: release all and pin 3 on A manually via Fleet.
	for _, r := range fleet.AllActive() {
		fleet.Release(r.ServiceID, r.ID)
	}
	cands := []router.Candidate{
		{Service: store.Service{ID: "a", Capacity: 4, Health: store.HealthHealthy}, UpstreamName: "code:latest", Capacity: 4},
		{Service: store.Service{ID: "b", Capacity: 4, Health: store.HealthHealthy}, UpstreamName: "code:latest", Capacity: 4},
	}
	for i := 0; i < 3; i++ {
		req, err := fleet.Acquire("code", []router.Candidate{cands[0]})
		if err != nil {
			t.Fatal(err)
		}
		_ = req
	}
	req, cand, err := sel.AcquireForModel(context.Background(), "code")
	if err != nil {
		t.Fatal(err)
	}
	if req.ServiceID != "b" || cand.Service.ID != "b" {
		t.Fatalf("expected B due to lower load, got %s", req.ServiceID)
	}
}

func buildFakeOllama(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("caller")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "../../.."))
	src := filepath.Join(root, "fake-ollama")
	out := filepath.Join(t.TempDir(), "fake-ollama")
	cmd := exec.Command("go", "build", "-o", out, ".")
	cmd.Dir = src
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if outBytes, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fake-ollama: %v\n%s", err, outBytes)
	}
	return out
}

func startFake(t *testing.T, bin, name, token, models, delayMs string) (baseURL, statsURL string) {
	t.Helper()
	// Use :0 via env — fake listens on LISTEN_ADDR; pick a free port with a tiny helper.
	lnAddr := freePort(t)
	cmd := exec.Command(bin)
	cmd.Env = append(os.Environ(),
		"LISTEN_ADDR="+lnAddr,
		"FAKE_NAME="+name,
		"FAKE_TOKEN="+token,
		"FAKE_MODELS="+models,
		"CHUNK_DELAY_MS="+delayMs,
		"CHUNK_COUNT=25",
	)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	})
	baseURL = "http://127.0.0.1" + lnAddr
	statsURL = baseURL + "/debug/stats"
	waitHealthy(t, baseURL+"/healthz")
	return baseURL, statsURL
}

func freePort(t *testing.T) string {
	t.Helper()
	// Ask kernel for an ephemeral port.
	l, err := netListen()
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	// addr is host:port — fake wants :port or host:port; extract port.
	_, port, _ := splitHostPort(addr)
	_ = l.Close()
	return ":" + port
}

func waitHealthy(t *testing.T, url string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := http.Get(url)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == 200 {
				return
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("fake not healthy: %s", url)
}

type stats struct {
	Total int64 `json:"total_requests"`
}

func fetchStats(t *testing.T, url string) stats {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var s stats
	if err := json.NewDecoder(resp.Body).Decode(&s); err != nil {
		t.Fatal(err)
	}
	return s
}
