package admin

import (
	"context"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/mcp"
	"github.com/vincenttisseront/uniflot/gateway/internal/router"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

type SyncLoop struct {
	Store        *store.Store
	Fleet        *router.Fleet
	Client       *http.Client
	OnFleetEvent func(store.AuditEvent)
}

func (s *SyncLoop) RunOnce(ctx context.Context) error {
	services, err := s.Store.ListServices(ctx)
	if err != nil {
		return err
	}
	settings, _ := s.Store.GetFleetSettings(ctx)
	ttl := time.Duration(settings.InventoryTTLSeconds) * time.Second
	if ttl <= 0 {
		ttl = time.Duration(store.DefaultInventoryTTLSeconds) * time.Second
	}
	if groups, err := s.Store.ListCapacityGroups(ctx); err == nil {
		for _, g := range groups {
			s.Fleet.SetGroupCapacity(g.ID, g.Capacity)
		}
	}

	client := s.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}

	// Collect raw models across all services, then assign public identities globally.
	type svcResult struct {
		svc     store.Service
		health  store.HealthStatus
		detail  string
		models  []store.ModelReplica
		okSync  bool
		retry   time.Duration
		netFail bool
	}
	results := make([]svcResult, 0, len(services))

	for _, svc := range services {
		s.Fleet.EnsureService(svc.ID, svc.DesiredState)
		if svc.CapacityGroupID != nil {
			s.Fleet.BindServiceGroup(svc.ID, *svc.CapacityGroupID)
		}

		// Space out probes while suspended (temporary network backoff).
		if svc.SuspendedUntil != nil && time.Now().Before(*svc.SuspendedUntil) {
			s.Fleet.SuspendUntil(svc.ID, *svc.SuspendedUntil)
			results = append(results, svcResult{svc: svc, health: svc.Health, detail: "suspendu temporairement", okSync: false})
			continue
		}

		probeCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		if svc.Kind == "mcp" {
			health, detail, ver := mcp.ProbeMCP(probeCtx, client, svc)
			cancel()
			if ver != "" {
				_ = s.Store.UpdateMCPProtocolVersion(ctx, svc.ID, ver)
				svc.MCPProtocolVersion = ver
			}
			results = append(results, svcResult{
				svc:     svc,
				health:  health,
				detail:  detail,
				okSync:  false, // MCP has no model inventory
				netFail: health == store.HealthUnhealthy && !strings.HasPrefix(detail, "HTTP "),
			})
			continue
		}
		res := router.ProbeUpstreamDetailed(probeCtx, client, svc)
		cancel()
		results = append(results, svcResult{
			svc:     svc,
			health:  res.Health,
			detail:  res.Detail,
			models:  res.Models,
			okSync:  res.Health == store.HealthHealthy,
			retry:   res.RetryAfter,
			netFail: res.NetworkFail,
		})
	}

	now := time.Now().UTC()
	var allRaw []store.ModelReplica
	rawBySvc := map[string][]store.ModelReplica{}

	for _, r := range results {
		if r.okSync {
			rawBySvc[r.svc.ID] = r.models
			allRaw = append(allRaw, r.models...)
		}
	}
	assigned := router.AssignPublicIdentities(allRaw)
	bySvcAssigned := map[string][]store.ModelReplica{}
	for _, m := range assigned {
		bySvcAssigned[m.ServiceID] = append(bySvcAssigned[m.ServiceID], m)
	}

	for _, r := range results {
		svc := r.svc
		health := r.health
		detail := r.detail

		if r.netFail {
			failures := svc.ConsecutiveFailures + 1
			var until *time.Time
			if failures >= 3 {
				u := now.Add(backoffDuration(failures))
				until = &u
				s.Fleet.SuspendUntil(svc.ID, u)
				detail = detail + "; suspension temporaire jusqu’à " + u.Format(time.RFC3339)
			}
			_ = s.Store.UpdateServiceSuspension(ctx, svc.ID, until, failures)
		} else if health == store.HealthRateLimited {
			u := now.Add(r.retry)
			if r.retry <= 0 {
				u = now.Add(30 * time.Second)
			}
			s.Fleet.SuspendUntil(svc.ID, u)
			_ = s.Store.UpdateServiceSuspension(ctx, svc.ID, &u, svc.ConsecutiveFailures)
			detail = detail + "; Retry-After respecté"
		} else if health == store.HealthHealthy {
			s.Fleet.ClearSuspension(svc.ID)
			_ = s.Store.UpdateServiceSuspension(ctx, svc.ID, nil, 0)
		} else if health == store.HealthAuthRefused {
			// Auth refusal is not a network outage — do not treat as "host down".
			s.Fleet.ClearSuspension(svc.ID)
			_ = s.Store.UpdateServiceSuspension(ctx, svc.ID, nil, 0)
		}

		prevHealth := svc.Health
		if err := s.Store.UpdateServiceHealth(ctx, svc.ID, health, detail, now); err != nil {
			log.Printf("health update %s: %v", svc.ID, err)
		}
		// Only emit when leaving a healthy state (avoid seed/startup noise).
		if health != store.HealthHealthy && prevHealth == store.HealthHealthy && s.OnFleetEvent != nil {
			hostName := ""
			if svc.HostID != nil {
				if hosts, err := s.Store.ListHosts(ctx); err == nil {
					for _, h := range hosts {
						if h.ID == *svc.HostID {
							hostName = h.Name
							break
						}
					}
				}
			}
			s.OnFleetEvent(store.AuditEvent{
				Actor:      "sync",
				Role:       "system",
				Action:     FleetActionError,
				TargetType: "service",
				TargetID:   svc.ID,
				Result:     string(health),
				Detail:     "host=" + hostName + " service=" + svc.Name + " · " + detail,
			})
		}

		if r.okSync {
			models := bySvcAssigned[svc.ID]
			staleAfter := now.Add(ttl)
			for i := range models {
				sa := staleAfter
				models[i].StaleAfter = &sa
			}
			if err := s.Store.ReplaceModels(ctx, svc.ID, models); err != nil {
				log.Printf("model sync %s: %v", svc.ID, err)
			}
		} else {
			// Partial failure: keep last known inventory; refresh stale_after window if still within TTL.
			_ = s.Store.TouchModelStaleAfter(ctx, svc.ID, now.Add(ttl))
		}

		if svc.DesiredState == store.DesiredMaintenance {
			s.Fleet.Drain(svc.ID)
		}
	}

	_ = settings
	_ = rawBySvc
	return nil
}

func backoffDuration(failures int) time.Duration {
	// 15s, 30s, 60s, capped at 2m
	d := time.Duration(15*(1<<(failures-3))) * time.Second
	if d > 2*time.Minute {
		d = 2 * time.Minute
	}
	if d < 15*time.Second {
		d = 15 * time.Second
	}
	return d
}

func (s *SyncLoop) Start(ctx context.Context, every time.Duration) {
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			if err := s.RunOnce(ctx); err != nil {
				log.Printf("sync: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}
