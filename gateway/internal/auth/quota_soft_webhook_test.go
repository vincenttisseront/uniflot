package auth_test

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
	"github.com/vincenttisseront/uniflot/gateway/internal/quota"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestSoftQuotaNotifier(t *testing.T) {
	a := &auth.Auth{}
	a.SetKeys([]store.ClientKey{{
		ID: "k1", Label: "quota", KeyValue: "quota-key",
		Status: store.KeyActive, Scope: store.ScopeFleet, RPMLimit: 1,
	}})
	limiter := quota.New()
	var phases []string
	var mu atomic.Int32
	notify := func(info auth.ClientKeyInfo, phase string, waited bool) {
		phases = append(phases, phase)
		mu.Add(1)
	}
	h := a.RequireClientKeyQuotaSoftNotify(limiter, func() auth.SoftQuotaPolicy {
		return auth.SoftQuotaPolicy{Enabled: true, MaxWait: 50 * time.Millisecond}
	}, nil, notify, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	// First request consumes the RPM slot.
	req1 := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	req1.Header.Set("Authorization", "Bearer quota-key")
	rr1 := httptest.NewRecorder()
	h(rr1, req1)
	if rr1.Code != http.StatusOK {
		t.Fatalf("first status %d", rr1.Code)
	}

	// Second should soft-wait then either pass or exhaust quickly.
	req2 := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	req2.Header.Set("Authorization", "Bearer quota-key")
	rr2 := httptest.NewRecorder()
	h(rr2, req2)
	if mu.Load() < 1 {
		t.Fatalf("expected soft quota notify, phases=%v status=%d", phases, rr2.Code)
	}
}
