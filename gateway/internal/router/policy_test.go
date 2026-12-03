package router_test

import (
	"context"
	"testing"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/router"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestPolicyPriorityWithFailover(t *testing.T) {
	fleet := router.NewFleetWithOptions(router.FleetOptions{Policy: store.PolicyPriority})
	fleet.EnsureService("a", store.DesiredAdmitting)
	fleet.EnsureService("b", store.DesiredAdmitting)
	inv := router.NewMemoryInventory(
		[]store.Service{
			{ID: "a", Capacity: 2, Health: store.HealthHealthy, Priority: 10, Weight: 1},
			{ID: "b", Capacity: 2, Health: store.HealthHealthy, Priority: 50, Weight: 1},
		},
		[]store.ModelReplica{
			{ServiceID: "a", PublicName: "code:latest", UpstreamName: "code:latest"},
			{ServiceID: "b", PublicName: "code:latest", UpstreamName: "code:latest"},
		},
	)
	inv.SetRoutingPolicy(store.PolicyPriority)
	sel := &router.Selector{Store: inv, Fleet: fleet, Policy: inv}

	r1, _, err := sel.AcquireForModel(context.Background(), "code")
	if err != nil {
		t.Fatal(err)
	}
	if r1.ServiceID != "a" {
		t.Fatalf("priority prefers A, got %s", r1.ServiceID)
	}
	r2, _, err := sel.AcquireForModel(context.Background(), "code")
	if err != nil {
		t.Fatal(err)
	}
	if r2.ServiceID != "a" {
		t.Fatalf("still A while seats free, got %s", r2.ServiceID)
	}
	// A full → failover to B
	r3, _, err := sel.AcquireForModel(context.Background(), "code")
	if err != nil {
		t.Fatal(err)
	}
	if r3.ServiceID != "b" {
		t.Fatalf("failover to B expected, got %s", r3.ServiceID)
	}
}

