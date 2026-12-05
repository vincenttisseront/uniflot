package router_test

import (
	"bytes"
	"context"
	"encoding/base64"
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
	"testing"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
	"github.com/vincenttisseront/uniflot/gateway/internal/mcp"
	"github.com/vincenttisseront/uniflot/gateway/internal/router"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestExtractOpenAIImagesBase64(t *testing.T) {
	png := base64.StdEncoding.EncodeToString([]byte{0x89, 0x50, 0x4e, 0x47})
	raw, _ := json.Marshal([]map[string]any{
		{"type": "text", "text": "what is this?"},
		{"type": "image_url", "image_url": map[string]any{"url": "data:image/png;base64," + png}},
	})
	parsed, has, err := router.ExtractOpenAIImages(raw)
	if err != nil || !has {
		t.Fatalf("extract: has=%v err=%v", has, err)
	}
	if parsed.Text != "what is this?" || len(parsed.Images) != 1 || parsed.Images[0].Base64 != png {
		t.Fatalf("parsed %#v", parsed)
	}
}

func TestModelSupportsVisionFromShow(t *testing.T) {
	show := []byte(`{"capabilities":["completion","vision"],"details":{"family":"llava","families":["llava"]}}`)
	if !router.ModelSupportsVision(show, "x") {
		t.Fatal("expected vision from capabilities")
	}
	no := []byte(`{"capabilities":["completion"],"details":{"family":"llama","families":["llama"]}}`)
	if router.ModelSupportsVision(no, "code:latest") {
		t.Fatal("code should not be vision")
	}
	if !router.ModelSupportsVision(no, "llava:7b") {
		t.Fatal("name heuristic should allow llava")
	}
}

func TestOpenAIVisionPassthroughAndReject(t *testing.T) {
	fakeBin := buildFakeOllama(t)
	aURL, _ := startFake(t, fakeBin, "A", "token-a", "code:latest,llava:latest", "5")

	svc := store.Service{
		ID: "svc-a", Name: "ollama", BaseURL: aURL,
		AuthHeaderName: "Authorization", AuthHeaderType: "Bearer",
		UpstreamToken: "token-a", Capacity: 4, Health: store.HealthHealthy,
		DesiredState: store.DesiredAdmitting, Weight: 1, Priority: 100,
	}
	inv := router.NewMemoryInventory(
		[]store.Service{svc},
		[]store.ModelReplica{
			{ServiceID: "svc-a", PublicName: "code:latest", UpstreamName: "code:latest", Digest: "sha256:x"},
			{ServiceID: "svc-a", PublicName: "llava:latest", UpstreamName: "llava:latest", Digest: "sha256:y"},
		},
	)
	fleet := router.NewFleet()
	fleet.EnsureService("svc-a", store.DesiredAdmitting)
	proxy := router.NewProxy(&router.Selector{Store: inv, Fleet: fleet, Policy: inv})

	authMw := &auth.DemoAuth{ClientAPIKey: "k"}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/chat/completions", authMw.RequireClientKey(proxy.HandleOpenAIChatCompletions))

	png := base64.StdEncoding.EncodeToString([]byte("fake-png-bytes-for-test-image-data"))
	mkBody := func(model string) []byte {
		b, _ := json.Marshal(map[string]any{
			"model":  model,
			"stream": false,
			"messages": []map[string]any{{
				"role": "user",
				"content": []map[string]any{
					{"type": "text", "text": "describe"},
					{"type": "image_url", "image_url": map[string]any{"url": "data:image/png;base64," + png}},
				},
			}},
		})
		return b
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(mkBody("code")))
	req.Header.Set("Authorization", "Bearer k")
	req.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 reject, got %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Uniflot-Vision") != "unsupported" {
		t.Fatalf("vision header %q", rec.Header().Get("X-Uniflot-Vision"))
	}
	if !strings.Contains(rec.Body.String(), "vision_unsupported") {
		t.Fatalf("body %s", rec.Body.String())
	}

	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(mkBody("llava")))
	req2.Header.Set("Authorization", "Bearer k")
	req2.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec2, req2)
	if rec2.Code != 200 {
		t.Fatalf("vision chat: %d %s", rec2.Code, rec2.Body.String())
	}
	if rec2.Header().Get("X-Uniflot-Vision") != "passthrough" {
		t.Fatalf("vision header %q", rec2.Header().Get("X-Uniflot-Vision"))
	}
	if got := rec2.Header().Get("X-Uniflot-OpenAI-Compat"); !strings.Contains(got, "vision") {
		t.Fatalf("compat %q", got)
	}

	last, err := http.Get(aURL + "/debug/last-chat")
	if err != nil {
		t.Fatal(err)
	}
	defer last.Body.Close()
	raw, _ := io.ReadAll(last.Body)
	if !strings.Contains(string(raw), `"images"`) || !strings.Contains(string(raw), png) {
		t.Fatalf("upstream missing images: %s", raw)
	}
}

