package router

import (
	"testing"
	"time"
)

func TestLoadHeatmapSeedAndSample(t *testing.T) {
	h := NewLoadHeatmap()
	now := time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC)
	h.Sample(now, []HeatSample{
		{Model: "code", ServiceID: "svc-a", HostName: "ubuntu-a", Load: 0.4},
		{Model: "code", ServiceID: "svc-b", HostName: "ubuntu-b", Load: 0.7},
	})
	cells := h.Matrix()
	if len(cells) < 24 {
		t.Fatalf("expected seeded cells across 24h, got %d", len(cells))
	}
	models, hosts := h.Summary()
	if len(models) != 1 || models[0] != "code" {
		t.Fatalf("models=%v", models)
	}
	if len(hosts) != 2 {
		t.Fatalf("hosts=%v", hosts)
	}

	later := now.Add(2 * time.Hour)
	h.Sample(later, []HeatSample{
		{Model: "code", ServiceID: "svc-a", HostName: "ubuntu-a", Load: 0.9},
	})
	latest := h.Matrix()
	found := false
	for _, c := range latest {
		if c.Hour == 23 && c.ServiceID == "svc-a" && c.Load == 0.9 {
			found = true
		}
	}
	if !found {
		t.Fatal("latest hour missing updated sample")
	}
}

func TestStickyCountByService(t *testing.T) {
	s := NewStickyStore(true, time.Hour)
	s.Bind("sess-1", "code", "svc-a")
	s.Bind("sess-2", "code", "svc-a")
	s.Bind("sess-3", "chat", "svc-b")
	counts := s.CountByService()
	if counts["svc-a"] != 2 || counts["svc-b"] != 1 {
		t.Fatalf("counts=%v", counts)
	}
}
