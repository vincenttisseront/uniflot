package auth_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
	"github.com/vincenttisseront/uniflot/gateway/internal/quota"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestClientQuotaReturns429BeforeHandler(t *testing.T) {
	a := &auth.Auth{Secret: []byte("test-secret")}
	a.SetKeys([]store.ClientKey{{
		ID: "id-q", Label: "quota", KeyValue: "quota-key", Scope: store.ScopeFleet,
		Status: store.KeyActive, RPMLimit: 2,
	}})
	lim := quota.New()
	hits := 0
	h := a.RequireClientKeyQuota(lim, nil, func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`ok`))
	})
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Authorization", "Bearer quota-key")
		rr := httptest.NewRecorder()
		h(rr, req)
		if rr.Code != 200 {
			t.Fatalf("req %d: want 200 got %d", i+1, rr.Code)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer quota-key")
	rr := httptest.NewRecorder()
	h(rr, req)
	if rr.Code != http.StatusTooManyRequests {
		t.Fatalf("3rd want 429 got %d body=%s", rr.Code, rr.Body.String())
	}
	var body map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &body)
	if body["kind"] != "client_quota" {
		t.Fatalf("kind=%v", body["kind"])
	}
	if hits != 2 {
		t.Fatalf("handler should run twice only, got %d", hits)
	}
}

func TestSuspendedKeyRefused(t *testing.T) {
	a := &auth.Auth{Secret: []byte("test-secret")}
	a.SetKeys([]store.ClientKey{{
		ID: "id-s", Label: "susp", KeyValue: "susp-key", Scope: store.ScopeFleet,
		Status: store.KeySuspended,
	}})

	called := false
	h := a.RequireClientKeyQuota(quota.New(), nil, func(w http.ResponseWriter, r *http.Request) {
		called = true
	})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer susp-key")
	rr := httptest.NewRecorder()
	h(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("want 403 got %d", rr.Code)
	}
	if called {
		t.Fatal("handler must not run")
	}
}

func TestKeyIPRestrictionRefused(t *testing.T) {
	a := &auth.Auth{Secret: []byte("test-secret")}
	a.SetKeys([]store.ClientKey{{
		ID: "id-ip", Label: "ip", KeyValue: "ip-key", Scope: store.ScopeFleet,
		Status: store.KeyActive, AllowedCIDRs: []string{"10.0.0.0/24"},
	}})
	called := false
	h := a.RequireClientKeyQuota(quota.New(), nil, func(w http.ResponseWriter, r *http.Request) {
		called = true
	})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	req.Header.Set("Authorization", "Bearer ip-key")
	rr := httptest.NewRecorder()
	h(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("want 403 got %d", rr.Code)
	}
	var body map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &body)
	if body["kind"] != "ip_forbidden" {
		t.Fatalf("kind=%v", body["kind"])
	}
	if called {
		t.Fatal("handler must not run")
	}
}

func TestKeyScheduleRestrictionRefused(t *testing.T) {
	a := &auth.Auth{
		Secret: []byte("test-secret"),
		Now: func() time.Time {
			return time.Date(2026, 12, 7, 21, 0, 0, 0, time.UTC) // Monday 21:00 UTC
		},
	}
	a.SetKeys([]store.ClientKey{{
		ID: "id-win", Label: "window", KeyValue: "window-key", Scope: store.ScopeFleet,
		Status: store.KeyActive, AllowedWindows: []string{"mon-fri@08:00-18:00"},
	}})
	called := false
	h := a.RequireClientKeyQuota(quota.New(), nil, func(w http.ResponseWriter, r *http.Request) {
		called = true
	})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	req.Header.Set("Authorization", "Bearer window-key")
	rr := httptest.NewRecorder()
	h(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("want 403 got %d", rr.Code)
	}
	var body map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &body)
	if body["kind"] != "schedule_forbidden" {
		t.Fatalf("kind=%v", body["kind"])
	}
	if called {
		t.Fatal("handler must not run")
	}
}

func TestChatRoleCannotPassRemoteControlHelper(t *testing.T) {
	if auth.CanRemoteControl(store.RoleChat) {
		t.Fatal("chat must not remote control")
	}
	if auth.CanManageKeys(store.RoleOperator) {
		t.Fatal("operator must not manage keys")
	}
	if !auth.CanOperateFleet(store.RoleOperator) {
		t.Fatal("operator can operate fleet")
	}
}

func TestSessionRoles(t *testing.T) {
	a := &auth.Auth{Secret: []byte("sess"), LocalAuthEnabled: true, DemoAdminUser: "admin", DemoAdminPassword: "pw"}
	tok, sess, _, ok := a.LoginLocal(context.Background(), "admin", "pw")
	if !ok || sess.Role != store.RoleAdmin {
		t.Fatalf("login failed sess=%+v", sess)
	}
	parsed, ok := a.ParseSession(tok)
	if !ok || parsed.User != "admin" {
		t.Fatal("parse failed")
	}
	oidcTok, oidcSess, ok := a.IssueOIDCSession("oidc-user", store.RoleOperator)
	if !ok || oidcSess.Via != "oidc" {
		t.Fatal("oidc session")
	}
	if _, ok := a.ParseSession(oidcTok); !ok {
		t.Fatal("oidc parse")
	}
}

func TestBootstrapRequiresLocalAuthAndStore(t *testing.T) {
	a := &auth.Auth{Secret: []byte("sess"), LocalAuthEnabled: false}
	if a.NeedsBootstrapAdmin(context.Background()) {
		t.Fatal("bootstrap must be off when local auth disabled")
	}
	_, _, msg, ok := a.BootstrapFirstAdmin(context.Background(), "admin", "password1")
	if ok || msg == "" {
		t.Fatalf("expected failure without local auth, ok=%v msg=%q", ok, msg)
	}

	a.LocalAuthEnabled = true
	if a.NeedsBootstrapAdmin(context.Background()) {
		t.Fatal("bootstrap must be off without store")
	}
	_, _, msg, ok = a.BootstrapFirstAdmin(context.Background(), "admin", "short")
	if ok || !strings.Contains(msg, "court") {
		t.Fatalf("expected short password error, ok=%v msg=%q", ok, msg)
	}
	_, _, msg, ok = a.BootstrapFirstAdmin(context.Background(), "admin", "password1")
	if ok || !strings.Contains(msg, "magasin") {
		t.Fatalf("expected store missing error, ok=%v msg=%q", ok, msg)
	}
}
