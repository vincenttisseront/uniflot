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

	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
	"github.com/vincenttisseront/uniflot/gateway/internal/httputil"
	"github.com/vincenttisseront/uniflot/gateway/internal/mcp"
	"github.com/vincenttisseront/uniflot/gateway/internal/metrics"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
	"github.com/vincenttisseront/uniflot/gateway/internal/trace"
)

// HandleOpenAIModels implements GET /v1/models from the federated catalogue.
// When Profiles is configured, enabled logical profiles are listed first (e.g. auto).
// Physical public names remain listed for backward compatibility; opaque clients
// still must not learn placement from response headers.
func (p *Proxy) HandleOpenAIModels(w http.ResponseWriter, r *http.Request) {
	rights := rightsFromRequest(r)
	type item struct {
		ID      string `json:"id"`
		Object  string `json:"object"`
		Created int64  `json:"created"`
		OwnedBy string `json:"owned_by"`
	}
	data := make([]item, 0, 16)
	seen := map[string]struct{}{}
	if p.Profiles != nil {
		if profiles, err := p.Profiles.ListEnabledProfiles(r.Context()); err == nil {
			for _, pr := range profiles {
				name := strings.TrimSpace(pr.Name)
				if name == "" {
					continue
				}
				key := strings.ToLower(name)
				if _, ok := seen[key]; ok {
					continue
				}
				seen[key] = struct{}{}
				created := time.Now().Unix()
				if !pr.UpdatedAt.IsZero() {
					created = pr.UpdatedAt.Unix()
				} else if !pr.CreatedAt.IsZero() {
					created = pr.CreatedAt.Unix()
				}
				data = append(data, item{ID: name, Object: "model", Created: created, OwnedBy: "uniflot"})
			}
		}
	}
	models, err := p.Selector.Catalogue(r.Context(), rights)
	if err != nil {
		http.Error(w, `{"error":{"message":"inventory unavailable","type":"server_error"}}`, http.StatusInternalServerError)
		return
	}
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
		key := strings.ToLower(m.PublicName)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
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
// Lot 19: vision passthrough + optional MCP fleet tools injection/execution.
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
	wantMCP := WantMCPTools(r)
	if wantMCP {
		flags.MCPTools = true
	}

	priority := ParsePriorityClass(r)
	w.Header().Set("X-Uniflot-Priority", priority.HeaderValue())
	w.Header().Set("X-Uniflot-OpenAI-Compat", compatHeaderValue(flags))

	cachePol := p.cachePolicySnapshot()
	cacheKey := ""
	bypassCache := req.Stream || wantMCP
	if cachePol.Enabled {
		if bypassCache {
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
	live, cand, canaryHit, sticky, logicalModel, err := p.acquireLogical(r.Context(), req.Model, rights, sessionID, priority)
	if err != nil {
		p.writeOpenAIRouteError(w, r, err, logicalModel)
		return
	}
	defer p.Selector.Fleet.Release(live.ServiceID, live.ID)
	if logicalModel == "" {
		logicalModel = req.Model
	}

	msgs, hasVision, err := req.ToChatMessages()
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(fmt.Sprintf(`{"error":{"message":%q,"type":"invalid_request_error","code":"invalid_image","param":"messages"}}`, err.Error())))
		return
	}
	if hasVision {
		flags.Vision = true
		w.Header().Set("X-Uniflot-OpenAI-Compat", compatHeaderValue(flags))
		okVision, vErr := p.ProbeVisionCapability(r.Context(), cand.Service, cand.UpstreamName)
		if vErr != nil {
			http.Error(w, `{"error":{"message":"vision capability probe failed","type":"server_error"}}`, http.StatusBadGateway)
			return
		}
		if !okVision {
			writeVisionRejectOpenAI(w, req.Model)
			return
		}
		w.Header().Set("X-Uniflot-Vision", "passthrough")
	}

	tools := req.Tools
	var mcpNames map[string]struct{}
	mcpInjected := 0
	if wantMCP && p.MCP != nil {
		info := auth.ClientKeyFromContext(r.Context())
		cat, _, catErr := p.MCP.FleetCatalogue(r.Context(), info)
		if catErr != nil {
			http.Error(w, `{"error":{"message":"mcp catalogue unavailable","type":"server_error"}}`, http.StatusBadGateway)
			return
		}
		mcpTools := mcp.ToOpenAITools(cat)
		mcpNames = mcp.ToolNameSet(cat)
		mcpInjected = len(mcpTools)
		tools = mergeOpenAITools(tools, mcpTools)
		w.Header().Set("X-Uniflot-MCP-Tools", fmt.Sprintf("injected=%d", mcpInjected))
	} else if wantMCP && p.MCP == nil {
		w.Header().Set("X-Uniflot-MCP-Tools", "injected=0")
	}

	mode, maxTok := p.contextPolicy()
	ctxRes := TruncateMessages(msgs, mode, maxTok)
	stream := req.Stream
	svc := cand.Service
	openaiUp := IsOpenAICompatKind(svc.Kind)
	shadowPath := UpstreamChatPath(svc.Kind)
	var shadowPayload []byte
	if openaiUp {
		shadowPayload, _ = json.Marshal(BuildOpenAIChatPayload(
			cand.UpstreamName, ctxRes.Messages, stream, tools, req.ToolChoice, req.ResponseFormat,
		))
	} else {
		shadowPayload, _ = json.Marshal(BuildOllamaChatPayload(
			cand.UpstreamName, ctxRes.Messages, stream, tools, req.ToolChoice, req.ResponseFormat,
		))
	}

	upCtx, cancelUp := context.WithCancel(r.Context())
	defer cancelUp()
	corrID := trace.CorrelationID(r.Context(), live.ID)

	resp, latencyMs, err := p.doUpstreamChat(upCtx, r, svc, cand.UpstreamName, ctxRes.Messages, stream, tools, req.ToolChoice, req.ResponseFormat)
	if err != nil {
		p.recordCanaryOutcome(r.Context(), logicalModel, canaryHit, cand, corrID, 0, latencyMs, err.Error())
		msg := "upstream unreachable"
		if !IsOperatorSession(r) {
			msg = SanitizeUpstreamError(err.Error())
			if msg == "" || msg == err.Error() {
				msg = "upstream unreachable"
			}
		}
		http.Error(w, fmt.Sprintf(`{"error":{"message":%q,"type":"server_error"}}`, msg), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	shadowHit := false
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(resp.Body)
		detail := strings.TrimSpace(string(b))
		p.recordCanaryOutcome(r.Context(), logicalModel, canaryHit, cand, corrID, resp.StatusCode, latencyMs, detail)
		if p.Traffic != nil {
			_ = p.Traffic.MaybeShadow(r.Context(), p.HTTP, logicalModel, shadowPath, shadowPayload, svc, resp.StatusCode, latencyMs, corrID)
		}
		if !IsOperatorSession(r) {
			detail = SanitizeUpstreamError(detail)
		}
		http.Error(w, fmt.Sprintf(`{"error":{"message":%q,"type":"upstream_error"}}`, detail), resp.StatusCode)
		return
	}

	p.recordCanaryOutcome(r.Context(), logicalModel, canaryHit, cand, corrID, resp.StatusCode, latencyMs, "")
	if p.Traffic != nil {
		shadowHit = p.Traffic.MaybeShadow(r.Context(), p.HTTP, logicalModel, shadowPath, shadowPayload, svc, resp.StatusCode, latencyMs, corrID)
		p.Traffic.MaybeDualPathCanary(r.Context(), p.HTTP, logicalModel, shadowPath, shadowPayload, svc, resp.StatusCode, latencyMs, corrID, canaryHit)
	}

	streamPol := p.streamPolicySnapshot()
	p.RecordFailoverIfNeeded(r.Context(), logicalModel, svc.ID, live.ID)
	p.WriteOpsHeadersSticky(w, r.Context(), svc, live.ID, sticky)
	w.Header().Set("X-Uniflot-Context", contextHeaderValue(ctxRes))
	w.Header().Set("X-Uniflot-Stream", streamModeHeader(streamPol))
	if openaiUp {
		w.Header().Set("X-Uniflot-Upstream-Kind", "openai")
	} else {
		w.Header().Set("X-Uniflot-Upstream-Kind", "ollama")
	}
	if canaryHit {
		w.Header().Set("X-Uniflot-Canary", "1")
	}
	if shadowHit {
		w.Header().Set("X-Uniflot-Shadow", "1")
	}
	p.applyClientOpacity(w, r, live.ID)
	id := "chatcmpl-" + live.ID
	created := time.Now().Unix()
	bodyReader := io.Reader(resp.Body)
	if openaiUp && stream {
		bodyReader = NewRewriteSSEModelReader(resp.Body, logicalModel)
	}
	observed := metrics.NewObservedReader(bodyReader)

	if !stream {
		raw, _ := io.ReadAll(observed)
		msg, finish, executed := p.runMCPToolLoop(r, upCtx, svc, cand.UpstreamName, ctxRes.Messages, raw, tools, req, mcpNames, wantMCP)
		if wantMCP {
			w.Header().Set("X-Uniflot-MCP-Tools", fmt.Sprintf("injected=%d,executed=%d", mcpInjected, executed))
		}
		var payload []byte
		if openaiUp && executed == 0 {
			payload = rewriteOpenAIResponseModel(raw, logicalModel)
		} else {
			mapped, mappedFinish := MapOllamaAssistantToOpenAI(msg, "")
			if mappedFinish != "" {
				finish = mappedFinish
			}
			payload, _ = json.Marshal(map[string]any{
				"id":      id,
				"object":  "chat.completion",
				"created": created,
				"model":   logicalModel,
				"choices": []map[string]any{{
					"index":         0,
					"message":       mapped,
					"finish_reason": finish,
				}},
			})
		}
		if cacheKey != "" && executed == 0 {
			p.Cache.Put(cacheKey, CachedResponse{
				StatusCode:  http.StatusOK,
				ContentType: "application/json",
				Body:        payload,
			})
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
		p.observePerf(r.Context(), logicalModel, false, observed, float64(latencyMs))
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	if openaiUp {
		// Upstream already emits OpenAI SSE — coalesce/passthrough; model rewritten via RewriteSSEModelReader.
		_ = PipeUpstreamStream(w, observed, cancelUp, streamPol)
	} else {
		_ = PipeOpenAISSE(w, observed, cancelUp, streamPol, OpenAISSEMeta{
			ID:      id,
			Created: created,
			Model:   logicalModel,
		})
	}
	p.observePerf(r.Context(), logicalModel, true, observed, 0)
}

func (p *Proxy) doUpstreamChat(
	ctx context.Context,
	r *http.Request,
	svc store.Service,
	upstreamModel string,
	messages []ChatMessage,
	stream bool,
	tools []json.RawMessage,
	toolChoice json.RawMessage,
	responseFormat json.RawMessage,
) (*http.Response, int, error) {
	var upstreamPayload []byte
	if IsOpenAICompatKind(svc.Kind) {
		upstreamPayload, _ = json.Marshal(BuildOpenAIChatPayload(
			upstreamModel, messages, stream, tools, toolChoice, responseFormat,
		))
	} else {
		upstreamPayload, _ = json.Marshal(BuildOllamaChatPayload(
			upstreamModel, messages, stream, tools, toolChoice, responseFormat,
		))
	}
	upReq, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(svc.BaseURL, "/")+UpstreamChatPath(svc.Kind), bytes.NewReader(upstreamPayload))
	if err != nil {
		return nil, 0, err
	}
	upReq.Header.Set("Content-Type", "application/json")
	if svc.UpstreamToken != "" {
		upReq.Header.Set(svc.AuthHeaderName, authValue(svc))
	}
	trace.ApplyUpstreamFromContext(r.Context(), upReq.Header)
	started := time.Now()
	httpClient, err := httputil.ClientForService(p.HTTP, svc.TLSSkipVerify)
	if err != nil {
		return nil, 0, err
	}
	resp, err := httpClient.Do(upReq)
	latencyMs := int(time.Since(started).Milliseconds())
	if err != nil {
		return nil, latencyMs, err
	}
	return resp, latencyMs, nil
}

// doOllamaChat keeps the historical name for callers/tests; prefers kind-aware routing.
func (p *Proxy) doOllamaChat(
	ctx context.Context,
	r *http.Request,
	svc store.Service,
	upstreamModel string,
	messages []ChatMessage,
	stream bool,
	tools []json.RawMessage,
	toolChoice json.RawMessage,
	responseFormat json.RawMessage,
) (*http.Response, int, error) {
	return p.doUpstreamChat(ctx, r, svc, upstreamModel, messages, stream, tools, toolChoice, responseFormat)
}

func parseOllamaAssistant(raw []byte) OllamaMessage {
	var ollama struct {
		Message  OllamaMessage `json:"message"`
		Response string        `json:"response"`
	}
	_ = json.Unmarshal(raw, &ollama)
	msg := ollama.Message
	if msg.Content == "" && ollama.Response != "" {
		msg.Content = ollama.Response
	}
	return msg
}

func parseUpstreamAssistant(svc store.Service, raw []byte) OllamaMessage {
	if IsOpenAICompatKind(svc.Kind) {
		return parseOpenAIAssistant(raw)
	}
	return parseOllamaAssistant(raw)
}

func (p *Proxy) runMCPToolLoop(
	r *http.Request,
	upCtx context.Context,
	svc store.Service,
	upstreamModel string,
	msgs []ChatMessage,
	firstRaw []byte,
	tools []json.RawMessage,
	req OpenAIChatRequest,
	mcpNames map[string]struct{},
	wantMCP bool,
) (OllamaMessage, string, int) {
	msg := parseUpstreamAssistant(svc, firstRaw)
	finish := "stop"
	if len(msg.ToolCalls) > 0 {
		finish = "tool_calls"
	}
	if !wantMCP || p.MCP == nil || len(mcpNames) == 0 || len(msg.ToolCalls) == 0 {
		return msg, finish, 0
	}
	if !allToolCallsAreMCP(msg.ToolCalls, mcpNames) {
		return msg, finish, 0
	}

	info := auth.ClientKeyFromContext(r.Context())
	currentMsgs := msgs
	executed := 0
	for round := 0; round < mcpToolMaxRounds; round++ {
		if len(msg.ToolCalls) == 0 || !allToolCallsAreMCP(msg.ToolCalls, mcpNames) {
			break
		}
		results := make([]mcp.CallToolResult, 0, len(msg.ToolCalls))
		for _, tc := range msg.ToolCalls {
			res, err := p.MCP.CallFleetTool(r.Context(), info, tc.Function.Name, parseToolCallArgsMap(tc.Function.Arguments))
			if err != nil {
				res.Text = err.Error()
				res.IsError = true
			}
			results = append(results, res)
			executed++
		}
		currentMsgs = appendMCPToolResults(currentMsgs, msg.ToolCalls, results)

		resp, _, err := p.doUpstreamChat(upCtx, r, svc, upstreamModel, currentMsgs, false, tools, req.ToolChoice, req.ResponseFormat)
		if err != nil {
			msg = OllamaMessage{Role: "assistant", Content: "MCP tool follow-up failed: " + err.Error()}
			return msg, "stop", executed
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode >= 300 {
			msg = OllamaMessage{Role: "assistant", Content: fmt.Sprintf("upstream error after MCP tools: %s", strings.TrimSpace(string(raw)))}
			return msg, "stop", executed
		}
		msg = parseUpstreamAssistant(svc, raw)
		if len(msg.ToolCalls) == 0 {
			return msg, "stop", executed
		}
		if !allToolCallsAreMCP(msg.ToolCalls, mcpNames) {
			return msg, "tool_calls", executed
		}
	}
	if len(msg.ToolCalls) > 0 {
		return msg, "tool_calls", executed
	}
	return msg, "stop", executed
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
