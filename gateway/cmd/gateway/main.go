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

	fleet := router.NewFleet()
	sel := &router.Selector{Store: st, Fleet: fleet}
	proxy := router.NewProxy(sel)
	demoAuth := &auth.DemoAuth{
		AdminUser:     cfg.AdminUser,
		AdminPassword: cfg.AdminPassword,
		ClientAPIKey:  cfg.ClientAPIKey,
		Secret:        []byte(cfg.SessionSecret),
	}

	sync := &admin.SyncLoop{Store: st, Fleet: fleet, Client: &http.Client{Timeout: 10 * time.Second}}
	_ = sync.RunOnce(ctx)
	sync.Start(ctx, cfg.HealthInterval)

	api := &admin.API{
		Store:      st,
		Fleet:      fleet,
		Auth:       demoAuth,
		Controller: connectors.StubController{},
		EnvLabel:   cfg.EnvironmentLabel,
		SyncNow: func() error {
			return sync.RunOnce(context.Background())
		},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("/api/tags", demoAuth.RequireClientKey(proxy.HandleTags))
	mux.HandleFunc("/api/generate", demoAuth.RequireClientKey(proxy.HandleGenerate))
	mux.HandleFunc("/api/chat", demoAuth.RequireClientKey(proxy.HandleChat))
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

func withCORS(origin string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o := origin
		if o == "*" || o == "" {
			o = r.Header.Get("Origin")
		}
		if o != "" {
			w.Header().Set("Access-Control-Allow-Origin", o)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-API-Key")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		// Support path prefix when console proxies /gateway
		if strings.HasPrefix(r.URL.Path, "/gateway/") {
			r2 := r.Clone(r.Context())
			r2.URL.Path = strings.TrimPrefix(r.URL.Path, "/gateway")
			next.ServeHTTP(w, r2)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func init() {
	log.SetOutput(os.Stdout)
}
