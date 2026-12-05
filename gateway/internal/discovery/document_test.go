package discovery

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/mcp"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

type fakeModels struct {
	rows []store.ModelReplica
}

func (f fakeModels) ListModels(context.Context) ([]store.ModelReplica, error) {
	return f.rows, nil
}

type fakeSettings struct {
	fs store.FleetSettings
}

func (f fakeSettings) GetFleetSettings(context.Context) (store.FleetSettings, error) {
	return f.fs, nil
}

func TestBuildDocument(t *testing.T) {
	doc := Build(context.Background(), Options{
		PublicBase:  "http://gw.example",
		Environment: "test",
		Now:         func() time.Time { return time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC) },
		Models: fakeModels{rows: []store.ModelReplica{
			{PublicName: "code", UpstreamName: "code:latest", Engine: "ollama", Digest: "sha256:abc"},
			{PublicName: "code", UpstreamName: "code:latest", Engine: "ollama", Digest: "sha256:abc"},
		}},
		Settings: fakeSettings{fs: store.FleetSettings{
			QueueWaitMs: 1000, QueueMax: 32, SoftRPMWaitMs: 5000,
			SoftLimitsEnabled: true, PriorityQueueEnabled: true,
			QueueWaitVIPMs: 200, QueueWaitBatchMs: 5000,
		}},
	})
	if doc.SchemaVersion != 1 || doc.Name != "uniflot" {
		t.Fatalf("basic fields: %+v", doc)
	}
	if doc.BaseURL != "http://gw.example" {
		t.Fatalf("base %q", doc.BaseURL)
	}
	mcpBlock, _ := doc.MCP["protocol_versions"].([]string)
	if len(mcpBlock) != 1 || mcpBlock[0] != mcp.ProtocolVersion {
		t.Fatalf("mcp versions: %v", doc.MCP["protocol_versions"])
	}
	avail, _ := doc.Models["available"].([]ModelSummary)
	if len(avail) != 1 || avail[0].Name != "code" {
		t.Fatalf("models: %+v", avail)
	}
	if doc.Limits["queue_max"] != 32 || doc.Limits["soft_limits_enabled"] != true {
		t.Fatalf("limits: %+v", doc.Limits)
	}
	proto, _ := doc.Protocols["openai_compatible"].(map[string]any)
	if proto["chat"] != "/v1/chat/completions" {
		t.Fatalf("protocols: %+v", doc.Protocols)
	}
}

func TestHandlerPublicJSON(t *testing.T) {
	h := Handler(Options{PublicBase: "http://localhost:8080", Environment: "demo"})
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/.well-known/uniflot.json", nil)
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status %d", rr.Code)
	}
	if ct := rr.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("content-type %q", ct)
	}
	var doc Document
	if err := json.Unmarshal(rr.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.SchemaVersion != 1 {
		t.Fatalf("schema %d", doc.SchemaVersion)
	}
}
