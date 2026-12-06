package admin

import (
	"strings"
	"testing"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestHostAgentStatusHelpers(t *testing.T) {
	now := time.Now().UTC()
	host := store.Host{
		Name:                  "ubuntu-a",
		AgentBaseURL:          "http://ubuntu-a:9100",
		AgentToken:            "token-123456789012",
		AgentHeartbeatAt:      &now,
		AgentDeclaredCapacity: 2,
		CPUModel:              "AMD EPYC",
		CPUCores:              8,
		GPUSummary:            "RTX 4090",
		GPUVRAMMB:             24576,
	}
	if !hostAgentReachable(host) {
		t.Fatal("expected reachable host agent")
	}
	if got := hostAgentStatusLabel(host); got != "Joignable" {
		t.Fatalf("status=%q", got)
	}
	if !strings.Contains(hostGPU(host), "VRAM") {
		t.Fatalf("gpu summary=%q", hostGPU(host))
	}
	if !strings.Contains(hostCPU(host), "cœurs") {
		t.Fatalf("cpu summary=%q", hostCPU(host))
	}
}

func TestHostDisplayErrorSSHIgnoresAgentTLS(t *testing.T) {
	now := time.Now().UTC()
	host := store.Host{
		ManagementMode: "ssh",
		SSHConfigured:  true,
		SSHLastOKAt:    &now,
		AgentLastError: `Get "https://192.168.1.241:11434": tls: failed to verify certificate: x509: certificate signed by unknown authority`,
		SSHLastError:   "",
	}
	if got := hostDisplayError(host); got != "" {
		t.Fatalf("ssh host should hide agent TLS error, got %q", got)
	}
	if got := hostAgentStatusLabel(host); got != "SSH joignable" {
		t.Fatalf("status=%q", got)
	}
	host.SSHLastError = "dial tcp: connection refused"
	if got := hostDisplayError(host); got != "dial tcp: connection refused" {
		t.Fatalf("ssh error=%q", got)
	}
}

func TestHostInstallOneLinerContainsService(t *testing.T) {
	cmd := hostInstallOneLiner("ubuntu-c", "token-123456789012", "ollama", "ollama.service", 3)
	if !strings.Contains(cmd, "ollama.service") || !strings.Contains(cmd, "declared_capacity: 3") {
		t.Fatalf("unexpected command: %s", cmd)
	}
	if !strings.Contains(cmd, "/etc/systemd/system/uniflot-host-agent.service") {
		t.Fatalf("one-liner missing systemd unit install: %s", cmd)
	}
	if !strings.Contains(cmd, "/usr/local/bin/uniflot-host-agent") {
		t.Fatalf("one-liner missing binary install path: %s", cmd)
	}
	if !strings.Contains(cmd, "releases/download/") {
		t.Fatalf("one-liner missing release download: %s", cmd)
	}
}
