package connectors

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"strings"
)

// discoveryScriptBody is run via `bash -s` so functions and /dev/tcp work on Ubuntu hosts.
const discoveryScriptBody = `set +e
echo "HOSTNAME=$(hostname 2>/dev/null)"
echo "USER=$(whoami 2>/dev/null)"
echo "ARCH=$(uname -m 2>/dev/null)"
echo "KERNEL=$(uname -r 2>/dev/null)"
if [ -r /etc/machine-id ]; then echo "MACHINE_ID=$(cat /etc/machine-id)"; fi
if command -v nproc >/dev/null; then echo "CPU_CORES=$(nproc)"; fi
CPU_MODEL=$(lscpu 2>/dev/null | awk -F: '/Model name/{gsub(/^[ \t]+/,"",$2); print $2; exit}')
[ -n "$CPU_MODEL" ] && echo "CPU_MODEL=$CPU_MODEL"
if command -v nvidia-smi >/dev/null; then
  GPU_LINE=$(nvidia-smi --query-gpu=name,memory.total,memory.free,driver_version --format=csv,noheader,nounits 2>/dev/null | head -1)
  echo "GPU_CSV=$GPU_LINE"
  GPU_COUNT=$(nvidia-smi -L 2>/dev/null | wc -l | tr -d ' ')
  echo "GPU_COUNT=$GPU_COUNT"
fi
probe_svc() {
  name="$1"; kind="$2"; unit="$3"; port="$4"
  state=""; source="probe"
  if command -v systemctl >/dev/null && systemctl is-active --quiet "$unit" 2>/dev/null; then
    state="systemd_active"; source="systemd"
  elif (echo >/dev/tcp/127.0.0.1/$port) >/dev/null 2>&1; then
    state="port_open"
  elif command -v ss >/dev/null && ss -lnt 2>/dev/null | grep -q ":$port "; then
    state="port_open"
  fi
  if [ -n "$state" ]; then
    echo "SVC=$name|$kind|$unit|$port|$state|$source"
  fi
}
probe_svc ollama ollama ollama.service 11434
probe_svc vllm openai vllm.service 8000
probe_svc llama-cpp openai llama.service 8080
probe_svc text-generation-inference openai tgi.service 8080
if command -v curl >/dev/null; then
  TAGS=$(curl -sf --max-time 3 http://127.0.0.1:11434/api/tags 2>/dev/null | head -c 8000)
  [ -n "$TAGS" ] && echo "OLLAMA_TAGS_JSON=$TAGS"
fi
if command -v ollama >/dev/null; then
  OLLAMA_VER=$(ollama --version 2>/dev/null | head -1)
  [ -n "$OLLAMA_VER" ] && echo "OLLAMA_VERSION=$OLLAMA_VER"
fi
echo "UNIFLOT_DISCOVERY_DONE=1"
`

// DiscoveryScript is the allow-listed remote command for full SSH discovery.
var DiscoveryScript = "bash -s <<'UNIFLOT_DISC'\n" + discoveryScriptBody + "\nUNIFLOT_DISC"

// SSHDiscovery is the structured result of DiscoveryScript.
type SSHDiscovery struct {
	Inventory          map[string]any       `json:"inventory"`
	DiscoveredServices []DiscoveredService  `json:"discovered_services"`
	Hardware           AgentHardware        `json:"hardware"`
	HardwareProfile    AgentHardwareProfile `json:"hardware_profile"`
	SuggestedCapacity  int                  `json:"suggested_capacity"`
	Fingerprint        string               `json:"fingerprint"`
	Models             []map[string]any     `json:"models,omitempty"`
	OllamaVersion      string               `json:"ollama_version,omitempty"`
	Hostname           string               `json:"hostname,omitempty"`
	Raw                string               `json:"raw,omitempty"`
	Detections         []string             `json:"detections"`
}

// SSHDiscover runs the full discovery script over SSH and parses it.
// reachableHost is used to rewrite service BaseURL from 127.0.0.1 to a gateway-reachable address.
func SSHDiscover(ctx context.Context, ep SSHEndpoint, reachableHost string) (SSHDiscovery, error) {
	raw, err := SSHRun(ctx, ep, DiscoveryScript)
	disc := ParseDiscovery(raw, reachableHost)
	disc.Raw = raw
	return disc, err
}

