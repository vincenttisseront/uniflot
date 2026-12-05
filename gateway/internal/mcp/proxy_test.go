package mcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
	"github.com/vincenttisseront/uniflot/gateway/internal/mcp"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
	"github.com/vincenttisseront/uniflot/gateway/internal/trace"
)

type memMCP struct {
	services map[string]store.Service
	mu       sync.Mutex
	audit    []store.MCPToolCall
}

func (m *memMCP) GetMCPServiceByName(_ context.Context, name string) (store.Service, error) {
	for _, s := range m.services {
		if s.Name == name && s.Kind == "mcp" {
			return s, nil
		}
	}
	return store.Service{}, os.ErrNotExist
}

func (m *memMCP) ListMCPServices(context.Context) ([]store.Service, error) {
	out := make([]store.Service, 0, len(m.services))
	for _, s := range m.services {
		if s.Kind == "mcp" {
			out = append(out, s)
		}
	}
	return out, nil
}

func (m *memMCP) UpdateServiceSuspension(_ context.Context, id string, until *time.Time, failures int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	svc := m.services[id]
	svc.SuspendedUntil = until
	svc.ConsecutiveFailures = failures
	m.services[id] = svc
	return nil
}

func (m *memMCP) UpdateServiceHealth(_ context.Context, id string, health store.HealthStatus, detail string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	svc := m.services[id]
	svc.Health = health
	svc.LastProbeDetail = detail
	svc.LastProbeAt = &at
	m.services[id] = svc
	return nil
}

func (m *memMCP) UpdateMCPProtocolVersion(_ context.Context, id, version string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	svc := m.services[id]
	svc.MCPProtocolVersion = version
	m.services[id] = svc
	return nil
}

func (m *memMCP) AddMCPToolCall(_ context.Context, call store.MCPToolCall) (store.MCPToolCall, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.audit = append(m.audit, call)
	return call, nil
}

func TestMCPToolsListAndReadonlyCall(t *testing.T) {
	bin := buildFakeMCP(t)
	upURL := startFakeMCP(t, bin, "demo-readonly", "mcp-token")

	inv := &memMCP{services: map[string]store.Service{
		"1": {
			ID: "mcp-1", Name: "demo-readonly", Kind: "mcp",
			BaseURL: upURL, AuthHeaderName: "Authorization", AuthHeaderType: "Bearer",
			UpstreamToken: "mcp-token", Health: store.HealthHealthy,
			MCPProtocolVersion: mcp.ProtocolVersion,
		},
	}}
	proxy := mcp.NewProxy(inv, "http://localhost:3000")
	authMw := &auth.DemoAuth{ClientAPIKey: "fleet-key"}
	authMw.SetKeys([]store.ClientKey{
		{KeyValue: "fleet-key", Label: "fleet", Scope: store.ScopeFleet},
		{KeyValue: "no-mcp-key", Label: "redaction", Scope: store.ScopeModels, AllowedModels: []string{"redaction:latest"}},
	})

	mux := http.NewServeMux()
	mux.HandleFunc("/mcp/", authMw.RequireClientKey(proxy.Handle))

	// tools/list
	listBody, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/list",
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/mcp/demo-readonly", bytes.NewReader(listBody))
	req.Header.Set("Authorization", "Bearer fleet-key")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("tools/list: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "demo_info") {
		t.Fatalf("expected demo_info tool: %s", rec.Body.String())
	}
	if rec.Header().Get("X-Uniflot-MCP-Protocol") != mcp.ProtocolVersion {
		t.Fatalf("expected protocol %s, got %s", mcp.ProtocolVersion, rec.Header().Get("X-Uniflot-MCP-Protocol"))
	}

	// tools/call read-only
	callBody, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 2, "method": "tools/call",
		"params": map[string]any{
			"name":      "demo_info",
			"arguments": map[string]any{"topic": "recette"},
		},
	})
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/mcp/demo-readonly", bytes.NewReader(callBody))
	req2.Header.Set("Authorization", "Bearer fleet-key")
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("Accept", "application/json")
	mux.ServeHTTP(rec2, req2)
	if rec2.Code != 200 {
		t.Fatalf("tools/call: %d %s", rec2.Code, rec2.Body.String())
	}
	if !strings.Contains(rec2.Body.String(), "Aucun effet") && !strings.Contains(rec2.Body.String(), "Aucune modification") {
		t.Fatalf("expected readonly content: %s", rec2.Body.String())
	}

	// Streamable HTTP path (SSE)
	rec3 := httptest.NewRecorder()
	req3 := httptest.NewRequest(http.MethodPost, "/mcp/demo-readonly", bytes.NewReader(callBody))
	req3.Header.Set("Authorization", "Bearer fleet-key")
	req3.Header.Set("Content-Type", "application/json")
	req3.Header.Set("Accept", "application/json, text/event-stream")
	mux.ServeHTTP(rec3, req3)
	if rec3.Code != 200 {
		t.Fatalf("tools/call stream: %d %s", rec3.Code, rec3.Body.String())
	}
	ct := rec3.Header().Get("Content-Type")
	if !strings.Contains(ct, "text/event-stream") && !strings.Contains(rec3.Body.String(), "demo_info") && !strings.Contains(rec3.Body.String(), "Aucune modification") {
		// Accept either SSE or JSON depending on upstream; both are valid Streamable HTTP responses.
		if !strings.Contains(rec3.Body.String(), "Aucune modification") && !strings.Contains(rec3.Body.String(), "event:") {
			t.Fatalf("unexpected stream body ct=%s body=%s", ct, rec3.Body.String())
		}
	}
}

