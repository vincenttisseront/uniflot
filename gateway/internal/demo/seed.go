package demo

import (
	"context"
	"log"
	"os"

	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

type SeedConfig struct {
	OllamaAURL   string
	OllamaAToken string
	OllamaBURL   string
	OllamaBToken string
	Capacity     int
}

func DefaultSeedConfig() SeedConfig {
	return SeedConfig{
		OllamaAURL:   envOr("DEMO_OLLAMA_A_URL", "http://ollama-fake-a:11434"),
		OllamaAToken: envOr("DEMO_OLLAMA_A_TOKEN", "fake-token-a"),
		OllamaBURL:   envOr("DEMO_OLLAMA_B_URL", "http://ollama-fake-b:11434"),
		OllamaBToken: envOr("DEMO_OLLAMA_B_TOKEN", "fake-token-b"),
		Capacity:     8,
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

	_, err = st.UpsertService(ctx, store.Service{
		HostID:         &hostA.ID,
		Name:           "ollama",
		Kind:           "ollama",
		BaseURL:        cfg.OllamaAURL,
		AuthHeaderName: "Authorization",
		AuthHeaderType: "Bearer",
		UpstreamToken:  cfg.OllamaAToken,
		Capacity:       cfg.Capacity,
		DesiredState:   store.DesiredAdmitting,
	})
	if err != nil {
		return err
	}
	_, err = st.UpsertService(ctx, store.Service{
		HostID:         &hostB.ID,
		Name:           "ollama",
		Kind:           "ollama",
		BaseURL:        cfg.OllamaBURL,
		AuthHeaderName: "Authorization",
		AuthHeaderType: "Bearer",
		UpstreamToken:  cfg.OllamaBToken,
		Capacity:       cfg.Capacity,
		DesiredState:   store.DesiredAdmitting,
	})
	if err != nil {
		return err
	}
	log.Printf("demo seed: hosts ubuntu-a / ubuntu-b ready")
	return nil
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
