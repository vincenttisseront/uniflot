package connectors

import "testing"

func TestParseInventory(t *testing.T) {
	raw := "HOSTNAME=box\nCPU_CORES=8\nCPU_MODEL=Test CPU\nGPU_LINE=RTX 4090, 24564 MiB, 550.54\nOLLAMA=active\n"
	inv := ParseInventory(raw)
	if inv["hostname"] != "box" {
		t.Fatalf("hostname=%v", inv["hostname"])
	}
	if inv["cpu_cores"] != "8" {
		t.Fatalf("cores=%v", inv["cpu_cores"])
	}
	if inv["gpu_summary"] != "RTX 4090" {
		t.Fatalf("gpu=%v", inv["gpu_summary"])
	}
	if inv["ollama"] != "active" {
		t.Fatalf("ollama=%v", inv["ollama"])
	}
}

func TestAllowlistedCommands(t *testing.T) {
	if _, ok := AllowlistedSSHCommands["inventory"]; !ok {
		t.Fatal("missing inventory")
	}
	if _, ok := AllowlistedSSHCommands["discover"]; !ok {
		t.Fatal("missing discover")
	}
	if _, ok := AllowlistedSSHCommands["ollama-restart"]; !ok {
		t.Fatal("missing ollama-restart")
	}
}
