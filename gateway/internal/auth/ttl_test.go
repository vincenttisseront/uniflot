package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestMintAndResolveTTLToken(t *testing.T) {
	a := &Auth{Secret: []byte("test-session-secret"), Now: func() time.Time {
		return time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	}}
	a.ForceKey("parent-secret", ClientKeyInfo{
		ID: "key-parent", Label: "CI parent", Scope: store.ScopeFleet, Status: store.KeyActive,
	})

	tok, claims, err := a.MintTTLToken(ClientKeyInfo{
		ID: "key-parent", Label: "CI parent", Scope: store.ScopeFleet, Status: store.KeyActive,
	}, MintTTLOptions{TTL: 10 * time.Minute})
	if err != nil {
		t.Fatalf("mint: %v", err)
	}
	if !LooksLikeJWT(tok) {
		t.Fatalf("expected JWT shape, got %q", tok)
	}
	if claims.KeyID != "key-parent" || claims.Purpose != TTLTokenPurpose || claims.Iss != TTLTokenIssuer {
		t.Fatalf("claims: %+v", claims)
	}
	if claims.Exp != a.Now().Add(10*time.Minute).Unix() {
		t.Fatalf("exp=%d", claims.Exp)
	}

	info, ok := a.ResolveClientCredential(tok)
	if !ok || info.ID != "key-parent" {
		t.Fatalf("resolve jwt: ok=%v info=%+v", ok, info)
	}
	info2, ok := a.ResolveClientCredential("parent-secret")
	if !ok || info2.ID != "key-parent" {
		t.Fatalf("resolve raw: ok=%v info=%+v", ok, info2)
	}
}

func TestTTLTokenExpired(t *testing.T) {
	now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	a := &Auth{Secret: []byte("test-session-secret"), Now: func() time.Time { return now }}
	a.ForceKey("parent-secret", ClientKeyInfo{ID: "k1", Label: "k", Scope: store.ScopeFleet, Status: store.KeyActive})

	tok, _, err := a.MintTTLToken(ClientKeyInfo{ID: "k1", Scope: store.ScopeFleet}, MintTTLOptions{TTL: time.Minute, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	a.Now = func() time.Time { return now.Add(2 * time.Minute) }
	if _, err := a.ParseTTLToken(tok); err != ErrTTLExpired {
		t.Fatalf("want ErrTTLExpired, got %v", err)
	}
	if _, ok := a.ResolveClientCredential(tok); ok {
		t.Fatal("expired token must not resolve")
	}
}

func TestTTLTokenRejectsRevokedParent(t *testing.T) {
	a := &Auth{Secret: []byte("test-session-secret")}
	a.ForceKey("parent-secret", ClientKeyInfo{ID: "k1", Label: "k", Scope: store.ScopeFleet, Status: store.KeyActive})
	tok, _, err := a.MintTTLToken(ClientKeyInfo{ID: "k1", Scope: store.ScopeFleet}, MintTTLOptions{})
	if err != nil {
		t.Fatal(err)
	}
	a.ForceKey("parent-secret", ClientKeyInfo{ID: "k1", Label: "k", Scope: store.ScopeFleet, Status: store.KeyRevoked})
	// Revoked keys are skipped by SetKeys but ForceKey keeps them; Resolve still finds by id.
	info, ok := a.ResolveClientCredential(tok)
	if !ok || info.Status != store.KeyRevoked {
		t.Fatalf("expected revoked parent visible for middleware refusal, got ok=%v %+v", ok, info)
	}
}

func TestRequireClientKeyAcceptsTTL(t *testing.T) {
	a := &Auth{Secret: []byte("test-session-secret")}
	a.ForceKey("parent-secret", ClientKeyInfo{ID: "k1", Label: "k", Scope: store.ScopeFleet, Status: store.KeyActive})
	tok, _, err := a.MintTTLToken(ClientKeyInfo{ID: "k1", Scope: store.ScopeFleet}, MintTTLOptions{TTL: 5 * time.Minute})
	if err != nil {
		t.Fatal(err)
	}

	var saw string
	h := a.RequireClientKey(func(w http.ResponseWriter, r *http.Request) {
		info := ClientKeyFromContext(r.Context())
		if info == nil || info.ID != "k1" {
			t.Fatalf("context key: %+v", info)
		}
		saw = w.Header().Get("X-Uniflot-Auth")
		w.WriteHeader(http.StatusNoContent)
	})

	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	h(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if saw != "ttl" {
		t.Fatalf("X-Uniflot-Auth=%q", saw)
	}
}

func TestNormalizeTTL(t *testing.T) {
	if got := NormalizeTTL(0); got != DefaultTTL {
		t.Fatalf("default: %v", got)
	}
	if got := NormalizeTTL(10 * time.Second); got != MinTTL {
		t.Fatalf("min: %v", got)
	}
	if got := NormalizeTTL(48 * time.Hour); got != MaxTTL {
		t.Fatalf("max: %v", got)
	}
}