// ParseDiscovery turns DiscoveryScript output into structured fields.
func ParseDiscovery(raw, reachableHost string) SSHDiscovery {
	reachableHost = strings.TrimSpace(reachableHost)
	if reachableHost == "" {
		reachableHost = "127.0.0.1"
	}
	out := SSHDiscovery{
		Inventory:  map[string]any{"raw": raw},
		Detections: []string{},
	}
	var machineID, hostname, arch string
	var gpuName, gpuDriver string
	var gpuVRAMTotal, gpuVRAMFree, gpuCount, cpuCores int

	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || !strings.Contains(line, "=") {
			continue
		}
		k, v, _ := strings.Cut(line, "=")
		switch k {
		case "HOSTNAME":
			hostname = v
			out.Inventory["hostname"] = v
			out.Hostname = v
		case "USER":
			out.Inventory["user"] = v
		case "ARCH":
			arch = v
			out.Inventory["arch"] = v
		case "KERNEL":
			out.Inventory["kernel"] = v
		case "MACHINE_ID":
			machineID = v
			out.Inventory["machine_id"] = v
		case "CPU_CORES":
			out.Inventory["cpu_cores"] = v
			cpuCores, _ = strconv.Atoi(v)
		case "CPU_MODEL":
			out.Inventory["cpu_model"] = v
		case "GPU_CSV":
			out.Inventory["gpu_csv"] = v
			parts := strings.Split(v, ",")
			if len(parts) >= 1 {
				gpuName = strings.TrimSpace(parts[0])
				out.Inventory["gpu_summary"] = gpuName
			}
			if len(parts) >= 2 {
				gpuVRAMTotal, _ = strconv.Atoi(strings.TrimSpace(parts[1]))
			}
			if len(parts) >= 3 {
				gpuVRAMFree, _ = strconv.Atoi(strings.TrimSpace(parts[2]))
			}
			if len(parts) >= 4 {
				gpuDriver = strings.TrimSpace(parts[3])
				out.Inventory["gpu_driver"] = gpuDriver
			}
		case "GPU_COUNT":
			gpuCount, _ = strconv.Atoi(strings.TrimSpace(v))
		case "SVC":
			svc := parseSVCLine(v, reachableHost)
			if svc.Name != "" {
				out.DiscoveredServices = append(out.DiscoveredServices, svc)
			}
		case "OLLAMA_TAGS_JSON":
			out.Inventory["ollama_tags_snip"] = truncate(v, 400)
			out.Models = parseOllamaTagsJSON(v)
		case "OLLAMA_VERSION":
			out.OllamaVersion = v
			out.Inventory["ollama_version"] = v
		}
	}

	for _, s := range out.DiscoveredServices {
		if s.Name == "ollama" {
			out.Inventory["ollama"] = s.State
		}
	}

	out.Hardware = AgentHardware{
		CPUModel:       strMap(out.Inventory, "cpu_model"),
		CPUCores:       cpuCores,
		GPUSummary:     gpuName,
		GPUDriver:      gpuDriver,
		GPUVRAMMBTotal: gpuVRAMTotal,
		GPUVRAMMBFree:  gpuVRAMFree,
	}
	if gpuName != "" {
		out.Hardware.GPUs = []AgentGPU{{
			Name:   gpuName,
			Driver: gpuDriver,
			VRAMMB: gpuVRAMTotal,
		}}
	}
	out.HardwareProfile = buildSSHHardwareProfile(out.Hardware, gpuCount, arch)
	out.SuggestedCapacity = suggestSSHCapacity(out.Hardware)
	out.Fingerprint = sshFingerprint(machineID, hostname, arch)

	out.Detections = append(out.Detections, "SSH discovery")
	if hostname != "" {
		out.Detections = append(out.Detections, "hostname "+hostname)
	}
	if out.Hardware.CPUModel != "" {
		out.Detections = append(out.Detections, "CPU "+out.Hardware.CPUModel)
	}
	if out.HardwareProfile.Vendor != "" {
		out.Detections = append(out.Detections, "profil "+out.HardwareProfile.Vendor)
	}
	if out.SuggestedCapacity > 0 {
		out.Detections = append(out.Detections, fmt.Sprintf("capacité suggérée %d", out.SuggestedCapacity))
	}
	if n := len(out.DiscoveredServices); n > 0 {
		out.Detections = append(out.Detections, fmt.Sprintf("%d service(s) local(aux)", n))
	} else {
		out.Detections = append(out.Detections, "aucun service LLM détecté (ports/units connus)")
	}
	if n := len(out.Models); n > 0 {
		out.Detections = append(out.Detections, fmt.Sprintf("%d modèle(s) Ollama", n))
	}
	if out.Fingerprint != "" {
		out.Detections = append(out.Detections, "fingerprint")
	}
	return out
}

