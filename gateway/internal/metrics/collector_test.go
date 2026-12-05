package metrics

import (
	"bytes"
	"strings"
	"testing"
)

func TestPercentilesPerKey(t *testing.T) {
	r := New(128)
	for i := 1; i <= 100; i++ {
		r.Observe(Observation{
			KeyID:        "k1",
			KeyLabel:     "app",
			TTFTMs:       float64(i),
			TokensPerSec: float64(i) * 2,
		})
	}
	snaps := r.Snapshot()
	if len(snaps) != 1 {
		t.Fatalf("snaps=%d", len(snaps))
	}
	s := snaps[0]
	if s.TTFTMsP50 < 49 || s.TTFTMsP50 > 51 {
		t.Fatalf("ttft p50=%v", s.TTFTMsP50)
	}
	if s.TTFTMsP95 < 94 || s.TTFTMsP95 > 96 {
		t.Fatalf("ttft p95=%v", s.TTFTMsP95)
	}
	if s.TokensPerSecP50 < 98 || s.TokensPerSecP50 > 102 {
		t.Fatalf("tps p50=%v", s.TokensPerSecP50)
	}
}

func TestPrometheusExport(t *testing.T) {
	r := New(16)
	r.Observe(Observation{KeyID: "demo", KeyLabel: "Démo", TTFTMs: 40, TokensPerSec: 12})
	var buf bytes.Buffer
	if err := r.WritePrometheus(&buf); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, `uniflot_ttft_milliseconds{key_id="demo"`) {
		t.Fatalf("missing ttft metric:\n%s", out)
	}
	if !strings.Contains(out, `quantile="0.95"`) {
		t.Fatalf("missing p95:\n%s", out)
	}
	if !strings.Contains(out, "uniflot_tokens_per_second") {
		t.Fatalf("missing tps:\n%s", out)
	}
}

func TestDisabledNoObserve(t *testing.T) {
	r := New(8)
	r.SetEnabled(false)
	r.Observe(Observation{KeyID: "x", TTFTMs: 10, TokensPerSec: 1})
	if len(r.Snapshot()) != 0 {
		t.Fatal("expected empty when disabled")
	}
}
