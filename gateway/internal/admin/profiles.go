package admin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

// ProfilesStore is the persistence surface for capability profiles.
// *store.Store satisfies this (ListProfiles, GetProfileByName, UpsertProfile,
// DeleteProfile, SetProfileMembers, ResolveProfileModels).
type ProfilesStore interface {
	ListProfiles(ctx context.Context) ([]store.ServiceProfile, error)
	GetProfileByName(ctx context.Context, name string) (store.ServiceProfile, error)
	UpsertProfile(ctx context.Context, p store.ServiceProfile) (store.ServiceProfile, error)
	DeleteProfile(ctx context.Context, id string) error
	SetProfileMembers(ctx context.Context, profileID string, publicModels []string) error
	ResolveProfileModels(ctx context.Context, name string) (store.ProfileResolve, error)
}

func (a *API) profilesStore() ProfilesStore {
	if a.Store == nil {
		return nil
	}
	return a.Store
}

func (a *API) handleProfiles(w http.ResponseWriter, r *http.Request) {
	ps := a.profilesStore()
	if ps == nil {
		http.Error(w, `{"error":"profils indisponibles"}`, http.StatusServiceUnavailable)
		return
	}
	switch r.Method {
	case http.MethodGet:
		list, err := ps.ListProfiles(r.Context())
		if err != nil {
			http.Error(w, `{"error":"profils indisponibles"}`, http.StatusInternalServerError)
			return
		}
		if list == nil {
			list = []store.ServiceProfile{}
		}
		views := make([]map[string]any, 0, len(list))
		for _, p := range list {
			views = append(views, profileView(p, nil))
		}
		writeJSON(w, map[string]any{
			"environment":  a.EnvLabel,
			"refreshed_at": time.Now().UTC(),
			"profiles":     views,
		})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (a *API) handleProfileRoutes(w http.ResponseWriter, r *http.Request) {
	ps := a.profilesStore()
	if ps == nil {
		http.Error(w, `{"error":"profils indisponibles"}`, http.StatusServiceUnavailable)
		return
	}
	name := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/admin/profiles/"), "/")
	if name == "" || strings.Contains(name, "/") {
		http.NotFound(w, r)
		return
	}
	name = strings.ToLower(strings.TrimSpace(name))

	switch r.Method {
	case http.MethodGet:
		p, err := ps.GetProfileByName(r.Context(), name)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				http.Error(w, `{"error":"profil introuvable"}`, http.StatusNotFound)
				return
			}
			http.Error(w, `{"error":"profils indisponibles"}`, http.StatusInternalServerError)
			return
		}
		var resolve *store.ProfileResolve
		if resolved, err := ps.ResolveProfileModels(r.Context(), name); err == nil {
			resolve = &resolved
		}
		writeJSON(w, profileView(p, resolve))
	case http.MethodPut, http.MethodPost:
		a.upsertProfile(w, r, ps, name)
	case http.MethodDelete:
		if name == "auto" {
			http.Error(w, `{"error":"le profil « auto » est réservé et ne peut pas être supprimé"}`, http.StatusForbidden)
			return
		}
		p, err := ps.GetProfileByName(r.Context(), name)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				http.Error(w, `{"error":"profil introuvable"}`, http.StatusNotFound)
				return
			}
			http.Error(w, `{"error":"échec suppression"}`, http.StatusInternalServerError)
			return
		}
		if err := ps.DeleteProfile(r.Context(), p.ID); err != nil {
			http.Error(w, `{"error":"échec suppression"}`, http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]any{"ok": true, "name": name})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (a *API) upsertProfile(w http.ResponseWriter, r *http.Request, ps ProfilesStore, name string) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
		return
	}
	var req struct {
		Description       *string  `json:"description"`
		Enabled           *bool    `json:"enabled"`
		RequireJSONSchema *bool    `json:"require_json_schema"`
		LocalOnly         *bool    `json:"local_only"`
		MaxContextTokens  *int     `json:"max_context_tokens"`
		Members           []string `json:"members"`
	}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
			return
		}
	}

	cur := store.ServiceProfile{
		Name:           name,
		Enabled:        true,
		FallbackPolicy: store.FallbackCompatibleOnly,
	}
	if existing, err := ps.GetProfileByName(r.Context(), name); err == nil {
		cur = existing
		cur.Name = name
	} else if name == "auto" && cur.Description == "" {
		cur.Description = "Routage automatique sur toute la flotte"
		cur.ID = "auto"
	}

	if req.Description != nil {
		cur.Description = strings.TrimSpace(*req.Description)
	}
	if req.Enabled != nil {
		cur.Enabled = *req.Enabled
	}
	if req.RequireJSONSchema != nil {
		cur.RequireJSONSchema = *req.RequireJSONSchema
	}
	if req.LocalOnly != nil {
		cur.LocalOnly = *req.LocalOnly
	}
	if req.MaxContextTokens != nil && *req.MaxContextTokens >= 0 {
		cur.MaxContextTokens = *req.MaxContextTokens
	}

	membersProvided := false
	if len(body) > 0 {
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(body, &raw); err == nil {
			if _, ok := raw["members"]; ok {
				membersProvided = true
			}
		}
	}
	members := normalizeMembers(req.Members)

	saved, err := ps.UpsertProfile(r.Context(), cur)
	if err != nil {
		http.Error(w, `{"error":"échec enregistrement"}`, http.StatusInternalServerError)
		return
	}
	if membersProvided {
		if err := ps.SetProfileMembers(r.Context(), saved.ID, members); err != nil {
			http.Error(w, `{"error":"échec mise à jour des membres"}`, http.StatusInternalServerError)
			return
		}
		// Reload so response includes members.
		if fresh, err := ps.GetProfileByName(r.Context(), name); err == nil {
			saved = fresh
		}
	}
	writeJSON(w, profileView(saved, nil))
}

func normalizeMembers(in []string) []string {
	if in == nil {
		return []string{}
	}
	out := make([]string, 0, len(in))
	seen := map[string]struct{}{}
	for _, m := range in {
		m = strings.TrimSpace(m)
		if m == "" {
			continue
		}
		key := strings.ToLower(m)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, m)
	}
	return out
}

func profileMemberNames(members []store.ProfileMember) []string {
	if len(members) == 0 {
		return []string{}
	}
	out := make([]string, 0, len(members))
	for _, m := range members {
		if n := strings.TrimSpace(m.PublicModel); n != "" {
			out = append(out, n)
		}
	}
	return out
}

func profileView(p store.ServiceProfile, resolve *store.ProfileResolve) map[string]any {
	members := profileMemberNames(p.Members)
	allModels := false
	if resolve != nil {
		allModels = resolve.AllModels
		if len(resolve.Members) > 0 {
			members = resolve.Members
		}
	} else if len(members) == 0 && strings.EqualFold(p.Name, "auto") {
		allModels = true
	}
	return map[string]any{
		"id":                  p.ID,
		"name":                p.Name,
		"description":         p.Description,
		"enabled":             p.Enabled,
		"require_json_schema": p.RequireJSONSchema,
		"local_only":          p.LocalOnly,
		"max_context_tokens":  p.MaxContextTokens,
		"fallback_policy":     p.FallbackPolicy,
		"members":             members,
		"all_models":          allModels,
		"guarantees": map[string]any{
			"require_json_schema": p.RequireJSONSchema,
			"local_only":          p.LocalOnly,
			"max_context_tokens":  p.MaxContextTokens,
		},
		"created_at": p.CreatedAt,
		"updated_at": p.UpdatedAt,
	}
}
