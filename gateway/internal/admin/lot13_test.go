package admin

import "testing"

func TestFleetActionLabelsLot13(t *testing.T) {
	if fleetActionLabel(FleetActionStreamEmbed) != "Stream / embeddings" {
		t.Fatalf("label %q", fleetActionLabel(FleetActionStreamEmbed))
	}
	if !isFleetAction(FleetActionStreamEmbed) {
		t.Fatal("expected fleet action prefix")
	}
}
