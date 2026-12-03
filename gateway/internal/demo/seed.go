package demo

import (
	"context"
	"log"
	"os"
	"strconv"

	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

type SeedConfig struct {
	OllamaAURL   string
	OllamaAToken string
	OllamaBURL   string
	OllamaBToken string
	MCPURL       string
	MCPToken     string
	MCPName      string
	Capacity     int
	FleetKey     string
	RedactionKey string
}

func DefaultSeedConfig() SeedConfig {
	cap := 4
	if v := os.Getenv("DEMO_CAPACITY"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cap = n
		}
	}
	return SeedConfig{
		OllamaAURL:   envOr("DEMO_OLLAMA_A_URL", "http://ollama-fake-a:11434"),
		OllamaAToken: envOr("DEMO_OLLAMA_A_TOKEN", "fake-token-a"),
		OllamaBURL:   envOr("DEMO_OLLAMA_B_URL", "http://ollama-fake-b:11434"),
		OllamaBToken: envOr("DEMO_OLLAMA_B_TOKEN", "fake-token-b"),
		MCPURL:       envOr("DEMO_MCP_URL", "http://fake-mcp:8090"),
		MCPToken:     envOr("DEMO_MCP_TOKEN", "fake-mcp-token"),
		MCPName:      envOr("DEMO_MCP_NAME", "demo-readonly"),
		Capacity:     cap,
		FleetKey:     envOr("DEMO_CLIENT_API_KEY", "demo-client-key"),
		RedactionKey: envOr("DEMO_REDACTION_API_KEY", "demo-redaction-key"),
	}
}

func Seed(ctx context.Context, st *store.Store, cfg SeedConfig) error {
	hostA, err := st.UpsertHost(ctx, "ubuntu-a")
	if err != nil {
		return err
	}
	hostB, err := st.UpsertHost(ctx, "ubuntu-b")
	if err != nil {
		return err
	}

	groupA, err := st.UpsertCapacityGroup(ctx, "host-ubuntu-a", cfg.Capacity)
	if err != nil {
		return err
	}
	groupB, err := st.UpsertCapacityGroup(ctx, "host-ubuntu-b", cfg.Capacity)
	if err != nil {
		return err
	}

	_, err = st.UpsertService(ctx, store.Service{
		HostID:          &hostA.ID,
		Name:            "ollama",
		Kind:            "ollama",
		BaseURL:         cfg.OllamaAURL,
		AuthHeaderName:  "Authorization",
		AuthHeaderType:  "Bearer",
		UpstreamToken:   cfg.OllamaAToken,
		Capacity:        cfg.Capacity,
		CapacityGroupID: &groupA.ID,
		Weight:          1,
		Priority:        100,
		DesiredState:    store.DesiredAdmitting,
	})
	if err != nil {
		return err
	}
	_, err = st.UpsertService(ctx, store.Service{
		HostID:          &hostB.ID,
		Name:            "ollama",
		Kind:            "ollama",
		BaseURL:         cfg.OllamaBURL,
		AuthHeaderName:  "Authorization",
		AuthHeaderType:  "Bearer",
		UpstreamToken:   cfg.OllamaBToken,
		Capacity:        cfg.Capacity,
		CapacityGroupID: &groupB.ID,
		Weight:          1,
		Priority:        100,
		DesiredState:    store.DesiredAdmitting,
	})
	if err != nil {
		return err
	}

	_, err = st.UpsertClientKey(ctx, store.ClientKey{
		Label:    "Démo flotte",
		KeyValue: cfg.FleetKey,
		Scope:    store.ScopeFleet,
	})
	if err != nil {
		return err
	}
	_, err = st.UpsertClientKey(ctx, store.ClientKey{
		Label:           "Démo rédaction seule",
		KeyValue:        cfg.RedactionKey,
		Scope:           store.ScopeModels,
		AllowedModels:   []string{"redaction:latest"},
		AllowedServices: []string{}, // aucun MCP — refus lot 3
	})
	if err != nil {
		return err
	}

	hostMCP, err := st.UpsertHost(ctx, "mcp-lab")
	if err != nil {
		return err
	}
	_, err = st.UpsertService(ctx, store.Service{
		HostID:             &hostMCP.ID,
		Name:               cfg.MCPName,
		Kind:               "mcp",
		BaseURL:            cfg.MCPURL,
		AuthHeaderName:     "Authorization",
		AuthHeaderType:     "Bearer",
		UpstreamToken:      cfg.MCPToken,
		Capacity:           1,
		Weight:             1,
		Priority:           100,
		DesiredState:       store.DesiredAdmitting,
		MCPProtocolVersion: "2025-03-26",
	})
	if err != nil {
		return err
	}

	_, _ = st.UpdateFleetSettings(ctx, store.FleetSettings{
		RoutingPolicy:       store.PolicyMinLoad,
		InventoryTTLSeconds: store.DefaultInventoryTTLSeconds,
		QueueWaitMs:         0,
		QueueMax:            0,
	})

	log.Printf("demo seed: hosts ubuntu-a / ubuntu-b / mcp-lab capacity=%d keys=fleet+redaction mcp=%s", cfg.Capacity, cfg.MCPName)
	return nil
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
