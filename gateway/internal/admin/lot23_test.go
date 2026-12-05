package admin

import (
	"testing"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/connectors"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestSanitizeHostName(t *testing.T) {
	if got := sanitizeHostName("GPU_Lab.12"); got != "gpu-lab-12" {
		t.Fatalf("sanitize %q", got)
	}
	if got := sanitizeHostName("@@@"); got != "host-nouveau" {
		t.Fatalf("empty sanitize %q", got)
	}
}

func TestResolveHostIdentityIP(t *testing.T) {
	out := resolveHostIdentity("http://10.0.1.12:9100", "")
	if out["is_ip"] != true {
		t.Fatalf("expected is_ip")
	}
	sug, _ := out["suggested_name"].(string)
	if sug != "host-10-0-1-12" && sug == "" {
		t.Fatalf("suggested %q", sug)
	}
	explicit := resolveHostIdentity("http://10.0.1.12:9100", "gpu-lab")
	if explicit["host_name"] != "gpu-lab" {
		t.Fatalf("explicit override")
	}
}

func TestResolveHostIdentityHostname(t *testing.T) {
	out := resolveHostIdentity("https://ubuntu-a.lab.local:9100", "")
	if out["suggested_name"] != "ubuntu-a" {
		t.Fatalf("got %v", out["suggested_name"])
	}
}

func TestExpandCIDRHosts(t *testing.T) {
	hosts, err := expandCIDRHosts("10.0.1.0/30", 9100, 64)
	if err != nil {
		t.Fatal(err)
	}
	if len(hosts) == 0 {
		t.Fatal("expected hosts")
	}
	if _, err := expandCIDRHosts("10.0.0.0/16", 9100, 64); err == nil {
		t.Fatal("expected too-large CIDR error")
	}
}

func TestComputeDrift(t *testing.T) {
	drift := computeDrift(`{"service_name":"ollama"}`, `{"service_name":"vllm"}`)
	if drift == "[]" || drift == "" {
		t.Fatalf("expected mismatch drift, got %s", drift)
	}
	same := computeDrift(`{"a":1}`, `{"a":1}`)
	if same != "[]" {
		t.Fatalf("expected empty drift %s", same)
	}
}

func TestComputeHealthScore(t *testing.T) {
	info := connectors.AgentInfo{
		Version:     "1.0",
		HeartbeatAt: time.Now().UTC(),
		Hardware:    connectors.AgentHardware{GPUVRAMMBTotal: 24576},
		HardwareProfile: connectors.AgentHardwareProfile{Vendor: "nvidia"},
		DiscoveredServices: []connectors.DiscoveredService{{Name: "ollama"}},
	}
	score := computeHealthScore(store.Host{}, info, true)
	if score < 80 {
		t.Fatalf("expected high score, got %d", score)
	}
	q := computeHealthScore(store.Host{Quarantined: true}, info, true)
	if q > 25 {
		t.Fatalf("quarantine should cap score, got %d", q)
	}
}

func TestFleetActionLabelsLot23(t *testing.T) {
	if fleetActionLabel("host_quarantine") != "Quarantaine hôte" {
		t.Fatalf("label %q", fleetActionLabel("host_quarantine"))
	}
	if fleetActionLabel("host_model_pull") != "Pull modèle hôte" {
		t.Fatalf("pull label")
	}
}

func TestFirstDiscoveredHelpers(t *testing.T) {
	svcs := []connectors.DiscoveredService{
		{Name: "vllm", SystemdUnit: "vllm.service", Port: 8000},
	}
	if firstDiscoveredName(svcs, "ollama") != "vllm" {
		t.Fatal("name")
	}
	if firstDiscoveredUnit(nil, "ollama.service") != "ollama.service" {
		t.Fatal("fallback unit")
	}
}
