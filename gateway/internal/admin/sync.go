package admin

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/connectors"
	"github.com/vincenttisseront/uniflot/gateway/internal/mcp"
	"github.com/vincenttisseront/uniflot/gateway/internal/router"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

type SyncLoop struct {
	Store        *store.Store
	Fleet        *router.Fleet
	Client       *http.Client
	HostAgent    *connectors.HostAgentController
	WarmPool     *router.WarmPool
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
	hostByID := map[string]store.Host{}
	var hosts []store.Host
	if listed, err := s.Store.ListHosts(ctx); err == nil {
		hosts = listed
		for _, h := range listed {
			hostByID[h.ID] = h
		}
		s.syncHosts(ctx, hosts)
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
		// SSH-managed hosts: discovery found the LLM on localhost. If the gateway
		// cannot reach base_url (typical Ollama bind 127.0.0.1), fall back to an
		// SSH local probe for inventory + a clear Down reason.
		if res.NetworkFail && svc.HostID != nil {
			if host, ok := hostByID[*svc.HostID]; ok && hostIsSSHManaged(host) {
				sshCtx, sshCancel := context.WithTimeout(ctx, 12*time.Second)
				sshRes, _ := connectors.SSHProbeLocalLLM(sshCtx, syncHostSSHEndpoint(host), svc)
				sshCancel()
				if sshRes.OK {
					res.Models = sshRes.Models
					res.NetworkFail = true // base_url still unreachable for routing
					res.Health = store.HealthUnhealthy
					res.Detail = sshUnreachableDetail(svc.BaseURL, sshRes)
				} else if strings.TrimSpace(sshRes.Detail) != "" {
					res.Detail = res.Detail + "; SSH local: " + sshRes.Detail
				}
			}
		}
		results = append(results, svcResult{
			svc:     svc,
			health:  res.Health,
			detail:  res.Detail,
			models:  res.Models,
			// Sync model inventory even when HTTP is down but SSH local probe succeeded.
			okSync:  res.Health == store.HealthHealthy || len(res.Models) > 0,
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
	if s.WarmPool != nil {
		_ = s.WarmPool.Reconcile(ctx)
	}
	return nil
}

func (s *SyncLoop) syncHosts(ctx context.Context, hosts []store.Host) {
	if s.HostAgent == nil {
		return
	}
	for _, host := range hosts {
		// SSH-managed hosts are inventoried over SSH — never probe leftover agent HTTPS URLs
		// (avoids x509 noise from old agent_base_url / self-signed certs).
		if strings.EqualFold(strings.TrimSpace(host.ManagementMode), "ssh") {
			if host.AgentLastError != "" {
				_ = s.Store.ClearHostAgentLastError(ctx, host.ID)
			}
			continue
		}
		if strings.TrimSpace(host.AgentBaseURL) == "" || strings.TrimSpace(host.AgentToken) == "" {
			continue
		}
		ep := connectors.HostAgentEndpoint{
			BaseURL:       host.AgentBaseURL,
			Token:         host.AgentToken,
			TLSSkipVerify: host.AgentTLSSkipVerify,
		}
		info, err := s.HostAgent.ReadAgentInfo(ctx, ep)
		if err != nil {
			syncErr := s.Store.UpdateHostAgentSnapshot(ctx, host.ID, store.HostAgentSnapshot{
				Version:            host.AgentVersion,
				DeclaredCapacity:   host.AgentDeclaredCapacity,
				HeartbeatAt:        host.AgentHeartbeatAt,
				LastError:          err.Error(),
				CPUModel:           host.CPUModel,
				CPUCores:           host.CPUCores,
				GPUSummary:         host.GPUSummary,
				GPUDriver:          host.GPUDriver,
				GPUVRAMMB:          host.GPUVRAMMB,
				GPUVRAMFreeMB:      host.GPUVRAMFreeMB,
				InventoryUpdatedAt: host.InventoryUpdatedAt,
			})
			if syncErr != nil {
				log.Printf("host agent snapshot %s: %v", host.Name, syncErr)
			}
			if host.AgentLastError == "" && s.OnFleetEvent != nil {
				s.OnFleetEvent(store.AuditEvent{
					Actor:      "sync",
					Role:       "system",
					Action:     FleetActionAgentOffline,
					TargetType: "host",
					TargetID:   host.ID,
					Result:     "error",
					Detail:     "host=" + host.Name + " · " + err.Error(),
				})
			}
			continue
		}
		profile, _ := json.Marshal(info.HardwareProfile)
		observed, _ := json.Marshal(map[string]any{
			"discovered_services": info.DiscoveredServices,
			"agent_version":       info.Version,
			"declared_capacity":   info.DeclaredCapacity,
			"suggested_capacity":  info.SuggestedCapacity,
			"gpu_vendor":          info.HardwareProfile.Vendor,
		})
		hb := info.HeartbeatAt
		invAt := time.Now().UTC()
		score := 40
		if info.Version != "" {
			score += 10
		}
		if info.Hardware.GPUVRAMMBTotal > 0 || info.HardwareProfile.Vendor == "cpu" || info.HardwareProfile.Vendor == "apple" {
			score += 20
		}
		if len(info.DiscoveredServices) > 0 {
			score += 15
		}
		if time.Since(info.HeartbeatAt) < 2*time.Minute {
			score += 15
		}
		if host.Quarantined {
			score = 25
		}
		if err := s.Store.UpdateHostAgentSnapshot(ctx, host.ID, store.HostAgentSnapshot{
			Version:            info.Version,
			DeclaredCapacity:   info.DeclaredCapacity,
			HeartbeatAt:        &hb,
			LastError:          "",
			CPUModel:           info.Hardware.CPUModel,
			CPUCores:           info.Hardware.CPUCores,
			GPUSummary:         info.Hardware.GPUSummary,
			GPUDriver:          info.Hardware.GPUDriver,
			GPUVRAMMB:          info.Hardware.GPUVRAMMBTotal,
			GPUVRAMFreeMB:      info.Hardware.GPUVRAMMBFree,
			InventoryUpdatedAt: &invAt,
			Fingerprint:        info.Fingerprint,
			GPUVendor:          info.HardwareProfile.Vendor,
			GPUProfileJSON:     string(profile),
			SuggestedCapacity:  info.SuggestedCapacity,
			ObservedConfigJSON: string(observed),
			HealthScore:        score,
		}); err != nil {
			log.Printf("host agent snapshot %s: %v", host.Name, err)
			continue
		}
		// Auto-quarantine on fingerprint change after first enroll.
		if host.Fingerprint != "" && info.Fingerprint != "" && host.Fingerprint != info.Fingerprint {
			_ = s.Store.UpdateHostQuarantine(ctx, host.ID, true, "fingerprint mismatch — possible machine replace")
			if s.OnFleetEvent != nil {
				s.OnFleetEvent(store.AuditEvent{
					Actor: "sync", Role: "system", Action: "host_quarantine",
					TargetType: "host", TargetID: host.ID, Result: "true",
					Detail: "fingerprint mismatch host=" + host.Name,
				})
			}
		}
		// Auto-quarantine if GPU previously present then lost.
		hadGPU := host.GPUVRAMMB > 0 || (host.GPUVendor != "" && host.GPUVendor != "cpu")
		lostGPU := info.Hardware.GPUVRAMMBTotal <= 0 && info.HardwareProfile.Vendor == "cpu"
		if hadGPU && lostGPU && !host.Quarantined {
			_ = s.Store.UpdateHostQuarantine(ctx, host.ID, true, "GPU disparue — inventaire CPU-only après GPU")
			if s.OnFleetEvent != nil {
				s.OnFleetEvent(store.AuditEvent{
					Actor: "sync", Role: "system", Action: "host_quarantine",
					TargetType: "host", TargetID: host.ID, Result: "true",
					Detail: "gpu lost host=" + host.Name,
				})
			}
		}
		if s.OnFleetEvent != nil && (host.AgentHeartbeatAt == nil || host.AgentLastError != "") {
			s.OnFleetEvent(store.AuditEvent{
				Actor:      "sync",
				Role:       "system",
				Action:     FleetActionAgentOnline,
				TargetType: "host",
				TargetID:   host.ID,
				Result:     "ok",
				Detail:     "host=" + host.Name + " version=" + info.Version + " capacity=" + strconv.Itoa(info.DeclaredCapacity),
			})
		}
	}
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

func hostIsSSHManaged(host store.Host) bool {
	if strings.EqualFold(strings.TrimSpace(host.ManagementMode), "ssh") {
		return true
	}
	return host.SSHConfigured && strings.TrimSpace(host.AgentBaseURL) == ""
}

func syncHostSSHEndpoint(host store.Host) connectors.SSHEndpoint {
	return connectors.SSHEndpoint{
		Host:       host.SSHHost,
		Port:       host.SSHPort,
		User:       host.SSHUser,
		AuthMode:   host.SSHAuthMode,
		Password:   host.SSHPassword,
		PrivateKey: host.SSHPrivateKey,
	}
}

func sshUnreachableDetail(baseURL string, local connectors.SSHLocalProbe) string {
	base := strings.TrimSpace(baseURL)
	msg := "Ollama/LLM joignable en local via SSH, mais injoignable depuis la gateway sur " + base
	if local.LocalOnly || strings.Contains(local.BindHint, "127.0.0.1") || strings.Contains(local.BindHint, "::1") {
		msg += " — écoute loopback seulement"
		if local.BindHint != "" {
			msg += " (" + local.BindHint + ")"
		}
		msg += ". Exposez le service : OLLAMA_HOST=0.0.0.0:11434 puis systemctl restart ollama"
	} else if local.BindHint != "" {
		msg += " (bind " + local.BindHint + "). Vérifiez firewall / routage vers la gateway"
	} else {
		msg += ". Vérifiez que le port est exposé hors de 127.0.0.1"
	}
	return msg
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
