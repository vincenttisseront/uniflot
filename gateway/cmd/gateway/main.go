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
	"github.com/vincenttisseront/uniflot/gateway/internal/discovery"
	"github.com/vincenttisseront/uniflot/gateway/internal/httputil"
	"github.com/vincenttisseront/uniflot/gateway/internal/mcp"
	"github.com/vincenttisseront/uniflot/gateway/internal/metrics"
	"github.com/vincenttisseront/uniflot/gateway/internal/oidc"
	"github.com/vincenttisseront/uniflot/gateway/internal/quota"
	"github.com/vincenttisseront/uniflot/gateway/internal/router"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
	"github.com/vincenttisseront/uniflot/gateway/internal/trace"
	"github.com/vincenttisseront/uniflot/gateway/internal/webhooks"
)

func main() {
	_ = godotenv.Load()
	cfg := config.Load()
	httputil.AllowInsecureUpstreamTLS = cfg.AllowInsecureUpstreamTLS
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
		Policy:               settings.RoutingPolicy,
		QueueWait:            time.Duration(settings.QueueWaitMs) * time.Millisecond,
		QueueMax:             settings.QueueMax,
		PriorityQueueEnabled: settings.PriorityQueueEnabled,
		QueueWaitVIP:         time.Duration(settings.QueueWaitVIPMs) * time.Millisecond,
		QueueWaitBatch:       time.Duration(settings.QueueWaitBatchMs) * time.Millisecond,
	})
	stickyTTL := time.Duration(settings.StickyTTLSeconds) * time.Second
	if stickyTTL <= 0 {
		stickyTTL = 30 * time.Minute
	}
	sticky := router.NewStickyStore(settings.StickyEnabled, stickyTTL)
	sel := &router.Selector{Store: st, Fleet: fleet, Policy: st, Hosts: st, Sticky: sticky}
	proxy := router.NewProxy(sel)
	proxy.Profiles = st
	proxy.SetContextPolicy(settings.ContextMode, settings.ContextMaxTokens)
	proxy.SetStreamPolicy(router.StreamPolicy{
		CoalesceMs:       settings.StreamCoalesceMs,
		CoalesceMaxBytes: settings.StreamCoalesceMaxBytes,
		WriteTimeoutMs:   settings.StreamWriteTimeoutMs,
	})
	proxy.SetEmbedPolicy(router.EmbedPolicy{
		BatchMax:         settings.EmbedBatchMax,
		BatchConcurrency: settings.EmbedBatchConcurrency,
	})
	proxy.SetCachePolicy(router.CachePolicy{
		Enabled:    settings.ResponseCacheEnabled,
		TTLSeconds: settings.ResponseCacheTTLSeconds,
		MaxEntries: settings.ResponseCacheMaxEntries,
	})
	perfMetrics := metrics.New(settings.MetricsSampleSize)
	perfMetrics.SetEnabled(settings.MetricsEnabled)
	proxy.Metrics = perfMetrics
	softQuota := &auth.SoftQuotaHolder{}
	softWait := time.Duration(settings.SoftRPMWaitMs) * time.Millisecond
	if softWait <= 0 {
		softWait = 60 * time.Second
	}
	softQuota.Set(auth.SoftQuotaPolicy{
		Enabled: settings.SoftLimitsEnabled,
		MaxWait: softWait,
	})
	recordFleet := func(ev store.AuditEvent) {
		_, _ = st.AddAuditEvent(context.Background(), ev)
	}
	webhookDisp := webhooks.NewDispatcher(st)
	fleet.OnDrain = func(serviceID string, admission store.AdmissionState) {
		webhookDisp.Emit(context.Background(), webhooks.EventNodeDrain, map[string]any{
			"service_id": serviceID,
			"admission":  string(admission),
		})
	}
	proxy.OnModelUnavailable = func(ctx context.Context, publicModel string) {
		webhookDisp.Emit(ctx, webhooks.EventModelUnavailable, map[string]any{
			"model": publicModel,
		})
	}
	warmPool := &router.WarmPool{
		Store:   st,
		Fleet:   fleet,
		HTTP:    &http.Client{Timeout: 45 * time.Second},
		OnEvent: recordFleet,
	}
	sel.OnStickyFailover = func(sessionID, publicModel, fromService, toService string) {
		recordFleet(store.AuditEvent{
			Actor:         "router",
			Role:          "system",
			Action:        "fleet_sticky_failover",
			TargetType:    "service",
			TargetID:      toService,
			Result:        "remapped",
			Detail:        "model=" + publicModel + " from=" + fromService + " to=" + toService + " session=" + sessionID,
			CorrelationID: sessionID,
		})
	}
	traffic := router.NewTraffic(st)
	traffic.OnFleetEvent = recordFleet
	proxy.Traffic = traffic
	proxy.OnFleetEvent = recordFleet
	proxy.HostNames = func(ctx context.Context, serviceID string) (string, store.DesiredState) {
		svc, err := st.GetService(ctx, serviceID)
		if err != nil {
			return "", ""
		}
		hostName := ""
		if svc.HostID != nil {
			hosts, _ := st.ListHosts(ctx)
			for _, h := range hosts {
				if h.ID == *svc.HostID {
					hostName = h.Name
					break
				}
			}
		}
		return hostName, svc.DesiredState
	}
	gatewayAuth := &auth.Auth{
		DemoAdminUser:     cfg.AdminUser,
		DemoAdminPassword: cfg.AdminPassword,
		ClientAPIKey:      cfg.ClientAPIKey,
		Secret:            []byte(cfg.SessionSecret),
		LocalAuthEnabled:  cfg.LocalAuthEnabled,
		Store:             st,
	}
	if keys, err := st.ListClientKeys(ctx); err == nil {
		gatewayAuth.SetKeys(keys)
	}

	limiter := quota.New()
	refreshKeys := func() {
		if keys, err := st.ListClientKeys(context.Background()); err == nil {
			gatewayAuth.SetKeys(keys)
		}
	}

	// Lot 5: host-agent controller (falls back to « Pilotage distant non configuré » per host).
	hostCtrl := connectors.NewHostAgentController(connectors.StoreResolver{Store: st})
	hostCtrl.AllowInsecureTLS = cfg.AllowInsecureHostAgentTLS
	if err := hostCtrl.LoadCACertFile(cfg.HostAgentCAFile); err != nil {
		log.Fatalf("host agent CA: %v", err)
	}
	if cfg.DemoHostAgentURL != "" && cfg.DemoHostAgentToken != "" {
		if hosts, err := st.ListHosts(ctx); err == nil {
			for _, h := range hosts {
				if h.Name == "ubuntu-a" {
					_ = st.UpdateHostAgent(ctx, h.ID, cfg.DemoHostAgentURL, cfg.DemoHostAgentToken, cfg.DemoHostAgentTLSSkip)
				}
			}
		}
	}

	sync := &admin.SyncLoop{
		Store:        st,
		Fleet:        fleet,
		Client:       &http.Client{Timeout: 10 * time.Second},
		HostAgent:    hostCtrl,
		WarmPool:     warmPool,
		OnFleetEvent: recordFleet,
	}
	_ = sync.RunOnce(ctx)
	sync.Start(ctx, cfg.HealthInterval)

	go func() {
		t := time.NewTicker(cfg.HealthInterval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				refreshKeys()
			}
		}
	}()

	var oidcClient *oidc.Client
	var mockOIDC *oidc.MockProvider
	if cfg.OIDCEnabled {
		oidcClient = &oidc.Client{
			Cfg: oidc.Config{
				Enabled:      true,
				Mock:         cfg.OIDCMock,
				Issuer:       cfg.OIDCIssuer,
				ClientID:     cfg.OIDCClientID,
				ClientSecret: cfg.OIDCClientSecret,
				RedirectURI:  cfg.OIDCRedirectURI,
				Scopes:       cfg.OIDCScopes,
			},
			Secret: []byte(cfg.SessionSecret),
			ResolveRole: func(groups []string, claimed store.Role) store.Role {
				mappings, err := st.ListOIDCRoleMappings(context.Background())
				if err != nil || len(mappings) == 0 {
					if claimed == "" {
						return store.RoleChat
					}
					return claimed
				}
				return oidc.ResolveRoleFromMappings(groups, claimed, mappings)
			},
		}
		if cfg.OIDCMock {
			mockOIDC = oidc.NewMock(cfg.OIDCIssuer, cfg.OIDCClientID, cfg.OIDCClientSecret, []byte(cfg.SessionSecret))
			oidcClient.Mock = mockOIDC
		}
	}

	mcpProxy := mcp.NewProxy(st, cfg.CORSOrigin)
	proxy.MCP = mcpProxy

	api := &admin.API{
		Store:        st,
		Fleet:        fleet,
		Auth:         gatewayAuth,
		Controller:   hostCtrl,
		Ops:          connectors.NewOpTracker(),
		DrainTimeout: cfg.DrainTimeout,
		EnvLabel:     cfg.EnvironmentLabel,
		Proxy:        proxy,
		WarmPool:     warmPool,
		Metrics:      perfMetrics,
		PublicBase:   cfg.PublicBase,
		OIDC:         oidcClient,
		Limiter:      limiter,
		SoftQuota:    softQuota,
		Webhooks:     webhookDisp,
		Heatmap:      router.NewLoadHeatmap(),
		OnKeys:       refreshKeys,
		SyncNow: func() error {
			err := sync.RunOnce(context.Background())
			refreshKeys()
			return err
		},
	}

	recordRefusal := func(r *http.Request, kind, reason string, info *auth.ClientKeyInfo, status int) {
		ev := store.RefusalEvent{
			Kind:       kind,
			Reason:     reason,
			HTTPStatus: status,
		}
		if info != nil {
			ev.KeyID = info.ID
			ev.KeyLabel = info.Label
		}
		if r != nil {
			ev.CorrelationID = trace.FromContext(r.Context()).RequestID
		}
		_, _ = st.AddRefusalEvent(context.Background(), ev)
	}

	notifyQuotaSoft := func(info auth.ClientKeyInfo, phase string, waited bool) {
		webhookDisp.Emit(context.Background(), webhooks.EventQuotaSoft, map[string]any{
			"key_id":    info.ID,
			"key_label": info.Label,
			"phase":     phase,
			"waited":    waited,
			"rpm_limit": info.RPMLimit,
		})
	}

	protect := func(h http.HandlerFunc) http.HandlerFunc {
		return gatewayAuth.RequireClientKeyQuotaSoftNotify(limiter, softQuota.Get, recordRefusal, notifyQuotaSoft, h)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("/.well-known/uniflot.json", discovery.Handler(discovery.Options{
		PublicBase:  cfg.PublicBase,
		Environment: cfg.EnvironmentLabel,
		Models:      st,
		Settings:    st,
	}))
	mux.HandleFunc("/metrics", perfMetrics.HandlePrometheus)
	mux.HandleFunc("/v1/metrics", perfMetrics.HandleOTel)

	if mockOIDC != nil {
		mockOIDC.Mount(mux)
	}

	mux.HandleFunc("/api/tags", protect(proxy.HandleTags))
	mux.HandleFunc("/api/show", protect(proxy.HandleShow))
	mux.HandleFunc("/api/generate", protect(wrapFleetRefusal(proxy.HandleGenerate, st, fleet)))
	mux.HandleFunc("/api/chat", protect(wrapFleetRefusal(proxy.HandleChat, st, fleet)))
	mux.HandleFunc("/api/embed", protect(wrapFleetRefusal(proxy.HandleEmbed, st, fleet)))
	mux.HandleFunc("/api/pull", methodNotAllowed("pull non exposé par la passerelle"))
	mux.HandleFunc("/api/delete", methodNotAllowed("delete non exposé par la passerelle"))
	mux.HandleFunc("/api/create", methodNotAllowed("create non exposé par la passerelle"))
	mux.HandleFunc("/api/push", methodNotAllowed("push non exposé par la passerelle"))

	mux.HandleFunc("/v1/models", protect(proxy.HandleOpenAIModels))
	mux.HandleFunc("/v1/chat/completions", protect(wrapFleetRefusal(proxy.HandleOpenAIChatCompletions, st, fleet)))
	mux.HandleFunc("/v1/embeddings", protect(wrapFleetRefusal(proxy.HandleOpenAIEmbeddings, st, fleet)))
	mux.HandleFunc("/v1/mcp/tools", protect(mcpProxy.HandleOpenAIToolsList))
	// Lot 20 #19 — mint short-lived CI JWT from a parent client key (no RPM quota on mint).
	mux.HandleFunc("/v1/auth/token", gatewayAuth.RequireClientKey(gatewayAuth.HandleMintToken))

	mux.HandleFunc("/mcp", protect(mcpProxy.Handle))
	mux.HandleFunc("/mcp/", protect(mcpProxy.Handle))

	api.Mount(mux)

	handler := withCORS(cfg.CORSOrigin, trace.Middleware(mux))
	srv := &http.Server{Addr: cfg.ListenAddr, Handler: handler}

	go func() {
		log.Printf("uniflot gateway listening on %s (env=%s demo=%v oidc=%v mock=%v local_auth=%v)",
			cfg.ListenAddr, cfg.EnvironmentLabel, cfg.DemoMode, cfg.OIDCEnabled, cfg.OIDCMock, cfg.LocalAuthEnabled)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("listen: %v", err)
		}
	}()

	<-ctx.Done()
	shutdownCtx, c := context.WithTimeout(context.Background(), 10*time.Second)
	defer c()
	_ = srv.Shutdown(shutdownCtx)
}

