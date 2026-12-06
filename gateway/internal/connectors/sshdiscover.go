package connectors

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"regexp"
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
[ -z "$CPU_MODEL" ] && CPU_MODEL=$(awk -F: '/model name/{gsub(/^[ \t]+/,"",$2); print $2; exit}' /proc/cpuinfo 2>/dev/null)
[ -n "$CPU_MODEL" ] && echo "CPU_MODEL=$CPU_MODEL"

# --- GPU / driver (NVIDIA → AMD/ROCm → PCI + sysfs) ---
GPU_NAME=""; GPU_DRIVER=""; GPU_VRAM_TOTAL=""; GPU_VRAM_FREE=""; GPU_COUNT=0; GPU_VENDOR=""; GPU_PCI=""; GPU_LINE=""
if command -v nvidia-smi >/dev/null; then
  GPU_LINE=$(nvidia-smi --query-gpu=name,memory.total,memory.free,driver_version --format=csv,noheader,nounits 2>/dev/null | head -1)
  if [ -z "$GPU_LINE" ]; then
    GPU_LINE=$(nvidia-smi --query-gpu=name,memory.total,memory.free,driver_version --format=csv,noheader 2>/dev/null | head -1)
  fi
  if [ -n "$GPU_LINE" ]; then
    echo "GPU_CSV=$GPU_LINE"
    GPU_VENDOR=nvidia
  fi
  GPU_COUNT=$(nvidia-smi -L 2>/dev/null | wc -l | tr -d ' ')
  [ -z "$GPU_COUNT" ] && GPU_COUNT=0
  GPU_DRIVER=$(nvidia-smi --query-gpu=driver_version --format=csv,noheader 2>/dev/null | head -1 | tr -d ' ')
  if [ -z "$GPU_DRIVER" ] && [ -r /proc/driver/nvidia/version ]; then
    GPU_DRIVER=$(awk '/NVRM version:/{print $8; exit}' /proc/driver/nvidia/version 2>/dev/null)
  fi
fi
# AMD: ROCm tools first
if [ -z "$GPU_LINE" ] && command -v rocm-smi >/dev/null; then
  ROCM_NAME=$(rocm-smi --showproductname 2>/dev/null | awk -F: '/Card series|Card model|GPU/{gsub(/^[ \t]+/,"",$2); if(length($2)){print $2; exit}}')
  ROCM_VRAM=$(rocm-smi --showmeminfo vram 2>/dev/null | awk '/Total Memory \(B\)|Total Memory/{gsub(/[^0-9]/,"",$NF); if($NF+0>1048576){print int($NF/1024/1024); exit} else if($NF+0>0){print int($NF); exit}}')
  ROCM_USED=$(rocm-smi --showmeminfo vram 2>/dev/null | awk '/Used Memory \(B\)|Used Memory/{gsub(/[^0-9]/,"",$NF); if($NF+0>1048576){print int($NF/1024/1024); exit} else if($NF+0>0){print int($NF); exit}}')
  ROCM_DRV=$(rocm-smi --showdriverversion 2>/dev/null | awk -F: '/Driver/{gsub(/^[ \t]+/,"",$2); print $2; exit}')
  if [ -n "$ROCM_NAME" ] || [ -n "$ROCM_VRAM" ]; then
    GPU_VENDOR=amd; GPU_COUNT=1
    [ -n "$ROCM_NAME" ] && GPU_NAME="$ROCM_NAME" && echo "GPU_NAME=$GPU_NAME"
    [ -n "$ROCM_VRAM" ] && GPU_VRAM_TOTAL="$ROCM_VRAM"
    [ -n "$ROCM_USED" ] && GPU_VRAM_FREE=$((ROCM_VRAM - ROCM_USED))
    [ -n "$ROCM_DRV" ] && GPU_DRIVER="$ROCM_DRV"
  fi
