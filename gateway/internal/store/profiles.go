package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Fallback policies for service profiles.
const (
	FallbackCompatibleOnly = "compatible_only"
	FallbackNone           = "none"
)

// ProfileMember is one public model replica allowed in a capability profile.
type ProfileMember struct {
	PublicModel string `json:"public_model"`
	Weight      int    `json:"weight"`
}

// ServiceProfile is a logical capability name (e.g. auto, rapide) with guarantee flags.
//
// Seed note: profile "auto" is inserted with an empty member set. Empty members on
// "auto" mean "all non-stale catalogue models" until operators configure members —
// see ResolveProfileModels / ProfileResolve.AllModels.
type ServiceProfile struct {
	ID                string          `json:"id"`
	Name              string          `json:"name"`
	Description       string          `json:"description"`
	Enabled           bool            `json:"enabled"`
	RequireJSONSchema bool            `json:"require_json_schema"`
	LocalOnly         bool            `json:"local_only"`
	MaxContextTokens  int             `json:"max_context_tokens"`
	FallbackPolicy    string          `json:"fallback_policy"`
	CreatedAt         time.Time       `json:"created_at"`
	UpdatedAt         time.Time       `json:"updated_at"`
	Members           []ProfileMember `json:"members"`
}

// ProfileResolve is the expansion of a logical profile name to concrete public models.
type ProfileResolve struct {
	Profile ServiceProfile `json:"profile"`
	// Members are concrete public model names (weight-desc order).
	// Nil/empty with AllModels=false means an intentionally empty allow-list.
	Members []string `json:"members"`
	// AllModels is true when name is "auto" and members are empty: callers should
	// treat every non-stale catalogue public model as eligible.
	AllModels bool `json:"all_models"`
}

const profileSelectColumns = `
	id, name, description, enabled, require_json_schema, local_only,
	max_context_tokens, fallback_policy, created_at, updated_at`

type profileScanner interface {
	Scan(dest ...any) error
}

func scanServiceProfile(row profileScanner) (ServiceProfile, error) {
	var p ServiceProfile
	err := row.Scan(
		&p.ID, &p.Name, &p.Description, &p.Enabled, &p.RequireJSONSchema, &p.LocalOnly,
		&p.MaxContextTokens, &p.FallbackPolicy, &p.CreatedAt, &p.UpdatedAt,
	)
	if p.Members == nil {
		p.Members = []ProfileMember{}
	}
	return p, err
}

func normalizeFallbackPolicy(policy string) string {
	switch strings.TrimSpace(strings.ToLower(policy)) {
	case FallbackNone:
		return FallbackNone
	default:
		return FallbackCompatibleOnly
	}
}

