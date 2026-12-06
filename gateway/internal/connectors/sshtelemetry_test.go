package connectors

import "testing"

func TestParseSSHGPUTelemetrySysfs(t *testing.T) {
	raw := "UPDATED_AT=2026-12-06T13:00:00Z\nGPU_SYSFS=0|Radeon RX 7700 XT|12|2048|12288|62.0|85.5\n"
	tel := ParseSSHGPUTelemetry(raw)
	if len(tel.GPUs) != 1 {
		t.Fatalf("gpus=%d", len(tel.GPUs))
	}
	g := tel.GPUs[0]
	if g.Name != "Radeon RX 7700 XT" || g.MemTotalMB != 12288 || g.UtilPercent != 12 {
		t.Fatalf("%+v", g)
	}
}
