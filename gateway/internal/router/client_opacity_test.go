package router_test

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
	"github.com/vincenttisseront/uniflot/gateway/internal/router"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestRewriteOpenAISSEModel(t *testing.T) {
	t.Parallel()

	chunk := []byte(`data: {"id":"chatcmpl-1","object":"chat.completion.chunk","model":"llama3:8b","choices":[{"index":0,"delta":{"content":"hi"}}]}` + "\n\n")
	got := router.RewriteOpenAISSEModel(chunk, "auto")
	if !bytes.Contains(got, []byte(`"model":"auto"`)) {
		t.Fatalf("expected model auto, got %s", got)
	}
	if bytes.Contains(got, []byte("llama3:8b")) {
		t.Fatalf("upstream model leaked: %s", got)
	}
	if !bytes.HasPrefix(got, []byte("data: {")) {
		t.Fatalf("expected data prefix, got %s", got)
	}
	if !bytes.HasSuffix(got, []byte("\n\n")) {
		t.Fatalf("expected trailing newlines preserved, got %q", got)
	}

	done := []byte("data: [DONE]\n\n")
	if !bytes.Equal(router.RewriteOpenAISSEModel(done, "auto"), done) {
		t.Fatalf("[DONE] must be unchanged")
	}

	plain := []byte("event: ping\n\n")
	if !bytes.Equal(router.RewriteOpenAISSEModel(plain, "auto"), plain) {
		t.Fatalf("non-JSON SSE must be unchanged")
	}

	noModel := []byte(`data: {"id":"x","choices":[]}` + "\n")
	if !bytes.Equal(router.RewriteOpenAISSEModel(noModel, "auto"), noModel) {
		t.Fatalf("JSON without model must be unchanged")
	}

	rawJSON := []byte(`{"model":"secret-host/model","object":"chat.completion.chunk"}`)
	rewritten := router.RewriteOpenAISSEModel(rawJSON, "code")
	if !bytes.Contains(rewritten, []byte(`"model":"code"`)) {
		t.Fatalf("raw JSON rewrite failed: %s", rewritten)
	}
}

func TestSanitizeUpstreamError(t *testing.T) {
	t.Parallel()

	cases := []struct {
		in      string
		mustNot []string
		must    []string
	}{
		{
			in:      `Post "http://gpu-01.lab.local:11434/api/chat": dial tcp 10.0.0.5:11434: connection refused`,
			mustNot: []string{"gpu-01.lab.local", "10.0.0.5", "http://"},
			must:    []string{"[redacted]", "connection refused"},
		},
		{
			in:      `upstream base_url=https://ollama.internal/v1 failed`,
			mustNot: []string{"ollama.internal", "https://"},
			must:    []string{"base_url=[redacted]"},
		},
		{
			in:      `model not found`,
			mustNot: nil,
			must:    []string{"model not found"},
		},
	}
	for _, tc := range cases {
		got := router.SanitizeUpstreamError(tc.in)
		for _, bad := range tc.mustNot {
			if strings.Contains(got, bad) {
				t.Fatalf("sanitize(%q)=%q still contains %q", tc.in, got, bad)
			}
		}
		for _, want := range tc.must {
			if !strings.Contains(got, want) {
				t.Fatalf("sanitize(%q)=%q missing %q", tc.in, got, want)
			}
		}
	}
}

func TestRewriteSSEModelReader(t *testing.T) {
	t.Parallel()

	upstream := strings.Join([]string{
		`data: {"id":"1","model":"upstream-a","choices":[{"delta":{"content":"a"}}]}`,
		``,
		`data: {"id":"1","model":"upstream-a","choices":[{"delta":{"content":"b"}}]}`,
		``,
		`data: [DONE]`,
		``,
		``,
	}, "\n")

	// Feed in tiny chunks so buffering across Read calls is exercised.
	src := &chunkReader{data: []byte(upstream), size: 17}
	r := router.NewRewriteSSEModelReader(src, "auto")
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, []byte("upstream-a")) {
		t.Fatalf("upstream model leaked through reader: %s", out)
	}
	if !bytes.Contains(out, []byte(`"model":"auto"`)) {
		t.Fatalf("expected rewritten model, got %s", out)
	}
	if !bytes.Contains(out, []byte("data: [DONE]")) {
		t.Fatalf("expected [DONE] preserved, got %s", out)
	}
	if c := bytes.Count(out, []byte(`"model":"auto"`)); c != 2 {
		t.Fatalf("expected 2 rewritten chunks, got %d in %s", c, out)
	}
}

