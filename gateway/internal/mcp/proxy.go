// Package mcp implements the Uniflot HTTP proxy for MCP Streamable HTTP.
// Tested protocol revision: 2025-03-26. Legacy per-service URLs stay available,
// while /mcp and /mcp/fleet expose the unified fleet catalogue.
// Tool calls are never automatically retried.
package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
	"github.com/vincenttisseront/uniflot/gateway/internal/httputil"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
	"github.com/vincenttisseront/uniflot/gateway/internal/trace"
)

// ProtocolVersion is the Streamable HTTP revision explicitly tested with the demo client/server.
const ProtocolVersion = "2025-03-26"

type Inventory interface {
	GetMCPServiceByName(ctx context.Context, name string) (store.Service, error)
	ListMCPServices(ctx context.Context) ([]store.Service, error)
}

type serviceStateStore interface {
	UpdateServiceSuspension(ctx context.Context, id string, until *time.Time, failures int) error
	UpdateServiceHealth(ctx context.Context, id string, health store.HealthStatus, detail string, at time.Time) error
	UpdateMCPProtocolVersion(ctx context.Context, id, version string) error
}

type auditStore interface {
	AddMCPToolCall(ctx context.Context, call store.MCPToolCall) (store.MCPToolCall, error)
}

type Proxy struct {
	Store  Inventory
	HTTP   *http.Client
	Origin string // allowed Origin (empty = echo request Origin when present)
}

type rpcEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type toolCallParams struct {
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
}

type catalogTool struct {
	DisplayName    string
	BackendService string
	BackendTool    string
	Raw            map[string]any
}

func NewProxy(inv Inventory, corsOrigin string) *Proxy {
	return &Proxy{
		Store:  inv,
		HTTP:   &http.Client{Timeout: 0},
		Origin: corsOrigin,
	}
}

// Handle routes /mcp (fleet catalogue), /mcp/fleet, and /mcp/{service}.
func (p *Proxy) Handle(w http.ResponseWriter, r *http.Request) {
	if !p.applyCORS(w, r) {
		return
	}

	info := auth.ClientKeyFromContext(r.Context())
	if info == nil {
		http.Error(w, `{"error":"clé cliente invalide"}`, http.StatusUnauthorized)
		return
	}

	path := strings.TrimPrefix(r.URL.Path, "/mcp")
	path = strings.Trim(path, "/")
	if path == "" || path == "fleet" {
		p.handleFleet(w, r, info)
		return
	}

	parts := strings.SplitN(path, "/", 2)
	svcName := parts[0]
	if !ServiceAllowed(info, svcName) {
		http.Error(w, `{"error":"accès MCP refusé pour ce service"}`, http.StatusForbidden)
		return
	}
	svc, err := p.Store.GetMCPServiceByName(r.Context(), svcName)
	if err != nil || svc.Kind != "mcp" {
		http.Error(w, `{"error":"service MCP introuvable"}`, http.StatusNotFound)
		return
	}
	body, env, err := readRPCBody(r)
	if err != nil {
		http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
		return
	}
	if until, open := breakerOpen(svc); open {
		p.writeBreakerOpen(w, svc, until)
		if env.Method == "tools/call" {
			p.recordToolCall(r.Context(), info, store.MCPToolCall{
				ToolName:       toolNameFromParams(env.Params),
				BackendService: svc.Name,
				BackendTool:    toolNameFromParams(env.Params),
				Result:         "breaker_open",
				DurationMs:     0,
				ArgsRedacted:   redactArgsString(toolArgsFromParams(env.Params)),
				CorrelationID:  trace.FromContext(r.Context()).RequestID,
			})
		}
		return
	}
	toolName := toolNameFromParams(env.Params)
	if !ToolAllowed(info, toolName) {
		p.writeRPCError(w, env.ID, -32602, "outil non autorisé: "+toolName)
		return
	}
	args := toolArgsFromParams(env.Params)
	call := store.MCPToolCall{
		KeyID:          info.ID,
		KeyLabel:       info.Label,
		ToolName:       toolName,
		BackendService: svc.Name,
		BackendTool:    toolName,
		ArgsRedacted:   redactArgsString(args),
		CorrelationID:  trace.FromContext(r.Context()).RequestID,
	}
	p.proxyToService(w, r, svc, body, env.Method, &call)
}

