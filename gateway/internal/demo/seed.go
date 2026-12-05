package demo

import (
	"context"
	"log"
	"os"
	"strconv"

	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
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
	QuotaKey     string
	QuotaRPM     int

	AdminUser        string
	AdminPassword    string
	OperatorUser     string
	OperatorPassword string
	ChatUser         string
	ChatPassword     string
	EmergencyUser    string
	EmergencyPassword string
}

func DefaultSeedConfig() SeedConfig {
	cap := 4
	if v := os.Getenv("DEMO_CAPACITY"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cap = n
		}
	}
	rpm := 2
	if v := os.Getenv("DEMO_QUOTA_RPM"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			rpm = n
		}
	}
	return SeedConfig{
		OllamaAURL:        envOr("DEMO_OLLAMA_A_URL", "http://ollama-fake-a:11434"),
		OllamaAToken:      envOr("DEMO_OLLAMA_A_TOKEN", "fake-token-a"),
		OllamaBURL:        envOr("DEMO_OLLAMA_B_URL", "http://ollama-fake-b:11434"),
		OllamaBToken:      envOr("DEMO_OLLAMA_B_TOKEN", "fake-token-b"),
		MCPURL:            envOr("DEMO_MCP_URL", "http://fake-mcp:8090"),
		MCPToken:          envOr("DEMO_MCP_TOKEN", "fake-mcp-token"),
		MCPName:           envOr("DEMO_MCP_NAME", "demo-readonly"),
		Capacity:          cap,
		FleetKey:          envOr("DEMO_CLIENT_API_KEY", "demo-client-key"),
		RedactionKey:      envOr("DEMO_REDACTION_API_KEY", "demo-redaction-key"),
		QuotaKey:          envOr("DEMO_QUOTA_API_KEY", "demo-quota-key"),
		QuotaRPM:          rpm,
		AdminUser:         envOr("DEMO_ADMIN_USER", "admin"),
		AdminPassword:     envOr("DEMO_ADMIN_PASSWORD", "demo-admin-password"),
		OperatorUser:      envOr("DEMO_OPERATOR_USER", "operateur"),
		OperatorPassword:  envOr("DEMO_OPERATOR_PASSWORD", "demo-operator-password"),
		ChatUser:          envOr("DEMO_CHAT_USER", "chat"),
		ChatPassword:      envOr("DEMO_CHAT_PASSWORD", "demo-chat-password"),
		EmergencyUser:     envOr("EMERGENCY_ADMIN_USER", "secours"),
		EmergencyPassword: envOr("EMERGENCY_ADMIN_PASSWORD", "demo-emergency-password"),
	}
}

func Seed(ctx context.Context, st *store.Store, cfg SeedConfig) error {
	hostA, createdA, err := st.EnsureHost(ctx, "ubuntu-a")
	if err != nil {
		return err
	}
	if createdA {
		_, _ = st.AddAuditEvent(ctx, store.AuditEvent{
			Actor: "demo-seed", Role: "system", Action: "fleet_enroll",
			TargetType: "host", TargetID: hostA.ID, Result: "created",
			Detail: "host=ubuntu-a",
		})
	}
	hostB, createdB, err := st.EnsureHost(ctx, "ubuntu-b")
	if err != nil {
		return err
	}
	if createdB {
		_, _ = st.AddAuditEvent(ctx, store.AuditEvent{
			Actor: "demo-seed", Role: "system", Action: "fleet_enroll",
			TargetType: "host", TargetID: hostB.ID, Result: "created",
			Detail: "host=ubuntu-b",
		})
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
		Status:   store.KeyActive,
	})
	if err != nil {
		return err
	}
	_, err = st.UpsertClientKey(ctx, store.ClientKey{
		Label:           "Démo rédaction seule",
		KeyValue:        cfg.RedactionKey,
		Scope:           store.ScopeModels,
		Status:          store.KeyActive,
		AllowedModels:   []string{"redaction:latest"},
		AllowedServices: []string{},
	})
	if err != nil {
		return err
	}
	_, err = st.UpsertClientKey(ctx, store.ClientKey{
		Label:    "Démo quota 2 rpm",
		KeyValue: cfg.QuotaKey,
		Scope:    store.ScopeFleet,
		Status:   store.KeyActive,
		RPMLimit: cfg.QuotaRPM,
	})
	if err != nil {
		return err
	}

	hostMCP, createdMCP, err := st.EnsureHost(ctx, "mcp-lab")
	if err != nil {
		return err
	}
	if createdMCP {
		_, _ = st.AddAuditEvent(ctx, store.AuditEvent{
			Actor: "demo-seed", Role: "system", Action: "fleet_enroll",
			TargetType: "host", TargetID: hostMCP.ID, Result: "created",
			Detail: "host=mcp-lab",
		})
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

	if err := seedUser(ctx, st, cfg.AdminUser, cfg.AdminPassword, store.RoleAdmin, true, false); err != nil {
		return err
	}
	if err := seedUser(ctx, st, cfg.OperatorUser, cfg.OperatorPassword, store.RoleOperator, true, false); err != nil {
		return err
	}
	if err := seedUser(ctx, st, cfg.ChatUser, cfg.ChatPassword, store.RoleChat, true, false); err != nil {
		return err
	}
	if cfg.EmergencyUser != "" && cfg.EmergencyPassword != "" {
		if err := seedUser(ctx, st, cfg.EmergencyUser, cfg.EmergencyPassword, store.RoleAdmin, true, true); err != nil {
			return err
		}
	}

	_, _ = st.UpdateFleetSettings(ctx, store.FleetSettings{
		RoutingPolicy:       store.PolicyMinLoad,
		InventoryTTLSeconds: store.DefaultInventoryTTLSeconds,
		QueueWaitMs:         0,
		QueueMax:            0,
		StickyEnabled:       true,
		StickyTTLSeconds:    1800,
	})

	// Synthetic GPU inventory for vram_load demos (no real GPU in Compose).
	// A is tighter on free VRAM than B so charge+VRAM prefers B when loads are equal.
	_ = st.UpdateHostVRAM(ctx, hostA.ID, 24576, 8192)
	_ = st.UpdateHostVRAM(ctx, hostB.ID, 24576, 20480)

	log.Printf("demo seed: hosts A/B/mcp keys=fleet+redaction+quota(%drpm) users=admin/operateur/chat/secours sticky+vram")
	return nil
}

func seedUser(ctx context.Context, st *store.Store, username, password string, role store.Role, enabled, emergency bool) error {
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	_, err = st.UpsertLocalUser(ctx, store.LocalUser{
		Username:     username,
		PasswordHash: hash,
		Role:         role,
		Enabled:      enabled,
		Emergency:    emergency,
	})
	return err
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
