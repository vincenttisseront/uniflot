package api

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type agentInventory struct {
	CPUModel       string          `json:"cpu_model"`
	CPUCores       int             `json:"cpu_cores"`
	GPUSummary     string          `json:"gpu_summary"`
	GPUDriver      string          `json:"gpu_driver"`
	GPUVRAMMBTotal int             `json:"gpu_vram_mb_total"`
	GPUVRAMMBFree  int             `json:"gpu_vram_mb_free"`
	GPUs           []agentGPUEntry `json:"gpus"`
}

type agentGPUEntry struct {
	Name       string `json:"name"`
	Driver     string `json:"driver"`
	VRAMMB     int    `json:"vram_mb"`
	VRAMFreeMB int    `json:"vram_free_mb"`
}

func detectInventory(ctx context.Context) agentInventory {
	inv := agentInventory{
		CPUModel: strings.TrimSpace(readCPUModel()),
		CPUCores: runtime.NumCPU(),
	}
	inv.GPUs, inv.GPUDriver, inv.GPUVRAMMBTotal, inv.GPUVRAMMBFree = readGPUs(ctx)
	inv.GPUSummary = summarizeGPUs(inv.GPUs)
	return inv
}

func readCPUModel() string {
	f, err := os.Open("/proc/cpuinfo")
	if err != nil {
		return runtime.GOARCH
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(strings.ToLower(line), "model name") {
			if _, value, ok := strings.Cut(line, ":"); ok {
				return strings.TrimSpace(value)
			}
		}
	}
	return runtime.GOARCH
}

func readGPUs(ctx context.Context) ([]agentGPUEntry, string, int, int) {
	if _, err := exec.LookPath("nvidia-smi"); err != nil {
		return nil, "", 0, 0
	}
	cmdCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cmdCtx, "nvidia-smi", "--query-gpu=name,memory.total,memory.free,driver_version", "--format=csv,noheader,nounits")
	out, err := cmd.Output()
	if err != nil {
		return nil, "", 0, 0
	}
	var (
		gpus   []agentGPUEntry
		driver string
		total  int
		free   int
	)
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	for sc.Scan() {
		parts := strings.Split(sc.Text(), ",")
		if len(parts) < 4 {
			continue
		}
		vram, _ := strconv.Atoi(strings.TrimSpace(parts[1]))
		vramFree, _ := strconv.Atoi(strings.TrimSpace(parts[2]))
		gpu := agentGPUEntry{
			Name:       strings.TrimSpace(parts[0]),
			VRAMMB:     vram,
			VRAMFreeMB: vramFree,
			Driver:     strings.TrimSpace(parts[3]),
		}
		if driver == "" {
			driver = gpu.Driver
		}
		total += gpu.VRAMMB
		free += gpu.VRAMFreeMB
		gpus = append(gpus, gpu)
	}
	return gpus, driver, total, free
}

func summarizeGPUs(gpus []agentGPUEntry) string {
	if len(gpus) == 0 {
		return "Aucun GPU détecté"
	}
	counts := map[string]int{}
	order := make([]string, 0, len(gpus))
	for _, gpu := range gpus {
		if _, ok := counts[gpu.Name]; !ok {
			order = append(order, gpu.Name)
		}
		counts[gpu.Name]++
	}
	parts := make([]string, 0, len(order))
	for _, name := range order {
		part := name
		if counts[name] > 1 {
			part += " x" + strconv.Itoa(counts[name])
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, ", ")
}