func (p *Proxy) handleFleet(w http.ResponseWriter, r *http.Request, info *auth.ClientKeyInfo) {
	if r.Method == http.MethodGet {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Uniflot-MCP-Service", "fleet")
		w.Header().Set("X-Uniflot-MCP-Protocol", ProtocolVersion)
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, ": connected unified-fleet\n\n")
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		return
	}
	if r.Method == http.MethodDelete {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	body, env, err := readRPCBody(r)
	if err != nil {
		http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
		return
	}
	switch env.Method {
	case "initialize":
		p.writeRPC(w, env.ID, map[string]any{
			"protocolVersion": ProtocolVersion,
			"capabilities": map[string]any{
				"tools": map[string]any{},
			},
			"serverInfo": map[string]any{
				"name":    "uniflot-fleet",
				"version": "0.9.0",
			},
			"instructions": "Catalogue MCP flotte Uniflot. Les outils exposés dépendent des ACL de la clé cliente et des backends actuellement sains.",
		})
	case "notifications/initialized", "ping":
		if env.ID == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		p.writeRPC(w, env.ID, map[string]any{})
	case "tools/list":
		p.handleFleetToolsList(w, r, env.ID, info)
	case "tools/call":
		p.handleFleetToolCall(w, r, body, env, info)
	default:
		p.writeRPCError(w, env.ID, -32601, "method not found: "+env.Method)
	}
}

func (p *Proxy) handleFleetToolsList(w http.ResponseWriter, r *http.Request, id any, info *auth.ClientKeyInfo) {
	tools, degraded, err := p.buildCatalogue(r.Context(), info)
	if err != nil {
		http.Error(w, `{"error":"catalogue MCP indisponible"}`, http.StatusBadGateway)
		return
	}
	out := make([]map[string]any, 0, len(tools))
	for _, t := range tools {
		row := cloneMap(t.Raw)
		row["name"] = t.DisplayName
		if desc, _ := row["description"].(string); desc != "" {
			row["description"] = fmt.Sprintf("[%s] %s", t.BackendService, desc)
		}
		ann, _ := row["annotations"].(map[string]any)
		if ann == nil {
			ann = map[string]any{}
		}
		ann["x-uniflot-backend_service"] = t.BackendService
		ann["x-uniflot-backend_tool"] = t.BackendTool
		row["annotations"] = ann
		out = append(out, row)
	}
	w.Header().Set("X-Uniflot-MCP-Service", "fleet")
	w.Header().Set("X-Uniflot-MCP-Protocol", ProtocolVersion)
	w.Header().Set("X-Uniflot-MCP-Degraded", strconv.Itoa(degraded))
	p.writeRPC(w, id, map[string]any{"tools": out})
}

func (p *Proxy) handleFleetToolCall(w http.ResponseWriter, r *http.Request, _ []byte, env rpcEnvelope, info *auth.ClientKeyInfo) {
	var params toolCallParams
	_ = json.Unmarshal(env.Params, &params)
	if params.Name == "" {
		p.writeRPCError(w, env.ID, -32602, "nom d’outil requis")
		return
	}
	tools, _, err := p.buildCatalogue(r.Context(), info)
	if err != nil {
		http.Error(w, `{"error":"catalogue MCP indisponible"}`, http.StatusBadGateway)
		return
	}
	catalogue := map[string]catalogTool{}
	for _, t := range tools {
		catalogue[t.DisplayName] = t
		catalogue[t.BackendService+"."+t.BackendTool] = t
	}
	selected, ok := catalogue[params.Name]
	if !ok {
		p.writeRPCError(w, env.ID, -32602, "outil inconnu ou non autorisé: "+params.Name)
		return
	}
	svc, err := p.Store.GetMCPServiceByName(r.Context(), selected.BackendService)
	if err != nil {
		http.Error(w, `{"error":"service MCP introuvable"}`, http.StatusNotFound)
		return
	}
	if until, open := breakerOpen(svc); open {
		p.writeBreakerOpen(w, svc, until)
		p.recordToolCall(r.Context(), info, store.MCPToolCall{
			ToolName:       params.Name,
			BackendService: svc.Name,
			BackendTool:    selected.BackendTool,
			Result:         "breaker_open",
			DurationMs:     0,
			ArgsRedacted:   redactArgsString(params.Arguments),
			CorrelationID:  trace.FromContext(r.Context()).RequestID,
		})
		return
	}
	params.Name = selected.BackendTool
	env.Params, _ = json.Marshal(params)
	body, _ := json.Marshal(env)
	call := store.MCPToolCall{
		KeyID:          info.ID,
		KeyLabel:       info.Label,
		ToolName:       selected.DisplayName,
		BackendService: selected.BackendService,
		BackendTool:    selected.BackendTool,
		ArgsRedacted:   redactArgsString(params.Arguments),
		CorrelationID:  trace.FromContext(r.Context()).RequestID,
	}
	p.proxyToService(w, r, svc, body, env.Method, &call)
}

