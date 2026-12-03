// Fake MCP Streamable HTTP server for Uniflot demo (lot 3).
// Protocol revision explicitly tested: 2025-03-26 (Streamable HTTP).
// Exposes a single read-only tool with no side effects.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

const ProtocolVersion = "2025-03-26"

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string    `json:"jsonrpc"`
	ID      any       `json:"id,omitempty"`
	Result  any       `json:"result,omitempty"`
	Error   *rpcError `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type server struct {
	token      string
	name       string
	listCount  atomic.Int64
	callCount  atomic.Int64
	streamMode bool // if true, tools/call answers via SSE
}

func main() {
	addr := envOr("LISTEN_ADDR", ":8090")
	s := &server{
		token:      envOr("FAKE_MCP_TOKEN", "fake-mcp-token"),
		name:       envOr("FAKE_MCP_NAME", "demo-readonly"),
		streamMode: envOr("FAKE_MCP_STREAM", "true") == "true",
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleMCP)
	mux.HandleFunc("/mcp", s.handleMCP)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("/debug/stats", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"name":       s.name,
			"protocol":   ProtocolVersion,
			"list_count": s.listCount.Load(),
			"call_count": s.callCount.Load(),
		})
	})

	log.Printf("fake-mcp %s listening on %s protocol=%s", s.name, addr, ProtocolVersion)
	log.Fatal(http.ListenAndServe(addr, mux))
}

func (s *server) handleMCP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, Accept, Mcp-Session-Id")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if !s.checkAuth(r) {
		http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
		return
	}

	switch r.Method {
	case http.MethodGet:
		// Optional SSE stream endpoint — no tools executed.
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprintf(w, ": connected %s\n\n", ProtocolVersion)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		return
	case http.MethodPost:
		s.handlePost(w, r)
	case http.MethodDelete:
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *server) handlePost(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, `{"error":"bad request"}`, http.StatusBadRequest)
		return
	}
	var req rpcRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeJSON(w, rpcResponse{
			JSONRPC: "2.0",
			ID:      nil,
			Error:   &rpcError{Code: -32700, Message: "parse error"},
		})
		return
	}

	accept := r.Header.Get("Accept")
	wantStream := strings.Contains(accept, "text/event-stream") && s.streamMode

	resp := s.dispatch(req)
	if req.ID == nil && resp.Error == nil {
		// notification — no body
		w.WriteHeader(http.StatusAccepted)
		return
	}

	// Streamable HTTP: tools/call may be returned as SSE when client accepts it.
	if wantStream && req.Method == "tools/call" {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("MCP-Protocol-Version", ProtocolVersion)
		w.WriteHeader(http.StatusOK)
		b, _ := json.Marshal(resp)
		_, _ = fmt.Fprintf(w, "event: message\ndata: %s\n\n", b)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		return
	}

	w.Header().Set("MCP-Protocol-Version", ProtocolVersion)
	writeJSON(w, resp)
}

func (s *server) dispatch(req rpcRequest) rpcResponse {
	switch req.Method {
	case "initialize":
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": ProtocolVersion,
				"capabilities": map[string]any{
					"tools": map[string]any{},
				},
				"serverInfo": map[string]any{
					"name":    s.name,
					"version": "0.1.0-demo",
				},
				"instructions": "Service MCP de démonstration Uniflot — outil en lecture seule uniquement.",
			},
		}
	case "notifications/initialized", "ping":
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}
	case "tools/list":
		s.listCount.Add(1)
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"tools": []map[string]any{
					{
						"name":        "demo_info",
						"description": "Retourne des informations de démonstration en lecture seule (aucun effet de bord).",
						"inputSchema": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"topic": map[string]any{
									"type":        "string",
									"description": "Sujet optionnel à mentionner dans la réponse",
								},
							},
						},
						"annotations": map[string]any{
							"readOnlyHint":    true,
							"destructiveHint": false,
							"idempotentHint":  true,
							"openWorldHint":   false,
						},
					},
				},
			},
		}
	case "tools/call":
		s.callCount.Add(1)
		var params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		_ = json.Unmarshal(req.Params, &params)
		if params.Name != "demo_info" {
			return rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32602, Message: "outil inconnu: " + params.Name},
			}
		}
		topic := "général"
		if params.Arguments != nil {
			if t, ok := params.Arguments["topic"].(string); ok && t != "" {
				topic = t
			}
		}
		text := fmt.Sprintf(
			"Uniflot MCP démo (%s). Protocole %s. Sujet=%s. Horodatage UTC=%s. Aucune modification effectuée.",
			s.name, ProtocolVersion, topic, time.Now().UTC().Format(time.RFC3339),
		)
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"content": []map[string]any{
					{"type": "text", "text": text},
				},
				"isError": false,
			},
		}
	default:
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32601, Message: "method not found: " + req.Method},
		}
	}
}

func (s *server) checkAuth(r *http.Request) bool {
	auth := r.Header.Get("Authorization")
	if strings.HasPrefix(auth, "Bearer ") {
		return strings.TrimPrefix(auth, "Bearer ") == s.token
	}
	return false
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