func normalizeProfileName(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

// profileAllModels reports whether empty members should expand to the full catalogue.
// Only the seeded "auto" profile uses this convention.
func profileAllModels(name string, memberCount int) bool {
	return memberCount == 0 && normalizeProfileName(name) == "auto"
}

func (s *Store) loadProfileMembers(ctx context.Context, profileID string) ([]ProfileMember, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT public_model, weight
		FROM service_profile_members
		WHERE profile_id = $1
		ORDER BY weight DESC, public_model ASC`, profileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ProfileMember{}
	for rows.Next() {
		var m ProfileMember
		if err := rows.Scan(&m.PublicModel, &m.Weight); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) loadAllProfileMembers(ctx context.Context) (map[string][]ProfileMember, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT profile_id, public_model, weight
		FROM service_profile_members
		ORDER BY profile_id, weight DESC, public_model ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]ProfileMember{}
	for rows.Next() {
		var id string
		var m ProfileMember
		if err := rows.Scan(&id, &m.PublicModel, &m.Weight); err != nil {
			return nil, err
		}
		out[id] = append(out[id], m)
	}
	return out, rows.Err()
}

func memberPublicNames(members []ProfileMember) []string {
	if len(members) == 0 {
		return nil
	}
	out := make([]string, 0, len(members))
	for _, m := range members {
		if n := strings.TrimSpace(m.PublicModel); n != "" {
			out = append(out, n)
		}
	}
	return out
}

// ListProfiles returns every service profile with members attached.
func (s *Store) ListProfiles(ctx context.Context) ([]ServiceProfile, error) {
	membersByID, err := s.loadAllProfileMembers(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT `+profileSelectColumns+`
		FROM service_profiles
		ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ServiceProfile
	for rows.Next() {
		p, err := scanServiceProfile(rows)
		if err != nil {
			return nil, err
		}
		if m, ok := membersByID[p.ID]; ok {
			p.Members = m
		} else {
			p.Members = []ProfileMember{}
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ListEnabledProfiles returns enabled profiles only (catalogue / router surface).
func (s *Store) ListEnabledProfiles(ctx context.Context) ([]ServiceProfile, error) {
	all, err := s.ListProfiles(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ServiceProfile, 0, len(all))
	for _, p := range all {
		if p.Enabled {
			out = append(out, p)
		}
	}
	return out, nil
}

// GetProfileByName loads a profile by logical name (case-insensitive).
func (s *Store) GetProfileByName(ctx context.Context, name string) (ServiceProfile, error) {
	n := normalizeProfileName(name)
	if n == "" {
		return ServiceProfile{}, pgx.ErrNoRows
	}
	row := s.pool.QueryRow(ctx, `
		SELECT `+profileSelectColumns+`
		FROM service_profiles WHERE lower(name) = $1`, n)
	p, err := scanServiceProfile(row)
	if err != nil {
		return ServiceProfile{}, err
	}
	members, err := s.loadProfileMembers(ctx, p.ID)
	if err != nil {
		return ServiceProfile{}, err
	}
	p.Members = members
	return p, nil
}

// UpsertProfile inserts or updates a profile by name (or by id when provided).
func (s *Store) UpsertProfile(ctx context.Context, p ServiceProfile) (ServiceProfile, error) {
	p.Name = normalizeProfileName(p.Name)
	if p.Name == "" {
		return ServiceProfile{}, errors.New("profile name required")
	}
	if p.ID == "" {
		p.ID = uuid.NewString()
	}
	p.FallbackPolicy = normalizeFallbackPolicy(p.FallbackPolicy)
	if p.MaxContextTokens < 0 {
		p.MaxContextTokens = 0
	}
	if p.Description == "" {
		// keep empty string; DB default also ''
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO service_profiles (
			id, name, description, enabled, require_json_schema, local_only,
			max_context_tokens, fallback_policy
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (name) DO UPDATE SET
			description = EXCLUDED.description,
			enabled = EXCLUDED.enabled,
			require_json_schema = EXCLUDED.require_json_schema,
			local_only = EXCLUDED.local_only,
			max_context_tokens = EXCLUDED.max_context_tokens,
			fallback_policy = EXCLUDED.fallback_policy,
			updated_at = NOW()
		RETURNING `+profileSelectColumns+`
	`, p.ID, p.Name, p.Description, p.Enabled, p.RequireJSONSchema, p.LocalOnly,
		p.MaxContextTokens, p.FallbackPolicy,
	).Scan(
		&p.ID, &p.Name, &p.Description, &p.Enabled, &p.RequireJSONSchema, &p.LocalOnly,
		&p.MaxContextTokens, &p.FallbackPolicy, &p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		return ServiceProfile{}, err
	}
	members, err := s.loadProfileMembers(ctx, p.ID)
	if err != nil {
		return ServiceProfile{}, err
	}
	p.Members = members
	return p, nil
}

// DeleteProfile removes a profile and its members (CASCADE).
func (s *Store) DeleteProfile(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("profile id required")
	}
	tag, err := s.pool.Exec(ctx, `DELETE FROM service_profiles WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

// SetProfileMembers replaces the member set for a profile.
// publicModels are stored with default weight 100 in list order (earlier = higher weight).
func (s *Store) SetProfileMembers(ctx context.Context, profileID string, publicModels []string) error {
	profileID = strings.TrimSpace(profileID)
	if profileID == "" {
		return errors.New("profile id required")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var exists string
	if err := tx.QueryRow(ctx, `SELECT id FROM service_profiles WHERE id = $1`, profileID).Scan(&exists); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM service_profile_members WHERE profile_id = $1`, profileID); err != nil {
		return err
	}
	seen := map[string]struct{}{}
	for i, raw := range publicModels {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		// Higher weight for earlier entries so Resolve order prefers declared priority.
		weight := 1000 - i
		if weight < 1 {
			weight = 1
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO service_profile_members (profile_id, public_model, weight)
			VALUES ($1, $2, $3)
		`, profileID, name, weight); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE service_profiles SET updated_at = NOW() WHERE id = $1`, profileID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ResolveProfileModels expands a logical profile name to concrete public models.
//
// For the seeded "auto" profile with an empty member set, Members is nil and
// AllModels is true — callers should use every non-stale catalogue model.
func (s *Store) ResolveProfileModels(ctx context.Context, name string) (ProfileResolve, error) {
	p, err := s.GetProfileByName(ctx, name)
	if err != nil {
		return ProfileResolve{}, err
	}
	members := memberPublicNames(p.Members)
	all := profileAllModels(p.Name, len(members))
	return ProfileResolve{
		Profile:   p,
		Members:   members,
		AllModels: all,
	}, nil
}
