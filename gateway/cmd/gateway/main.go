package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/joho/godotenv"
	"github.com/vincenttisseront/uniflot/gateway/internal/admin"
	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
	"github.com/vincenttisseront/uniflot/gateway/internal/config"
	"github.com/vincenttisseront/uniflot/gateway/internal/connectors"
	"github.com/vincenttisseront/uniflot/gateway/internal/demo"
	"github.com/vincenttisseront/uniflot/gateway/internal/mcp"
	"github.com/vincenttisseront/uniflot/gateway/internal/router"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func main() {
	_ = godotenv.Load()
	cfg := config.Load()
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	st, err := store.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer st.Close()

	if err := st.Migrate(ctx, cfg.MigrationsPath); err != nil {
		log.Fatalf("migrate: %v", err)
	}

	if cfg.DemoMode {
		if err := demo.Seed(ctx, st, demo.DefaultSeedConfig()); err != nil {
			log.Fatalf("demo seed: %v", err)
		}
	}

	settings, _ := st.GetFleetSettings(ctx)
	fleet := router.NewFleetWithOptions(router.FleetOptions{
		Policy:    settings.RoutingPolicy,
		QueueWait: time.Duration(settings.QueueWaitMs) * time.Millisecond,
		QueueMax:  settings.QueueMax,
	})
	sel := &router.Selector{Store: st, Fleet: fleet, Policy: st}
	proxy := router.NewProxy(sel)
	demoAuth := &auth.DemoAuth{
		AdminUser:     cfg.AdminUser,
		AdminPassword: cfg.AdminPassword,
		ClientAPIKey:  cfg.ClientAPIKey,
		Secret:        []byte(cfg.SessionSecret),
	}
	if keys, err := st.ListClientKeys(ctx); err == nil {
		demoAuth.SetKeys(keys)
	}

	sync := &admin.SyncLoop{Store: st, Fleet: fleet, Client: &http.Client{Timeout: 10 * time.Second}}
	_ = sync.RunOnce(ctx)
	sync.Start(ctx, cfg.HealthInterval)

	// Refresh key cache periodically after sync (new keys from seed/admin).
	go func() {
		t := time.NewTicker(cfg.HealthInterval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if keys, err := st.ListClientKeys(ctx); err == nil {
					demoAuth.SetKeys(keys)
				}
			}
		}
	}()

	publicBase := envOr("PUBLIC_GATEWAY_URL", "http://localhost:8080")
	mcpProxy := mcp.NewProxy(st, cfg.CORSOrigin)

	api := &admin.API{
		Store:      st,
		Fleet:      fleet,
		Auth:       demoAuth,
		Controller: connectors.StubController{},
		EnvLabel:   cfg.EnvironmentLabel,
		Proxy:      proxy,
		PublicBase: publicBase,
		SyncNow: func() error {
			err := sync.RunOnce(context.Background())
			if keys, e2 := st.ListClientKeys(context.Background()); e2 == nil {
				demoAuth.SetKeys(keys)
			}
			return err
		},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	// Native Ollama façade
	mux.HandleFunc("/api/tags", demoAuth.RequireClientKey(proxy.HandleTags))
	mux.HandleFunc("/api/show", demoAuth.RequireClientKey(proxy.HandleShow))
	mux.HandleFunc("/api/generate", demoAuth.RequireClientKey(proxy.HandleGenerate))
	mux.HandleFunc("/api/chat", demoAuth.RequireClientKey(proxy.HandleChat))
	mux.HandleFunc("/api/embed", demoAuth.RequireClientKey(proxy.HandleEmbed))
	mux.HandleFunc("/api/pull", methodNotAllowed("pull non exposé par la passerelle"))
	mux.HandleFunc("/api/delete", methodNotAllowed("delete non exposé par la passerelle"))
	mux.HandleFunc("/api/create", methodNotAllowed("create non exposé par la passerelle"))
	mux.HandleFunc("/api/push", methodNotAllowed("push non exposé par la passerelle"))

	// OpenAI-compatible façade
	mux.HandleFunc("/v1/models", demoAuth.RequireClientKey(proxy.HandleOpenAIModels))
	mux.HandleFunc("/v1/chat/completions", demoAuth.RequireClientKey(proxy.HandleOpenAIChatCompletions))

	// MCP Streamable HTTP — one URL per registered service, no catalogue merge
	mux.HandleFunc("/mcp/", demoAuth.RequireClientKey(mcpProxy.Handle))

	api.Mount(mux)

	handler := withCORS(cfg.CORSOrigin, mux)
	srv := &http.Server{Addr: cfg.ListenAddr, Handler: handler}

	go func() {
		log.Printf("uniflot gateway listening on %s (env=%s demo=%v)", cfg.ListenAddr, cfg.EnvironmentLabel, cfg.DemoMode)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("listen: %v", err)
		}
	}()

	<-ctx.Done()
	shutdownCtx, c := context.WithTimeout(context.Background(), 10*time.Second)
	defer c()
	_ = srv.Shutdown(shutdownCtx)
}

func methodNotAllowed(msg string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"`+msg+`"}`, http.StatusMethodNotAllowed)
	}
}

func withCORS(origin string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o := origin
		if o == "*" || o == "" {
			o = r.Header.Get("Origin")
		}
		if o != "" {
			w.Header().Set("Access-Control-Allow-Origin", o)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-API-Key, Accept, Mcp-Session-Id, MCP-Protocol-Version")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/gateway/") {
			r2 := r.Clone(r.Context())
			r2.URL.Path = strings.TrimPrefix(r.URL.Path, "/gateway")
			next.ServeHTTP(w, r2)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func init() {
	log.SetOutput(os.Stdout)
}