func TestRewriteSSEModelReaderEmptyModelPassthrough(t *testing.T) {
	t.Parallel()
	src := strings.NewReader("data: {\"model\":\"x\"}\n\n")
	r := router.NewRewriteSSEModelReader(src, "")
	if _, ok := r.(*router.RewriteSSEModelReader); ok {
		t.Fatal("empty logical model should return underlying reader")
	}
}

func TestClientOpaqueHeaders(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	rec.Header().Set("X-Uniflot-Service", "svc-1")
	rec.Header().Set("X-Uniflot-Host", "gpu-01")
	rec.Header().Set("X-Uniflot-Upstream-Kind", "openai")
	rec.Header().Set("X-Uniflot-Canary", "1")
	rec.Header().Set("X-Uniflot-Shadow", "1")
	rec.Header().Set("X-Uniflot-Desired", "running")
	rec.Header().Set("X-Uniflot-Admission", "admitting")
	rec.Header().Set("X-Uniflot-Request", "req_keep")

	router.ClientOpaqueHeaders(rec)
	for _, h := range router.OperatorOnlyResponseHeaders {
		if rec.Header().Get(h) != "" {
			t.Fatalf("expected %s stripped, got %q", h, rec.Header().Get(h))
		}
	}
	if rec.Header().Get("X-Uniflot-Request") != "req_keep" {
		t.Fatalf("correlation id must be kept")
	}

	router.WriteClientSafeHeaders(rec, "req_new")
	if rec.Header().Get("X-Uniflot-Request") != "req_new" {
		t.Fatalf("safe headers should set request id")
	}
}

func TestIsOperatorSession(t *testing.T) {
	t.Parallel()

	admin := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	admin.Header.Set("X-Uniflot-Role", string(store.RoleAdmin))
	if !router.IsOperatorSession(admin) {
		t.Fatal("admin role should be operator session")
	}

	op := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	op.Header.Set("X-Uniflot-Role", string(store.RoleOperator))
	if !router.IsOperatorSession(op) {
		t.Fatal("operator role should be operator session")
	}

	consoleChat := httptest.NewRequest(http.MethodPost, "/api/admin/chat/completions", nil)
	if !router.IsOperatorSession(consoleChat) {
		t.Fatal("admin chat path should be operator session")
	}

	client := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	client = client.WithContext(auth.ContextWithClientKey(client.Context(), &auth.ClientKeyInfo{
		ID: "key-1", Label: "app", Scope: store.ScopeFleet, Status: store.KeyActive,
	}))
	if router.IsOperatorSession(client) {
		t.Fatal("bearer client API key must not be operator session")
	}

	chatRole := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	chatRole.Header.Set("X-Uniflot-Role", string(store.RoleChat))
	if router.IsOperatorSession(chatRole) {
		t.Fatal("chat role on /v1 must not see topology")
	}
}

type chunkReader struct {
	data []byte
	off  int
	size int
}

func (c *chunkReader) Read(p []byte) (int, error) {
	if c.off >= len(c.data) {
		return 0, io.EOF
	}
	n := c.size
	if n <= 0 {
		n = 1
	}
	if n > len(p) {
		n = len(p)
	}
	if c.off+n > len(c.data) {
		n = len(c.data) - c.off
	}
	copy(p, c.data[c.off:c.off+n])
	c.off += n
	return n, nil
}
