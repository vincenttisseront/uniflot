package admin

import "testing"

func TestFleetActionLabelsLot15(t *testing.T) {
	if fleetActionLabel(FleetActionMetrics) != "Métriques perf" {
		t.Fatalf("label %q", fleetActionLabel(FleetActionMetrics))
	}
	if fleetActionLabel(FleetActionCanaryPerf) != "Canary dual-path" {
		t.Fatalf("label %q", fleetActionLabel(FleetActionCanaryPerf))
	}
	if !isFleetAction(FleetActionMetrics) || !isFleetAction(FleetActionCanaryPerf) {
		t.Fatal("expected fleet action prefix")
	}
}
