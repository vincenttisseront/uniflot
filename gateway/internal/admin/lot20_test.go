package admin

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestPublicMintTokenHandler(t *testing.T) {
	a := &auth.Auth{Secret: []byte("lot20-mint-secret")}
	a.ForceKey("parent-raw", auth.ClientKeyInfo{
		ID: "kid-1", Label: "CI", Scope: store.ScopeFleet, Status: store.KeyActive,
	})

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/auth/token", a.RequireClientKey(a.HandleMintToken))

	body, _ := json.Marshal(map[string]any{"ttl_seconds": 180, "label": "gha-job"})
	req := httptest.NewRequest(http.MethodPost, "/v1/auth/token", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer parent-raw")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	tok, _ := resp["access_token"].(string)
	if tok == "" || !auth.LooksLikeJWT(tok) {
		t.Fatalf("access_token=%v", resp["access_token"])
	}
	if int(resp["expires_in"].(float64)) != 180 {
		t.Fatalf("expires_in=%v", resp["expires_in"])
	}

	// Use minted JWT against a protected route.
	mux.HandleFunc("/v1/models", a.RequireClientKey(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	req2 := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	req2.Header.Set("Authorization", "Bearer "+tok)
	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusNoContent {
		t.Fatalf("jwt auth status=%d", rec2.Code)
	}
	if rec2.Header().Get("X-Uniflot-Auth") != "ttl" {
		t.Fatalf("auth header=%q", rec2.Header().Get("X-Uniflot-Auth"))
	}
}
