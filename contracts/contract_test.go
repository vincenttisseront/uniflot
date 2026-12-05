// Package contracts is the public Uniflot integrator sandbox suite (lot 20 #20).
//
// Run against a live gateway:
//
//	UNIFLOT_BASE_URL=http://localhost:8080 UNIFLOT_API_KEY=demo-client-key go test -count=1 ./...
//
// Or via Compose:
//
//	docker compose --profile contracts run --rm contracts
package contracts

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func baseURL(t *testing.T) string {
	t.Helper()
	u := strings.TrimRight(envOr("UNIFLOT_BASE_URL", "http://localhost:8080"), "/")
	return u
}

func apiKey(t *testing.T) string {
	t.Helper()
	k := envOr("UNIFLOT_API_KEY", "demo-client-key")
	if k == "" {
		t.Fatal("UNIFLOT_API_KEY required")
	}
	return k
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func client() *http.Client {
	return &http.Client{Timeout: 20 * time.Second}
}

func doJSON(t *testing.T, method, url, key string, body any, headers map[string]string) (int, http.Header, map[string]any, []byte) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, rdr)
	if err != nil {
		t.Fatal(err)
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := client().Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var parsed map[string]any
	if len(raw) > 0 && (raw[0] == '{' || raw[0] == '[') {
		_ = json.Unmarshal(raw, &parsed)
	}
	return res.StatusCode, res.Header, parsed, raw
}

func TestHealthz(t *testing.T) {
	code, _, _, raw := doJSON(t, http.MethodGet, baseURL(t)+"/healthz", "", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("healthz status=%d body=%s", code, raw)
	}
}

func TestDiscoveryWellKnown(t *testing.T) {
	code, hdr, doc, raw := doJSON(t, http.MethodGet, baseURL(t)+"/.well-known/uniflot.json", "", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("discovery status=%d body=%s", code, raw)
	}
	if ct := hdr.Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("content-type=%q", ct)
	}
	if doc["name"] != "uniflot" {
		t.Fatalf("name=%v", doc["name"])
	}
	protocols, _ := doc["protocols"].(map[string]any)
	if protocols == nil {
		t.Fatalf("missing protocols: %s", raw)
	}
	oa, _ := protocols["openai_compatible"].(map[string]any)
	if oa["chat"] == nil || oa["auth_token"] == nil {
		t.Fatalf("openai_compatible incomplete: %#v", oa)
	}
	uni, _ := protocols["uniflot"].(map[string]any)
	if uni["ttl_tokens"] == nil {
		t.Fatalf("expected ttl_tokens in discovery: %#v", uni)
	}
}

func TestOpenAIModels(t *testing.T) {
	code, _, doc, raw := doJSON(t, http.MethodGet, baseURL(t)+"/v1/models", apiKey(t), nil, nil)
	if code != http.StatusOK {
		t.Fatalf("models status=%d body=%s", code, raw)
	}
	if doc["object"] != "list" && doc["data"] == nil {
		// Accept either OpenAI list shape or Uniflot-compatible payload with data[].
		t.Fatalf("unexpected models payload: %s", raw)
	}
}

func TestChatCompletions(t *testing.T) {
	code, hdr, doc, raw := doJSON(t, http.MethodPost, baseURL(t)+"/v1/chat/completions", apiKey(t), map[string]any{
		"model":  envOr("UNIFLOT_MODEL", "code"),
		"stream": false,
		"messages": []map[string]string{
			{"role": "user", "content": "contract-test ping"},
		},
	}, map[string]string{"X-Request-Id": "contract-chat-1"})
	if code != http.StatusOK {
		t.Fatalf("chat status=%d body=%s", code, raw)
	}
	if hdr.Get("X-Request-Id") != "contract-chat-1" {
		t.Fatalf("missing request id echo: %v", hdr.Get("X-Request-Id"))
	}
	if hdr.Get("X-Uniflot-Auth") != "api_key" {
		t.Fatalf("X-Uniflot-Auth=%q", hdr.Get("X-Uniflot-Auth"))
	}
	choices, _ := doc["choices"].([]any)
	if len(choices) == 0 && doc["message"] == nil {
		t.Fatalf("no choices: %s", raw)
	}
}

func TestEmbeddings(t *testing.T) {
	code, _, doc, raw := doJSON(t, http.MethodPost, baseURL(t)+"/v1/embeddings", apiKey(t), map[string]any{
		"model": envOr("UNIFLOT_EMBED_MODEL", "code"),
		"input": []string{"hello", "world"},
	}, nil)
	if code != http.StatusOK {
		t.Fatalf("embeddings status=%d body=%s", code, raw)
	}
	data, _ := doc["data"].([]any)
	if len(data) == 0 {
		t.Fatalf("no embedding data: %s", raw)
	}
}

func TestTTLTokenMintAndUse(t *testing.T) {
	code, _, mint, raw := doJSON(t, http.MethodPost, baseURL(t)+"/v1/auth/token", apiKey(t), map[string]any{
		"ttl_seconds": 300,
		"label":       "contract-suite",
	}, nil)
	if code != http.StatusOK {
		t.Fatalf("mint status=%d body=%s", code, raw)
	}
	tok, _ := mint["access_token"].(string)
	if tok == "" || strings.Count(tok, ".") != 2 {
		t.Fatalf("bad access_token: %v", mint["access_token"])
	}
	if mint["token_type"] != "Bearer" {
		t.Fatalf("token_type=%v", mint["token_type"])
	}

	code2, hdr, _, raw2 := doJSON(t, http.MethodPost, baseURL(t)+"/v1/chat/completions", tok, map[string]any{
		"model":  envOr("UNIFLOT_MODEL", "code"),
		"stream": false,
		"messages": []map[string]string{
			{"role": "user", "content": "ttl-contract"},
		},
	}, nil)
	if code2 != http.StatusOK {
		t.Fatalf("chat with ttl status=%d body=%s", code2, raw2)
	}
	if hdr.Get("X-Uniflot-Auth") != "ttl" {
		t.Fatalf("expected X-Uniflot-Auth=ttl got %q", hdr.Get("X-Uniflot-Auth"))
	}
}

func TestUnauthorized(t *testing.T) {
	code, _, _, _ := doJSON(t, http.MethodGet, baseURL(t)+"/v1/models", "definitely-not-a-key", nil, nil)
	if code != http.StatusUnauthorized {
		t.Fatalf("want 401 got %d", code)
	}
}

func TestOllamaTags(t *testing.T) {
	code, _, doc, raw := doJSON(t, http.MethodGet, baseURL(t)+"/api/tags", apiKey(t), nil, nil)
	if code != http.StatusOK {
		t.Fatalf("tags status=%d body=%s", code, raw)
	}
	if doc["models"] == nil {
		t.Fatalf("expected models in tags: %s", raw)
	}
}

// Example documents the env vars integrators must set.
func Example() {
	fmt.Println("UNIFLOT_BASE_URL=http://localhost:8080")
	fmt.Println("UNIFLOT_API_KEY=<client-key-or-minted-jwt>")
	// Output:
	// UNIFLOT_BASE_URL=http://localhost:8080
	// UNIFLOT_API_KEY=<client-key-or-minted-jwt>
}
