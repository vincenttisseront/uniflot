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
}

func Load() Config {
	return Config{
		ListenAddr:       envOr("GATEWAY_LISTEN", ":8080"),
		DatabaseURL:      envOr("DATABASE_URL", "postgres://uniflot:uniflot@localhost:5432/uniflot?sslmode=disable"),
		EnvironmentLabel: envOr("ENVIRONMENT_LABEL", "Démonstration"),
		DemoMode:         envOr("DEMO_MODE", "true") == "true",
		AdminUser:        envOr("DEMO_ADMIN_USER", "admin"),
		AdminPassword:    envOr("DEMO_ADMIN_PASSWORD", "demo-admin-password"),
		ClientAPIKey:     envOr("DEMO_CLIENT_API_KEY", "demo-client-key"),
		SessionSecret:    envOr("SESSION_SECRET", "demo-session-secret-change-me"),
		HealthInterval:   durationOr("HEALTH_INTERVAL", 10*time.Second),
		SyncInterval:     durationOr("SYNC_INTERVAL", 30*time.Second),
		CORSOrigin:       envOr("CORS_ORIGIN", "http://localhost:3000"),
		MigrationsPath:   envOr("MIGRATIONS_PATH", "migrations"),
	}
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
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
