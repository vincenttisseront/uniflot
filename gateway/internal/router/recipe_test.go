package router_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
	"github.com/vincenttisseront/uniflot/gateway/internal/router"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

// §3 recipe: federated tags, cross-model load routing, drain→503, sync new model.
func TestRecipeSection3FederatedCatalogueAndRouting(t *testing.T) {
	fakeBin := buildFakeOllama(t)
	aURL, aStats := startFake(t, fakeBin, "A", "token-a", "code:latest,redaction:latest", "40")
	bURL, bStats := startFake(t, fakeBin, "B", "token-b", "code:latest,traduction:latest", "40")

	// Align digests for code:latest so they federate to one public entry.
	setDigest(t, aURL, "code:latest", "sha256:sharedcode")
	setDigest(t, bURL, "code:latest", "sha256:sharedcode")

	groupA := "grp-a"
	groupB := "grp-b"
	svcA := store.Service{
		ID: "svc-a", Name: "ollama", Kind: "ollama", BaseURL: aURL,
		AuthHeaderName: "Authorization", AuthHeaderType: "Bearer",
		UpstreamToken: "token-a", Capacity: 4, CapacityGroupID: &groupA,
		DesiredState: store.DesiredAdmitting, Health: store.HealthHealthy, Weight: 1, Priority: 100,
	}
	svcB := store.Service{
		ID: "svc-b", Name: "ollama", Kind: "ollama", BaseURL: bURL,
		AuthHeaderName: "Authorization", AuthHeaderType: "Bearer",
		UpstreamToken: "token-b", Capacity: 4, CapacityGroupID: &groupB,
		DesiredState: store.DesiredAdmitting, Health: store.HealthHealthy, Weight: 1, Priority: 100,
	}

	raw := []store.ModelReplica{
		{ServiceID: "svc-a", UpstreamName: "code:latest", Digest: "sha256:sharedcode", Engine: "ollama"},
		{ServiceID: "svc-a", UpstreamName: "redaction:latest", Digest: "sha256:red-a", Engine: "ollama"},
		{ServiceID: "svc-b", UpstreamName: "code:latest", Digest: "sha256:sharedcode", Engine: "ollama"},
		{ServiceID: "svc-b", UpstreamName: "traduction:latest", Digest: "sha256:tr-b", Engine: "ollama"},
	}
	assigned := router.AssignPublicIdentities(raw)
	inv := router.NewMemoryInventory([]store.Service{svcA, svcB}, assigned)
	inv.SetCapacityGroup(store.CapacityGroup{ID: groupA, Name: "a", Capacity: 4})
	inv.SetCapacityGroup(store.CapacityGroup{ID: groupB, Name: "b", Capacity: 4})

	fleet := router.NewFleet()
	fleet.EnsureService("svc-a", store.DesiredAdmitting)
	fleet.EnsureService("svc-b", store.DesiredAdmitting)
	fleet.SetGroupCapacity(groupA, 4)
	fleet.SetGroupCapacity(groupB, 4)
	fleet.BindServiceGroup("svc-a", groupA)
	fleet.BindServiceGroup("svc-b", groupB)

	sel := &router.Selector{Store: inv, Fleet: fleet, Policy: inv}
	proxy := router.NewProxy(sel)
	demoAuth := &auth.DemoAuth{ClientAPIKey: "fleet-key"}
	demoAuth.SetKeys([]store.ClientKey{
		{KeyValue: "fleet-key", Scope: store.ScopeFleet, Label: "fleet"},
		{KeyValue: "redaction-key", Scope: store.ScopeModels, AllowedModels: []string{"redaction:latest"}, Label: "red"},
	})

	mux := http.NewServeMux()
	mux.HandleFunc("/api/tags", demoAuth.RequireClientKey(proxy.HandleTags))
	mux.HandleFunc("/api/generate", demoAuth.RequireClientKey(proxy.HandleGenerate))

	// 1) Fleet key sees exactly 3 models; code once.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/tags", nil)
	req.Header.Set("Authorization", "Bearer fleet-key")
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("tags status %d %s", rec.Code, rec.Body.String())
	}
	var tags struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &tags); err != nil {
		t.Fatal(err)
	}
	if len(tags.Models) != 3 {
		t.Fatalf("expected 3 models, got %d %#v", len(tags.Models), tags.Models)
	}
	names := map[string]int{}
	for _, m := range tags.Models {
		names[m.Name]++
	}
	if names["code:latest"] != 1 {
		t.Fatalf("code:latest must appear once, got %#v", names)
	}

	// Limited key sees only redaction.
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/api/tags", nil)
	req2.Header.Set("Authorization", "Bearer redaction-key")
	mux.ServeHTTP(rec2, req2)
	var tags2 struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	_ = json.Unmarshal(rec2.Body.Bytes(), &tags2)
	if len(tags2.Models) != 1 || tags2.Models[0].Name != "redaction:latest" {
		t.Fatalf("limited key expected only redaction, got %#v", tags2.Models)
	}

	// 2) Cross-model load: 3 redaction on A, 1 traduction on B → code goes to B.
	for i := 0; i < 3; i++ {
		req, _, err := sel.AcquireForModel(context.Background(), "redaction:latest")
		if err != nil {
			t.Fatal(err)
		}
		if req.ServiceID != "svc-a" {
			t.Fatalf("redaction must stay on A, got %s", req.ServiceID)
		}
	}
	tr, _, err := sel.AcquireForModel(context.Background(), "traduction:latest")
	if err != nil {
		t.Fatal(err)
	}
	if tr.ServiceID != "svc-b" {
		t.Fatalf("traduction on B, got %s", tr.ServiceID)
	}

	codeReq, cand, err := sel.AcquireForModel(context.Background(), "code:latest")
	if err != nil {
		t.Fatal(err)
	}
	if codeReq.ServiceID != "svc-b" || cand.Service.ID != "svc-b" {
		t.Fatalf("code should route to B (1/4 vs 3/4), got %s", codeReq.ServiceID)
	}
	fleet.Release(codeReq.ServiceID, codeReq.ID)

	// redaction never on B
	for _, r := range fleet.AllActive() {
		if r.PublicModel == "redaction:latest" && r.ServiceID == "svc-b" {
			t.Fatal("redaction must never land on B")
		}
	}

	// Shared ceiling: group A at 4 with 3 active — one more ok, then saturated at service/group.
	_, _, err = sel.AcquireForModel(context.Background(), "redaction:latest")
	if err != nil {
		t.Fatalf("4th seat on A should succeed: %v", err)
	}
	_, _, err = sel.AcquireForModel(context.Background(), "redaction:latest")
	if err != router.ErrSaturated && err != router.ErrNoReplica {
		// A full; no other redaction replica → no replica or saturated
		if err == nil {
			t.Fatal("expected rejection when A full for redaction")
		}
	}

	// Release pinned seats before drain scenario.
	for _, r := range fleet.AllActive() {
		fleet.Release(r.ServiceID, r.ID)
	}

	// 3) Drain A mid-generation: in-flight finishes; redaction → 503; code/traduction on B.
	body := []byte(`{"model":"code","prompt":"long","stream":true}`)
	httpReq := httptest.NewRequest(http.MethodPost, "/api/generate", bytes.NewReader(body))
	httpReq.Header.Set("Authorization", "Bearer fleet-key")
	httpReq = httpReq.WithContext(auth.ContextWithClientKey(httpReq.Context(), &auth.ClientKeyInfo{Scope: store.ScopeFleet}))
	recStream := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		proxy.HandleGenerate(recStream, httpReq)
	}()

	deadline := time.Now().Add(3 * time.Second)
	var first string
	for time.Now().Before(deadline) {
		if fleet.ActiveCount("svc-a") == 1 {
			first = "svc-a"
			break
		}
		if fleet.ActiveCount("svc-b") == 1 {
			first = "svc-b"
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if first == "" {
		t.Fatal("expected in-flight generate")
	}
	// Force drain A specifically for the recipe (if stream landed on B, still drain A).
	fleet.Drain("svc-a")
	inv.SetService(func() store.Service {
		s := svcA
		s.DesiredState = store.DesiredMaintenance
		return s
	}())

	_, _, err = sel.AcquireForModel(context.Background(), "redaction:latest")
	if err != router.ErrNoReplica {
		t.Fatalf("redaction after A drained expected 503/ErrNoReplica, got %v", err)
	}

	code2, c2, err := sel.AcquireForModel(context.Background(), "code")
	if err != nil {
		t.Fatalf("code should still work on B: %v", err)
	}
	if code2.ServiceID != "svc-b" {
		t.Fatalf("code expected on B, got %s", code2.ServiceID)
	}
	_ = c2
	fleet.Release(code2.ServiceID, code2.ID)

	<-done

	// 4) B announces a fourth model → after sync inventory update, client lists it.
	addModel(t, bURL, "resume:latest", "sha256:resume-b")
	// Simulate sync: probe B tags and reassign.
	health, _, models, err := router.ProbeUpstream(context.Background(), http.DefaultClient, svcB)
	if err != nil || health != store.HealthHealthy {
		t.Fatalf("probe B: health=%s err=%v", health, err)
	}
	// Keep A's models, replace B's.
	aModels := []store.ModelReplica{}
	for _, m := range assigned {
		if m.ServiceID == "svc-a" {
			aModels = append(aModels, m)
		}
	}
	for i := range models {
		models[i].ServiceID = "svc-b"
		models[i].Engine = "ollama"
	}
	merged := router.AssignPublicIdentities(append(aModels, models...))
	inv.SetModels(merged)

	rec3 := httptest.NewRecorder()
	req3 := httptest.NewRequest(http.MethodGet, "/api/tags", nil)
	req3.Header.Set("Authorization", "Bearer fleet-key")
	mux.ServeHTTP(rec3, req3)
	var tags3 struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	_ = json.Unmarshal(rec3.Body.Bytes(), &tags3)
	foundResume := false
	for _, m := range tags3.Models {
		if m.Name == "resume:latest" {
			foundResume = true
		}
	}
	if !foundResume {
		t.Fatalf("expected resume:latest after sync, got %#v", tags3.Models)
	}
	if len(tags3.Models) != 4 {
		t.Fatalf("expected 4 models after sync, got %d", len(tags3.Models))
	}

	_ = aStats
	_ = bStats
}

func setDigest(t *testing.T, baseURL, name, digest string) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"name": name, "digest": digest})
	resp, err := http.Post(baseURL+"/debug/set-digest", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("set-digest: %s", b)
	}
}

func addModel(t *testing.T, baseURL, name, digest string) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"name": name, "digest": digest})
	resp, err := http.Post(baseURL+"/debug/add-model", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("add-model: %s", b)
	}
}
