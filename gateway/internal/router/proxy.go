package router

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

type Proxy struct {
	Selector *Selector
	HTTP     *http.Client
}

func NewProxy(sel *Selector) *Proxy {
	return &Proxy{
		Selector: sel,
		HTTP: &http.Client{
			Timeout: 0, // streaming
		},
	}
}

func (p *Proxy) HandleGenerate(w http.ResponseWriter, r *http.Request) {
	p.handleInference(w, r, "/api/generate")
}

func (p *Proxy) HandleChat(w http.ResponseWriter, r *http.Request) {
	p.handleInference(w, r, "/api/chat")
}

func (p *Proxy) handleInference(w http.ResponseWriter, r *http.Request, path string) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, `{"error":"bad request"}`, http.StatusBadRequest)
		return
	}
	var meta struct {
		Model string `json:"model"`
	}
	if err := json.Unmarshal(body, &meta); err != nil || meta.Model == "" {
		http.Error(w, `{"error":"model required"}`, http.StatusBadRequest)
		return
	}

	req, cand, err := p.Selector.AcquireForModel(r.Context(), meta.Model)
	if err != nil {
		writeRouteError(w, err)
		return
	}
	defer p.Selector.Fleet.Release(req.ServiceID, req.ID)

	svc := cand.Service
	upstreamBody := rewriteModel(body, cand.UpstreamName)
	upReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, strings.TrimRight(svc.BaseURL, "/")+path, bytes.NewReader(upstreamBody))
	if err != nil {
		http.Error(w, `{"error":"upstream request failed"}`, http.StatusBadGateway)
		return
	}
	upReq.Header.Set("Content-Type", "application/json")
	if svc.UpstreamToken != "" {
		upReq.Header.Set(svc.AuthHeaderName, authValue(svc))
	}

	started := time.Now()
	resp, err := p.HTTP.Do(upReq)
	if err != nil {
		log.Printf("upstream error service=%s model=%s: %v", svc.ID, meta.Model, err)
		http.Error(w, `{"error":"upstream unreachable"}`, http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	for k, vals := range resp.Header {
		if strings.EqualFold(k, "Transfer-Encoding") || strings.EqualFold(k, "Content-Length") {
			continue
		}
		for _, v := range vals {
			w.Header().Add(k, v)
		}
	}
	w.Header().Set("X-Uniflot-Service", svc.ID)
	w.Header().Set("X-Uniflot-Request", req.ID)
	w.WriteHeader(resp.StatusCode)

	flusher, _ := w.(http.Flusher)
	buf := make([]byte, 4096)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, writeErr := w.Write(buf[:n]); writeErr != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
		if readErr != nil {
			if readErr != io.EOF {
				log.Printf("stream end err request=%s after=%s: %v", req.ID, time.Since(started), readErr)
			}
			return
		}
	}
}

func (p *Proxy) HandleTags(w http.ResponseWriter, r *http.Request) {
	models, err := p.Selector.Store.ListModels(r.Context())
	if err != nil {
		http.Error(w, `{"error":"inventory unavailable"}`, http.StatusInternalServerError)
		return
	}
	// Deduplicate by public name for lot 1 minimal federation.
	seen := map[string]store.ModelReplica{}
	for _, m := range models {
		if _, ok := seen[m.PublicName]; !ok {
			seen[m.PublicName] = m
		}
	}
	type tag struct {
		Name       string `json:"name"`
		Model      string `json:"model"`
		ModifiedAt string `json:"modified_at"`
		Size       int64  `json:"size"`
		Digest     string `json:"digest"`
	}
	out := make([]tag, 0, len(seen))
	for _, m := range seen {
		out = append(out, tag{
			Name:       m.PublicName,
			Model:      m.PublicName,
			ModifiedAt: m.LastSeenAt.UTC().Format(time.RFC3339),
			Digest:     m.Digest,
			Size:       0,
		})
	}
	writeJSON(w, map[string]any{"models": out})
}

func writeRouteError(w http.ResponseWriter, err error) {
	switch err {
	case ErrModelUnknown:
		http.Error(w, `{"error":"model not found"}`, http.StatusNotFound)
	case ErrNoReplica:
		w.Header().Set("Retry-After", "5")
		http.Error(w, `{"error":"no healthy replica admitting traffic"}`, http.StatusServiceUnavailable)
	case ErrSaturated:
		w.Header().Set("Retry-After", "2")
		http.Error(w, `{"error":"fleet saturated"}`, http.StatusTooManyRequests)
	default:
		http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusInternalServerError)
	}
}

func rewriteModel(body []byte, upstreamName string) []byte {
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		return body
	}
	raw["model"] = upstreamName
	b, err := json.Marshal(raw)
	if err != nil {
		return body
	}
	return b
}

func authValue(svc store.Service) string {
	if strings.EqualFold(svc.AuthHeaderType, "Bearer") {
		return "Bearer " + svc.UpstreamToken
	}
	if strings.EqualFold(svc.AuthHeaderType, "Raw") {
		return svc.UpstreamToken
	}
	return svc.AuthHeaderType + " " + svc.UpstreamToken
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// ProbeUpstream checks /api/tags on a service.
func ProbeUpstream(ctx context.Context, client *http.Client, svc store.Service) (store.HealthStatus, string, []store.ModelReplica, error) {
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(svc.BaseURL, "/")+"/api/tags", nil)
	if err != nil {
		return store.HealthUnhealthy, err.Error(), nil, err
	}
	if svc.UpstreamToken != "" {
		req.Header.Set(svc.AuthHeaderName, authValue(svc))
	}
	resp, err := client.Do(req)
	if err != nil {
		return store.HealthUnhealthy, err.Error(), nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return store.HealthAuthRefused, fmt.Sprintf("HTTP %d", resp.StatusCode), nil, nil
	}
	if resp.StatusCode >= 300 {
		return store.HealthUnhealthy, fmt.Sprintf("HTTP %d", resp.StatusCode), nil, nil
	}
	var parsed struct {
		Models []struct {
			Name   string `json:"name"`
			Model  string `json:"model"`
			Digest string `json:"digest"`
		} `json:"models"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return store.HealthUnhealthy, "invalid tags payload", nil, err
	}
	now := time.Now().UTC()
	var models []store.ModelReplica
	for _, m := range parsed.Models {
		name := m.Name
		if name == "" {
			name = m.Model
		}
		models = append(models, store.ModelReplica{
			ServiceID:    svc.ID,
			PublicName:   name,
			UpstreamName: name,
			Digest:       m.Digest,
			LastSeenAt:   now,
		})
	}
	return store.HealthHealthy, fmt.Sprintf("HTTP %d", resp.StatusCode), models, nil
}