func (p *Proxy) buildCatalogue(ctx context.Context, info *auth.ClientKeyInfo) ([]catalogTool, int, error) {
	services, err := p.Store.ListMCPServices(ctx)
	if err != nil {
		return nil, 0, err
	}
	client := p.HTTP
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	var raw []catalogTool
	seen := map[string]int{}
	degraded := 0
	for _, svc := range services {
		if !ServiceAllowed(info, svc.Name) {
			continue
		}
		if _, open := breakerOpen(svc); open {
			degraded++
			continue
		}
		probeCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		ver, listed, err := ListTools(probeCtx, client, svc)
		cancel()
		if err != nil {
			degraded++
			p.markServiceResult(ctx, svc, 0, err)
			continue
		}
		p.markServiceResult(ctx, svc, http.StatusOK, nil)
		if ver != "" {
			p.setProtocolVersion(ctx, svc, ver)
		}
		for _, tool := range listed {
			name, _ := tool["name"].(string)
			if name == "" {
				continue
			}
			seen[name]++
			raw = append(raw, catalogTool{
				DisplayName:    name,
				BackendService: svc.Name,
				BackendTool:    name,
				Raw:            cloneMap(tool),
			})
		}
	}
	for i := range raw {
		if seen[raw[i].BackendTool] > 1 {
			raw[i].DisplayName = raw[i].BackendService + "." + raw[i].BackendTool
		}
	}
	filtered := raw[:0]
	for _, tool := range raw {
		if ToolAllowed(info, tool.DisplayName) || ToolAllowed(info, tool.BackendTool) {
			filtered = append(filtered, tool)
		}
	}
	return filtered, degraded, nil
}

