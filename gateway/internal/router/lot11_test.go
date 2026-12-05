package router_test

import (
	"context"
	"testing"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/router"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestStickySessionPrefersSameNode(t *testing.T) {
	hostA := "host-a"
	hostB := "host-b"
	svcA := store.Service{
		ID: "svc-a", HostID: &hostA, Capacity: 4, Health: store.HealthHealthy,
		DesiredState: store.DesiredAdmitting, Weight: 1, Priority: 100,
	}
	svcB := store.Service{
		ID: "svc-b", HostID: &hostB, Capacity: 4, Health: store.HealthHealthy,
		DesiredState: store.DesiredAdmitting, Weight: 1, Priority: 100,
	}
	inv := router.NewMemoryInventory(
		[]store.Service{svcA, svcB},
		[]store.ModelReplica{
			{ServiceID: "svc-a", PublicName: "code:latest", UpstreamName: "code:latest"},
			{ServiceID: "svc-b", PublicName: "code:latest", UpstreamName: "code:latest"},
		},
	)
	inv.SetHost(store.Host{ID: hostA, Name: "ubuntu-a", GPUVRAMMB: 24576, GPUVRAMFreeMB: 20480})
	inv.SetHost(store.Host{ID: hostB, Name: "ubuntu-b", GPUVRAMMB: 24576, GPUVRAMFreeMB: 8192})

	fleet := router.NewFleet()
	fleet.EnsureService("svc-a", store.DesiredAdmitting)
	fleet.EnsureService("svc-b", store.DesiredAdmitting)
	sticky := router.NewStickyStore(true, time.Hour)
	sel := &router.Selector{Store: inv, Fleet: fleet, Policy: inv, Hosts: inv, Sticky: sticky}

	req1, _, out1, err := sel.AcquireForModelRightsSticky(context.Background(), "code", router.ClientRights{Scope: store.ScopeFleet}, "conv-1")
	if err != nil {
		t.Fatal(err)
	}
	if out1.Status != router.StickyNew {
		t.Fatalf("first sticky status=%s want new", out1.Status)
	}
	first := req1.ServiceID
	fleet.Release(req1.ServiceID, req1.ID)

	// Load the sticky node so min_load alone would prefer the peer; sticky must still pin.
	for i := 0; i < 3; i++ {
		r, err := fleet.Acquire("code", []router.Candidate{
			{Service: store.Service{ID: first, Capacity: 4, Health: store.HealthHealthy}, Capacity: 4},
		})
		if err != nil {
			t.Fatal(err)
		}
		_ = r
	}

	req2, cand2, out2, err := sel.AcquireForModelRightsSticky(context.Background(), "code", router.ClientRights{Scope: store.ScopeFleet}, "conv-1")
	if err != nil {
		t.Fatal(err)
	}
	if out2.Status != router.StickyHit {
		t.Fatalf("second sticky status=%s want hit", out2.Status)
	}
	if req2.ServiceID != first || cand2.Service.ID != first {
		t.Fatalf("sticky miss: first=%s second=%s", first, req2.ServiceID)
	}
	fleet.Release(req2.ServiceID, req2.ID)
}

func TestStickyMissRemapsWhenPreferredDrained(t *testing.T) {
	svcA := store.Service{ID: "svc-a", Capacity: 2, Health: store.HealthHealthy, DesiredState: store.DesiredAdmitting}
	svcB := store.Service{ID: "svc-b", Capacity: 2, Health: store.HealthHealthy, DesiredState: store.DesiredAdmitting}
	inv := router.NewMemoryInventory(
		[]store.Service{svcA, svcB},
		[]store.ModelReplica{
			{ServiceID: "svc-a", PublicName: "code:latest", UpstreamName: "code:latest"},
			{ServiceID: "svc-b", PublicName: "code:latest", UpstreamName: "code:latest"},
		},
	)
	fleet := router.NewFleet()
	fleet.EnsureService("svc-a", store.DesiredAdmitting)
	fleet.EnsureService("svc-b", store.DesiredAdmitting)
	sticky := router.NewStickyStore(true, time.Hour)
	var failoverFrom, failoverTo string
	sel := &router.Selector{
		Store: inv, Fleet: fleet, Policy: inv, Sticky: sticky,
		OnStickyFailover: func(_, _, from, to string) {
			failoverFrom, failoverTo = from, to
		},
	}

	req1, _, _, err := sel.AcquireForModelRightsSticky(context.Background(), "code", router.ClientRights{Scope: store.ScopeFleet}, "s1")
	if err != nil {
		t.Fatal(err)
	}
	first := req1.ServiceID
	fleet.Release(req1.ServiceID, req1.ID)
	fleet.Drain(first)

	req2, _, out2, err := sel.AcquireForModelRightsSticky(context.Background(), "code", router.ClientRights{Scope: store.ScopeFleet}, "s1")
	if err != nil {
		t.Fatal(err)
	}
	if out2.Status != router.StickyMiss {
		t.Fatalf("status=%s want miss", out2.Status)
	}
	if req2.ServiceID == first {
		t.Fatalf("expected remap away from drained %s", first)
	}
	if failoverFrom != first || failoverTo != req2.ServiceID {
		t.Fatalf("failover hook from=%s to=%s", failoverFrom, failoverTo)
	}
	fleet.Release(req2.ServiceID, req2.ID)
}