fi
# PCI identity (always useful for AMD consumer cards without ROCm)
if command -v lspci >/dev/null; then
  GPU_PCI=$(lspci -nn 2>/dev/null | grep -Ei 'VGA|3D|Display' | grep -Eiv 'ASPEED|Matrox|Cirrus|QEMU|Virtio|Microsoft Basic|Intel Corporation.*UHD|Intel Corporation.*HD Graphics' | head -1)
  if [ -z "$GPU_PCI" ]; then
    GPU_PCI=$(lspci -nn 2>/dev/null | grep -Ei 'VGA|3D|Display' | grep -Eiv 'ASPEED|Matrox|Cirrus|QEMU|Virtio|Microsoft Basic' | head -1)
  fi
  if [ -n "$GPU_PCI" ]; then
    echo "GPU_PCI=$GPU_PCI"
    if [ -z "$GPU_NAME" ]; then
      GPU_NAME=$(echo "$GPU_PCI" | sed -E 's/^[0-9a-f:.]+[[:space:]]+//; s/(VGA compatible controller|3D controller|Display controller)( \[[0-9a-f]+\])?:[[:space:]]+//I')
      echo "GPU_NAME=$GPU_NAME"
    fi
    echo "$GPU_PCI" | grep -qi nvidia && GPU_VENDOR=nvidia
    echo "$GPU_PCI" | grep -qiE 'amd|ati|advanced micro|\[1002:' && GPU_VENDOR=amd
    echo "$GPU_PCI" | grep -qi 'intel' && [ -z "$GPU_VENDOR" ] && GPU_VENDOR=intel
    [ "$GPU_COUNT" = "0" ] && GPU_COUNT=1
  fi
fi
# sysfs VRAM (amdgpu / xe / i915 expose mem_info_vram_*)
if [ -z "$GPU_VRAM_TOTAL" ]; then
  for card in /sys/class/drm/card[0-9]; do
    [ -f "$card/device/mem_info_vram_total" ] || continue
    VT=$(cat "$card/device/mem_info_vram_total" 2>/dev/null)
    VU=$(cat "$card/device/mem_info_vram_used" 2>/dev/null)
    if [ -n "$VT" ] && [ "$VT" -gt 0 ] 2>/dev/null; then
      GPU_VRAM_TOTAL=$((VT / 1024 / 1024))
      if [ -n "$VU" ] && [ "$VU" -ge 0 ] 2>/dev/null; then
        GPU_VRAM_FREE=$(( (VT - VU) / 1024 / 1024 ))
      fi
      break
    fi
  done
fi
# Kernel driver versions
if [ -z "$GPU_DRIVER" ] && [ -r /proc/driver/nvidia/version ]; then
  GPU_DRIVER=$(awk '/NVRM version:/{print $8; exit}' /proc/driver/nvidia/version 2>/dev/null)
fi
if [ -z "$GPU_DRIVER" ] && command -v modinfo >/dev/null; then
  if [ "$GPU_VENDOR" = "amd" ] || lsmod 2>/dev/null | grep -q '^amdgpu'; then
    GPU_DRIVER=$(modinfo amdgpu 2>/dev/null | awk '/^version:/{print $2; exit}')
    [ -z "$GPU_DRIVER" ] && [ -r /sys/module/amdgpu/version ] && GPU_DRIVER=$(cat /sys/module/amdgpu/version)
    [ -z "$GPU_DRIVER" ] && GPU_DRIVER=$(modinfo amdgpu 2>/dev/null | awk '/^vermagic:/{print $2; exit}')
  fi
  if [ -z "$GPU_DRIVER" ]; then
    GPU_DRIVER=$(modinfo nvidia 2>/dev/null | awk '/^version:/{print $2; exit}')
  fi
fi
# drm driver name as last-resort label
if [ -z "$GPU_DRIVER" ]; then
  for card in /sys/class/drm/card[0-9]; do
    if [ -r "$card/device/driver" ]; then
      GPU_DRIVER=$(basename "$(readlink -f "$card/device/driver" 2>/dev/null)" 2>/dev/null)
      [ -n "$GPU_DRIVER" ] && break
    fi
  done