func (p *Proxy) proxyToService(w http.ResponseWriter, r *http.Request, svc store.Service, body []byte, rpcMethod string, call *store.MCPToolCall) {
	upReq, err := http.NewRequestWithContext(r.Context(), r.Method, upstreamURL(svc), bytes.NewReader(body))
	if err != nil {
		http.Error(w, `{"error":"échec requête amont"}`, http.StatusBadGateway)
		return
	}
	if ct := r.Header.Get("Content-Type"); ct != "" {
		upReq.Header.Set("Content-Type", ct)
	} else if r.Method == http.MethodPost {
		upReq.Header.Set("Content-Type", "application/json")
	}
	if accept := r.Header.Get("Accept"); accept != "" {
		upReq.Header.Set("Accept", accept)
	} else {
		upReq.Header.Set("Accept", "application/json, text/event-stream")
	}
	if sess := r.Header.Get("Mcp-Session-Id"); sess != "" {
		upReq.Header.Set("Mcp-Session-Id", sess)
	}
	if pv := r.Header.Get("MCP-Protocol-Version"); pv != "" {
		upReq.Header.Set("MCP-Protocol-Version", pv)
	} else {
		upReq.Header.Set("MCP-Protocol-Version", ProtocolVersion)
	}
	if svc.UpstreamToken != "" {
		upReq.Header.Set(svc.AuthHeaderName, authHeaderValue(svc))
	}
	trace.ApplyUpstreamFromContext(r.Context(), upReq.Header)

	started := time.Now()
	httpClient, err := p.httpClientFor(svc)
	if err != nil {
		http.Error(w, `{"error":"`+err.Error()+`"}`, http.StatusBadGateway)
		return
	}
	resp, err := httpClient.Do(upReq)
	if err != nil {
		p.markServiceResult(r.Context(), svc, 0, err)
		if call != nil {
			call.Result = "upstream_error"
			call.DurationMs = int(time.Since(started).Milliseconds())
			p.recordToolCall(r.Context(), auth.ClientKeyFromContext(r.Context()), *call)
		}
		log.Printf("mcp upstream unreachable service=%s method=%s: %v", svc.Name, rpcMethod, err)
		http.Error(w, `{"error":"service MCP injoignable"}`, http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	p.markServiceResult(r.Context(), svc, resp.StatusCode, nil)
	if ver := resp.Header.Get("MCP-Protocol-Version"); ver != "" {
		p.setProtocolVersion(r.Context(), svc, ver)
	}

	for k, vals := range resp.Header {
		if strings.EqualFold(k, "Transfer-Encoding") || strings.EqualFold(k, "Content-Length") {
			continue
		}
		for _, v := range vals {
			w.Header().Add(k, v)
		}
	}
	w.Header().Set("X-Uniflot-MCP-Service", svc.Name)
	w.Header().Set("X-Uniflot-MCP-Protocol", ProtocolVersion)
	w.WriteHeader(resp.StatusCode)

	flusher, _ := w.(http.Flusher)
	buf := make([]byte, 4096)
	result := fmt.Sprintf("http_%d", resp.StatusCode)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, writeErr := w.Write(buf[:n]); writeErr != nil {
				if call != nil {
					call.Result = "client_disconnect"
					call.DurationMs = int(time.Since(started).Milliseconds())
					p.recordToolCall(r.Context(), auth.ClientKeyFromContext(r.Context()), *call)
				}
				log.Printf("mcp client disconnect service=%s method=%s after=%s", svc.Name, rpcMethod, time.Since(started))
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
		if readErr != nil {
			if readErr != io.EOF {
				result = "stream_error"
				log.Printf("mcp stream err service=%s method=%s: %v", svc.Name, rpcMethod, readErr)
			}
			if call != nil {
				call.Result = result
				call.DurationMs = int(time.Since(started).Milliseconds())
				p.recordToolCall(r.Context(), auth.ClientKeyFromContext(r.Context()), *call)
			}
			return
		}
	}
}

// ServiceAllowed reports whether the client key may use the named MCP service.
func ServiceAllowed(info *auth.ClientKeyInfo, serviceName string) bool {
	if info == nil {
		return false
	}
	if len(info.AllowedServices) == 0 {
		return info.Scope == store.ScopeFleet
	}
	for _, s := range info.AllowedServices {
		if s == serviceName || s == "*" {
			return true
		}
	}
	return false
}

func ToolAllowed(info *auth.ClientKeyInfo, toolName string) bool {
	if info == nil {
		return false
	}
	if len(info.AllowedTools) == 0 {
		return true
	}
	for _, allowed := range info.AllowedTools {
		allowed = strings.TrimSpace(allowed)
		if allowed == "" {
			continue
		}
		if allowed == "*" || allowed == toolName {
			return true
		}
		if strings.HasPrefix(toolName, allowed+".") || strings.HasSuffix(toolName, "."+allowed) {
			return true
		}
	}
	return false
}

func authHeaderValue(svc store.Service) string {
	if strings.EqualFold(svc.AuthHeaderType, "Bearer") {
		return "Bearer " + svc.UpstreamToken
	}
	if strings.EqualFold(svc.AuthHeaderType, "Raw") {
		return svc.UpstreamToken
	}
	return svc.AuthHeaderType + " " + svc.UpstreamToken
}

func rpcMethod(body []byte) string {
	var req struct {
		Method string `json:"method"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return ""
	}
	return req.Method
}

// ListTools performs tools/list against an upstream MCP service (admin use — never tools/call).
func ListTools(ctx context.Context, client *http.Client, svc store.Service) (protocol string, tools []map[string]any, err error) {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	httpClient, err := httputil.ClientForService(client, svc.TLSSkipVerify)
	if err != nil {
		return "", nil, err
	}
	payload, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/list",
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, upstreamURL(svc), bytes.NewReader(payload))
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", ProtocolVersion)
	if svc.UpstreamToken != "" {
		req.Header.Set(svc.AuthHeaderName, authHeaderValue(svc))
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return "", nil, fmt.Errorf("authentification amont refusée (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode >= 300 {
		return "", nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	protocol = resp.Header.Get("MCP-Protocol-Version")
	if protocol == "" {
		protocol = ProtocolVersion
	}
	var rpc struct {
		Result struct {
			Tools []map[string]any `json:"tools"`
		} `json:"result"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &rpc); err != nil {
		return protocol, nil, fmt.Errorf("réponse MCP invalide")
	}
	if rpc.Error != nil {
		return protocol, nil, fmt.Errorf("%s", rpc.Error.Message)
	}
	return protocol, rpc.Result.Tools, nil
}

// ProbeMCP checks reachability via initialize (does not call tools).
func ProbeMCP(ctx context.Context, client *http.Client, svc store.Service) (store.HealthStatus, string, string) {
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	httpClient, err := httputil.ClientForService(client, svc.TLSSkipVerify)
	if err != nil {
		return store.HealthUnhealthy, err.Error(), ""
	}
	payload, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": ProtocolVersion,
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "uniflot-gateway", "version": "0.3.0"},
		},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, upstreamURL(svc), bytes.NewReader(payload))
	if err != nil {
		return store.HealthUnhealthy, err.Error(), ""
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", ProtocolVersion)
	if svc.UpstreamToken != "" {
		req.Header.Set(svc.AuthHeaderName, authHeaderValue(svc))
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return store.HealthUnhealthy, err.Error(), ""
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return store.HealthAuthRefused, fmt.Sprintf("HTTP %d authentification amont refusée", resp.StatusCode), ""
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return store.HealthRateLimited, fmt.Sprintf("HTTP %d", resp.StatusCode), ""
	}
	if resp.StatusCode >= 300 {
		return store.HealthUnhealthy, fmt.Sprintf("HTTP %d", resp.StatusCode), ""
	}
	var rpc struct {
		Result struct {
			ProtocolVersion string `json:"protocolVersion"`
		} `json:"result"`
	}
	_ = json.Unmarshal(body, &rpc)
	ver := rpc.Result.ProtocolVersion
	if ver == "" {
		ver = resp.Header.Get("MCP-Protocol-Version")
	}
	if ver == "" {
		ver = ProtocolVersion
	}
	return store.HealthHealthy, fmt.Sprintf("HTTP %d initialize ok", resp.StatusCode), ver
}

