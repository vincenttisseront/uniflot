package router

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/httputil"
	"github.com/vincenttisseront/uniflot/gateway/internal/trace"
)

// EmbedPolicy controls gateway-side /v1/embeddings batching (lot 13).
type EmbedPolicy struct {
	BatchMax         int // max inputs per upstream /api/embed call
	BatchConcurrency int // parallel upstream calls when splitting
}

func normalizeEmbedPolicy(p EmbedPolicy) EmbedPolicy {
	if p.BatchMax <= 0 {
		p.BatchMax = 32
	}
	if p.BatchConcurrency <= 0 {
		p.BatchConcurrency = 4
	}
	return p
}

// ParseEmbedInputs accepts OpenAI-style input: string or []string.
func ParseEmbedInputs(raw json.RawMessage) ([]string, error) {
	if len(bytes.TrimSpace(raw)) == 0 || string(raw) == "null" {
		return nil, fmt.Errorf("input required")
	}
	var asString string
	if err := json.Unmarshal(raw, &asString); err == nil {
		return []string{asString}, nil
	}
	var asList []string
	if err := json.Unmarshal(raw, &asList); err == nil {
		if len(asList) == 0 {
			return nil, fmt.Errorf("input required")
		}
		return asList, nil
	}
	return nil, fmt.Errorf("input must be string or array of strings")
}

// SplitEmbedBatches slices inputs into chunks of at most batchMax.
func SplitEmbedBatches(inputs []string, batchMax int) [][]string {
	if batchMax <= 0 {
		batchMax = 32
	}
	if len(inputs) == 0 {
		return nil
	}
	out := make([][]string, 0, (len(inputs)+batchMax-1)/batchMax)
	for i := 0; i < len(inputs); i += batchMax {
		end := i + batchMax
		if end > len(inputs) {
			end = len(inputs)
		}
		out = append(out, inputs[i:end])
	}
	return out
}

// HandleOpenAIEmbeddings implements POST /v1/embeddings with gateway-side batching.
func (p *Proxy) HandleOpenAIEmbeddings(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, `{"error":{"message":"bad request","type":"invalid_request_error"}}`, http.StatusBadRequest)
		return
	}
	var req struct {
		Model string          `json:"model"`
		Input json.RawMessage `json:"input"`
	}
	if err := json.Unmarshal(body, &req); err != nil || strings.TrimSpace(req.Model) == "" {
		http.Error(w, `{"error":{"message":"model required","type":"invalid_request_error"}}`, http.StatusBadRequest)
		return
	}
	inputs, err := ParseEmbedInputs(req.Input)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":{"message":%q,"type":"invalid_request_error"}}`, err.Error()), http.StatusBadRequest)
		return
	}

	rights := rightsFromRequest(r)
	// Embeddings default to batch/index priority; header can promote to VIP.
	priority := PriorityBatch
	if strings.TrimSpace(r.Header.Get("X-Uniflot-Priority")) != "" {
		priority = ParsePriorityClass(r)
	}
	w.Header().Set("X-Uniflot-Priority", priority.HeaderValue())
	// Embeddings skip sticky KV affinity.
	live, cand, _, err := p.Selector.AcquireForModelRightsStickyClass(r.Context(), req.Model, rights, "", priority)
	if err != nil {
		p.writeOpenAIRouteError(w, r, err, req.Model)
		return
	}
	defer p.Selector.Fleet.Release(live.ServiceID, live.ID)

	policy := p.embedPolicySnapshot()
	batches := SplitEmbedBatches(inputs, policy.BatchMax)
	vectors, err := p.embedBatches(r.Context(), cand, batches, policy.BatchConcurrency)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":{"message":%q,"type":"upstream_error"}}`, err.Error()), http.StatusBadGateway)
		return
	}

	data := make([]map[string]any, 0, len(vectors))
	for i, vec := range vectors {
		data = append(data, map[string]any{
			"object":    "embedding",
			"index":     i,
			"embedding": vec,
		})
	}

	p.RecordFailoverIfNeeded(r.Context(), req.Model, cand.Service.ID, live.ID)
	p.WriteOpsHeaders(w, r.Context(), cand.Service, live.ID)
	w.Header().Set("X-Uniflot-Embed-Batch", fmt.Sprintf("%d/%d", len(inputs), len(batches)))
	writeJSON(w, map[string]any{
		"object": "list",
		"data":   data,
		"model":  req.Model,
		"usage": map[string]any{
			"prompt_tokens": 0,
			"total_tokens":  0,
		},
	})
}

func (p *Proxy) embedBatches(ctx context.Context, cand Candidate, batches [][]string, concurrency int) ([][]float64, error) {
	if concurrency <= 0 {
		concurrency = 4
	}
	type job struct {
		idx  int
		in   []string
		out  [][]float64
		err  error
	}
	jobs := make([]job, len(batches))
	for i, b := range batches {
		jobs[i] = job{idx: i, in: b}
	}

	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	for i := range jobs {
		wg.Add(1)
		go func(j *job) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			vecs, err := p.callOllamaEmbed(ctx, cand, j.in)
			j.out = vecs
			j.err = err
		}(&jobs[i])
	}
	wg.Wait()

	var all [][]float64
	for _, j := range jobs {
		if j.err != nil {
			return nil, j.err
		}
		if len(j.out) != len(j.in) {
			return nil, fmt.Errorf("upstream returned %d embeddings for %d inputs", len(j.out), len(j.in))
		}
		all = append(all, j.out...)
	}
	return all, nil
}

func (p *Proxy) callOllamaEmbed(ctx context.Context, cand Candidate, inputs []string) ([][]float64, error) {
	svc := cand.Service
	payload, _ := json.Marshal(map[string]any{
		"model": cand.UpstreamName,
		"input": inputs,
	})
	upReq, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(svc.BaseURL, "/")+UpstreamEmbedPath(svc.Kind), bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	upReq.Header.Set("Content-Type", "application/json")
	if svc.UpstreamToken != "" {
		upReq.Header.Set(svc.AuthHeaderName, authValue(svc))
	}
	trace.ApplyUpstreamFromContext(ctx, upReq.Header)
	base := p.HTTP
	if base == nil {
		base = &http.Client{Timeout: 60 * time.Second}
	}
	client, err := httputil.ClientForService(base, svc.TLSSkipVerify)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(upReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if IsOpenAICompatKind(svc.Kind) {
		var oa struct {
			Data []struct {
				Embedding []float64 `json:"embedding"`
			} `json:"data"`
		}
		if err := json.Unmarshal(raw, &oa); err != nil {
			return nil, fmt.Errorf("invalid openai embed payload")
		}
		out := make([][]float64, 0, len(oa.Data))
		for _, d := range oa.Data {
			out = append(out, d.Embedding)
		}
		if len(out) == 0 {
			return nil, fmt.Errorf("empty embeddings")
		}
		return out, nil
	}
	var parsed struct {
		Embeddings [][]float64 `json:"embeddings"`
		Embedding  []float64   `json:"embedding"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("invalid embed payload")
	}
	if len(parsed.Embeddings) > 0 {
		return parsed.Embeddings, nil
	}
	if len(parsed.Embedding) > 0 {
		return [][]float64{parsed.Embedding}, nil
	}
	return nil, fmt.Errorf("empty embeddings")
}
