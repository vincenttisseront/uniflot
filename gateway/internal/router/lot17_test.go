package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestDrainFiresOnDrainHook(t *testing.T) {
	fleet := NewFleet()
	var gotID string
	var gotAdm store.AdmissionState
	fleet.OnDrain = func(serviceID string, admission store.AdmissionState) {
		gotID = serviceID
		gotAdm = admission
	}
	adm := fleet.Drain("svc-x")
	if gotID != "svc-x" || gotAdm != adm {
		t.Fatalf("hook got %q %q want svc-x %q", gotID, gotAdm, adm)
	}
}

func TestModelUnavailableHookOnOpenAI(t *testing.T) {
	proxy := NewProxy(nil)
	var fired atomic.Int32
	var gotModel string
	proxy.OnModelUnavailable = func(ctx context.Context, publicModel string) {
		gotModel = publicModel
		fired.Add(1)
	}
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	proxy.writeOpenAIRouteError(rr, req, ErrNoReplica, "code")
	if fired.Load() != 1 || gotModel != "code" {
		t.Fatalf("hook fired=%d model=%q", fired.Load(), gotModel)
	}
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("status %d", rr.Code)
	}
}

func TestModelUnavailableHookOnOllama(t *testing.T) {
	proxy := NewProxy(nil)
	var fired atomic.Int32
	proxy.OnModelUnavailable = func(ctx context.Context, publicModel string) {
		fired.Add(1)
	}
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/chat", nil)
	proxy.writeRouteError(rr, req, ErrNoReplica, "redaction")
	if fired.Load() != 1 {
		t.Fatalf("expected hook, got %d", fired.Load())
	}
}