func parseSVCLine(v, reachableHost string) DiscoveredService {
	parts := strings.Split(v, "|")
	if len(parts) < 6 {
		return DiscoveredService{}
	}
	port, _ := strconv.Atoi(parts[3])
	host := reachableHost
	if h, _, err := net.SplitHostPort(reachableHost); err == nil {
		host = h
	}
	return DiscoveredService{
		Name:        parts[0],
		Kind:        parts[1],
		SystemdUnit: parts[2],
		Port:        port,
		State:       parts[4],
		Source:      parts[5],
		BaseURL:     fmt.Sprintf("http://%s", net.JoinHostPort(host, strconv.Itoa(port))),
	}
}

func parseOllamaTagsJSON(raw string) []map[string]any {
	var body struct {
		Models []struct {
			Name   string `json:"name"`
			Digest string `json:"digest"`
			Size   int64  `json:"size"`
		} `json:"models"`
	}
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		return nil
	}
	out := make([]map[string]any, 0, len(body.Models))
	for _, m := range body.Models {
		out = append(out, map[string]any{
			"name":   m.Name,
			"digest": m.Digest,
			"size":   m.Size,
			"engine": "ollama",
		})
	}
	return out
}

func buildSSHHardwareProfile(hw AgentHardware, gpuCount int, arch string) AgentHardwareProfile {
	p := AgentHardwareProfile{
		Vendor:   "cpu",
		GPUCount: gpuCount,
		Summary:  hw.GPUSummary,
		Driver:   hw.GPUDriver,
	}
	if p.GPUCount == 0 && hw.GPUSummary != "" {
		p.GPUCount = 1
	}
	if hw.GPUSummary == "" {
		_ = arch
		return p
	}
	name := strings.ToLower(hw.GPUSummary)
	switch {
	case strings.Contains(name, "nvidia") || strings.Contains(name, "geforce") || strings.Contains(name, "tesla") ||
		strings.Contains(name, "a100") || strings.Contains(name, "h100") || strings.Contains(name, "l40") ||
		strings.Contains(name, "rtx") || strings.Contains(name, "quadro"):
		p.Vendor = "nvidia"
	case strings.Contains(name, "amd") || strings.Contains(name, "radeon") || strings.Contains(name, "instinct"):
		p.Vendor = "amd"
	case strings.Contains(name, "apple") || strings.Contains(name, "metal"):
		p.Vendor = "apple"
	default:
		if hw.GPUDriver != "" {
			p.Vendor = "nvidia"
		}
	}
	return p
}

func suggestSSHCapacity(hw AgentHardware) int {
	if hw.GPUVRAMMBTotal <= 0 {
		return 1
	}
	seats := hw.GPUVRAMMBTotal / (8 * 1024)
	if seats < 1 {
		return 1
	}
	if seats > 64 {
		return 64
	}
	return seats
}

func sshFingerprint(machineID, hostname, arch string) string {
	parts := []string{machineID, hostname, arch, "ssh"}
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return "ssh:" + hex.EncodeToString(sum[:16])
}

func strMap(m map[string]any, key string) string {
	if v, ok := m[key]; ok {
		return fmt.Sprint(v)
	}
	return ""
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
