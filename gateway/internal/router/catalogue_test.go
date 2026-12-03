package router_test

import (
	"testing"

	"github.com/vincenttisseront/uniflot/gateway/internal/router"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestAssignPublicIdentitiesSameDigestMerges(t *testing.T) {
	raw := []store.ModelReplica{
		{ServiceID: "a", UpstreamName: "code:latest", Digest: "sha256:abc", Engine: "ollama"},
		{ServiceID: "b", UpstreamName: "code:latest", Digest: "sha256:abc", Engine: "ollama"},
	}
	out := router.AssignPublicIdentities(raw)
	if len(out) != 2 {
		t.Fatalf("expected 2 replicas, got %d", len(out))
	}
	if out[0].PublicName != "code:latest" || out[1].PublicName != "code:latest" {
		t.Fatalf("expected same public name, got %q and %q", out[0].PublicName, out[1].PublicName)
	}
	fed := router.Federate(out, router.FederateOptions{})
	if len(fed) != 1 {
		t.Fatalf("expected 1 public model, got %d", len(fed))
	}
	if len(fed[0].Replicas) != 2 {
		t.Fatalf("expected 2 targets, got %d", len(fed[0].Replicas))
	}
}

func TestAssignPublicIdentitiesDivergentDigest(t *testing.T) {
	raw := []store.ModelReplica{
		{ServiceID: "a", UpstreamName: "code:latest", Digest: "sha256:aaaaaaaa", Engine: "ollama"},
		{ServiceID: "b", UpstreamName: "code:latest", Digest: "sha256:bbbbbbbb", Engine: "ollama"},
	}
	out := router.AssignPublicIdentities(raw)
	names := map[string]int{}
	for _, m := range out {
		names[m.PublicName]++
	}
	if len(names) != 2 {
		t.Fatalf("expected 2 distinct public names, got %#v", names)
	}
	if names["code:latest"] != 1 {
		t.Fatalf("expected bare code:latest kept once, got %#v", names)
	}
	fed := router.Federate(out, router.FederateOptions{})
	if len(fed) != 2 {
		t.Fatalf("expected 2 federated entries, got %d", len(fed))
	}
}

func TestDifferentEnginesNotMerged(t *testing.T) {
	raw := []store.ModelReplica{
		{ServiceID: "a", UpstreamName: "code:latest", Digest: "sha256:abc", Engine: "ollama"},
		{ServiceID: "b", UpstreamName: "code:latest", Digest: "sha256:abc", Engine: "openai"},
	}
	out := router.AssignPublicIdentities(raw)
	fed := router.Federate(out, router.FederateOptions{})
	if len(fed) != 2 {
		t.Fatalf("different engines must not merge, got %d", len(fed))
	}
}
