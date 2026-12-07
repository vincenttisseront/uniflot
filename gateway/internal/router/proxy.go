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
	"sync"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
	"github.com/vincenttisseront/uniflot/gateway/internal/httputil"
	"github.com/vincenttisseront/uniflot/gateway/internal/metrics"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
	"github.com/vincenttisseront/uniflot/gateway/internal/trace"
)

type Proxy struct {
	Selector     *Selector
	HTTP         *http.Client
	Traffic      *Traffic               // optional: shadow + canary (lot 7/15)
	Metrics      *metrics.Registry      // optional: TTFT / tokens/s per key (lot 15)
	OnFleetEvent func(store.AuditEvent) // optional: failover / upstream errors
	// OnModelUnavailable fires when no healthy replica admits traffic (lot 17 webhook).
	OnModelUnavailable func(ctx context.Context, publicModel string)
	HostNames          func(ctx context.Context, serviceID string) (hostName string, desired store.DesiredState)
	Cache              *ResponseCache // optional: semantic response cache (lot 14)
	// MCP optional: fleet MCP catalogue as OpenAI tools (lot 19).
	MCP MCPToolsBridge
	// Profiles optional: capability profiles (auto, …) → concrete public models.
	Profiles ProfileResolver

	contextMu        sync.RWMutex
	contextMode      store.ContextMode
	contextMaxTokens int

	streamMu     sync.RWMutex
	streamPolicy StreamPolicy

	embedMu     sync.RWMutex
	embedPolicy EmbedPolicy
}

func NewProxy(sel *Selector) *Proxy {
	return &Proxy{
		Selector:         sel,
		contextMode:      store.ContextOff,
		contextMaxTokens: 8192,
		streamPolicy: StreamPolicy{
			CoalesceMs:       25,
			CoalesceMaxBytes: 4096,
			WriteTimeoutMs:   5000,
		},
		embedPolicy: EmbedPolicy{
			BatchMax:         32,
			BatchConcurrency: 4,
		},
		Cache: NewResponseCache(CachePolicy{}),
		HTTP: &http.Client{
			Timeout: 0, // streaming
		},
	}
}

// SetContextPolicy configures gateway-side context truncation (lot 12).
func (p *Proxy) SetContextPolicy(mode store.ContextMode, maxTokens int) {
	if p == nil {
		return
	}
	if maxTokens <= 0 {
		maxTokens = 8192
	}
	switch mode {
	case store.ContextSliding, store.ContextSummary, store.ContextOff:
	default:
		mode = store.ContextOff
	}
	p.contextMu.Lock()
	p.contextMode = mode
	p.contextMaxTokens = maxTokens
	p.contextMu.Unlock()
}

func (p *Proxy) contextPolicy() (store.ContextMode, int) {
	p.contextMu.RLock()
	defer p.contextMu.RUnlock()
	mode := p.contextMode
	max := p.contextMaxTokens
	if max <= 0 {
		max = 8192
	}
	if mode == "" {
		mode = store.ContextOff
	}
	return mode, max
}

// SetStreamPolicy configures SSE/NDJSON coalescing and slow-client abort (lot 13).
func (p *Proxy) SetStreamPolicy(policy StreamPolicy) {
	if p == nil {
		return
	}
	p.streamMu.Lock()
	p.streamPolicy = normalizeStreamPolicy(policy)
	p.streamMu.Unlock()
}

func (p *Proxy) streamPolicySnapshot() StreamPolicy {
	p.streamMu.RLock()
	defer p.streamMu.RUnlock()
	return normalizeStreamPolicy(p.streamPolicy)
}

// SetEmbedPolicy configures /v1/embeddings gateway batching (lot 13).
func (p *Proxy) SetEmbedPolicy(policy EmbedPolicy) {
	if p == nil {
		return
	}
	p.embedMu.Lock()
	p.embedPolicy = normalizeEmbedPolicy(policy)
	p.embedMu.Unlock()
}

func (p *Proxy) embedPolicySnapshot() EmbedPolicy {
	p.embedMu.RLock()
	defer p.embedMu.RUnlock()
	return normalizeEmbedPolicy(p.embedPolicy)
}

// SetCachePolicy configures semantic response cache (lot 14 #7).
func (p *Proxy) SetCachePolicy(policy CachePolicy) {
	if p == nil {
		return
	}
	if p.Cache == nil {
		p.Cache = NewResponseCache(policy)
		return
	}
	p.Cache.Configure(policy)
}

