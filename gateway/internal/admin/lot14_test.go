package admin

import "testing"

func TestFleetActionLabelsLot14(t *testing.T) {
	if fleetActionLabel(FleetActionCacheVIP) != "Cache / files VIP" {
		t.Fatalf("label %q", fleetActionLabel(FleetActionCacheVIP))
	}
	if !isFleetAction(FleetActionCacheVIP) {
		t.Fatal("expected fleet action prefix")
	}
}
