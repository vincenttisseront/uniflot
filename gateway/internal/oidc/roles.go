package oidc

import (
	"strings"

	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func ResolveRoleFromMappings(groups []string, claimed store.Role, mappings []store.OIDCRoleMapping) store.Role {
	best := claimed
	bestRank := roleRank(claimed)
	groupSet := map[string]struct{}{}
	for _, g := range groups {
		g = strings.ToLower(strings.TrimSpace(g))
		if g != "" {
			groupSet[g] = struct{}{}
		}
	}
	for _, m := range mappings {
		name := strings.ToLower(strings.TrimSpace(m.GroupName))
		if _, ok := groupSet[name]; !ok {
			continue
		}
		if rank := roleRank(m.Role); rank > bestRank {
			best = m.Role
			bestRank = rank
		}
	}
	if best == "" {
		return store.RoleChat
	}
	return best
}

func roleRank(role store.Role) int {
	switch role {
	case store.RoleAdmin:
		return 3
	case store.RoleOperator:
		return 2
	case store.RoleChat:
		return 1
	default:
		return 0
	}
}
