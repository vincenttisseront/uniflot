package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

// CapabilityProfile is the admin JSON shape for a logical capacity profile.
type CapabilityProfile struct {
	ID                string    `json:"id,omitempty"`
	Name              string    `json:"name"`
	Description       string    `json:"description"`
	Enabled           bool      `json:"enabled"`
	RequireJSONSchema bool      `json:"require_json_schema"`
	LocalOnly         bool      `json:"local_only"`
	MaxContextTokens  int       `json:"max_context_tokens"`
	FallbackPolicy    string    `json:"fallback_policy,omitempty"`
	Members           []string  `json:"members"`
	CreatedAt         time.Time `json:"created_at,omitempty"`
	UpdatedAt         time.Time `json:"updated_at,omitempty"`
	AllModels         bool      `json:"all_models,omitempty"`
}

func profileToAPI(p store.ServiceProfile) CapabilityProfile {
	members := make([]string, 0, len(p.Members))
	for _, m := range p.Members {
		if strings.TrimSpace(m.PublicModel) != "" {
			members = append(members, m.PublicModel)
		}
	}
	return CapabilityProfile{
		ID:                p.ID,
		Name:              p.Name,
		Description:       p.Description,
		Enabled:           p.Enabled,
		RequireJSONSchema: p.RequireJSONSchema,
		LocalOnly:         p.LocalOnly,
		MaxContextTokens:  p.MaxContextTokens,
		FallbackPolicy:    p.FallbackPolicy,
		Members:           members,
		CreatedAt:         p.CreatedAt,
		UpdatedAt:         p.UpdatedAt,
		AllModels:         len(members) == 0 && strings.EqualFold(p.Name, "auto"),
	}
}

func (a *API) handleProfiles(w http.ResponseWriter, r *http.Request) {
	if a.Store == nil {
		http.Error(w, `{"error":"store indisponible"}`, http.StatusServiceUnavailable)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	list, err := a.Store.ListProfiles(r.Context())
	if err != nil {
		http.Error(w, `{"error":"lecture profils impossible"}`, http.StatusInternalServerError)
		return
	}
	out := make([]CapabilityProfile, 0, len(list))
	for _, p := range list {
		out = append(out, profileToAPI(p))
	}
	writeJSON(w, map[string]any{"profiles": out})
}

func (a *API) handleProfileRoutes(w http.ResponseWriter, r *http.Request) {
	if a.Store == nil {
		http.Error(w, `{"error":"store indisponible"}`, http.StatusServiceUnavailable)
		return
	}
	name := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/admin/profiles/"), "/")
	if name == "" || strings.Contains(name, "/") {
		http.NotFound(w, r)
		return
	}
	switch r.Method {
	case http.MethodGet:
		a.getProfile(w, r, name)
	case http.MethodPut, http.MethodPost:
		a.putProfile(w, r, name)
	case http.MethodDelete:
		a.deleteProfile(w, r, name)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (a *API) getProfile(w http.ResponseWriter, r *http.Request, name string) {
	p, err := a.Store.GetProfileByName(r.Context(), name)
	if errors.Is(err, pgx.ErrNoRows) {
		http.Error(w, `{"error":"profil introuvable"}`, http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, `{"error":"lecture profil impossible"}`, http.StatusInternalServerError)
		return
	}
	writeJSON(w, profileToAPI(p))
}

func (a *API) putProfile(w http.ResponseWriter, r *http.Request, name string) {
	var body CapabilityProfile
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
		return
	}
	body.Name = name
	if strings.TrimSpace(body.Name) == "" {
		http.Error(w, `{"error":"name requis"}`, http.StatusBadRequest)
		return
	}
	saved, err := a.Store.UpsertProfile(r.Context(), store.ServiceProfile{
		Name:              body.Name,
		Description:       body.Description,
		Enabled:           body.Enabled,
		RequireJSONSchema: body.RequireJSONSchema,
		LocalOnly:         body.LocalOnly,
		MaxContextTokens:  body.MaxContextTokens,
		FallbackPolicy:    body.FallbackPolicy,
	})
	if err != nil {
		http.Error(w, `{"error":"enregistrement profil impossible"}`, http.StatusInternalServerError)
		return
	}
	if body.Members != nil {
		if err := a.Store.SetProfileMembers(r.Context(), saved.ID, body.Members); err != nil {
			http.Error(w, `{"error":"membres profil impossibles"}`, http.StatusInternalServerError)
			return
		}
		saved, err = a.Store.GetProfileByName(r.Context(), saved.Name)
		if err != nil {
			http.Error(w, `{"error":"relecture profil impossible"}`, http.StatusInternalServerError)
			return
		}
	}
	writeJSON(w, profileToAPI(saved))
}

func (a *API) deleteProfile(w http.ResponseWriter, r *http.Request, name string) {
	if strings.EqualFold(strings.TrimSpace(name), "auto") {
		http.Error(w, `{"error":"profil auto non supprimable"}`, http.StatusBadRequest)
		return
	}
	p, err := a.Store.GetProfileByName(r.Context(), name)
	if errors.Is(err, pgx.ErrNoRows) {
		http.Error(w, `{"error":"profil introuvable"}`, http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, `{"error":"lecture profil impossible"}`, http.StatusInternalServerError)
		return
	}
	if err := a.Store.DeleteProfile(r.Context(), p.ID); err != nil {
		http.Error(w, `{"error":"suppression impossible"}`, http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "deleted": p.Name})
}

// Ensure seed profile exists (used by tests / optional boot). Not required: migration seeds auto.
func ensureAutoProfile(ctx context.Context, st *store.Store) error {
	if st == nil {
		return nil
	}
	_, err := st.GetProfileByName(ctx, "auto")
	if err == nil || !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	_, err = st.UpsertProfile(ctx, store.ServiceProfile{
		Name:           "auto",
		Description:    "Profil par défaut — choisir une réplique compatible dans la flotte",
		Enabled:        true,
		FallbackPolicy: store.FallbackCompatibleOnly,
	})
	return err
}