func TestOpenAIMCPToolsInjectAndExecute(t *testing.T) {
	fakeBin := buildFakeOllama(t)
	aURL, _ := startFake(t, fakeBin, "A", "token-a", "code:latest", "5")

	mcpBin := buildFakeMCPLot19(t)
	mcpURL := startFakeMCPLot19(t, mcpBin, "demo-readonly", "mcp-token")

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
	proxy := router.NewProxy(&router.Selector{Store: inv, Fleet: fleet, Policy: inv})

	mcpInv := &lot19MCPInv{services: map[string]store.Service{
		"demo-readonly": {
			ID: "mcp-1", Name: "demo-readonly", Kind: "mcp", BaseURL: mcpURL,
			AuthHeaderName: "Authorization", AuthHeaderType: "Bearer",
			UpstreamToken: "mcp-token", Health: store.HealthHealthy,
			MCPProtocolVersion: mcp.ProtocolVersion,
		},
	}}
	mcpProxy := mcp.NewProxy(mcpInv, "")
	proxy.MCP = mcpProxy

	authMw := &auth.Auth{ClientAPIKey: "k"}
	authMw.ForceKey("k", auth.ClientKeyInfo{
		ID: "k1", Label: "test", Scope: store.ScopeFleet, Status: store.KeyActive,
		AllowedServices: []string{"demo-readonly"},
	})
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/chat/completions", authMw.RequireClientKey(proxy.HandleOpenAIChatCompletions))
	mux.HandleFunc("/v1/mcp/tools", authMw.RequireClientKey(mcpProxy.HandleOpenAIToolsList))

	recList := httptest.NewRecorder()
	reqList := httptest.NewRequest(http.MethodGet, "/v1/mcp/tools", nil)
	reqList.Header.Set("Authorization", "Bearer k")
	mux.ServeHTTP(recList, reqList)
	if recList.Code != 200 {
		t.Fatalf("list tools: %d %s", recList.Code, recList.Body.String())
	}
	if !strings.Contains(recList.Body.String(), "demo_info") {
		t.Fatalf("expected demo_info in %s", recList.Body.String())
	}

	body, _ := json.Marshal(map[string]any{
		"model":  "code",
		"stream": false,
		"messages": []map[string]string{
			{"role": "user", "content": "use mcp please"},
		},
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer k")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Uniflot-MCP-Tools", "1")
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("mcp tools chat: %d %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("X-Uniflot-OpenAI-Compat"); !strings.Contains(got, "mcp_tools") {
		t.Fatalf("compat %q", got)
	}
	mcpHdr := rec.Header().Get("X-Uniflot-MCP-Tools")
	if !strings.Contains(mcpHdr, "injected=") || !strings.Contains(mcpHdr, "executed=") {
		t.Fatalf("mcp header %q", mcpHdr)
	}
	var out struct {
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Choices) != 1 || out.Choices[0].FinishReason != "stop" {
		t.Fatalf("expected final stop after MCP execute, got %#v body=%s", out, rec.Body.String())
	}
	if !strings.Contains(out.Choices[0].Message.Content, "after tool results") {
		t.Fatalf("expected post-tool content, got %q", out.Choices[0].Message.Content)
	}
}

type lot19MCPInv struct {
	services map[string]store.Service
	audit    []store.MCPToolCall
}

func (m *lot19MCPInv) GetMCPServiceByName(_ context.Context, name string) (store.Service, error) {
	s, ok := m.services[name]
	if !ok {
		return store.Service{}, router.ErrNotFound
	}
	return s, nil
}
func (m *lot19MCPInv) ListMCPServices(context.Context) ([]store.Service, error) {
	out := make([]store.Service, 0, len(m.services))
	for _, s := range m.services {
		out = append(out, s)
	}
	return out, nil
}
func (m *lot19MCPInv) UpdateServiceSuspension(_ context.Context, id string, until *time.Time, failures int) error {
	s := m.services[idName(m, id)]
	s.SuspendedUntil = until
	s.ConsecutiveFailures = failures
	m.services[s.Name] = s
	return nil
}
func (m *lot19MCPInv) UpdateServiceHealth(_ context.Context, id string, health store.HealthStatus, _ string, _ time.Time) error {
	s := m.services[idName(m, id)]
	s.Health = health
	m.services[s.Name] = s
	return nil
}
func (m *lot19MCPInv) UpdateMCPProtocolVersion(_ context.Context, id, version string) error {
	s := m.services[idName(m, id)]
	s.MCPProtocolVersion = version
	m.services[s.Name] = s
	return nil
}
func (m *lot19MCPInv) AddMCPToolCall(_ context.Context, call store.MCPToolCall) (store.MCPToolCall, error) {
	m.audit = append(m.audit, call)
	return call, nil
}

func idName(m *lot19MCPInv, id string) string {
	for name, s := range m.services {
		if s.ID == id || name == id {
			return s.Name
		}
	}
	return id
}

func buildFakeMCPLot19(t *testing.T) string {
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

func startFakeMCPLot19(t *testing.T, bin, name, token string) string {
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
			_ = resp.Body.Close()
			if resp.StatusCode == 200 {
				return base
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("fake-mcp not healthy")
	return base
}