func (p *Proxy) cachePolicySnapshot() CachePolicy {
	if p == nil || p.Cache == nil {
		return CachePolicy{}
	}
	return p.Cache.Policy()
}

// WriteOpsHeaders exposes routing + admission for console chat banner (CORS must expose them).
func (p *Proxy) WriteOpsHeaders(w http.ResponseWriter, ctx context.Context, svc store.Service, requestID string) {
	p.WriteOpsHeadersSticky(w, ctx, svc, requestID, StickyOutcome{})
}

// WriteOpsHeadersSticky adds session affinity headers when sticky routing is used.
func (p *Proxy) WriteOpsHeadersSticky(w http.ResponseWriter, ctx context.Context, svc store.Service, requestID string, sticky StickyOutcome) {
	w.Header().Set("X-Uniflot-Service", svc.ID)
	if requestID != "" {
		w.Header().Set("X-Uniflot-Request", requestID)
	}
	adm := store.AdmissionAdmitting
	if p.Selector != nil && p.Selector.Fleet != nil {
		adm = p.Selector.Fleet.Admission(svc.ID)
	}
	w.Header().Set("X-Uniflot-Admission", string(adm))
	hostName := ""
	desired := svc.DesiredState
	if p.HostNames != nil {
		if h, d := p.HostNames(ctx, svc.ID); h != "" || d != "" {
			hostName = h
			if d != "" {
				desired = d
			}
		}
	}
	if hostName != "" {
		w.Header().Set("X-Uniflot-Host", hostName)
	}
	w.Header().Set("X-Uniflot-Desired", string(desired))
	if sticky.SessionID != "" {
		w.Header().Set("X-Uniflot-Session", sticky.SessionID)
	}
	if sticky.Status != "" {
		w.Header().Set("X-Uniflot-Sticky", sticky.Status)
	}
}

// RecordFailoverIfNeeded emits fleet_failover when peers are draining/closed for the same model.
func (p *Proxy) RecordFailoverIfNeeded(ctx context.Context, publicModel, chosenID, requestID string) {
	if p.OnFleetEvent == nil || p.Selector == nil || p.Selector.Fleet == nil {
		return
	}
	cands, known, err := p.Selector.Resolve(ctx, publicModel)
	if err != nil || !known || len(cands) < 2 {
		return
	}
	var skipped []string
	for _, c := range cands {
		if c.Service.ID == chosenID {
			continue
		}
		adm := p.Selector.Fleet.Admission(c.Service.ID)
		if adm != store.AdmissionAdmitting {
			skipped = append(skipped, c.Service.ID+"("+string(adm)+")")
		}
	}
	if len(skipped) == 0 {
		return
	}
	host := ""
	if p.HostNames != nil {
		host, _ = p.HostNames(ctx, chosenID)
	}
	p.OnFleetEvent(store.AuditEvent{
		Actor:         "router",
		Role:          "system",
		Action:        "fleet_failover",
		TargetType:    "service",
		TargetID:      chosenID,
		Result:        "routed",
		Detail:        "model=" + publicModel + " host=" + host + " skipped=" + strings.Join(skipped, ","),
		CorrelationID: trace.CorrelationID(ctx, requestID),
	})
}

func (p *Proxy) HandleGenerate(w http.ResponseWriter, r *http.Request) {
	p.handleInference(w, r, "/api/generate")
}

func (p *Proxy) HandleChat(w http.ResponseWriter, r *http.Request) {
	p.handleInference(w, r, "/api/chat")
}

