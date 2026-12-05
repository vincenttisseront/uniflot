package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
)

func TestHandleAuthOptionsBootstrapFlag(t *testing.T) {
	a := &API{
		Auth:     &auth.Auth{Secret: []byte("sess"), LocalAuthEnabled: true},
		EnvLabel: "test",
	}
	req := httptest.NewRequest(http.MethodGet, "/api/admin/auth/options", nil)
	rr := httptest.NewRecorder()
	a.handleAuthOptions(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status=%d", rr.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["local_enabled"] != true {
		t.Fatalf("local_enabled=%v", body["local_enabled"])
	}
	// No store → bootstrap_admin false
	if body["bootstrap_admin"] != false {
		t.Fatalf("bootstrap_admin=%v want false without store", body["bootstrap_admin"])
	}
}

func TestHandleBootstrapAdminRejectsWhenDisabled(t *testing.T) {
	a := &API{Auth: &auth.Auth{Secret: []byte("sess"), LocalAuthEnabled: false}}
	req := httptest.NewRequest(http.MethodPost, "/api/admin/auth/bootstrap", strings.NewReader(`{"username":"admin","password":"password1"}`))
	rr := httptest.NewRecorder()
	a.handleBootstrapAdmin(rr, req)
	if rr.Code != http.StatusConflict && rr.Code != http.StatusBadRequest {
		t.Fatalf("want 409/400 got %d body=%s", rr.Code, rr.Body.String())
	}
}
