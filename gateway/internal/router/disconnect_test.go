package router_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/router"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestClientDisconnectReleasesSeat(t *testing.T) {
	fakeBin := buildFakeOllama(t)
	aURL, _ := startFake(t, fakeBin, "A", "token-a", "code:latest", "80")

	svc := store.Service{
		ID: "svc-a", BaseURL: aURL,
		AuthHeaderName: "Authorization", AuthHeaderType: "Bearer",
		UpstreamToken: "token-a", Capacity: 2, Health: store.HealthHealthy,
		DesiredState: store.DesiredAdmitting, Weight: 1, Priority: 100,
	}
	inv := router.NewMemoryInventory(
		[]store.Service{svc},
		[]store.ModelReplica{{ServiceID: "svc-a", PublicName: "code:latest", UpstreamName: "code:latest"}},
	)
	fleet := router.NewFleet()
	fleet.EnsureService("svc-a", store.DesiredAdmitting)
	sel := &router.Selector{Store: inv, Fleet: fleet}
	proxy := router.NewProxy(sel)

	ctx, cancel := context.WithCancel(context.Background())
	body := []byte(`{"model":"code","prompt":"x","stream":true}`)
	req := httptest.NewRequest(http.MethodPost, "/api/generate", bytes.NewReader(body)).WithContext(ctx)
	rec := httptest.NewRecorder()

	done := make(chan struct{})
	go func() {
		defer close(done)
		proxy.HandleGenerate(rec, req)
	}()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if fleet.ActiveCount("svc-a") == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if fleet.ActiveCount("svc-a") != 1 {
		t.Fatal("expected active seat")
	}
	cancel()
	<-done

	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if fleet.ActiveCount("svc-a") == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("seat not released after disconnect, active=%d", fleet.ActiveCount("svc-a"))
}