func (p *Proxy) applyCORS(w http.ResponseWriter, r *http.Request) bool {
	if origin := r.Header.Get("Origin"); origin != "" {
		if p.Origin != "" && p.Origin != "*" && origin != p.Origin {
			http.Error(w, `{"error":"origine non autorisée"}`, http.StatusForbidden)
			return false
		}
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		w.Header().Set("Vary", "Origin")
	}
	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-API-Key, Accept, Mcp-Session-Id, MCP-Protocol-Version, X-Uniflot-MCP-Tools, X-Request-Id, traceparent, tracestate")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Expose-Headers", "X-Request-Id, traceparent, tracestate, X-Uniflot-MCP-Service, X-Uniflot-MCP-Protocol, X-Uniflot-MCP-Tools")
		w.WriteHeader(http.StatusNoContent)
		return false
	}
	return true
}

func readRPCBody(r *http.Request) ([]byte, rpcEnvelope, error) {
	var env rpcEnvelope
	if r.Method != http.MethodPost {
		return nil, env, nil
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, env, err
	}
	if len(body) == 0 {
		return body, env, nil
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, env, err
	}
	return body, env, nil
}

func (p *Proxy) httpClient() *http.Client {
	if p.HTTP != nil {
		return p.HTTP
	}
	return &http.Client{Timeout: 0}
}

func (p *Proxy) httpClientFor(svc store.Service) (*http.Client, error) {
	return httputil.ClientForService(p.httpClient(), svc.TLSSkipVerify)
}

func upstreamURL(svc store.Service) string {
	return strings.TrimRight(svc.BaseURL, "/")
}

func breakerOpen(svc store.Service) (*time.Time, bool) {
	if svc.SuspendedUntil == nil {
		return nil, false
	}
	if time.Now().Before(*svc.SuspendedUntil) {
		return svc.SuspendedUntil, true
	}
	return nil, false
}

func (p *Proxy) writeBreakerOpen(w http.ResponseWriter, svc store.Service, until *time.Time) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Uniflot-MCP-Service", svc.Name)
	if until != nil {
		w.Header().Set("Retry-After", strconv.Itoa(maxInt(int(time.Until(*until).Seconds()), 1)))
	}
	w.WriteHeader(http.StatusServiceUnavailable)
	msg := "circuit breaker MCP ouvert"
	if until != nil {
		msg += " jusqu’à " + until.UTC().Format(time.RFC3339)
	}
	_, _ = w.Write([]byte(`{"error":"` + msg + `"}`))
}

func (p *Proxy) writeRPC(w http.ResponseWriter, id any, result any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Uniflot-MCP-Protocol", ProtocolVersion)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"result":  result,
	})
}

func (p *Proxy) writeRPCError(w http.ResponseWriter, id any, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Uniflot-MCP-Protocol", ProtocolVersion)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"error": map[string]any{
			"code":    code,
			"message": msg,
		},
	})
}

