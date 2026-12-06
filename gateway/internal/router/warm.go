package router

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/httputil"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

// WarmPool keeps N models hot per admitting Ollama node via keep_alive probes.
type WarmPool struct {
	Store  *store.Store
	Fleet  *Fleet
	HTTP   *http.Client
	OnEvent func(store.AuditEvent)

	mu       sync.Mutex
	last     WarmReconcileReport
	lastAt   time.Time
}

type WarmReconcileReport struct {
	Enabled   bool                         `json:"enabled"`
	Size      int                          `json:"size"`
	KeepAlive string                       `json:"keep_alive"`
	Services  []WarmServiceReport          `json:"services"`
	Errors    []string                     `json:"errors,omitempty"`
	At        time.Time                    `json:"at"`
}

type WarmServiceReport struct {
	ServiceID string   `json:"service_id"`
	Desired   []string `json:"desired"`
	Loaded    []string `json:"loaded,omitempty"`
	Pinned    []string `json:"pinned,omitempty"`
	Warmed    []string `json:"warmed,omitempty"`
	Skipped   string   `json:"skipped,omitempty"`
	Error     string   `json:"error,omitempty"`
}

func (w *WarmPool) LastReport() WarmReconcileReport {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.last
}

func (w *WarmPool) Reconcile(ctx context.Context) WarmReconcileReport {
	report := WarmReconcileReport{At: time.Now().UTC()}
	if w == nil || w.Store == nil {
		report.Errors = append(report.Errors, "warm pool unavailable")
		w.save(report)
		return report
	}
	settings, err := w.Store.GetFleetSettings(ctx)
	if err != nil {
		report.Errors = append(report.Errors, "fleet settings: "+err.Error())
		w.save(report)
		return report
	}
	report.Enabled = settings.WarmPoolEnabled
	report.Size = settings.WarmPoolSize
	report.KeepAlive = settings.WarmKeepAlive
	if !settings.WarmPoolEnabled {
		w.save(report)
		return report
	}

	client := w.HTTP
	if client == nil {
		client = &http.Client{Timeout: 45 * time.Second}
	}

	services, err := w.Store.ListServices(ctx)
	if err != nil {
		report.Errors = append(report.Errors, err.Error())
		w.save(report)
		return report
	}
	models, _ := w.Store.ListModels(ctx)
	pins, _ := w.Store.ListWarmPins(ctx)
	pinsBySvc := map[string][]store.WarmPin{}
	for _, p := range pins {
		pinsBySvc[p.ServiceID] = append(pinsBySvc[p.ServiceID], p)
	}
	modelsBySvc := map[string][]string{}
	for _, m := range models {
		if m.UpstreamName == "" {
			continue
		}
		modelsBySvc[m.ServiceID] = append(modelsBySvc[m.ServiceID], m.UpstreamName)
	}
	for sid := range modelsBySvc {
		sort.Strings(modelsBySvc[sid])
	}

	for _, svc := range services {
		if svc.Kind == "mcp" || IsOpenAICompatKind(svc.Kind) {
			// Warm pool uses Ollama /api/ps + keep_alive — skip OpenAI-compat upstreams.
			continue
		}
		row := WarmServiceReport{ServiceID: svc.ID}
		if svc.DesiredState == store.DesiredMaintenance {
			row.Skipped = "maintenance"
			report.Services = append(report.Services, row)
			continue
		}
		if w.Fleet != nil {
			adm := w.Fleet.Admission(svc.ID)
			if adm != store.AdmissionAdmitting {
				row.Skipped = string(adm)
				report.Services = append(report.Services, row)
				continue
			}
		}
		svcPins := pinsBySvc[svc.ID]
		for _, p := range svcPins {
			row.Pinned = append(row.Pinned, p.UpstreamName)
		}
		desired := store.WarmDesiredModels(svcPins, modelsBySvc[svc.ID], settings.WarmPoolSize)
		row.Desired = desired
		loaded, loadErr := listLoadedModels(ctx, client, svc)
		if loadErr != nil {
			row.Error = loadErr.Error()
			report.Services = append(report.Services, row)
			report.Errors = append(report.Errors, svc.ID+": "+loadErr.Error())
			continue
		}
		row.Loaded = loaded
		loadedSet := map[string]struct{}{}
		for _, name := range loaded {
			loadedSet[name] = struct{}{}
			base := strings.Split(name, ":")[0]
			loadedSet[base] = struct{}{}
		}
		for _, name := range desired {
			if modelLoaded(loadedSet, name) {
				continue
			}
			if err := warmModel(ctx, client, svc, name, settings.WarmKeepAlive); err != nil {
				row.Error = err.Error()
				report.Errors = append(report.Errors, svc.ID+"/"+name+": "+err.Error())
				continue
			}
			row.Warmed = append(row.Warmed, name)
			if w.OnEvent != nil {
				w.OnEvent(store.AuditEvent{
					Actor:      "warm-pool",
					Role:       "system",
					Action:     "fleet_warm_pool",
					TargetType: "service",
					TargetID:   svc.ID,
					Result:     "warmed",
					Detail:     "model=" + name + " keep_alive=" + settings.WarmKeepAlive,
				})
			}
		}
		report.Services = append(report.Services, row)
	}
	w.save(report)
	return report
}

func (w *WarmPool) save(report WarmReconcileReport) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.last = report
	w.lastAt = report.At
}

func modelLoaded(set map[string]struct{}, name string) bool {
	if _, ok := set[name]; ok {
		return true
	}
	base := strings.Split(name, ":")[0]
	_, ok := set[base]
	return ok
}

func listLoadedModels(ctx context.Context, client *http.Client, svc store.Service) ([]string, error) {
	httpClient, err := httputil.ClientForService(client, svc.TLSSkipVerify)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(svc.BaseURL, "/")+"/api/ps", nil)
	if err != nil {
		return nil, err
	}
	if svc.UpstreamToken != "" {
		req.Header.Set(svc.AuthHeaderName, authValue(svc))
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("api/ps status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var payload struct {
		Models []struct {
			Name  string `json:"name"`
			Model string `json:"model"`
		} `json:"models"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(payload.Models))
	for _, m := range payload.Models {
		name := m.Name
		if name == "" {
			name = m.Model
		}
		if name != "" {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out, nil
}

func warmModel(ctx context.Context, client *http.Client, svc store.Service, model, keepAlive string) error {
	if strings.TrimSpace(keepAlive) == "" {
		keepAlive = "30m"
	}
	payload, _ := json.Marshal(map[string]any{
		"model":      model,
		"messages":   []map[string]string{},
		"stream":     false,
		"keep_alive": keepAlive,
	})
	httpClient, err := httputil.ClientForService(client, svc.TLSSkipVerify)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(svc.BaseURL, "/")+"/api/chat", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if svc.UpstreamToken != "" {
		req.Header.Set(svc.AuthHeaderName, authValue(svc))
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("warm status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	log.Printf("warm-pool loaded service=%s model=%s keep_alive=%s", svc.ID, model, keepAlive)
	return nil
}
