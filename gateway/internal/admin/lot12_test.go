package admin

import "testing"

func TestFleetActionLabelsLot12(t *testing.T) {
	if fleetActionLabel(FleetActionWarmPool) != "Warm pool" {
		t.Fatalf("label %q", fleetActionLabel(FleetActionWarmPool))
	}
	if !isFleetAction(FleetActionWarmPool) {
		t.Fatal("warm pool should be fleet action")
	}
}
