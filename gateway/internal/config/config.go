package config

import (
	"os"
	"strconv"
	"time"
)

type Config struct {
	ListenAddr       string
	DatabaseURL      string
	EnvironmentLabel string
	DemoMode         bool
	AdminUser        string
	AdminPassword    string
	ClientAPIKey     string
	SessionSecret    string
	HealthInterval   time.Duration
	SyncInterval     time.Duration
	CORSOrigin       string
	MigrationsPath   string
	PublicBase       string

	LocalAuthEnabled bool
	// Emergency break-glass local account (always usable even if local auth disabled).
	EmergencyUser     string
	EmergencyPassword string

	OIDCEnabled      bool
	OIDCMock         bool
	OIDCIssuer       string
	OIDCClientID     string
	OIDCClientSecret string
	OIDCRedirectURI  string
	OIDCScopes       string

	OperatorUser     string
	OperatorPassword string
	ChatUser         string
	ChatPassword     string
	QuotaDemoKey     string
	QuotaDemoRPM     int

	// Lot 5 — optional demo wiring to a host agent (independent of Ollama API).
	DrainTimeout         time.Duration
	DemoHostAgentURL     string
	DemoHostAgentToken   string
	DemoHostAgentTLSSkip bool
	// HostAgentCAFile is an optional PEM CA for verifying host-agent TLS (preferred over skip-verify).
	HostAgentCAFile string
	// AllowInsecureHostAgentTLS gates per-host agent_tls_skip_verify (lab/demo only).
	AllowInsecureHostAgentTLS bool
	// AllowInsecureUpstreamTLS gates per-service tls_skip_verify for Ollama/MCP (lab/demo only, curl -k).
	AllowInsecureUpstreamTLS bool
}

func Load() Config {
	demoMode := envOr("DEMO_MODE", "true") == "true"
	return Config{
		ListenAddr:       envOr("GATEWAY_LISTEN", ":8080"),
		DatabaseURL:      envOr("DATABASE_URL", "postgres://uniflot:uniflot@localhost:5432/uniflot?sslmode=disable"),
		EnvironmentLabel: envOr("ENVIRONMENT_LABEL", "Démonstration"),
		DemoMode:         demoMode,
		AdminUser:        envOr("DEMO_ADMIN_USER", "admin"),
		AdminPassword:    envOr("DEMO_ADMIN_PASSWORD", "demo-admin-password"),
		ClientAPIKey:     envOr("DEMO_CLIENT_API_KEY", "demo-client-key"),
		SessionSecret:    envOr("SESSION_SECRET", "demo-session-secret-change-me"),
		HealthInterval:   durationOr("HEALTH_INTERVAL", 10*time.Second),
		SyncInterval:     durationOr("SYNC_INTERVAL", 30*time.Second),
		CORSOrigin:       envOr("CORS_ORIGIN", "http://localhost:3000"),
		MigrationsPath:   envOr("MIGRATIONS_PATH", "migrations"),
		PublicBase:       envOr("PUBLIC_GATEWAY_URL", "http://localhost:8080"),

		// Default true only when DEMO_MODE — prod must set LOCAL_AUTH_ENABLED explicitly.
		LocalAuthEnabled:  envBoolDefault("LOCAL_AUTH_ENABLED", demoMode),
		EmergencyUser:     envOr("EMERGENCY_ADMIN_USER", ""),
		EmergencyPassword: envOr("EMERGENCY_ADMIN_PASSWORD", ""),

		OIDCEnabled:      envOr("OIDC_ENABLED", "false") == "true",
		OIDCMock:         envOr("OIDC_MOCK", "false") == "true",
		OIDCIssuer:       envOr("OIDC_ISSUER", "http://localhost:8080"),
		OIDCClientID:     envOr("OIDC_CLIENT_ID", "uniflot-demo"),
		OIDCClientSecret: envOr("OIDC_CLIENT_SECRET", "uniflot-demo-secret"),
		OIDCRedirectURI:  envOr("OIDC_REDIRECT_URI", "http://localhost:3000/login/oidc/callback"),
		OIDCScopes:       envOr("OIDC_SCOPES", "openid profile email"),

		OperatorUser:     envOr("DEMO_OPERATOR_USER", "operateur"),
		OperatorPassword: envOr("DEMO_OPERATOR_PASSWORD", "demo-operator-password"),
		ChatUser:         envOr("DEMO_CHAT_USER", "chat"),
		ChatPassword:     envOr("DEMO_CHAT_PASSWORD", "demo-chat-password"),
		QuotaDemoKey:     envOr("DEMO_QUOTA_API_KEY", "demo-quota-key"),
		QuotaDemoRPM:     intOr("DEMO_QUOTA_RPM", 2),

		DrainTimeout:         durationOr("DRAIN_TIMEOUT", 2*time.Minute),
		DemoHostAgentURL:     envOr("DEMO_HOST_AGENT_URL", ""),
		DemoHostAgentToken:   envOr("DEMO_HOST_AGENT_TOKEN", ""),
		DemoHostAgentTLSSkip: envOr("DEMO_HOST_AGENT_TLS_SKIP", "false") == "true",
		HostAgentCAFile:      envOr("HOST_AGENT_CA_FILE", envOr("DEMO_HOST_AGENT_CA_FILE", "")),
		// Skip-verify only when DEMO_MODE or explicit ALLOW_INSECURE_HOST_AGENT_TLS — never silent default.
		AllowInsecureHostAgentTLS: envOr("ALLOW_INSECURE_HOST_AGENT_TLS", "") == "true" || demoMode,
		AllowInsecureUpstreamTLS:  envOr("ALLOW_INSECURE_UPSTREAM_TLS", "") == "true" || demoMode,
	}
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envBoolDefault(k string, def bool) bool {
	v := os.Getenv(k)
	if v == "" {
		return def
	}
	return v == "true" || v == "1"
}

func intOr(k string, def int) int {
	v := os.Getenv(k)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func durationOr(k string, def time.Duration) time.Duration {
	v := os.Getenv(k)
	if v == "" {
		return def
	}
	if sec, err := strconv.Atoi(v); err == nil {
		return time.Duration(sec) * time.Second
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return def
	}
	return d
}