// refusalWriter records fleet_saturated / queue_full when the router returns 429.
type refusalWriter struct {
	http.ResponseWriter
	st            *store.Store
	status        int
	info          *auth.ClientKeyInfo
	correlationID string
}

func (w *refusalWriter) WriteHeader(code int) {
	w.status = code
	if code == http.StatusTooManyRequests {
		kind := "fleet_saturated"
		reason := "flotte saturée"
		ev := store.RefusalEvent{Kind: kind, Reason: reason, HTTPStatus: code, CorrelationID: w.correlationID}
		if w.info != nil {
			ev.KeyID = w.info.ID
			ev.KeyLabel = w.info.Label
		}
		_, _ = w.st.AddRefusalEvent(context.Background(), ev)
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *refusalWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func wrapFleetRefusal(next http.HandlerFunc, st *store.Store, _ *router.Fleet) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		info := auth.ClientKeyFromContext(r.Context())
		next(&refusalWriter{
			ResponseWriter: w,
			st:             st,
			info:           info,
			correlationID:  trace.FromContext(r.Context()).RequestID,
		}, r)
	}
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
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-API-Key, Accept, Mcp-Session-Id, MCP-Protocol-Version, X-Uniflot-Session, X-Uniflot-Priority, X-Uniflot-MCP-Tools, X-Request-Id, traceparent, tracestate")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Expose-Headers", "X-Uniflot-Service, X-Uniflot-Request, X-Uniflot-Host, X-Uniflot-Admission, X-Uniflot-Desired, X-Uniflot-Canary, X-Uniflot-Shadow, X-Uniflot-Session, X-Uniflot-Sticky, X-Uniflot-Context, X-Uniflot-Stream, X-Uniflot-Embed-Batch, X-Uniflot-Cache, X-Uniflot-Priority, X-Uniflot-Quota, X-Uniflot-OpenAI-Compat, X-Uniflot-Vision, X-Uniflot-MCP-Tools, X-Uniflot-Auth, X-Request-Id, traceparent, tracestate")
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

func init() {
	log.SetOutput(os.Stdout)
}
