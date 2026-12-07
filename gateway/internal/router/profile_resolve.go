package router

import (
	"context"
	"strings"

	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

// ProfileGuarantees are absolute constraints advertised by a logical profile.
type ProfileGuarantees struct {
	RequireJSONSchema bool
	LocalOnly         bool
	MaxContextTokens  int
	FallbackPolicy    string
}

// ResolvedProfile is a logical service name (e.g. auto) expanded to concrete public models.
type ResolvedProfile struct {
	Name        string
	Description string
	Enabled     bool
	Guarantees  ProfileGuarantees
	// Members are concrete public model names. Empty + AllModels means every live catalogue model.
	Members   []string
	AllModels bool
}

// ProfileFromStore maps store.ProfileResolve into the router view.
func ProfileFromStore(r store.ProfileResolve) ResolvedProfile {
	p := r.Profile
	return ResolvedProfile{
		Name:        p.Name,
		Description: p.Description,
		Enabled:     p.Enabled,
		Guarantees: ProfileGuarantees{
			RequireJSONSchema: p.RequireJSONSchema,
			LocalOnly:         p.LocalOnly,
			MaxContextTokens:  p.MaxContextTokens,
			FallbackPolicy:    p.FallbackPolicy,
		},
		Members:   append([]string(nil), r.Members...),
		AllModels: r.AllModels,
	}
}

// ProfileResolver looks up capability profiles. *store.Store satisfies via ResolveProfileModels / ListEnabledProfiles.
type ProfileResolver interface {
	ResolveProfileModels(ctx context.Context, name string) (store.ProfileResolve, error)
	ListEnabledProfiles(ctx context.Context) ([]store.ServiceProfile, error)
}

// IsLogicalProfileName reports names that should be treated as profiles, not physical models.
// Convention: exact match against resolver; "auto" is always logical even before DB seed.
func IsLogicalProfileName(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" {
		return false
	}
	if n == "auto" {
		return true
	}
	// Other profiles are detected via ResolveProfileModels existence by callers.
	return false
}

// ExpandProfileToModels returns the catalogue public names a profile may use.
// If AllModels, returns allNames filtered only by rights (caller applies FilterByKeyRights first or after).
func ExpandProfileToModels(profile ResolvedProfile, allPublicNames []string) []string {
	if !profile.Enabled {
		return nil
	}
	if profile.AllModels || len(profile.Members) == 0 {
		out := make([]string, 0, len(allPublicNames))
		for _, n := range allPublicNames {
			if strings.TrimSpace(n) != "" {
				out = append(out, n)
			}
		}
		return out
	}
	allow := map[string]struct{}{}
	for _, m := range profile.Members {
		allow[strings.ToLower(strings.TrimSpace(m))] = struct{}{}
	}
	var out []string
	for _, n := range allPublicNames {
		if _, ok := allow[strings.ToLower(n)]; ok {
			out = append(out, n)
		}
	}
	return out
}

// PickProfileCandidate chooses the first public model name that has at least one known replica
// in preferOrder (typically ranked by selector). Returns "" if none.
func PickProfileCandidate(expanded []string, knownLive map[string]bool) string {
	for _, n := range expanded {
		if knownLive[n] || knownLive[strings.ToLower(n)] {
			return n
		}
	}
	// try case-insensitive scan of knownLive keys
	for _, n := range expanded {
		ln := strings.ToLower(n)
		for k, ok := range knownLive {
			if ok && strings.ToLower(k) == ln {
				return k
			}
		}
	}
	return ""
}
