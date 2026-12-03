package connectors

import (
	"context"
	"strings"
)

// StoreAgentSource is implemented by *store.Store (avoid import cycle via narrow interface).
type StoreAgentSource interface {
	GetHostAgentEndpoint(ctx context.Context, serviceID string) (baseURL, token, agentService string, tlsSkip bool, err error)
}

type StoreResolver struct {
	Store StoreAgentSource
}

func (r StoreResolver) ResolveAgent(ctx context.Context, serviceID string) (HostAgentEndpoint, error) {
	base, token, name, skip, err := r.Store.GetHostAgentEndpoint(ctx, serviceID)
	if err != nil {
		return HostAgentEndpoint{}, err
	}
	if strings.TrimSpace(base) == "" || strings.TrimSpace(token) == "" {
		return HostAgentEndpoint{}, ErrNotConfigured
	}
	return HostAgentEndpoint{
		BaseURL:       base,
		Token:         token,
		TLSSkipVerify: skip,
		AgentService:  name,
	}, nil
}
