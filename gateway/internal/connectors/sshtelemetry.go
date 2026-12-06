package connectors

import (
	"context"
	"strconv"
	"strings"
	"time"
)

// TelemetryScript gathers GPU util / VRAM over SSH (nvidia-smi or amdgpu sysfs).
const telemetryScriptBody = `set +e
echo "UPDATED_AT=$(date -u +%Y-%m-%dT%H:%M:%SZ)"
IDX=0
if command -v nvidia-smi >/dev/null; then
  nvidia-smi --query-gpu=index,name,utilization.gpu,memory.used,memory.total,temperature.gpu,power.draw --format=csv,noheader,nounits 2>/dev/null | while IFS= read -r line; do
    [ -z "$line" ] && continue
    echo "GPU_ROW=$line"
  done
  exit 0
fi
for card in /sys/class/drm/card[0-9]; do
  [ -f "$card/device/mem_info_vram_total" ] || continue
  NAME=""
  if command -v lspci >/dev/null; then
    NAME=$(lspci -nn 2>/dev/null | grep -Ei 'VGA|3D|Display' | grep -Eiv 'ASPEED|Matrox|Cirrus|QEMU|Virtio' | head -1)
  fi
  VT=$(cat "$card/device/mem_info_vram_total" 2>/dev/null)
  VU=$(cat "$card/device/mem_info_vram_used" 2>/dev/null)
  BUSY=$(cat "$card/device/gpu_busy_percent" 2>/dev/null)
  TEMP=$(cat "$card/device/hwmon/hwmon"*/temp1_input 2>/dev/null | head -1)
  [ -z "$TEMP" ] && TEMP=$(cat "$card/device/hwmon"/hwmon*/temp1_input 2>/dev/null | head -1)
  POWER=$(cat "$card/device/hwmon/hwmon"*/power1_average 2>/dev/null | head -1)
  [ -z "$POWER" ] && POWER=$(cat "$card/device/hwmon"/hwmon*/power1_average 2>/dev/null | head -1)
  VT_MB=0; VU_MB=0; TEMP_C=""; POWER_W=""; BUSY_P=0
  [ -n "$VT" ] && VT_MB=$((VT / 1024 / 1024))
  [ -n "$VU" ] && VU_MB=$((VU / 1024 / 1024))
  [ -n "$BUSY" ] && BUSY_P=$BUSY
  [ -n "$TEMP" ] && TEMP_C=$(awk -v t="$TEMP" 'BEGIN{printf "%.1f", t/1000}')
  [ -n "$POWER" ] && POWER_W=$(awk -v p="$POWER" 'BEGIN{printf "%.1f", p/1000000}')
  echo "GPU_SYSFS=$IDX|$NAME|$BUSY_P|$VU_MB|$VT_MB|$TEMP_C|$POWER_W"
  IDX=$((IDX+1))
done
`

// TelemetryScript is the allow-listed remote command for GPU telemetry.
var TelemetryScript = "bash -s <<'UNIFLOT_TEL'\n" + telemetryScriptBody + "\nUNIFLOT_TEL"

// SSHGPUTelemetry is a gateway-facing telemetry payload (compatible with host-agent shape).
type SSHGPUTelemetry struct {
	UpdatedAt string           `json:"updated_at"`
	GPUs      []SSHGPUTelemetryRow `json:"gpus"`
	Mode      string           `json:"mode"`
}

type SSHGPUTelemetryRow struct {
	Index       int     `json:"index"`
	Name        string  `json:"name"`
	UtilPercent float64 `json:"util_percent"`
	MemUsedMB   int     `json:"mem_used_mb"`
	MemTotalMB  int     `json:"mem_total_mb"`
	TempC       float64 `json:"temp_c"`
	PowerW      float64 `json:"power_w"`
}

// SSHGPUTelemetryRun executes telemetry over SSH.
func SSHGPUTelemetryRun(ctx context.Context, ep SSHEndpoint) (SSHGPUTelemetry, error) {
	raw, err := SSHRun(ctx, ep, TelemetryScript)
	out := ParseSSHGPUTelemetry(raw)
	return out, err
}

// ParseSSHGPUTelemetry parses TelemetryScript output.
func ParseSSHGPUTelemetry(raw string) SSHGPUTelemetry {
	out := SSHGPUTelemetry{
		UpdatedAt: time.Now().UTC().Format(time.RFC3339),
		Mode:      "ssh",
		GPUs:      []SSHGPUTelemetryRow{},
	}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || !strings.Contains(line, "=") {
			continue
		}
		k, v, _ := strings.Cut(line, "=")
		switch k {
		case "UPDATED_AT":
			if v != "" {
				out.UpdatedAt = v
			}
		case "GPU_ROW":
			// index,name,util,mem_used,mem_total,temp,power
			parts := strings.Split(v, ",")
			if len(parts) < 5 {
				continue
			}
			idx, _ := strconv.Atoi(strings.TrimSpace(parts[0]))
			util, _ := strconv.ParseFloat(strings.TrimSpace(parts[2]), 64)
			used := parseMemMB(parts[3])
			total := parseMemMB(parts[4])
			temp, _ := strconv.ParseFloat(strings.TrimSpace(parts[5]), 64)
			power := 0.0
			if len(parts) >= 7 {
				power, _ = strconv.ParseFloat(strings.TrimSpace(parts[6]), 64)
			}
			out.GPUs = append(out.GPUs, SSHGPUTelemetryRow{
				Index: idx, Name: strings.TrimSpace(parts[1]),
				UtilPercent: util, MemUsedMB: used, MemTotalMB: total,
				TempC: temp, PowerW: power,
			})
		case "GPU_SYSFS":
			parts := strings.Split(v, "|")
			if len(parts) < 5 {
				continue
			}
			idx, _ := strconv.Atoi(parts[0])
			util, _ := strconv.ParseFloat(parts[2], 64)
			used, _ := strconv.Atoi(parts[3])
			total, _ := strconv.Atoi(parts[4])
			temp, _ := strconv.ParseFloat(parts[5], 64)
			power := 0.0
			if len(parts) >= 7 {
				power, _ = strconv.ParseFloat(parts[6], 64)
			}
			out.GPUs = append(out.GPUs, SSHGPUTelemetryRow{
				Index: idx, Name: cleanGPUName(parts[1]),
				UtilPercent: util, MemUsedMB: used, MemTotalMB: total,
				TempC: temp, PowerW: power,
			})
		}
	}
	return out
}