func TestMCPKeyWithoutRightsRefused(t *testing.T) {
	bin := buildFakeMCP(t)
	upURL := startFakeMCP(t, bin, "demo-readonly", "mcp-token")

	inv := &memMCP{services: map[string]store.Service{
		"1": {
			ID: "mcp-1", Name: "demo-readonly", Kind: "mcp",
			BaseURL: upURL, AuthHeaderName: "Authorization", AuthHeaderType: "Bearer",
			UpstreamToken: "mcp-token", Health: store.HealthHealthy,
		},
	}}
	proxy := mcp.NewProxy(inv, "")
	authMw := &auth.DemoAuth{}
	authMw.SetKeys([]store.ClientKey{
		{KeyValue: "no-mcp-key", Label: "redaction", Scope: store.ScopeModels, AllowedModels: []string{"redaction:latest"}},
	})
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp/", authMw.RequireClientKey(proxy.Handle))

	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/mcp/demo-readonly", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer no-mcp-key")
	req.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestMCPNoAutomaticRetryOnToolCall(t *testing.T) {
	var hits atomic.Int64
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Error(w, `{"error":"boom"}`, http.StatusBadGateway)
	}))
	t.Cleanup(up.Close)

	inv := &memMCP{services: map[string]store.Service{
		"1": {
			ID: "mcp-1", Name: "demo-readonly", Kind: "mcp",
			BaseURL: up.URL, AuthHeaderName: "Authorization", AuthHeaderType: "Bearer",
			UpstreamToken: "t", Health: store.HealthHealthy,
		},
	}}
	proxy := mcp.NewProxy(inv, "")
	authMw := &auth.DemoAuth{ClientAPIKey: "fleet-key"}
	authMw.SetKeys([]store.ClientKey{{KeyValue: "fleet-key", Scope: store.ScopeFleet}})
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp/", authMw.RequireClientKey(proxy.Handle))

	body, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "demo_info", "arguments": map[string]any{}},
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/mcp/demo-readonly", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer fleet-key")
	req.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec, req)
	if hits.Load() != 1 {
		t.Fatalf("expected exactly 1 upstream call (no auto-retry), got %d", hits.Load())
	}
}

func TestServiceAllowed(t *testing.T) {
	fleet := &auth.ClientKeyInfo{Scope: store.ScopeFleet}
	if !mcp.ServiceAllowed(fleet, "any") {
		t.Fatal("fleet should allow")
	}
	restrictedFleet := &auth.ClientKeyInfo{Scope: store.ScopeFleet, AllowedServices: []string{"demo-readonly"}}
	if !mcp.ServiceAllowed(restrictedFleet, "demo-readonly") || mcp.ServiceAllowed(restrictedFleet, "other") {
		t.Fatal("fleet restrictions should apply when services are listed")
	}
	restricted := &auth.ClientKeyInfo{Scope: store.ScopeModels, AllowedServices: []string{"demo-readonly"}}
	if !mcp.ServiceAllowed(restricted, "demo-readonly") {
		t.Fatal("explicit allow")
	}
	if mcp.ServiceAllowed(restricted, "other") {
		t.Fatal("should deny other")
	}
	none := &auth.ClientKeyInfo{Scope: store.ScopeModels}
	if mcp.ServiceAllowed(none, "demo-readonly") {
		t.Fatal("empty services should deny")
	}
}

