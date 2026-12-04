package admin

import (
	"testing"
)

func TestFleetActionLabelsLot7(t *testing.T) {
	if fleetActionLabel(FleetActionShadow) != "Shadow traffic" {
		t.Fatalf("shadow label %q", fleetActionLabel(FleetActionShadow))
	}
	if fleetActionLabel(FleetActionCanary) != "Canary modèle" {
		t.Fatalf("canary label %q", fleetActionLabel(FleetActionCanary))
	}
	if !isFleetAction(FleetActionShadow) || !isFleetAction(FleetActionCanary) {
		t.Fatal("expected fleet_ prefix")
	}
	if enabledResult(true) != "enabled" || enabledResult(false) != "disabled" {
		t.Fatal("enabledResult")
	}
}