func (p *Proxy) markServiceResult(ctx context.Context, svc store.Service, status int, err error) {
	state, ok := p.Store.(serviceStateStore)
	if !ok {
		return
	}
	now := time.Now().UTC()
	switch {
	case err != nil:
		failures := svc.ConsecutiveFailures + 1
		var until *time.Time
		detail := err.Error()
		if failures >= 3 {
			u := now.Add(backoffDuration(failures))
			until = &u
			detail += "; circuit breaker ouvert jusqu’à " + u.Format(time.RFC3339)
		}
		_ = state.UpdateServiceSuspension(ctx, svc.ID, until, failures)
		_ = state.UpdateServiceHealth(ctx, svc.ID, store.HealthUnhealthy, detail, now)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		_ = state.UpdateServiceSuspension(ctx, svc.ID, nil, 0)
		_ = state.UpdateServiceHealth(ctx, svc.ID, store.HealthAuthRefused, fmt.Sprintf("HTTP %d authentification amont refusée", status), now)
	case status == http.StatusTooManyRequests:
		u := now.Add(30 * time.Second)
		_ = state.UpdateServiceSuspension(ctx, svc.ID, &u, svc.ConsecutiveFailures)
		_ = state.UpdateServiceHealth(ctx, svc.ID, store.HealthRateLimited, "HTTP 429; Retry-After respecté côté breaker MCP", now)
	case status >= 500:
		failures := svc.ConsecutiveFailures + 1
		var until *time.Time
		detail := fmt.Sprintf("HTTP %d", status)
		if failures >= 3 {
			u := now.Add(backoffDuration(failures))
			until = &u
			detail += "; circuit breaker ouvert jusqu’à " + u.Format(time.RFC3339)
		}
		_ = state.UpdateServiceSuspension(ctx, svc.ID, until, failures)
		_ = state.UpdateServiceHealth(ctx, svc.ID, store.HealthUnhealthy, detail, now)
	default:
		_ = state.UpdateServiceSuspension(ctx, svc.ID, nil, 0)
		_ = state.UpdateServiceHealth(ctx, svc.ID, store.HealthHealthy, fmt.Sprintf("HTTP %d ok", maxInt(status, 200)), now)
	}
}

func (p *Proxy) setProtocolVersion(ctx context.Context, svc store.Service, version string) {
	state, ok := p.Store.(serviceStateStore)
	if !ok || version == "" {
		return
	}
	_ = state.UpdateMCPProtocolVersion(ctx, svc.ID, version)
}

func (p *Proxy) recordToolCall(ctx context.Context, info *auth.ClientKeyInfo, call store.MCPToolCall) {
	sink, ok := p.Store.(auditStore)
	if !ok {
		return
	}
	if call.KeyID == "" && info != nil {
		call.KeyID = info.ID
		call.KeyLabel = info.Label
	}
	if call.ArgsRedacted == "" {
		call.ArgsRedacted = "{}"
	}
	if call.CorrelationID == "" {
		call.CorrelationID = trace.FromContext(ctx).RequestID
	}
	_, _ = sink.AddMCPToolCall(ctx, call)
}

func redactArgsString(args map[string]any) string {
	if len(args) == 0 {
		return "{}"
	}
	b, err := json.Marshal(redactAny(args))
	if err != nil {
		return `{"_error":"redaction_failed"}`
	}
	return string(b)
}

func redactAny(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, child := range x {
			lk := strings.ToLower(k)
			if strings.Contains(lk, "token") || strings.Contains(lk, "secret") || strings.Contains(lk, "password") || strings.Contains(lk, "apikey") || strings.Contains(lk, "api_key") || lk == "key" {
				out[k] = "[REDACTED]"
				continue
			}
			out[k] = redactAny(child)
		}
		return out
	case []any:
		out := make([]any, 0, len(x))
		for _, child := range x {
			out = append(out, redactAny(child))
		}
		return out
	case string:
		if len(x) > 256 {
			return x[:256] + "…"
		}
		return x
	default:
		return x
	}
}

func toolNameFromParams(raw json.RawMessage) string {
	var params toolCallParams
	_ = json.Unmarshal(raw, &params)
	return params.Name
}

func toolArgsFromParams(raw json.RawMessage) map[string]any {
	var params toolCallParams
	_ = json.Unmarshal(raw, &params)
	return params.Arguments
}

func cloneMap(in map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range in {
		out[k] = v
	}
	return out
}

func backoffDuration(failures int) time.Duration {
	d := time.Duration(15*(1<<(failures-3))) * time.Second
	if d > 2*time.Minute {
		d = 2 * time.Minute
	}
	if d < 15*time.Second {
		d = 15 * time.Second
	}
	return d
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
