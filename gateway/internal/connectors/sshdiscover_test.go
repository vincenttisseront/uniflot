package connectors

import "testing"

func TestParseDiscovery(t *testing.T) {
	raw := stringsJoin(
		"HOSTNAME=ollamabuntu",
		"ARCH=x86_64",
		"MACHINE_ID=abc123",
		"CPU_CORES=16",
		"CPU_MODEL=AMD Ryzen 9",
		"GPU_CSV=NVIDIA GeForce RTX 4090, 24564, 24000, 550.54",
		"GPU_COUNT=1",
		"SVC=ollama|ollama|ollama.service|11434|systemd_active|systemd",
		`OLLAMA_TAGS_JSON={"models":[{"name":"llama3.2:latest","digest":"sha256:abc","size":123}]}`,
		"OLLAMA_VERSION=ollama version is 0.5.0",
		"UNIFLOT_DISCOVERY_DONE=1",
	)
	disc := ParseDiscovery(raw, "192.168.1.241")
	if disc.Hostname != "ollamabuntu" {
		t.Fatalf("hostname=%q", disc.Hostname)
	}
	if disc.Hardware.CPUCores != 16 {
		t.Fatalf("cores=%d", disc.Hardware.CPUCores)
	}
	if disc.Hardware.GPUVRAMMBTotal != 24564 {
		t.Fatalf("vram=%d", disc.Hardware.GPUVRAMMBTotal)
	}
	if disc.HardwareProfile.Vendor != "nvidia" {
		t.Fatalf("vendor=%q", disc.HardwareProfile.Vendor)
	}
	if disc.SuggestedCapacity < 2 {
		t.Fatalf("capacity=%d", disc.SuggestedCapacity)
	}
	if len(disc.DiscoveredServices) != 1 {
		t.Fatalf("services=%d", len(disc.DiscoveredServices))
	}
	svc := disc.DiscoveredServices[0]
	if svc.Name != "ollama" || svc.BaseURL != "http://192.168.1.241:11434" {
		t.Fatalf("svc=%+v", svc)
	}
	if len(disc.Models) != 1 || disc.Models[0]["name"] != "llama3.2:latest" {
		t.Fatalf("models=%v", disc.Models)
	}
	if !stringsHasPrefix(disc.Fingerprint, "ssh:") {
		t.Fatalf("fingerprint=%q", disc.Fingerprint)
	}
	if len(disc.Detections) < 3 {
		t.Fatalf("detections=%v", disc.Detections)
	}
}

func TestParseDiscoveryNoServices(t *testing.T) {
	disc := ParseDiscovery("HOSTNAME=empty\nARCH=x86_64\nUNIFLOT_DISCOVERY_DONE=1\n", "10.0.0.1")
	if len(disc.DiscoveredServices) != 0 {
		t.Fatalf("want 0 services")
	}
	if disc.SuggestedCapacity != 1 {
		t.Fatalf("capacity=%d", disc.SuggestedCapacity)
	}
}

func stringsJoin(lines ...string) string {
	out := ""
	for i, l := range lines {
		if i > 0 {
			out += "\n"
		}
		out += l
	}
	return out + "\n"
}

func stringsHasPrefix(s, p string) bool {
	return len(s) >= len(p) && s[:len(p)] == p
}