func TestPolicyOverridePerModel(t *testing.T) {
	fleet := router.NewFleetWithOptions(router.FleetOptions{Policy: store.PolicyMinLoad})
	fleet.EnsureService("a", store.DesiredAdmitting)
	fleet.EnsureService("b", store.DesiredAdmitting)
	inv := router.NewMemoryInventory(
		[]store.Service{
			{ID: "a", Capacity: 4, Health: store.HealthHealthy, Priority: 10, Weight: 1},
			{ID: "b", Capacity: 4, Health: store.HealthHealthy, Priority: 50, Weight: 1},
		},
		[]store.ModelReplica{
			{ServiceID: "a", PublicName: "code:latest", UpstreamName: "code:latest"},
			{ServiceID: "b", PublicName: "code:latest", UpstreamName: "code:latest"},
		},
	)
	inv.SetRoutingPolicy(store.PolicyMinLoad)
	inv.SetModelOverride("code:latest", store.PolicyPriority)
	sel := &router.Selector{Store: inv, Fleet: fleet, Policy: inv}

	// Occupy A so min_load would prefer B, but priority override still prefers A.
	req, err := fleet.Acquire("x", []router.Candidate{
		{Service: store.Service{ID: "a", Capacity: 4, Health: store.HealthHealthy}, Capacity: 4},
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = req

	got, _, err := sel.AcquireForModel(context.Background(), "code")
	if err != nil {
		t.Fatal(err)
	}
	if got.ServiceID != "a" {
		t.Fatalf("override priority should still prefer A, got %s", got.ServiceID)
	}
}

func TestSharedCapacityGroupCeiling(t *testing.T) {
	fleet := router.NewFleet()
	gid := "gpu-1"
	fleet.SetGroupCapacity(gid, 2)
	fleet.EnsureService("s1", store.DesiredAdmitting)
	fleet.EnsureService("s2", store.DesiredAdmitting)
	fleet.BindServiceGroup("s1", gid)
	fleet.BindServiceGroup("s2", gid)

	svc1 := store.Service{ID: "s1", Capacity: 8, Health: store.HealthHealthy, CapacityGroupID: &gid}
	svc2 := store.Service{ID: "s2", Capacity: 8, Health: store.HealthHealthy, CapacityGroupID: &gid}
	cands := []router.Candidate{
		{Service: svc1, UpstreamName: "m", Capacity: 8, GroupCap: 2},
		{Service: svc2, UpstreamName: "m", Capacity: 8, GroupCap: 2},
	}
	r1, err := fleet.Acquire("m", cands)
	if err != nil {
		t.Fatal(err)
	}
	r2, err := fleet.Acquire("m", cands)
	if err != nil {
		t.Fatal(err)
	}
	_, err = fleet.Acquire("m", cands)
	if err != router.ErrSaturated {
		t.Fatalf("group ceiling 2 expected saturated, got %v (active=%d+%d)", err, fleet.ActiveCount("s1"), fleet.ActiveCount("s2"))
	}
	fleet.Release(r1.ServiceID, r1.ID)
	fleet.Release(r2.ServiceID, r2.ID)
}

func TestQueueFullReturnsSaturated(t *testing.T) {
	fleet := router.NewFleetWithOptions(router.FleetOptions{
		Policy:    store.PolicyMinLoad,
		QueueWait: 50 * time.Millisecond,
		QueueMax:  1,
	})
	fleet.EnsureService("a", store.DesiredAdmitting)
	cands := []router.Candidate{
		{Service: store.Service{ID: "a", Capacity: 1, Health: store.HealthHealthy}, Capacity: 1},
	}
	held, err := fleet.Acquire("m", cands)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	errCh := make(chan error, 2)
	go func() {
		_, err := fleet.AcquireWait(ctx, "m", cands, store.PolicyMinLoad)
		errCh <- err
	}()
	time.Sleep(10 * time.Millisecond)
	go func() {
		_, err := fleet.AcquireWait(ctx, "m", cands, store.PolicyMinLoad)
		errCh <- err
	}()

	var sawQueueFull, sawSaturated bool
	for i := 0; i < 2; i++ {
		err := <-errCh
		if err == router.ErrQueueFull {
			sawQueueFull = true
		}
		if err == router.ErrSaturated {
			sawSaturated = true
		}
	}
	if !sawQueueFull && !sawSaturated {
		t.Fatalf("expected queue full and/or saturated while seat held")
	}
	fleet.Release(held.ServiceID, held.ID)
}

func TestWeightedPolicyRespectsWeights(t *testing.T) {
	// Deterministic RNG via FleetOptions — many samples should prefer heavier weight.
	fleet := router.NewFleetWithOptions(router.FleetOptions{Policy: store.PolicyWeighted})
	fleet.EnsureService("a", store.DesiredAdmitting)
	fleet.EnsureService("b", store.DesiredAdmitting)
	inv := router.NewMemoryInventory(
		[]store.Service{
			{ID: "a", Capacity: 100, Health: store.HealthHealthy, Weight: 9, Priority: 100},
			{ID: "b", Capacity: 100, Health: store.HealthHealthy, Weight: 1, Priority: 100},
		},
		[]store.ModelReplica{
			{ServiceID: "a", PublicName: "code:latest", UpstreamName: "code:latest"},
			{ServiceID: "b", PublicName: "code:latest", UpstreamName: "code:latest"},
		},
	)
	inv.SetRoutingPolicy(store.PolicyWeighted)
	sel := &router.Selector{Store: inv, Fleet: fleet, Policy: inv}

	counts := map[string]int{}
	var held []*router.LiveRequest
	for i := 0; i < 40; i++ {
		r, _, err := sel.AcquireForModel(context.Background(), "code")
		if err != nil {
			t.Fatal(err)
		}
		counts[r.ServiceID]++
		held = append(held, r)
	}
	for _, r := range held {
		fleet.Release(r.ServiceID, r.ID)
	}
	if counts["a"] < counts["b"] {
		t.Fatalf("weighted policy expected more on A, got %#v", counts)
	}
}
