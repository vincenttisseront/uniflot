package admin

import (
	"testing"

	"github.com/vincenttisseront/uniflot/gateway/internal/webhooks"
)

func TestFleetActionLabelsLot17(t *testing.T) {
	if fleetActionLabel(FleetActionWebhooks) != "Webhooks flotte" {
		t.Fatalf("label %q", fleetActionLabel(FleetActionWebhooks))
	}
	if !isFleetAction(FleetActionWebhooks) {
		t.Fatal("expected fleet_ prefix")
	}
}

func TestNormalizeWebhookEvents(t *testing.T) {
	out, err := normalizeWebhookEvents([]string{webhooks.EventNodeDrain, webhooks.EventNodeDrain, " "})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0] != webhooks.EventNodeDrain {
		t.Fatalf("got %#v", out)
	}
	_, err = normalizeWebhookEvents([]string{"bogus"})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestValidateWebhookURL(t *testing.T) {
	if err := validateWebhookURL("https://hooks.example/ci"); err != nil {
		t.Fatal(err)
	}
	if err := validateWebhookURL("ftp://x"); err == nil {
		t.Fatal("expected scheme error")
	}
	if err := validateWebhookURL(""); err == nil {
		t.Fatal("expected empty error")
	}
}
