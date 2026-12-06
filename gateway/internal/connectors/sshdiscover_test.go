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
		"GPU_VENDOR=nvidia",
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
	if disc.Hardware.GPUDriver != "550.54" {
		t.Fatalf("driver=%q", disc.Hardware.GPUDriver)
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

func TestParseDiscoveryGPUMiBUnitsAndPCIFallback(t *testing.T) {
	raw := stringsJoin(
		"HOSTNAME=box",
		"ARCH=x86_64",
		"GPU_CSV=Tesla T4, 15360 MiB, 15100 MiB, 535.104.05",
		"GPU_DRIVER=535.104.05",
		"GPU_COUNT=1",
		"UNIFLOT_DISCOVERY_DONE=1",
	)
	disc := ParseDiscovery(raw, "10.0.0.2")
	if disc.Hardware.GPUSummary != "Tesla T4" {
		t.Fatalf("name=%q", disc.Hardware.GPUSummary)
	}
	if disc.Hardware.GPUVRAMMBTotal != 15360 {
		t.Fatalf("vram=%d", disc.Hardware.GPUVRAMMBTotal)
	}
	if disc.Hardware.GPUDriver != "535.104.05" {
		t.Fatalf("driver=%q", disc.Hardware.GPUDriver)
	}
}

func TestParseDiscoveryLSPCIFallback(t *testing.T) {
	raw := stringsJoin(
		"HOSTNAME=box",
		"GPU_PCI=01:00.0 VGA compatible controller: NVIDIA Corporation GA102 [GeForce RTX 3080] [10de:2206] (rev a1)",
		"GPU_NAME=NVIDIA Corporation GA102 [GeForce RTX 3080] [10de:2206] (rev a1)",
		"GPU_VENDOR=nvidia",
		"GPU_DRIVER=550.90.07",
		"GPU_COUNT=1",
		"UNIFLOT_DISCOVERY_DONE=1",
	)
	disc := ParseDiscovery(raw, "10.0.0.3")
	if disc.Hardware.GPUSummary != "GeForce RTX 3080" {
		t.Fatalf("gpu=%q", disc.Hardware.GPUSummary)
	}
	if disc.HardwareProfile.Vendor != "nvidia" {
		t.Fatalf("vendor=%q", disc.HardwareProfile.Vendor)
	}
	if disc.Hardware.GPUDriver != "550.90.07" {
		t.Fatalf("driver=%q", disc.Hardware.GPUDriver)
	}
}

func TestParseDiscoveryAMDRX7700(t *testing.T) {
	raw := stringsJoin(
		"HOSTNAME=ollamabuntupc",
		"GPU_PCI=06:00.0 VGA compatible controller [0300]: Advanced Micro Devices, Inc. [AMD/ATI] Navi 32 [Radeon RX 7700 XT / 7800 XT] [1002:747e] (rev c8)",
		"GPU_NAME=Advanced Micro Devices, Inc. [AMD/ATI] Navi 32 [Radeon RX 7700 XT / 7800 XT] [1002:747e] (rev c8)",
		"GPU_VENDOR=amd",
		"GPU_DRIVER=6.8.0-87-generic",
		"GPU_VRAM_TOTAL=12288",
		"GPU_VRAM_FREE=11000",
		"GPU_COUNT=1",
		"UNIFLOT_DISCOVERY_DONE=1",
	)
	disc := ParseDiscovery(raw, "192.168.1.241")
	if disc.Hardware.GPUSummary != "Radeon RX 7700 XT / 7800 XT" {
		t.Fatalf("gpu=%q", disc.Hardware.GPUSummary)
	}
	if disc.HardwareProfile.Vendor != "amd" {
		t.Fatalf("vendor=%q", disc.HardwareProfile.Vendor)
	}
	if disc.Hardware.GPUDriver != "6.8.0-87-generic" {
		t.Fatalf("driver=%q", disc.Hardware.GPUDriver)
	}
	if disc.Hardware.GPUVRAMMBTotal != 12288 {
		t.Fatalf("vram=%d", disc.Hardware.GPUVRAMMBTotal)
	}
	if disc.SuggestedCapacity < 1 {
		t.Fatalf("capacity=%d", disc.SuggestedCapacity)
	}
}

func TestCleanGPUName(t *testing.T) {
	in := "06:00.0 VGA compatible controller [0300]: Advanced Micro Devices, Inc. [AMD/ATI] Navi 32 [Radeon RX 7700 XT / 7800 XT] [1002:747e] (rev c8)"
	if got := cleanGPUName(in); got != "Radeon RX 7700 XT / 7800 XT" {
		t.Fatalf("got=%q", got)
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
