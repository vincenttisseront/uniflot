// Package mcp implements the Uniflot HTTP proxy for MCP Streamable HTTP.
// Tested protocol revision: 2025-03-26. One URL per registered service; no catalogue merge.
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
	"strings"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

// ProtocolVersion is the Streamable HTTP revision explicitly tested with the demo client/server.
const ProtocolVersion = "2025-03-26"

type Inventory interface {
	GetMCPServiceByName(ctx context.Context, name string) (store.Service, error)
	ListMCPServices(ctx context.Context) ([]store.Service, error)
}

type Proxy struct {
	Store  Inventory
	HTTP   *http.Client
	Origin string // allowed Origin (empty = echo request Origin when present)
}

func NewProxy(inv Inventory, corsOrigin string) *Proxy {
	return &Proxy{
		Store:  inv,
		HTTP:   &http.Client{Timeout: 0},
		Origin: corsOrigin,
	}
}

// Handle routes /mcp/{service}… Streamable HTTP passthrough with rights check.
func (p *Proxy) Handle(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/mcp/")
	path = strings.Trim(path, "/")
	if path == "" {
		http.Error(w, `{"error":"service MCP requis"}`, http.StatusBadRequest)
		return
	}
	parts := strings.SplitN(path, "/", 2)
	svcName := parts[0]

	info := auth.ClientKeyFromContext(r.Context())
	if info == nil {
		http.Error(w, `{"error":"clé cliente invalide"}`, http.StatusUnauthorized)
		return
	}
	if !ServiceAllowed(info, svcName) {
		http.Error(w, `{"error":"accès MCP refusé pour ce service"}`, http.StatusForbidden)
		return
	}

	svc, err := p.Store.GetMCPServiceByName(r.Context(), svcName)
	if err != nil {
		http.Error(w, `{"error":"service MCP introuvable"}`, http.StatusNotFound)
		return
	}
	if svc.Kind != "mcp" {
		http.Error(w, `{"error":"service MCP introuvable"}`, http.StatusNotFound)
		return
	}

	// Origin check for browser MCP clients.
	if origin := r.Header.Get("Origin"); origin != "" {
		if p.Origin != "" && p.Origin != "*" && origin != p.Origin {
			http.Error(w, `{"error":"origine non autorisée"}`, http.StatusForbidden)
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		w.Header().Set("Vary", "Origin")
	}

	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-API-Key, Accept, Mcp-Session-Id, MCP-Protocol-Version")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
		w.WriteHeader(http.StatusNoContent)
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
		return
	}

	// Detect tools/call for logging (never retry).
	method := rpcMethod(body)
	caller := info.Label
	if caller == "" {
		caller = info.ID
	}

	upURL := strings.TrimRight(svc.BaseURL, "/")
	if !strings.HasSuffix(upURL, "/mcp") && !strings.Contains(strings.TrimPrefix(svc.BaseURL, "http://"), "/") {
		// base URL is host root — demo fake-mcp serves at /
		upURL = strings.TrimRight(svc.BaseURL, "/")
	}

	upReq, err := http.NewRequestWithContext(r.Context(), r.Method, upURL, bytes.NewReader(body))
	if err != nil {
		http.Error(w, `{"error":"échec requête amont"}`, http.StatusBadGateway)
		return
	}
	// Forward relevant headers; never the inbound client key as upstream token.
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

	started := time.Now()
	resp, err := p.HTTP.Do(upReq)
	if err != nil {
		log.Printf("mcp upstream unreachable service=%s method=%s caller=%s: %v", svc.Name, method, caller, err)
		http.Error(w, `{"error":"service MCP injoignable"}`, http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	// No automatic retry — including for tools/call — once the upstream was reached.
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
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, writeErr := w.Write(buf[:n]); writeErr != nil {
				log.Printf("mcp client disconnect service=%s method=%s after=%s", svc.Name, method, time.Since(started))
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
		if readErr != nil {
			if readErr != io.EOF {
				log.Printf("mcp stream err service=%s method=%s: %v", svc.Name, method, readErr)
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
	if info.Scope == store.ScopeFleet {
		return true
	}
	for _, s := range info.AllowedServices {
		if s == serviceName || s == "*" {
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
	payload, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/list",
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(svc.BaseURL, "/"), bytes.NewReader(payload))
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", ProtocolVersion)
	if svc.UpstreamToken != "" {
		req.Header.Set(svc.AuthHeaderName, authHeaderValue(svc))
	}
	resp, err := client.Do(req)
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
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(svc.BaseURL, "/"), bytes.NewReader(payload))
	if err != nil {
		return store.HealthUnhealthy, err.Error(), ""
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", ProtocolVersion)
	if svc.UpstreamToken != "" {
		req.Header.Set(svc.AuthHeaderName, authHeaderValue(svc))
	}
	resp, err := client.Do(req)
	if err != nil {
		return store.HealthUnhealthy, err.Error(), ""
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return store.HealthAuthRefused, fmt.Sprintf("HTTP %d authentification amont refusée", resp.StatusCode), ""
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
