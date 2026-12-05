package router

import (
	"context"
	"testing"

	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestFilterQuarantinedHosts(t *testing.T) {
	hostID := "h1"
	inv := NewMemoryInventory(
		[]store.Service{{
			ID: "svc1", Name: "ollama", Kind: "ollama", BaseURL: "http://x",
			HostID: &hostID, Capacity: 2, DesiredState: store.DesiredAdmitting, Health: store.HealthHealthy,
		}},
		[]store.ModelReplica{{ServiceID: "svc1", PublicName: "llama", UpstreamName: "llama"}},
	)
	inv.SetHost(store.Host{ID: hostID, Name: "gpu-a", Quarantined: true})
	fleet := NewFleet()
	sel := &Selector{Store: inv, Fleet: fleet, Hosts: inv, Policy: inv}
	cands, known, err := sel.ResolveFor(context.Background(), "llama", ClientRights{Scope: store.ScopeFleet})
	if err != nil {
		t.Fatal(err)
	}
	if !known {
		t.Fatal("model should be known")
	}
	if len(cands) != 0 {
		t.Fatalf("quarantined host must block admission, got %d candidates", len(cands))
	}
	inv.SetHost(store.Host{ID: hostID, Name: "gpu-a", Quarantined: false})
	cands, _, err = sel.ResolveFor(context.Background(), "llama", ClientRights{Scope: store.ScopeFleet})
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) != 1 {
		t.Fatalf("expected 1 candidate after unquarantine, got %d", len(cands))
	}
}
