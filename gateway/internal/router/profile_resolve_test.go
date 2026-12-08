package router

import "testing"

func TestExpandProfileToModelsAll(t *testing.T) {
	p := ResolvedProfile{Name: "auto", Enabled: true, AllModels: true}
	got := ExpandProfileToModels(p, []string{"a", "b"})
	if len(got) != 2 {
		t.Fatalf("got=%v", got)
	}
}

func TestExpandProfileToModelsMembers(t *testing.T) {
	p := ResolvedProfile{Name: "rapide", Enabled: true, Members: []string{"code", "fast"}}
	got := ExpandProfileToModels(p, []string{"code", "other", "fast"})
	if len(got) != 2 || got[0] != "code" || got[1] != "fast" {
		t.Fatalf("got=%v", got)
	}
}

func TestPickProfileCandidate(t *testing.T) {
	live := map[string]bool{"code:latest": true, "other": true}
	got := PickProfileCandidate([]string{"missing", "code:latest"}, live)
	if got != "code:latest" {
		t.Fatalf("got=%q", got)
	}
}

func TestIsLogicalProfileName(t *testing.T) {
	if !IsLogicalProfileName("auto") || IsLogicalProfileName("llama3") {
		t.Fatal("auto only by convention")
	}
}
