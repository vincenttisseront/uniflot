package admin_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestChatUserStopRefused(t *testing.T) {
	a := &auth.Auth{Secret: []byte("rbac-secret")}
	tok, _, ok := a.IssueOIDCSession("chat-user", store.RoleChat)
	if !ok {
		t.Fatal("session")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/stop", a.RequireRoles(func(w http.ResponseWriter, r *http.Request) {
		role := store.Role(r.Header.Get("X-Uniflot-Role"))
		if !auth.CanRemoteControl(role) {
			http.Error(w, `{"error":"arrêt et pilotage refusés pour un utilisateur du chat"}`, http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusOK)
	}, store.RoleAdmin, store.RoleOperator, store.RoleChat))

	req := httptest.NewRequest(http.MethodPost, "/stop", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("want 403 got %d body=%s", rr.Code, rr.Body.String())
	}
	var body map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &body)
	if body["error"] == nil {
		t.Fatal("expected error message")
	}

	// Operator is allowed by CanRemoteControl (connector may still be stub).
	tokOp, _, ok := a.IssueOIDCSession("op", store.RoleOperator)
	if !ok {
		t.Fatal("op session")
	}
	req2 := httptest.NewRequest(http.MethodPost, "/stop", nil)
	req2.Header.Set("Authorization", "Bearer "+tokOp)
	rr2 := httptest.NewRecorder()
	mux.ServeHTTP(rr2, req2)
	if rr2.Code != http.StatusOK {
		t.Fatalf("operator want 200 got %d", rr2.Code)
	}
}