func TestToolAllowed(t *testing.T) {
	info := &auth.ClientKeyInfo{AllowedTools: []string{"alpha.demo_info", "health_check"}}
	if !mcp.ToolAllowed(info, "alpha.demo_info") {
		t.Fatal("alias should allow exact match")
	}
	if !mcp.ToolAllowed(info, "health_check") {
		t.Fatal("raw tool should allow exact match")
	}
	if mcp.ToolAllowed(info, "beta.demo_info") {
		t.Fatal("other alias should be denied")
	}
	if mcp.ToolAllowed(info, "dangerous") {
		t.Fatal("unexpected tool allowed")
	}
}

func TestUnifiedFleetCatalogueNamespacesDuplicateToolsAndAuditsCalls(t *testing.T) {
	bin := buildFakeMCP(t)
	alphaURL := startFakeMCP(t, bin, "alpha", "alpha-token")
	betaURL := startFakeMCP(t, bin, "beta", "beta-token")

	inv := &memMCP{services: map[string]store.Service{
		"alpha-id": {
			ID: "alpha-id", Name: "alpha", Kind: "mcp",
			BaseURL: alphaURL, AuthHeaderName: "Authorization", AuthHeaderType: "Bearer",
			UpstreamToken: "alpha-token", Health: store.HealthHealthy,
		},
		"beta-id": {
			ID: "beta-id", Name: "beta", Kind: "mcp",
			BaseURL: betaURL, AuthHeaderName: "Authorization", AuthHeaderType: "Bearer",
			UpstreamToken: "beta-token", Health: store.HealthHealthy,
		},
	}}
	proxy := mcp.NewProxy(inv, "")
	authMw := &auth.DemoAuth{}
	authMw.SetKeys([]store.ClientKey{
		{KeyValue: "fleet-key", Label: "fleet", Scope: store.ScopeFleet},
	})
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", authMw.RequireClientKey(proxy.Handle))
	mux.HandleFunc("/mcp/", authMw.RequireClientKey(proxy.Handle))

	listBody, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/list",
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(listBody))
	req.Header.Set("Authorization", "Bearer fleet-key")
	req.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("fleet tools/list: %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"name":"alpha.demo_info"`) || !strings.Contains(body, `"name":"beta.demo_info"`) {
		t.Fatalf("expected namespaced duplicate tools, got %s", body)
	}

	callBody, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 2, "method": "tools/call",
		"params": map[string]any{
			"name": "alpha.demo_info",
			"arguments": map[string]any{
				"topic": "diagnostic",
				"token": "must-hide",
			},
		},
	})
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(callBody))
	req2.Header.Set("Authorization", "Bearer fleet-key")
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("X-Request-Id", "mcp-corr-1")
	trace.Middleware(mux).ServeHTTP(rec2, req2)
	if rec2.Code != 200 {
		t.Fatalf("fleet tools/call: %d %s", rec2.Code, rec2.Body.String())
	}
	if !strings.Contains(rec2.Body.String(), "Uniflot MCP démo (alpha)") {
		t.Fatalf("expected alpha backend response, got %s", rec2.Body.String())
	}
	if len(inv.audit) != 1 {
		t.Fatalf("expected 1 audited tool call, got %d", len(inv.audit))
	}
	if inv.audit[0].ToolName != "alpha.demo_info" || inv.audit[0].BackendService != "alpha" {
		t.Fatalf("unexpected audit row: %+v", inv.audit[0])
	}
	if !strings.Contains(inv.audit[0].ArgsRedacted, "[REDACTED]") {
		t.Fatalf("expected redacted args, got %s", inv.audit[0].ArgsRedacted)
	}
	if inv.audit[0].CorrelationID != "mcp-corr-1" {
		t.Fatalf("expected correlation_id mcp-corr-1, got %q", inv.audit[0].CorrelationID)
	}
}