func TestVRAMLoadPrefersHigherFreeVRAM(t *testing.T) {
	hostA := "ha"
	hostB := "hb"
	svcA := store.Service{
		ID: "svc-a", HostID: &hostA, Capacity: 4, Health: store.HealthHealthy,
		DesiredState: store.DesiredAdmitting, Weight: 1, Priority: 100,
	}
	svcB := store.Service{
		ID: "svc-b", HostID: &hostB, Capacity: 4, Health: store.HealthHealthy,
		DesiredState: store.DesiredAdmitting, Weight: 1, Priority: 100,
	}
	inv := router.NewMemoryInventory(
		[]store.Service{svcA, svcB},
		[]store.ModelReplica{
			{ServiceID: "svc-a", PublicName: "code:latest", UpstreamName: "code:latest"},
			{ServiceID: "svc-b", PublicName: "code:latest", UpstreamName: "code:latest"},
		},
	)
	inv.SetRoutingPolicy(store.PolicyVRAMLoad)
	inv.SetSticky(false, 1800)
	inv.SetHost(store.Host{ID: hostA, Name: "a", GPUVRAMMB: 24576, GPUVRAMFreeMB: 4096})
	inv.SetHost(store.Host{ID: hostB, Name: "b", GPUVRAMMB: 24576, GPUVRAMFreeMB: 20000})

	fleet := router.NewFleetWithOptions(router.FleetOptions{Policy: store.PolicyVRAMLoad})
	fleet.EnsureService("svc-a", store.DesiredAdmitting)
	fleet.EnsureService("svc-b", store.DesiredAdmitting)
	sel := &router.Selector{Store: inv, Fleet: fleet, Policy: inv, Hosts: inv, Sticky: router.NewStickyStore(false, time.Hour)}

	req, cand, err := sel.AcquireForModel(context.Background(), "code")
	if err != nil {
		t.Fatal(err)
	}
	if req.ServiceID != "svc-b" || cand.Service.ID != "svc-b" {
		t.Fatalf("expected svc-b (more free VRAM), got %s", req.ServiceID)
	}
	if cand.VRAMFreeMB != 20000 {
		t.Fatalf("VRAM free not enriched: %d", cand.VRAMFreeMB)
	}
	fleet.Release(req.ServiceID, req.ID)
}

func TestMinLoadUsesVRAMAsTieBreaker(t *testing.T) {
	eligible := []router.Candidate{
		{
			Service: store.Service{ID: "a", Capacity: 4, Health: store.HealthHealthy},
			Active: 0, Capacity: 4, VRAMTotalMB: 24576, VRAMFreeMB: 4000,
		},
		{
			Service: store.Service{ID: "b", Capacity: 4, Health: store.HealthHealthy},
			Active: 0, Capacity: 4, VRAMTotalMB: 24576, VRAMFreeMB: 20000,
		},
	}
	// Access via Acquire with empty prefer — both idle, min_load should pick higher free VRAM.
	fleet := router.NewFleetWithOptions(router.FleetOptions{Policy: store.PolicyMinLoad})
	fleet.EnsureService("a", store.DesiredAdmitting)
	fleet.EnsureService("b", store.DesiredAdmitting)
	req, err := fleet.AcquireWithPolicy("code", eligible, store.PolicyMinLoad)
	if err != nil {
		t.Fatal(err)
	}
	if req.ServiceID != "b" {
		t.Fatalf("tie-break expected b, got %s", req.ServiceID)
	}
}