fi
[ -n "$GPU_DRIVER" ] && echo "GPU_DRIVER=$GPU_DRIVER"
[ -n "$GPU_VENDOR" ] && echo "GPU_VENDOR=$GPU_VENDOR"
[ -n "$GPU_VRAM_TOTAL" ] && echo "GPU_VRAM_TOTAL=$GPU_VRAM_TOTAL"
[ -n "$GPU_VRAM_FREE" ] && echo "GPU_VRAM_FREE=$GPU_VRAM_FREE"
echo "GPU_COUNT=$GPU_COUNT"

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
	var gpuName, gpuDriver, gpuVendorHint, gpuPCI string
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
			name, tot, free, drv := parseGPUCSV(v)
			if name != "" {
				gpuName = name
				out.Inventory["gpu_summary"] = gpuName
			}
			if tot > 0 {
				gpuVRAMTotal = tot
			}
			if free > 0 {
				gpuVRAMFree = free
			}
			if drv != "" {
				gpuDriver = drv
				out.Inventory["gpu_driver"] = gpuDriver
			}
			if gpuVendorHint == "" {
				gpuVendorHint = "nvidia"
			}
		case "GPU_NAME":
			if strings.TrimSpace(v) != "" {
				gpuName = strings.TrimSpace(v)
				out.Inventory["gpu_summary"] = gpuName
			}
		case "GPU_DRIVER":
			if strings.TrimSpace(v) != "" {
				gpuDriver = strings.TrimSpace(v)
				out.Inventory["gpu_driver"] = gpuDriver
			}
		case "GPU_VENDOR":
			gpuVendorHint = strings.TrimSpace(v)
			out.Inventory["gpu_vendor"] = gpuVendorHint
		case "GPU_PCI":
			gpuPCI = v
			out.Inventory["gpu_pci"] = v
		case "GPU_VRAM_TOTAL":
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
				gpuVRAMTotal = n
			}
		case "GPU_VRAM_FREE":
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
				gpuVRAMFree = n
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

	if gpuName == "" && gpuPCI != "" {
		gpuName = strings.TrimSpace(gpuPCI)
	}
	gpuName = cleanGPUName(gpuName)
	if gpuName != "" {
		out.Inventory["gpu_summary"] = gpuName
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
	out.HardwareProfile = buildSSHHardwareProfile(out.Hardware, gpuCount, arch, gpuVendorHint)
	out.SuggestedCapacity = suggestSSHCapacity(out.Hardware)
	out.Fingerprint = sshFingerprint(machineID, hostname, arch)

	out.Detections = append(out.Detections, "SSH discovery")
	if hostname != "" {
		out.Detections = append(out.Detections, "hostname "+hostname)
	}
	if out.Hardware.CPUModel != "" {
		out.Detections = append(out.Detections, "CPU "+out.Hardware.CPUModel)
	}
	if out.Hardware.GPUSummary != "" {
		out.Detections = append(out.Detections, "GPU "+out.Hardware.GPUSummary)
	}
	if out.Hardware.GPUDriver != "" {
		out.Detections = append(out.Detections, "driver "+out.Hardware.GPUDriver)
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

// parseGPUCSV parses nvidia-smi csv (with or without "MiB" units).
func parseGPUCSV(v string) (name string, totalMB, freeMB int, driver string) {
	parts := strings.Split(v, ",")
	if len(parts) >= 1 {
		name = strings.TrimSpace(parts[0])
	}
	if len(parts) >= 2 {
		totalMB = parseMemMB(parts[1])
	}
	if len(parts) >= 3 {
		freeMB = parseMemMB(parts[2])
	}
	if len(parts) >= 4 {
		driver = strings.TrimSpace(parts[3])
	}
	return
}

func parseMemMB(s string) int {
	s = strings.TrimSpace(strings.ToLower(s))
	s = strings.ReplaceAll(s, "mib", "")
	s = strings.ReplaceAll(s, "mb", "")
	s = strings.TrimSpace(s)
	n, _ := strconv.Atoi(s)
	return n
}

// cleanGPUName turns verbose lspci lines into a short product label.
// e.g. "Advanced Micro Devices, Inc. [AMD/ATI] Navi 32 [Radeon RX 7700 XT / 7800 XT] [1002:747e] (rev c8)"
// → "Radeon RX 7700 XT / 7800 XT"
func cleanGPUName(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	// Prefer marketing name in brackets: [Radeon …] / [GeForce …]
	if m := gpuBracketName.FindStringSubmatch(raw); len(m) == 2 {
		return strings.TrimSpace(m[1])
	}
	// Drop PCI address / class prefix if still present.
	raw = gpuPCIPrefix.ReplaceAllString(raw, "")
	raw = gpuClassPrefix.ReplaceAllString(raw, "")
	// Drop trailing PCI id + rev.
	raw = gpuPCISuffix.ReplaceAllString(raw, "")
	raw = strings.ReplaceAll(raw, "Advanced Micro Devices, Inc.", "AMD")
	raw = strings.ReplaceAll(raw, "[AMD/ATI]", "")
	raw = strings.Join(strings.Fields(raw), " ")
	return strings.TrimSpace(raw)
}

var (
	gpuBracketName = regexp.MustCompile(`\[((?:Radeon|GeForce|Quadro|Tesla|RTX|RX|Instinct|Arc)[^\]]*)\]`)
	gpuPCIPrefix   = regexp.MustCompile(`(?i)^[0-9a-f:.]+[[:space:]]+`)
	gpuClassPrefix = regexp.MustCompile(`(?i)^(VGA compatible controller|3D controller|Display controller)( \[[0-9a-f]+\])?:[[:space:]]*`)
	gpuPCISuffix   = regexp.MustCompile(`(?i)[[:space:]]*\[[0-9a-f]{4}:[0-9a-f]{4}\].*$`)
)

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

func buildSSHHardwareProfile(hw AgentHardware, gpuCount int, arch, vendorHint string) AgentHardwareProfile {
	p := AgentHardwareProfile{
		Vendor:   "cpu",
		GPUCount: gpuCount,
		Summary:  hw.GPUSummary,
		Driver:   hw.GPUDriver,
	}
	if p.GPUCount == 0 && hw.GPUSummary != "" {
		p.GPUCount = 1
	}
	hint := strings.ToLower(strings.TrimSpace(vendorHint))
	switch hint {
	case "nvidia", "amd", "apple", "intel":
		p.Vendor = hint
	}
	if hw.GPUSummary == "" && p.Vendor == "cpu" {
		_ = arch
		return p
	}
	name := strings.ToLower(hw.GPUSummary)
	switch {
	case p.Vendor != "cpu":
		// keep hint
	case strings.Contains(name, "nvidia") || strings.Contains(name, "geforce") || strings.Contains(name, "tesla") ||
		strings.Contains(name, "a100") || strings.Contains(name, "h100") || strings.Contains(name, "l40") ||
		strings.Contains(name, "rtx") || strings.Contains(name, "quadro") || strings.Contains(name, "titan"):
		p.Vendor = "nvidia"
	case strings.Contains(name, "amd") || strings.Contains(name, "radeon") || strings.Contains(name, "instinct") ||
		strings.Contains(name, "advanced micro"):
		p.Vendor = "amd"
	case strings.Contains(name, "apple") || strings.Contains(name, "metal"):
		p.Vendor = "apple"
	case strings.Contains(name, "intel") && (strings.Contains(name, "arc") || strings.Contains(name, "xe") || strings.Contains(name, "uhd") || strings.Contains(name, "iris")):
		p.Vendor = "intel"
	default:
		if hw.GPUDriver != "" || strings.Contains(name, "[10de:") { // NVIDIA PCI vendor
			p.Vendor = "nvidia"
		} else if strings.Contains(name, "[1002:") { // AMD PCI vendor
			p.Vendor = "amd"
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
