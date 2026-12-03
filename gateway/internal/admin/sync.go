package admin

import (
	"context"
	"log"
	"net/http"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/router"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

type SyncLoop struct {
	Store  *store.Store
	Fleet  *router.Fleet
	Client *http.Client
}

func (s *SyncLoop) RunOnce(ctx context.Context) error {
	services, err := s.Store.ListServices(ctx)
	if err != nil {
		return err
	}
	client := s.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	for _, svc := range services {
		s.Fleet.EnsureService(svc.ID, svc.DesiredState)
		probeCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		health, detail, models, err := router.ProbeUpstream(probeCtx, client, svc)
		cancel()
		now := time.Now().UTC()
		if err != nil && health == store.HealthHealthy {
			health = store.HealthUnhealthy
			detail = err.Error()
		}
		if err := s.Store.UpdateServiceHealth(ctx, svc.ID, health, detail, now); err != nil {
			log.Printf("health update %s: %v", svc.ID, err)
		}
		if health == store.HealthHealthy {
			if err := s.Store.ReplaceModels(ctx, svc.ID, models); err != nil {
				log.Printf("model sync %s: %v", svc.ID, err)
			}
		}
		// Keep admission aligned with desired state after probe.
		if svc.DesiredState == store.DesiredMaintenance {
			s.Fleet.Drain(svc.ID)
		}
	}
	return nil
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