func (p *Proxy) HandleEmbed(w http.ResponseWriter, r *http.Request) {
	p.handleInference(w, r, "/api/embed")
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

	priority := ParsePriorityClass(r)
	w.Header().Set("X-Uniflot-Priority", priority.HeaderValue())

	streaming := BodyRequestsStream(body)
	cachePol := p.cachePolicySnapshot()
	cacheKey := ""
	if cachePol.Enabled {
		if streaming {
			w.Header().Set("X-Uniflot-Cache", CacheBypass)
		} else {
			cacheKey = PromptCacheKey(meta.Model, body)
			if hit, ok := p.Cache.Get(cacheKey); ok {
				w.Header().Set("Content-Type", hit.ContentType)
				if hit.ContentType == "" {
					w.Header().Set("Content-Type", "application/json")
				}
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
	req, cand, canaryHit, sticky, err := p.acquirePrimary(r.Context(), meta.Model, rights, sessionID, priority)
	if err != nil {
		p.writeRouteError(w, r, err, meta.Model)
		return
	}
	defer p.Selector.Fleet.Release(req.ServiceID, req.ID)

	svc := cand.Service
	if IsOpenAICompatKind(svc.Kind) {
		http.Error(w, `{"error":"service OpenAI-compat — utilisez /v1/chat/completions (ou /v1/embeddings)"}`, http.StatusNotImplemented)
		return
	}
	if (path == "/api/chat" || path == "/api/generate") && OllamaBodyHasImages(body) {
		okVision, vErr := p.ProbeVisionCapability(r.Context(), svc, cand.UpstreamName)
		if vErr != nil {
			http.Error(w, `{"error":"vision capability probe failed"}`, http.StatusBadGateway)
			return
		}
		if !okVision {
			writeVisionRejectOllama(w, meta.Model)
			return
		}
		w.Header().Set("X-Uniflot-Vision", "passthrough")
	}
	mode, maxTok := p.contextPolicy()
	trimmedBody, ctxRes := ApplyContextToOllamaBody(body, mode, maxTok)
	upstreamBody := rewriteModel(trimmedBody, cand.UpstreamName)
	upCtx, cancelUp := context.WithCancel(r.Context())
	defer cancelUp()
	upReq, err := http.NewRequestWithContext(upCtx, http.MethodPost, strings.TrimRight(svc.BaseURL, "/")+path, bytes.NewReader(upstreamBody))
	if err != nil {
		http.Error(w, `{"error":"upstream request failed"}`, http.StatusBadGateway)
		return
	}
	upReq.Header.Set("Content-Type", "application/json")
	if svc.UpstreamToken != "" {
		upReq.Header.Set(svc.AuthHeaderName, authValue(svc))
	}
	trace.ApplyUpstreamFromContext(r.Context(), upReq.Header)
	corrID := trace.CorrelationID(r.Context(), req.ID)

	started := time.Now()
	httpClient, err := httputil.ClientForService(p.HTTP, svc.TLSSkipVerify)
	if err != nil {
		http.Error(w, `{"error":"`+err.Error()+`"}`, http.StatusBadGateway)
		return
	}
	resp, err := httpClient.Do(upReq)
	if err != nil {
		log.Printf("upstream error service=%s model=%s: %v", svc.ID, meta.Model, err)
		p.recordCanaryOutcome(r.Context(), meta.Model, canaryHit, cand, corrID, 0, int(time.Since(started).Milliseconds()), err.Error())
		http.Error(w, `{"error":"upstream unreachable"}`, http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	latencyMs := int(time.Since(started).Milliseconds())
	p.recordCanaryOutcome(r.Context(), meta.Model, canaryHit, cand, corrID, resp.StatusCode, latencyMs, "")
	// Shadow never blocks the client path; duplicate after primary status is known.
	shadowHit := false
	if p.Traffic != nil {
		shadowHit = p.Traffic.MaybeShadow(r.Context(), httpClient, meta.Model, path, trimmedBody, svc, resp.StatusCode, latencyMs, corrID)
		p.Traffic.MaybeDualPathCanary(r.Context(), httpClient, meta.Model, path, trimmedBody, svc, resp.StatusCode, latencyMs, corrID, canaryHit)
	}

	// No automatic retry after the request reached an upstream. No mid-stream server change.
	for k, vals := range resp.Header {
		if strings.EqualFold(k, "Transfer-Encoding") || strings.EqualFold(k, "Content-Length") {
			continue
		}
		for _, v := range vals {
			w.Header().Add(k, v)
		}
	}
	streamPol := p.streamPolicySnapshot()
	p.RecordFailoverIfNeeded(r.Context(), meta.Model, svc.ID, req.ID)
	p.WriteOpsHeadersSticky(w, r.Context(), svc, req.ID, sticky)
	w.Header().Set("X-Uniflot-Context", contextHeaderValue(ctxRes))
	w.Header().Set("X-Uniflot-Stream", streamModeHeader(streamPol))
	if canaryHit {
		w.Header().Set("X-Uniflot-Canary", "1")
	}
	if shadowHit {
		w.Header().Set("X-Uniflot-Shadow", "1")
	}
	observed := metrics.NewObservedReader(resp.Body)

	if !streaming && cacheKey != "" && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		raw, err := io.ReadAll(observed)
		if err != nil {
			http.Error(w, `{"error":"upstream read failed"}`, http.StatusBadGateway)
			return
		}
		ct := resp.Header.Get("Content-Type")
		p.Cache.Put(cacheKey, CachedResponse{StatusCode: resp.StatusCode, ContentType: ct, Body: raw})
		w.WriteHeader(resp.StatusCode)
		_, _ = w.Write(raw)
		p.observePerf(r.Context(), meta.Model, false, observed, float64(latencyMs))
		return
	}

	w.WriteHeader(resp.StatusCode)
	if err := PipeUpstreamStream(w, observed, cancelUp, streamPol); err != nil && err != io.EOF {
		if err != ErrSlowClient && err != ErrStreamBufferFull {
			log.Printf("stream end err request=%s after=%s: %v", req.ID, time.Since(started), err)
		} else {
			log.Printf("stream abort slow client request=%s after=%s: %v", req.ID, time.Since(started), err)
		}
	}
	fallbackTTFT := float64(latencyMs)
	if streaming {
		fallbackTTFT = 0
	}
	p.observePerf(r.Context(), meta.Model, streaming, observed, fallbackTTFT)
}

// acquireLogical resolves capability profiles then acquires a seat.
// logicalName is what clients must see in response.model (profile or physical).
func (p *Proxy) acquireLogical(ctx context.Context, requested string, rights ClientRights, sessionID string, class PriorityClass) (*LiveRequest, Candidate, bool, StickyOutcome, string, error) {
	requested = strings.TrimSpace(requested)
	logical := requested
	if p != nil && p.Profiles != nil && requested != "" {
		if res, err := p.Profiles.ResolveProfileModels(ctx, requested); err == nil {
			rp := ProfileFromStore(res)
			if rp.Enabled {
				logical = rp.Name
				var catalogueNames []string
				if p.Selector != nil {
					if models, cerr := p.Selector.Catalogue(ctx, rights); cerr == nil {
						for _, m := range models {
							catalogueNames = append(catalogueNames, m.PublicName)
						}
					}
				}
				expanded := ExpandProfileToModels(rp, catalogueNames)
				if len(expanded) == 0 {
					return nil, Candidate{}, false, StickyOutcome{}, logical, ErrNoReplica
				}
				var lastErr error
				for _, name := range expanded {
					live, cand, canary, sticky, err := p.acquirePrimary(ctx, name, rights, sessionID, class)
					if err == nil {
						return live, cand, canary, sticky, logical, nil
					}
					lastErr = err
				}
				if lastErr == nil {
					lastErr = ErrNoReplica
				}
				return nil, Candidate{}, false, StickyOutcome{}, logical, lastErr
			}
		}
	}
	live, cand, canary, sticky, err := p.acquirePrimary(ctx, requested, rights, sessionID, class)
	return live, cand, canary, sticky, logical, err
}

func (p *Proxy) applyClientOpacity(w http.ResponseWriter, r *http.Request, requestID string) {
	if IsOperatorSession(r) {
		return
	}
	WriteClientSafeHeaders(w, requestID)
}

func (p *Proxy) acquirePrimary(ctx context.Context, publicModel string, rights ClientRights, sessionID string, class PriorityClass) (*LiveRequest, Candidate, bool, StickyOutcome, error) {
	if p.Traffic != nil {
		if cand, hit, _, err := p.Traffic.MaybeCanary(ctx, publicModel); err == nil && hit {
			req, err := p.Selector.AcquireCandidate(ctx, publicModel, cand)
			if err == nil {
				// Canary path skips sticky bind so baseline KV affinity stays intact.
				out := StickyOutcome{SessionID: NormalizeSessionID(sessionID), Status: StickyDisabled, ServiceID: cand.Service.ID}
				return req, cand, true, out, nil
			}
			// Fall back to baseline if canary seat unavailable.
			log.Printf("canary acquire failed model=%s: %v", publicModel, err)
		} else if err != nil {
			log.Printf("canary lookup: %v", err)
		}
	}
	req, cand, sticky, err := p.Selector.AcquireForModelRightsStickyClass(ctx, publicModel, rights, sessionID, class)
	return req, cand, false, sticky, err
}

func (p *Proxy) recordCanaryOutcome(ctx context.Context, publicModel string, canaryHit bool, cand Candidate, corrID string, status, latencyMs int, errMsg string) {
	if p.Traffic == nil || p.Traffic.Store == nil {
		return
	}
	// Persist while live canary is enabled OR dual-path measurement is on.
	route, ok, err := p.Traffic.Store.GetCanaryRoute(ctx, publicModel)
	if err != nil || !ok || (!route.Enabled && !route.DualPathEnabled) {
		return
	}
	if !route.Enabled && !canaryHit {
		// Dual-path only: skip per-request canary_outcomes noise; perf table covers it.
		return
	}
	p.Traffic.RecordCanary(ctx, store.CanaryOutcome{
		PublicModel:   publicModel,
		Canary:        canaryHit,
		ServiceID:     cand.Service.ID,
		UpstreamName:  cand.UpstreamName,
		CorrelationID: corrID,
		HTTPStatus:    status,
		LatencyMs:     latencyMs,
		Error:         errMsg,
	})
}

func (p *Proxy) observePerf(ctx context.Context, publicModel string, streaming bool, observed *metrics.ObservedReader, fallbackTTFTMs float64) {
	if p == nil || p.Metrics == nil || !p.Metrics.Enabled() {
		return
	}
	info := auth.ClientKeyFromContext(ctx)
	if info == nil || info.ID == "" {
		return
	}
	ttft := float64(0)
	tps := float64(0)
	if observed != nil {
		ttft = observed.TTFTMs()
		tps = observed.TokensPerSec()
	}
	if ttft <= 0 && fallbackTTFTMs > 0 {
		ttft = fallbackTTFTMs
	}
	if ttft <= 0 && observed != nil && observed.TTFTMs() > 0 {
		ttft = observed.TTFTMs()
	}
	p.Metrics.Observe(metrics.Observation{
		KeyID:        info.ID,
		KeyLabel:     info.Label,
		PublicModel:  publicModel,
		TTFTMs:       ttft,
		TokensPerSec: tps,
		Streaming:    streaming,
	})
}

func (p *Proxy) HandleShow(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, `{"error":"bad request"}`, http.StatusBadRequest)
		return
	}
	var meta struct {
		Name  string `json:"name"`
		Model string `json:"model"`
	}
	_ = json.Unmarshal(body, &meta)
	name := meta.Name
	if name == "" {
		name = meta.Model
	}
	if name == "" {
		http.Error(w, `{"error":"model required"}`, http.StatusBadRequest)
		return
	}
	rights := rightsFromRequest(r)
	req, cand, err := p.Selector.AcquireForModelRights(r.Context(), name, rights)
	if err != nil {
		p.writeRouteError(w, r, err, name)
		return
	}
	defer p.Selector.Fleet.Release(req.ServiceID, req.ID)

	svc := cand.Service
	payload, _ := json.Marshal(map[string]string{"name": cand.UpstreamName, "model": cand.UpstreamName})
	upReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, strings.TrimRight(svc.BaseURL, "/")+"/api/show", bytes.NewReader(payload))
	if err != nil {
		http.Error(w, `{"error":"upstream request failed"}`, http.StatusBadGateway)
		return
	}
	upReq.Header.Set("Content-Type", "application/json")
	if svc.UpstreamToken != "" {
		upReq.Header.Set(svc.AuthHeaderName, authValue(svc))
	}
	trace.ApplyUpstreamFromContext(r.Context(), upReq.Header)
	httpClient, err := httputil.ClientForService(p.HTTP, svc.TLSSkipVerify)
	if err != nil {
		http.Error(w, `{"error":"`+err.Error()+`"}`, http.StatusBadGateway)
		return
	}
	resp, err := httpClient.Do(upReq)
	if err != nil {
		http.Error(w, `{"error":"upstream unreachable"}`, http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Uniflot-Service", svc.ID)
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

func (p *Proxy) HandleTags(w http.ResponseWriter, r *http.Request) {
	rights := rightsFromRequest(r)
	models, err := p.Selector.Catalogue(r.Context(), rights)
	if err != nil {
		http.Error(w, `{"error":"inventory unavailable"}`, http.StatusInternalServerError)
		return
	}
	type tag struct {
		Name       string `json:"name"`
		Model      string `json:"model"`
		ModifiedAt string `json:"modified_at"`
		Size       int64  `json:"size"`
		Digest     string `json:"digest"`
		Details    any    `json:"details,omitempty"`
	}
	out := make([]tag, 0, len(models))
	for _, m := range models {
		// Skip fully stale entries (all replicas expired).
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

func rightsFromRequest(r *http.Request) ClientRights {
	info := auth.ClientKeyFromContext(r.Context())
	if info == nil {
		return ClientRights{Scope: store.ScopeFleet}
	}
	return ClientRights{Scope: info.Scope, Allowed: info.AllowedModels, Groups: info.AllowedGroups}
}

func writeRouteError(w http.ResponseWriter, err error) {
	writeRouteErrorWithHook(w, err, nil, "")
}

func (p *Proxy) writeRouteError(w http.ResponseWriter, r *http.Request, err error, publicModel string) {
	hook := func(model string) {
		if p != nil && p.OnModelUnavailable != nil {
			p.OnModelUnavailable(r.Context(), model)
		}
	}
	writeRouteErrorWithHook(w, err, hook, publicModel)
}

func writeRouteErrorWithHook(w http.ResponseWriter, err error, onUnavailable func(string), publicModel string) {
	switch err {
	case ErrModelUnknown:
		http.Error(w, `{"error":"model not found"}`, http.StatusNotFound)
	case ErrForbidden:
		http.Error(w, `{"error":"model not found"}`, http.StatusNotFound) // do not reveal forbidden models
	case ErrNoReplica:
		if onUnavailable != nil {
			onUnavailable(publicModel)
		}
		w.Header().Set("Retry-After", "5")
		http.Error(w, `{"error":"no healthy replica admitting traffic"}`, http.StatusServiceUnavailable)
	case ErrSaturated, ErrQueueFull:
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

// ProbeResult captures classified upstream diagnostics.
type ProbeResult struct {
	Health      store.HealthStatus
	Detail      string
	Models      []store.ModelReplica
	RetryAfter  time.Duration
	NetworkFail bool
}

// ProbeUpstream checks /api/tags on a service and classifies failures.
func ProbeUpstream(ctx context.Context, client *http.Client, svc store.Service) (store.HealthStatus, string, []store.ModelReplica, error) {
	res := ProbeUpstreamDetailed(ctx, client, svc)
	var err error
	if res.NetworkFail {
		err = fmt.Errorf("%s", res.Detail)
	}
	return res.Health, res.Detail, res.Models, err
}

func ProbeUpstreamDetailed(ctx context.Context, client *http.Client, svc store.Service) ProbeResult {
	httpClient, err := httputil.ClientForService(client, svc.TLSSkipVerify)
	if err != nil {
		return ProbeResult{Health: store.HealthUnhealthy, Detail: err.Error(), NetworkFail: true}
	}
	listPath := UpstreamListPath(svc.Kind)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(svc.BaseURL, "/")+listPath, nil)
	if err != nil {
		return ProbeResult{Health: store.HealthUnhealthy, Detail: err.Error(), NetworkFail: true}
	}
	if svc.UpstreamToken != "" {
		req.Header.Set(svc.AuthHeaderName, authValue(svc))
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return ProbeResult{Health: store.HealthUnhealthy, Detail: err.Error(), NetworkFail: true}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return ProbeResult{Health: store.HealthAuthRefused, Detail: fmt.Sprintf("HTTP %d authentification amont refusée", resp.StatusCode)}
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		ra := parseRetryAfter(resp.Header.Get("Retry-After"))
		return ProbeResult{Health: store.HealthRateLimited, Detail: "HTTP 429", RetryAfter: ra}
	}
	if resp.StatusCode >= 300 {
		return ProbeResult{Health: store.HealthUnhealthy, Detail: fmt.Sprintf("HTTP %d", resp.StatusCode)}
	}
	now := time.Now().UTC()
	engine := EngineForKind(svc.Kind)
	if IsOpenAICompatKind(svc.Kind) {
		models, err := parseOpenAIModelsListBody(body, svc.ID, engine, now)
		if err != nil {
			return ProbeResult{Health: store.HealthUnhealthy, Detail: "invalid openai models payload"}
		}
		return ProbeResult{Health: store.HealthHealthy, Detail: fmt.Sprintf("HTTP %d", resp.StatusCode), Models: models}
	}
	var parsed struct {
		Models []struct {
			Name   string `json:"name"`
			Model  string `json:"model"`
			Digest string `json:"digest"`
		} `json:"models"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return ProbeResult{Health: store.HealthUnhealthy, Detail: "invalid tags payload"}
	}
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
			Engine:       engine,
			LastSeenAt:   now,
		})
	}
	return ProbeResult{Health: store.HealthHealthy, Detail: fmt.Sprintf("HTTP %d", resp.StatusCode), Models: models}
}

func parseRetryAfter(v string) time.Duration {
	if v == "" {
		return 30 * time.Second
	}
	if sec, err := time.ParseDuration(v + "s"); err == nil {
		return sec
	}
	if t, err := http.ParseTime(v); err == nil {
		d := time.Until(t)
		if d > 0 {
			return d
		}
	}
	return 30 * time.Second
}
