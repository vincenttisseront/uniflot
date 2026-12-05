package router

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/metrics"
	"github.com/vincenttisseront/uniflot/gateway/internal/trace"
)

// HandleOpenAIModels implements GET /v1/models from the federated catalogue.
func (p *Proxy) HandleOpenAIModels(w http.ResponseWriter, r *http.Request) {
	rights := rightsFromRequest(r)
	models, err := p.Selector.Catalogue(r.Context(), rights)
	if err != nil {
		http.Error(w, `{"error":{"message":"inventory unavailable","type":"server_error"}}`, http.StatusInternalServerError)
		return
	}
	type item struct {
		ID      string `json:"id"`
		Object  string `json:"object"`
		Created int64  `json:"created"`
		OwnedBy string `json:"owned_by"`
	}
	data := make([]item, 0, len(models))
	for _, m := range models {
		live := false
		for _, rep := range m.Replicas {
			if !rep.Stale {
				live = true
				break
			}
		}
		if !live && len(m.Replicas) > 0 {
			continue
		}
		data = append(data, item{
			ID:      m.PublicName,
			Object:  "model",
			Created: m.LastSeenAt.Unix(),
			OwnedBy: "uniflot",
		})
	}
	writeJSON(w, map[string]any{"object": "list", "data": data})
}

