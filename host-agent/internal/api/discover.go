package api

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type hardwareProfile struct {
	Vendor    string `json:"vendor"` // nvidia | amd | apple | cpu
	CUDAArch  string `json:"cuda_arch,omitempty"`
	MIG       bool   `json:"mig,omitempty"`
	GPUCount  int    `json:"gpu_count"`
	Summary   string `json:"summary"`
	Driver    string `json:"driver,omitempty"`
}

func machineFingerprint() string {
	parts := []string{}
	if b, err := os.ReadFile("/etc/machine-id"); err == nil {
		parts = append(parts, strings.TrimSpace(string(b)))
	}
	if name, err := os.Hostname(); err == nil {
		parts = append(parts, name)
	}
	if ifaces, err := net.Interfaces(); err == nil {
		for _, iface := range ifaces {
			if iface.Flags&net.FlagLoopback != 0 || len(iface.HardwareAddr) == 0 {
				continue
			}
			parts = append(parts, iface.HardwareAddr.String())
			break
		}
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(sum[:16])
}

func buildHardwareProfile(inv agentInventory) hardwareProfile {
	p := hardwareProfile{
		Vendor:   "cpu",
		GPUCount: len(inv.GPUs),
		Summary:  inv.GPUSummary,
		Driver:   inv.GPUDriver,
	}
	if len(inv.GPUs) == 0 {
		if runtime.GOOS == "darwin" {
			p.Vendor = "apple"
			p.Summary = "Apple Silicon / Metal"
		}
		return p
	}
	name := strings.ToLower(inv.GPUs[0].Name)
	switch {
	case strings.Contains(name, "nvidia") || strings.Contains(name, "geforce") || strings.Contains(name, "tesla") || strings.Contains(name, "a100") || strings.Contains(name, "h100") || strings.Contains(name, "l40") || strings.Contains(name, "rtx"):
		p.Vendor = "nvidia"
	case strings.Contains(name, "amd") || strings.Contains(name, "radeon") || strings.Contains(name, "instinct"):
		p.Vendor = "amd"
	case strings.Contains(name, "apple") || strings.Contains(name, "metal"):
		p.Vendor = "apple"
	default:
		if inv.GPUDriver != "" {
			p.Vendor = "nvidia"
		}
	}
	return p
}

func suggestCapacity(inv agentInventory) int {
	if inv.GPUVRAMMBTotal <= 0 {
		return 1
	}
	// Rough seats: ~8 GiB VRAM per concurrent generation seat.
	seats := inv.GPUVRAMMBTotal / (8 * 1024)
	if seats < 1 {
		return 1
	}
	if seats > 64 {
		return 64
	}
	return seats
}

type discoveredService struct {
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Port        int    `json:"port,omitempty"`
	SystemdUnit string `json:"systemd_unit,omitempty"`
	BaseURL     string `json:"base_url,omitempty"`
	State       string `json:"state,omitempty"`
	Source      string `json:"source"`
}

func discoverLocalServices(ctx context.Context) []discoveredService {
	candidates := []struct {
		name, kind, unit string
		port             int
	}{
		{"ollama", "ollama", "ollama.service", 11434},
		{"vllm", "openai", "vllm.service", 8000},
		{"llama-cpp", "openai", "llama.service", 8080},
		{"text-generation-inference", "openai", "tgi.service", 8080},
	}
	var out []discoveredService
	for _, c := range candidates {
		item := discoveredService{Name: c.name, Kind: c.kind, Port: c.port, SystemdUnit: c.unit, Source: "probe"}
		base := "http://127.0.0.1:" + strconv.Itoa(c.port)
		item.BaseURL = base
		if unitActive(ctx, c.unit) {
			item.State = "systemd_active"
			item.Source = "systemd"
			out = append(out, item)
			continue
		}
		if portOpen(ctx, c.port) {
			item.State = "port_open"
			out = append(out, item)
		}
	}
	return out
}

func unitActive(ctx context.Context, unit string) bool {
	if _, err := exec.LookPath("systemctl"); err != nil {
		return false
	}
	cmdCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(cmdCtx, "systemctl", "is-active", "--quiet", unit)
	return cmd.Run() == nil
}

func portOpen(ctx context.Context, port int) bool {
	d := net.Dialer{Timeout: 400 * time.Millisecond}
	conn, err := d.DialContext(ctx, "tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

type localModel struct {
	Name   string `json:"name"`
	Digest string `json:"digest,omitempty"`
	Size   int64  `json:"size,omitempty"`
	Engine string `json:"engine"`
}

func listLocalModels(ctx context.Context) []localModel {
	client := &http.Client{Timeout: 2 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:11434/api/tags", nil)
	if err != nil {
		return nil
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var body struct {
		Models []struct {
			Name       string `json:"name"`
			Digest     string `json:"digest"`
			Size       int64  `json:"size"`
			Details    any    `json:"details"`
			ModifiedAt string `json:"modified_at"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil
	}
	out := make([]localModel, 0, len(body.Models))
	for _, m := range body.Models {
		out = append(out, localModel{Name: m.Name, Digest: m.Digest, Size: m.Size, Engine: "ollama"})
	}
	return out
}

type gpuTelemetry struct {
	UpdatedAt string           `json:"updated_at"`
	GPUs      []gpuTelemetryRow `json:"gpus"`
}

type gpuTelemetryRow struct {
	Index       int     `json:"index"`
	Name        string  `json:"name"`
	UtilPercent float64 `json:"util_percent"`
	MemUsedMB   int     `json:"mem_used_mb"`
	MemTotalMB  int     `json:"mem_total_mb"`
	TempC       float64 `json:"temp_c"`
	PowerW      float64 `json:"power_w"`
}

func readGPUTelemetry(ctx context.Context) gpuTelemetry {
	out := gpuTelemetry{UpdatedAt: time.Now().UTC().Format(time.RFC3339)}
	if _, err := exec.LookPath("nvidia-smi"); err != nil {
		return out
	}
	cmdCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cmdCtx, "nvidia-smi",
		"--query-gpu=index,name,utilization.gpu,memory.used,memory.total,temperature.gpu,power.draw",
		"--format=csv,noheader,nounits")
	raw, err := cmd.Output()
	if err != nil {
		return out
	}
	sc := bufio.NewScanner(strings.NewReader(string(raw)))
	for sc.Scan() {
		parts := strings.Split(sc.Text(), ",")
		if len(parts) < 7 {
			continue
		}
		idx, _ := strconv.Atoi(strings.TrimSpace(parts[0]))
		util, _ := strconv.ParseFloat(strings.TrimSpace(parts[2]), 64)
		memUsed, _ := strconv.Atoi(strings.TrimSpace(parts[3]))
		memTotal, _ := strconv.Atoi(strings.TrimSpace(parts[4]))
		temp, _ := strconv.ParseFloat(strings.TrimSpace(parts[5]), 64)
		power, _ := strconv.ParseFloat(strings.TrimSpace(parts[6]), 64)
		out.GPUs = append(out.GPUs, gpuTelemetryRow{
			Index: idx, Name: strings.TrimSpace(parts[1]),
			UtilPercent: util, MemUsedMB: memUsed, MemTotalMB: memTotal,
			TempC: temp, PowerW: power,
		})
	}
	return out
}

func updateStatus(version string) map[string]any {
	ollamaVer := ""
	if path, err := exec.LookPath("ollama"); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, path, "--version")
		if b, err := cmd.Output(); err == nil {
			ollamaVer = strings.TrimSpace(string(b))
		}
	}
	bin, _ := os.Executable()
	return map[string]any{
		"agent_version":   version,
		"agent_binary":    filepath.Base(bin),
		"ollama_version":  ollamaVer,
		"update_channel":  "manual",
		"note":            "Mise à jour orchestrée côté gateway (drain → replace binary/unit → health).",
	}
}
