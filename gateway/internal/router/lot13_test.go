package router_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
	"github.com/vincenttisseront/uniflot/gateway/internal/router"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestParseEmbedInputsAndSplitBatches(t *testing.T) {
	one, err := router.ParseEmbedInputs(json.RawMessage(`"hello"`))
	if err != nil || len(one) != 1 || one[0] != "hello" {
		t.Fatalf("string input: %#v %v", one, err)
	}
	many, err := router.ParseEmbedInputs(json.RawMessage(`["a","b","c"]`))
	if err != nil || len(many) != 3 {
		t.Fatalf("array input: %#v %v", many, err)
	}
	batches := router.SplitEmbedBatches(many, 2)
	if len(batches) != 2 || len(batches[0]) != 2 || len(batches[1]) != 1 {
		t.Fatalf("batches %#v", batches)
	}
}

func TestOpenAIEmbeddingsBatch(t *testing.T) {
	fakeBin := buildFakeOllama(t)
	aURL, _ := startFake(t, fakeBin, "A", "token-a", "code:latest", "5")

	svc := store.Service{
		ID: "svc-a", Name: "ollama", BaseURL: aURL,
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
	sel := &router.Selector{Store: inv, Fleet: fleet, Policy: inv}
	proxy := router.NewProxy(sel)
	proxy.SetEmbedPolicy(router.EmbedPolicy{BatchMax: 2, BatchConcurrency: 2})

	authMw := &auth.DemoAuth{ClientAPIKey: "k"}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/embeddings", authMw.RequireClientKey(proxy.HandleOpenAIEmbeddings))

	body, _ := json.Marshal(map[string]any{
		"model": "code",
		"input": []string{"one", "two", "three"},
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/embeddings", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer k")
	req.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("embeddings: %d %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("X-Uniflot-Embed-Batch"); got != "3/2" {
		t.Fatalf("batch header %q", got)
	}
	var out struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float64 `json:"embedding"`
		} `json:"data"`
		Model string `json:"model"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Model != "code" || len(out.Data) != 3 {
		t.Fatalf("unexpected %#v", out)
	}
	if out.Data[0].Index != 0 || out.Data[2].Index != 2 {
		t.Fatalf("indexes %#v", out.Data)
	}
	if len(out.Data[1].Embedding) != 3 {
		t.Fatalf("vector %#v", out.Data[1].Embedding)
	}
}

func TestOpenAIEmbeddingsSingleString(t *testing.T) {
	fakeBin := buildFakeOllama(t)
	aURL, _ := startFake(t, fakeBin, "A", "token-a", "code:latest", "5")

	svc := store.Service{
		ID: "svc-a", BaseURL: aURL,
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
	proxy := router.NewProxy(&router.Selector{Store: inv, Fleet: fleet, Policy: inv})

	body, _ := json.Marshal(map[string]any{"model": "code", "input": "solo"})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/embeddings", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer k")
	(&auth.DemoAuth{ClientAPIKey: "k"}).RequireClientKey(proxy.HandleOpenAIEmbeddings)(rec, req)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("X-Uniflot-Embed-Batch"); got != "1/1" {
		t.Fatalf("batch header %q", got)
	}
}

func TestStreamCoalesceOpenAI(t *testing.T) {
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
	proxy.SetStreamPolicy(router.StreamPolicy{CoalesceMs: 40, CoalesceMaxBytes: 8192, WriteTimeoutMs: 2000})

	authMw := &auth.DemoAuth{ClientAPIKey: "k"}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/chat/completions", authMw.RequireClientKey(proxy.HandleOpenAIChatCompletions))

	body, _ := json.Marshal(map[string]any{
		"model":  "code",
		"stream": true,
		"messages": []map[string]string{
			{"role": "user", "content": "hi"},
		},
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer k")
	req.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("sse: %d %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("X-Uniflot-Stream"); got != "coalesce" {
		t.Fatalf("stream header %q", got)
	}
	out := rec.Body.String()
	if !strings.Contains(out, "data:") || !strings.Contains(out, "[DONE]") {
		t.Fatalf("expected SSE, got %s", out)
	}
	events := 0
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "data: {") {
			events++
		}
	}
	// With coalesce window, many Ollama chunks should collapse into fewer SSE events.
	if events >= 20 {
		t.Fatalf("expected coalesced events (<20), got %d", events)
	}
}

func TestStreamSlowClientAbortsUpstream(t *testing.T) {
	var upstreamActive atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamActive.Add(1)
		defer upstreamActive.Add(-1)
		flusher, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.WriteHeader(200)
		for i := 0; i < 200; i++ {
			select {
			case <-r.Context().Done():
				return
			default:
			}
			_, _ = w.Write([]byte(`{"response":"x","done":false}` + "\n"))
			if flusher != nil {
				flusher.Flush()
			}
			time.Sleep(5 * time.Millisecond)
		}
		_, _ = w.Write([]byte(`{"response":"","done":true}` + "\n"))
	}))
	defer upstream.Close()

	svc := store.Service{
		ID: "svc-a", BaseURL: upstream.URL,
		Capacity: 2, Health: store.HealthHealthy,
		DesiredState: store.DesiredAdmitting, Weight: 1, Priority: 100,
	}
	inv := router.NewMemoryInventory(
		[]store.Service{svc},
		[]store.ModelReplica{{ServiceID: "svc-a", PublicName: "code:latest", UpstreamName: "code:latest"}},
	)
	fleet := router.NewFleet()
	fleet.EnsureService("svc-a", store.DesiredAdmitting)
	proxy := router.NewProxy(&router.Selector{Store: inv, Fleet: fleet, Policy: inv})
	proxy.SetStreamPolicy(router.StreamPolicy{CoalesceMs: 0, CoalesceMaxBytes: 64, WriteTimeoutMs: 30})

	slow := &slowWriter{delay: 80 * time.Millisecond, maxWrites: 3}
	req := httptest.NewRequest(http.MethodPost, "/api/generate", bytes.NewReader([]byte(
		`{"model":"code","prompt":"x","stream":true}`,
	)))
	proxy.HandleGenerate(slow, req)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if upstreamActive.Load() == 0 && fleet.ActiveCount("svc-a") == 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("upstream still active=%d seats=%d", upstreamActive.Load(), fleet.ActiveCount("svc-a"))
}

type slowWriter struct {
	header    http.Header
	status    int
	writes    int
	maxWrites int
	delay     time.Duration
}

func (s *slowWriter) Header() http.Header {
	if s.header == nil {
		s.header = make(http.Header)
	}
	return s.header
}

func (s *slowWriter) Write(b []byte) (int, error) {
	s.writes++
	if s.writes <= s.maxWrites {
		time.Sleep(s.delay)
	} else {
		time.Sleep(s.delay * 20)
	}
	return len(b), nil
}

func (s *slowWriter) WriteHeader(status int) { s.status = status }
func (s *slowWriter) Flush()                 {}

func TestPipeUpstreamStreamCoalesceBytes(t *testing.T) {
	pr, pw := io.Pipe()
	go func() {
		defer pw.Close()
		for i := 0; i < 10; i++ {
			_, _ = pw.Write([]byte("abcdefghij\n"))
			time.Sleep(2 * time.Millisecond)
		}
	}()
	rec := httptest.NewRecorder()
	err := router.PipeUpstreamStream(rec, pr, func() {}, router.StreamPolicy{
		CoalesceMs: 30, CoalesceMaxBytes: 40, WriteTimeoutMs: 1000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Body.Len() < 100 {
		t.Fatalf("expected coalesced body, got %d bytes", rec.Body.Len())
	}
}