func TestUnifiedFleetCatalogueFiltersUnauthorizedTools(t *testing.T) {
	bin := buildFakeMCP(t)
	alphaURL := startFakeMCP(t, bin, "alpha", "alpha-token")
	betaURL := startFakeMCP(t, bin, "beta", "beta-token")

	inv := &memMCP{services: map[string]store.Service{
		"alpha-id": {
			ID: "alpha-id", Name: "alpha", Kind: "mcp",
			BaseURL: alphaURL, AuthHeaderName: "Authorization", AuthHeaderType: "Bearer",
			UpstreamToken: "alpha-token", Health: store.HealthHealthy,
		},
		"beta-id": {
			ID: "beta-id", Name: "beta", Kind: "mcp",
			BaseURL: betaURL, AuthHeaderName: "Authorization", AuthHeaderType: "Bearer",
			UpstreamToken: "beta-token", Health: store.HealthHealthy,
		},
	}}
	proxy := mcp.NewProxy(inv, "")
	authMw := &auth.DemoAuth{}
	authMw.SetKeys([]store.ClientKey{{
		KeyValue: "fleet-key", Label: "fleet", Scope: store.ScopeFleet, AllowedTools: []string{"alpha.demo_info"},
	}})
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", authMw.RequireClientKey(proxy.Handle))
	mux.HandleFunc("/mcp/", authMw.RequireClientKey(proxy.Handle))

	listBody, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/list",
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(listBody))
	req.Header.Set("Authorization", "Bearer fleet-key")
	req.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("fleet tools/list: %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"name":"alpha.demo_info"`) {
		t.Fatalf("expected authorized tool, got %s", body)
	}
	if strings.Contains(body, `"name":"beta.demo_info"`) {
		t.Fatalf("unexpected unauthorized tool, got %s", body)
	}

	callBody, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 2, "method": "tools/call",
		"params": map[string]any{"name": "beta.demo_info", "arguments": map[string]any{}},
	})
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(callBody))
	req2.Header.Set("Authorization", "Bearer fleet-key")
	req2.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec2, req2)
	if !strings.Contains(rec2.Body.String(), "non autorisé") {
		t.Fatalf("expected authorization failure, got %s", rec2.Body.String())
	}
}

func TestCircuitBreakerOpensAfterRepeatedBackendFailures(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"boom"}`, http.StatusBadGateway)
	}))
	t.Cleanup(up.Close)

	inv := &memMCP{services: map[string]store.Service{
		"bad-id": {
			ID: "bad-id", Name: "bad", Kind: "mcp",
			BaseURL: up.URL, AuthHeaderName: "Authorization", AuthHeaderType: "Bearer",
			UpstreamToken: "t", Health: store.HealthHealthy,
		},
	}}
	proxy := mcp.NewProxy(inv, "")
	authMw := &auth.DemoAuth{}
	authMw.SetKeys([]store.ClientKey{{KeyValue: "fleet-key", Label: "fleet", Scope: store.ScopeFleet}})
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp/", authMw.RequireClientKey(proxy.Handle))

	callBody, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "demo_info", "arguments": map[string]any{}},
	})
	for i := 0; i < 3; i++ {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/mcp/bad", bytes.NewReader(callBody))
		req.Header.Set("Authorization", "Bearer fleet-key")
		req.Header.Set("Content-Type", "application/json")
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadGateway {
			t.Fatalf("attempt %d expected 502, got %d %s", i+1, rec.Code, rec.Body.String())
		}
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/mcp/bad", bytes.NewReader(callBody))
	req.Header.Set("Authorization", "Bearer fleet-key")
	req.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected breaker-open 503, got %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "circuit breaker MCP ouvert") {
		t.Fatalf("expected breaker message, got %s", rec.Body.String())
	}
	svc := inv.services["bad-id"]
	if svc.SuspendedUntil == nil || !time.Now().Before(*svc.SuspendedUntil) {
		t.Fatalf("expected suspended service, got %+v", svc)
	}
}

func buildFakeMCP(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("caller")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "../../.."))
	src := filepath.Join(root, "fake-mcp")
	out := filepath.Join(t.TempDir(), "fake-mcp")
	cmd := exec.Command("go", "build", "-o", out, ".")
	cmd.Dir = src
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fake-mcp: %v\n%s", err, b)
	}
	return out
}

func startFakeMCP(t *testing.T, bin, name, token string) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(l.Addr().String())
	_ = l.Close()
	addr := ":" + port
	cmd := exec.Command(bin)
	cmd.Env = append(os.Environ(),
		"LISTEN_ADDR="+addr,
		"FAKE_MCP_NAME="+name,
		"FAKE_MCP_TOKEN="+token,
		"FAKE_MCP_STREAM=true",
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
	base := "http://127.0.0.1" + addr
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := http.Get(base + "/healthz")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == 200 {
				return base
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("fake-mcp not healthy")
	return base
}
