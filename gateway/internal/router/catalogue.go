package router

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

// PublicModel is one federated catalogue entry (possibly many replicas).
type PublicModel struct {
	PublicName string               `json:"public_name"`
	Upstream   string               `json:"upstream_name"`
	Digest     string               `json:"digest,omitempty"`
	Engine     string               `json:"engine"`
	Identity   string               `json:"identity_key"`
	Replicas   []PublicModelReplica `json:"replicas"`
	LastSeenAt time.Time            `json:"last_seen_at"`
}

type PublicModelReplica struct {
	ServiceID    string    `json:"service_id"`
	UpstreamName string    `json:"upstream_name"`
	Digest       string    `json:"digest,omitempty"`
	LastSeenAt   time.Time `json:"last_seen_at"`
	Stale        bool      `json:"stale"`
}

type FederateOptions struct {
	Now time.Time
}

// AssignPublicIdentities maps raw upstream replicas to stable public names.
// Same native name + same digest → one identity. Divergent digests keep distinct public names.
// Never silently merges different engines.
func AssignPublicIdentities(raw []store.ModelReplica) []store.ModelReplica {
	type slot struct {
		native string
		digest string
		engine string
		public string
	}
	// First-seen digest per native+engine owns a candidate public name.
	owners := map[string]slot{} // key = engine|native
	claimed := map[string]string{} // publicName -> engine that owns it
	out := make([]store.ModelReplica, 0, len(raw))

	// Deterministic order: engine, native name, digest, service.
	sorted := append([]store.ModelReplica{}, raw...)
	sort.SliceStable(sorted, func(i, j int) bool {
		ei, ej := sorted[i].Engine, sorted[j].Engine
		if ei == "" {
			ei = "ollama"
		}
		if ej == "" {
			ej = "ollama"
		}
		if ei != ej {
			return ei < ej
		}
		if sorted[i].UpstreamName != sorted[j].UpstreamName {
			return sorted[i].UpstreamName < sorted[j].UpstreamName
		}
		if sorted[i].Digest != sorted[j].Digest {
			return sorted[i].Digest < sorted[j].Digest
		}
		return sorted[i].ServiceID < sorted[j].ServiceID
	})

	for _, m := range sorted {
		engine := m.Engine
		if engine == "" {
			engine = "ollama"
		}
		native := m.UpstreamName
		if native == "" {
			native = m.PublicName
		}
		ownerKey := engine + "|" + strings.ToLower(native)
		dig := strings.TrimSpace(m.Digest)
		public := native
		if existing, ok := owners[ownerKey]; ok {
			if dig != "" && existing.digest != "" && !sameDigest(existing.digest, dig) {
				public = divergentPublicName(native, dig)
			} else if dig == "" && existing.digest != "" {
				sid := m.ServiceID
				if len(sid) > 8 {
					sid = sid[:8]
				}
				public = divergentPublicName(native, "unknown-"+sid)
			} else if dig != "" && existing.digest == "" {
				public = native
				owners[ownerKey] = slot{native: native, digest: dig, engine: engine, public: public}
			} else {
				public = existing.public
			}
		} else {
			owners[ownerKey] = slot{native: native, digest: dig, engine: engine, public: public}
		}
		// Never silently merge different engines under one public name.
		if eng, ok := claimed[public]; ok && eng != engine {
			public = enginePrefixedName(engine, native)
		}
		claimed[public] = engine
		m.UpstreamName = native
		m.PublicName = public
		m.Engine = engine
		m.IdentityKey = engine + "|" + public + "|" + dig
		out = append(out, m)
	}
	return out
}

func enginePrefixedName(engine, native string) string {
	base, tag := splitModelTag(native)
	if tag == "" {
		return engine + "-" + base
	}
	return fmt.Sprintf("%s-%s:%s", engine, base, tag)
}

func sameDigest(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

func divergentPublicName(native, digest string) string {
	short := digestShort(digest)
	base, tag := splitModelTag(native)
	if tag == "" {
		return fmt.Sprintf("%s-%s", base, short)
	}
	// Ollama-valid: name:tag form — encode divergence in the tag.
	return fmt.Sprintf("%s:%s-%s", base, tag, short)
}

func digestShort(d string) string {
	d = strings.TrimPrefix(strings.ToLower(d), "sha256:")
	d = strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			return r
		}
		return -1
	}, d)
	if len(d) > 8 {
		d = d[:8]
	}
	if d == "" {
		d = "unknown"
	}
	return d
}

func splitModelTag(name string) (base, tag string) {
	if i := strings.LastIndexByte(name, ':'); i >= 0 {
		return name[:i], name[i+1:]
	}
	return name, ""
}

// Federate builds the gateway catalogue from replica rows (already assigned public names).
func Federate(replicas []store.ModelReplica, opts FederateOptions) []PublicModel {
	now := opts.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	byPublic := map[string]*PublicModel{}
	order := []string{}
	for _, m := range replicas {
		stale := false
		if m.StaleAfter != nil && now.After(*m.StaleAfter) {
			stale = true
		}
		pm, ok := byPublic[m.PublicName]
		if !ok {
			pm = &PublicModel{
				PublicName: m.PublicName,
				Upstream:   m.UpstreamName,
				Digest:     m.Digest,
				Engine:     m.Engine,
				Identity:   m.IdentityKey,
				LastSeenAt: m.LastSeenAt,
			}
			byPublic[m.PublicName] = pm
			order = append(order, m.PublicName)
		}
		if m.LastSeenAt.After(pm.LastSeenAt) {
			pm.LastSeenAt = m.LastSeenAt
		}
		if pm.Digest == "" && m.Digest != "" {
			pm.Digest = m.Digest
		}
		pm.Replicas = append(pm.Replicas, PublicModelReplica{
			ServiceID:    m.ServiceID,
			UpstreamName: m.UpstreamName,
			Digest:       m.Digest,
			LastSeenAt:   m.LastSeenAt,
			Stale:        stale,
		})
	}
	out := make([]PublicModel, 0, len(order))
	for _, name := range order {
		out = append(out, *byPublic[name])
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PublicName < out[j].PublicName })
	return out
}

// FilterByKeyRights keeps models allowed for a client key scope.
func FilterByKeyRights(models []PublicModel, scope store.KeyScope, allowed []string) []PublicModel {
	if scope == "" || scope == store.ScopeFleet {
		return models
	}
	allow := map[string]struct{}{}
	for _, a := range allowed {
		allow[strings.ToLower(strings.TrimSpace(a))] = struct{}{}
		base := strings.Split(a, ":")[0]
		allow[strings.ToLower(base)] = struct{}{}
	}
	var out []PublicModel
	for _, m := range models {
		if ModelAllowed(m.PublicName, store.ScopeModels, allowed) {
			out = append(out, m)
		} else if _, ok := allow[strings.ToLower(m.PublicName)]; ok {
			out = append(out, m)
		}
	}
	return out
}

func ModelAllowed(publicName string, scope store.KeyScope, allowed []string) bool {
	if scope == "" || scope == store.ScopeFleet {
		return true
	}
	for _, a := range allowed {
		if ModelMatches(a, publicName) || ModelMatches(publicName, a) {
			return true
		}
	}
	return false
}
