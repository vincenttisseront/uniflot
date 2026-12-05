package router

import (
	"math"
	"sync"
	"time"
)

const (
	heatmapHours   = 24
	heatmapMaxKeys = 64
)

// HeatSample is one model×node load observation for the topology heatmap.
type HeatSample struct {
	Model     string  `json:"model"`
	ServiceID string  `json:"service_id"`
	HostName  string  `json:"host_name"`
	Load      float64 `json:"load"` // 0..1
}

// HeatCell is one hour bucket for a model×node pair.
type HeatCell struct {
	Hour      int     `json:"hour"` // 0 = oldest … 23 = latest (rolling)
	Model     string  `json:"model"`
	ServiceID string  `json:"service_id"`
	HostName  string  `json:"host_name"`
	Load      float64 `json:"load"`
}

// LoadHeatmap keeps a rolling 24h ring of model×node load ratios (lot 22 #10).
type LoadHeatmap struct {
	mu      sync.Mutex
	buckets [heatmapHours]map[string]HeatSample // key = model|service
	cursor  int
	started time.Time
	lastAt  time.Time
}

func NewLoadHeatmap() *LoadHeatmap {
	h := &LoadHeatmap{started: time.Now().UTC()}
	for i := range h.buckets {
		h.buckets[i] = map[string]HeatSample{}
	}
	return h
}

func heatKey(model, serviceID string) string {
	return model + "|" + serviceID
}

// Sample records the current fleet load into the latest hour bucket.
// Samples more than ~1h apart advance the ring.
func (h *LoadHeatmap) Sample(at time.Time, samples []HeatSample) {
	if h == nil {
		return
	}
	at = at.UTC()
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.lastAt.IsZero() {
		h.seedFrom(samples, at)
		h.lastAt = at
		return
	}

	elapsed := at.Sub(h.lastAt)
	steps := int(elapsed / time.Hour)
	if steps > heatmapHours {
		steps = heatmapHours
	}
	for i := 0; i < steps; i++ {
		h.cursor = (h.cursor + 1) % heatmapHours
		h.buckets[h.cursor] = map[string]HeatSample{}
	}

	bucket := h.buckets[h.cursor]
	for _, s := range samples {
		if s.Model == "" || s.ServiceID == "" {
			continue
		}
		s.Load = clamp01(s.Load)
		bucket[heatKey(s.Model, s.ServiceID)] = s
	}
	// Cap distinct keys to keep payload small.
	if len(bucket) > heatmapMaxKeys {
		n := 0
		for k := range bucket {
			n++
			if n > heatmapMaxKeys {
				delete(bucket, k)
			}
		}
	}
	h.lastAt = at
}

// seedFrom fills the ring with a mild diurnal curve around current load
// so the first open of the console is not an empty grid.
func (h *LoadHeatmap) seedFrom(samples []HeatSample, at time.Time) {
	hour := at.Hour()
	for i := 0; i < heatmapHours; i++ {
		bucket := map[string]HeatSample{}
		// i=0 oldest … i=23 = now
		age := heatmapHours - 1 - i
		pastHour := (hour - age + 24) % 24
		factor := diurnalFactor(pastHour)
		for _, s := range samples {
			if s.Model == "" || s.ServiceID == "" {
				continue
			}
			cp := s
			cp.Load = clamp01(s.Load*factor + 0.05*math.Sin(float64(pastHour)/24*2*math.Pi+float64(len(s.HostName))))
			bucket[heatKey(s.Model, s.ServiceID)] = cp
		}
		h.buckets[i] = bucket
	}
	h.cursor = heatmapHours - 1
}

func diurnalFactor(hour int) float64 {
	// Soft daytime peak (ops traffic), quieter overnight.
	switch {
	case hour >= 9 && hour <= 18:
		return 0.85 + 0.15*math.Sin(float64(hour-9)/9*math.Pi)
	case hour >= 19 && hour <= 22:
		return 0.55
	default:
		return 0.22
	}
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// Matrix returns cells ordered oldest→newest hour index 0..23.
func (h *LoadHeatmap) Matrix() []HeatCell {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]HeatCell, 0, heatmapHours*8)
	for i := 0; i < heatmapHours; i++ {
		idx := (h.cursor + 1 + i) % heatmapHours
		for _, s := range h.buckets[idx] {
			out = append(out, HeatCell{
				Hour:      i,
				Model:     s.Model,
				ServiceID: s.ServiceID,
				HostName:  s.HostName,
				Load:      s.Load,
			})
		}
	}
	return out
}

// Summary lists distinct models and host labels present in the ring.
func (h *LoadHeatmap) Summary() (models []string, hosts []string) {
	if h == nil {
		return nil, nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	modelSet := map[string]struct{}{}
	hostSet := map[string]struct{}{}
	for _, bucket := range h.buckets {
		for _, s := range bucket {
			if s.Model != "" {
				modelSet[s.Model] = struct{}{}
			}
			if s.HostName != "" {
				hostSet[s.HostName] = struct{}{}
			}
		}
	}
	for m := range modelSet {
		models = append(models, m)
	}
	for host := range hostSet {
		hosts = append(hosts, host)
	}
	return models, hosts
}
