// Package discovery builds the public /.well-known/uniflot.json document (lot 18 #15).
package discovery

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/mcp"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

const SchemaVersion = 1

// ModelSummary is a public catalogue entry (no ACL filtering — full fleet view).
type ModelSummary struct {
	Name   string `json:"name"`
	Engine string `json:"engine,omitempty"`
	Digest string `json:"digest,omitempty"`
}

// Document is the machine-readable Uniflot discovery payload.
type Document struct {
	SchemaVersion int    `json:"schema_version"`
	Name          string `json:"name"`
	Description   string `json:"description"`
	BaseURL       string `json:"base_url,omitempty"`
	Environment   string `json:"environment,omitempty"`
	GeneratedAt   string `json:"generated_at"`

	Protocols map[string]any `json:"protocols"`
	Models    map[string]any `json:"models"`
	MCP       map[string]any `json:"mcp"`
	Limits    map[string]any `json:"limits"`
	Headers   map[string]any `json:"headers"`
}

// ModelLister supplies federated model replicas for the discovery catalogue.
type ModelLister interface {
	ListModels(ctx context.Context) ([]store.ModelReplica, error)
}

// SettingsSource supplies fleet defaults for the limits section.
type SettingsSource interface {
	GetFleetSettings(ctx context.Context) (store.FleetSettings, error)
}

// Options configures document generation.
type Options struct {
	PublicBase  string
	Environment string
	Now         func() time.Time
	Models      ModelLister
	Settings    SettingsSource
}

// Build assembles a discovery document from live fleet state when available.
func Build(ctx context.Context, opt Options) Document {
	now := time.Now().UTC()
	if opt.Now != nil {
		now = opt.Now().UTC()
	}
	base := strings.TrimRight(opt.PublicBase, "/")

	doc := Document{
		SchemaVersion: SchemaVersion,
		Name:          "uniflot",
		Description:   "Uniflot gateway — Ollama / OpenAI-compatible / MCP fleet proxy",
		BaseURL:       base,
		Environment:   opt.Environment,
		GeneratedAt:   now.Format(time.RFC3339),
		Protocols: map[string]any{
			"openai_compatible": map[string]any{
				"base":       "/v1",
				"models":     "/v1/models",
				"chat":       "/v1/chat/completions",
				"embeddings": "/v1/embeddings",
				"mcp_tools":  "/v1/mcp/tools",
				"auth_token": "/v1/auth/token",
				"vision":     "image_url / data URL / http(s) → Ollama images[]; reject if model lacks vision",
				"mcp_as_tools": "header X-Uniflot-MCP-Tools injects fleet MCP catalogue into chat.completions tools",
			},
			"ollama_compatible": map[string]any{
				"tags":     "/api/tags",
				"show":     "/api/show",
				"chat":     "/api/chat",
				"generate": "/api/generate",
				"embed":    "/api/embed",
			},
			"mcp": map[string]any{
				"version":  mcp.ProtocolVersion,
				"endpoint": "/mcp",
			},
			"uniflot": map[string]any{
				"discovery":           "/.well-known/uniflot.json",
				"request_id_headers":  []string{"X-Request-Id", "X-Uniflot-Request"},
				"trace_headers":       []string{"traceparent", "tracestate"},
				"metrics_prometheus":  "/metrics",
				"metrics_otel":        "/v1/metrics",
				"ttl_tokens": map[string]any{
					"mint":           "/v1/auth/token",
					"admin_mint":     "/api/admin/tokens",
					"admin_key_mint": "/api/admin/keys/{id}/tokens",
					"alg":            "HS256",
					"purpose":        "ci",
					"default_ttl_s":  900,
					"max_ttl_s":      86400,
					"auth_header":    "X-Uniflot-Auth=ttl|api_key",
				},
				"contract_tests": "/contracts (compose profile contracts)",
			},
		},
		Models: map[string]any{
			"list_endpoints":  []string{"/v1/models", "/api/tags"},
			"catalogue_note":  "Authenticated list endpoints filter by client key scope; `available` below is the full fleet catalogue.",
			"available":       []ModelSummary{},
		},
		MCP: map[string]any{
			"endpoint":          "/mcp",
			"per_service":       "/mcp/{service}",
			"fleet":             "/mcp/fleet",
			"protocol_versions": []string{mcp.ProtocolVersion},
			"transport":         "streamable-http",
			"capabilities":      map[string]any{"tools": true, "openai_tools": true},
			"openai_tools_list": "/v1/mcp/tools",
			"openai_inject_header": "X-Uniflot-MCP-Tools",
			"auth":              "client_api_key",
		},
		Limits: map[string]any{
			"client_rpm":         "per_key rpm_limit (0=unlimited)",
			"priority_classes":   []string{"vip", "interactive", "batch"},
			"soft_rpm":           "optional bounded wait instead of immediate 429",
			"queue_wait_ms":      0,
			"queue_max":          0,
			"soft_rpm_wait_ms":   0,
			"priority_queue":     false,
			"queue_wait_vip_ms":  0,
			"queue_wait_batch_ms": 0,
		},
		Headers: map[string]any{
			"passthrough_inbound": []string{"X-Request-Id", "traceparent", "tracestate"},
			"echo_response":       []string{"X-Request-Id", "traceparent", "tracestate"},
			"gateway_ops": []string{
				"X-Uniflot-Request", "X-Uniflot-Service", "X-Uniflot-Host",
				"X-Uniflot-Session", "X-Uniflot-Priority", "X-Uniflot-OpenAI-Compat",
				"X-Uniflot-Vision", "X-Uniflot-MCP-Tools", "X-Uniflot-Auth",
			},
			"correlation": "X-Request-Id is stored as audit/MCP correlation_id; X-Uniflot-Request is the gateway seat id",
		},
	}

	if opt.Settings != nil {
		if fs, err := opt.Settings.GetFleetSettings(ctx); err == nil {
			doc.Limits["queue_wait_ms"] = fs.QueueWaitMs
			doc.Limits["queue_max"] = fs.QueueMax
			doc.Limits["soft_rpm_wait_ms"] = fs.SoftRPMWaitMs
			doc.Limits["soft_limits_enabled"] = fs.SoftLimitsEnabled
			doc.Limits["priority_queue"] = fs.PriorityQueueEnabled
			doc.Limits["queue_wait_vip_ms"] = fs.QueueWaitVIPMs
			doc.Limits["queue_wait_batch_ms"] = fs.QueueWaitBatchMs
		}
	}

	if opt.Models != nil {
		if raw, err := opt.Models.ListModels(ctx); err == nil {
			doc.Models["available"] = summarizeModels(raw)
		}
	}

	return doc
}

func summarizeModels(raw []store.ModelReplica) []ModelSummary {
	byName := map[string]ModelSummary{}
	for _, m := range raw {
		name := m.PublicName
		if name == "" {
			name = m.UpstreamName
		}
		if name == "" {
			continue
		}
		engine := m.Engine
		if engine == "" {
			engine = "ollama"
		}
		prev, ok := byName[name]
		if !ok || (prev.Digest == "" && m.Digest != "") {
			byName[name] = ModelSummary{Name: name, Engine: engine, Digest: m.Digest}
		}
	}
	out := make([]ModelSummary, 0, len(byName))
	for _, v := range byName {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Handler serves GET /.well-known/uniflot.json.
func Handler(opt Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
			return
		}
		doc := Build(r.Context(), opt)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "public, max-age=30")
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return
		}
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		_ = enc.Encode(doc)
	}
}