// HandleOpenAIChatCompletions implements POST /v1/chat/completions (± SSE).
// Lot 16: relays tools / tool_choice / response_format JSON to Ollama when present.
func (p *Proxy) HandleOpenAIChatCompletions(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, `{"error":{"message":"bad request","type":"invalid_request_error"}}`, http.StatusBadRequest)
		return
	}
	req, err := ParseOpenAIChatRequest(body)
	if err != nil {
		http.Error(w, `{"error":{"message":"model required","type":"invalid_request_error"}}`, http.StatusBadRequest)
		return
	}
	flags := DetectCompatFlags(req)

	priority := ParsePriorityClass(r)
	w.Header().Set("X-Uniflot-Priority", priority.HeaderValue())
	w.Header().Set("X-Uniflot-OpenAI-Compat", compatHeaderValue(flags))

	cachePol := p.cachePolicySnapshot()
	cacheKey := ""
	if cachePol.Enabled {
		if req.Stream {
			w.Header().Set("X-Uniflot-Cache", CacheBypass)
		} else {
			cacheKey = PromptCacheKey(req.Model, body)
			if hit, ok := p.Cache.Get(cacheKey); ok {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Uniflot-Cache", CacheHit)
				w.WriteHeader(hit.StatusCode)
				_, _ = w.Write(hit.Body)
				return
			}
			w.Header().Set("X-Uniflot-Cache", CacheMiss)
		}
	} else {
		w.Header().Set("X-Uniflot-Cache", CacheDisabled)
	}

	rights := rightsFromRequest(r)
	sessionID := r.Header.Get("X-Uniflot-Session")
	live, cand, canaryHit, sticky, err := p.acquirePrimary(r.Context(), req.Model, rights, sessionID, priority)
	if err != nil {
		p.writeOpenAIRouteError(w, r, err, req.Model)
		return
	}
	defer p.Selector.Fleet.Release(live.ServiceID, live.ID)

	msgs := req.ToChatMessages()
	mode, maxTok := p.contextPolicy()
	ctxRes := TruncateMessages(msgs, mode, maxTok)
	stream := req.Stream
	upstreamPayload, _ := json.Marshal(BuildOllamaChatPayload(
		cand.UpstreamName, ctxRes.Messages, stream, req.Tools, req.ToolChoice, req.ResponseFormat,
	))
	shadowPayload, _ := json.Marshal(BuildOllamaChatPayload(
		req.Model, ctxRes.Messages, stream, req.Tools, req.ToolChoice, req.ResponseFormat,
	))

	svc := cand.Service
	upCtx, cancelUp := context.WithCancel(r.Context())
	defer cancelUp()
	upReq, err := http.NewRequestWithContext(upCtx, http.MethodPost, strings.TrimRight(svc.BaseURL, "/")+"/api/chat", bytes.NewReader(upstreamPayload))
	if err != nil {
		http.Error(w, `{"error":{"message":"upstream request failed","type":"server_error"}}`, http.StatusBadGateway)
		return
	}
	upReq.Header.Set("Content-Type", "application/json")
	if svc.UpstreamToken != "" {
		upReq.Header.Set(svc.AuthHeaderName, authValue(svc))
	}
	trace.ApplyUpstreamFromContext(r.Context(), upReq.Header)
	corrID := trace.CorrelationID(r.Context(), live.ID)
	started := time.Now()
	resp, err := p.HTTP.Do(upReq)
	if err != nil {
		p.recordCanaryOutcome(r.Context(), req.Model, canaryHit, cand, corrID, 0, int(time.Since(started).Milliseconds()), err.Error())
		http.Error(w, `{"error":{"message":"upstream unreachable","type":"server_error"}}`, http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	latencyMs := int(time.Since(started).Milliseconds())
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(resp.Body)
		p.recordCanaryOutcome(r.Context(), req.Model, canaryHit, cand, corrID, resp.StatusCode, latencyMs, strings.TrimSpace(string(b)))
		if p.Traffic != nil {
			p.Traffic.MaybeShadow(r.Context(), p.HTTP, req.Model, "/api/chat", shadowPayload, svc, resp.StatusCode, latencyMs, corrID)
		}
		http.Error(w, fmt.Sprintf(`{"error":{"message":%q,"type":"upstream_error"}}`, strings.TrimSpace(string(b))), resp.StatusCode)
		return
	}

	p.recordCanaryOutcome(r.Context(), req.Model, canaryHit, cand, corrID, resp.StatusCode, latencyMs, "")
	if p.Traffic != nil {
		p.Traffic.MaybeShadow(r.Context(), p.HTTP, req.Model, "/api/chat", shadowPayload, svc, resp.StatusCode, latencyMs, corrID)
		p.Traffic.MaybeDualPathCanary(r.Context(), p.HTTP, req.Model, "/api/chat", shadowPayload, svc, resp.StatusCode, latencyMs, corrID, canaryHit)
	}

	streamPol := p.streamPolicySnapshot()
	p.RecordFailoverIfNeeded(r.Context(), req.Model, svc.ID, live.ID)
	p.WriteOpsHeadersSticky(w, r.Context(), svc, live.ID, sticky)
	w.Header().Set("X-Uniflot-Context", contextHeaderValue(ctxRes))
	w.Header().Set("X-Uniflot-Stream", streamModeHeader(streamPol))
	if canaryHit {
		w.Header().Set("X-Uniflot-Canary", "1")
	}
	id := "chatcmpl-" + live.ID
	created := time.Now().Unix()
	observed := metrics.NewObservedReader(resp.Body)

	if !stream {
		raw, _ := io.ReadAll(observed)
		var ollama struct {
			Message  OllamaMessage `json:"message"`
			Response string        `json:"response"`
		}
		_ = json.Unmarshal(raw, &ollama)
		msg, finish := MapOllamaAssistantToOpenAI(ollama.Message, ollama.Response)
		payload, _ := json.Marshal(map[string]any{
			"id":      id,
			"object":  "chat.completion",
			"created": created,
			"model":   req.Model,
			"choices": []map[string]any{{
				"index":         0,
				"message":       msg,
				"finish_reason": finish,
			}},
		})
		if cacheKey != "" {
			p.Cache.Put(cacheKey, CachedResponse{
				StatusCode:  http.StatusOK,
				ContentType: "application/json",
				Body:        payload,
			})
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
		p.observePerf(r.Context(), req.Model, false, observed, float64(latencyMs))
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	_ = PipeOpenAISSE(w, observed, cancelUp, streamPol, OpenAISSEMeta{
		ID:      id,
		Created: created,
		Model:   req.Model,
	})
	p.observePerf(r.Context(), req.Model, true, observed, 0)
}

func writeOpenAIRouteError(w http.ResponseWriter, err error) {
	writeOpenAIRouteErrorWithHook(w, err, nil, "")
}

func (p *Proxy) writeOpenAIRouteError(w http.ResponseWriter, r *http.Request, err error, publicModel string) {
	hook := func(model string) {
		if p != nil && p.OnModelUnavailable != nil {
			p.OnModelUnavailable(r.Context(), model)
		}
	}
	writeOpenAIRouteErrorWithHook(w, err, hook, publicModel)
}

func writeOpenAIRouteErrorWithHook(w http.ResponseWriter, err error, onUnavailable func(string), publicModel string) {
	switch err {
	case ErrModelUnknown, ErrForbidden:
		http.Error(w, `{"error":{"message":"model not found","type":"invalid_request_error"}}`, http.StatusNotFound)
	case ErrNoReplica:
		if onUnavailable != nil {
			onUnavailable(publicModel)
		}
		w.Header().Set("Retry-After", "5")
		http.Error(w, `{"error":{"message":"no healthy replica","type":"server_error"}}`, http.StatusServiceUnavailable)
	case ErrSaturated, ErrQueueFull:
		w.Header().Set("Retry-After", "2")
		http.Error(w, `{"error":{"message":"fleet saturated","type":"server_error"}}`, http.StatusTooManyRequests)
	default:
		http.Error(w, fmt.Sprintf(`{"error":{"message":%q,"type":"server_error"}}`, err.Error()), http.StatusInternalServerError)
	}
}
