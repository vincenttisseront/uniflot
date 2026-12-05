package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	TTLTokenIssuer  = "uniflot"
	TTLTokenPurpose = "ci"
	DefaultTTL      = 15 * time.Minute
	MinTTL          = 60 * time.Second
	MaxTTL          = 24 * time.Hour
)

var (
	ErrTTLInvalid   = errors.New("jeton TTL invalide")
	ErrTTLExpired   = errors.New("jeton TTL expiré")
	ErrTTLBadClaims = errors.New("revendications TTL invalides")
)

// TTLClaims is a short-lived HS256 JWT for ephemeral CI clients (lot 20 #19).
type TTLClaims struct {
	Iss     string `json:"iss"`
	Sub     string `json:"sub"` // parent client key id
	KeyID   string `json:"key_id"`
	Label   string `json:"label,omitempty"`
	Scope   string `json:"scope,omitempty"`
	JTI     string `json:"jti"`
	Iat     int64  `json:"iat"`
	Exp     int64  `json:"exp"`
	Purpose string `json:"purpose"`
}

// MintTTLOptions configures a short-lived token.
type MintTTLOptions struct {
	TTL   time.Duration
	Now   time.Time
	Label string // optional override label in claims
}

// NormalizeTTL clamps requested TTL into [MinTTL, MaxTTL]; zero → DefaultTTL.
func NormalizeTTL(d time.Duration) time.Duration {
	if d <= 0 {
		return DefaultTTL
	}
	if d < MinTTL {
		return MinTTL
	}
	if d > MaxTTL {
		return MaxTTL
	}
	return d
}

// LooksLikeJWT reports whether token has three base64url segments (JWT shape).
func LooksLikeJWT(token string) bool {
	parts := strings.Split(token, ".")
	return len(parts) == 3 && parts[0] != "" && parts[1] != "" && parts[2] != ""
}

// MintTTLToken signs a short-lived JWT that inherits the parent key identity.
func (a *Auth) MintTTLToken(parent ClientKeyInfo, opt MintTTLOptions) (token string, claims TTLClaims, err error) {
	if parent.ID == "" {
		return "", TTLClaims{}, fmt.Errorf("clé parente requise")
	}
	now := opt.Now
	if now.IsZero() {
		now = a.now()
	} else {
		now = now.UTC()
	}
	ttl := NormalizeTTL(opt.TTL)
	jti, err := randomJTI()
	if err != nil {
		return "", TTLClaims{}, err
	}
	label := parent.Label
	if opt.Label != "" {
		label = opt.Label
	}
	claims = TTLClaims{
		Iss:     TTLTokenIssuer,
		Sub:     parent.ID,
		KeyID:   parent.ID,
		Label:   label,
		Scope:   string(parent.Scope),
		JTI:     jti,
		Iat:     now.Unix(),
		Exp:     now.Add(ttl).Unix(),
		Purpose: TTLTokenPurpose,
	}
	token, err = a.signTTL(claims)
	if err != nil {
		return "", TTLClaims{}, err
	}
	return token, claims, nil
}

// ParseTTLToken verifies signature, issuer, purpose and expiry.
func (a *Auth) ParseTTLToken(token string) (TTLClaims, error) {
	if a == nil || len(a.Secret) == 0 {
		return TTLClaims{}, ErrTTLInvalid
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return TTLClaims{}, ErrTTLInvalid
	}
	mac := hmac.New(sha256.New, a.Secret)
	mac.Write([]byte(parts[0] + "." + parts[1]))
	expected := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(expected), []byte(parts[2])) {
		return TTLClaims{}, ErrTTLInvalid
	}
	hdrRaw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return TTLClaims{}, ErrTTLInvalid
	}
	var hdr map[string]string
	if err := json.Unmarshal(hdrRaw, &hdr); err != nil {
		return TTLClaims{}, ErrTTLInvalid
	}
	if !strings.EqualFold(hdr["alg"], "HS256") {
		return TTLClaims{}, ErrTTLInvalid
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return TTLClaims{}, ErrTTLInvalid
	}
	var claims TTLClaims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return TTLClaims{}, ErrTTLBadClaims
	}
	if claims.Iss != TTLTokenIssuer || claims.Purpose != TTLTokenPurpose {
		return TTLClaims{}, ErrTTLBadClaims
	}
	if claims.KeyID == "" {
		claims.KeyID = claims.Sub
	}
	if claims.KeyID == "" || claims.JTI == "" {
		return TTLClaims{}, ErrTTLBadClaims
	}
	if a.now().Unix() > claims.Exp {
		return TTLClaims{}, ErrTTLExpired
	}
	return claims, nil
}

// ResolveClientCredential accepts a long-lived API key or a short-lived CI JWT.
func (a *Auth) ResolveClientCredential(token string) (ClientKeyInfo, bool) {
	if token == "" {
		return ClientKeyInfo{}, false
	}
	if info, ok := a.LookupKey(token); ok {
		return info, true
	}
	if !LooksLikeJWT(token) {
		return ClientKeyInfo{}, false
	}
	claims, err := a.ParseTTLToken(token)
	if err != nil {
		return ClientKeyInfo{}, false
	}
	info, ok := a.LookupKeyByID(claims.KeyID)
	if !ok {
		return ClientKeyInfo{}, false
	}
	return info, true
}

// LookupKeyByID finds a cached client key by its id (used by TTL JWT resolution).
func (a *Auth) LookupKeyByID(id string) (ClientKeyInfo, bool) {
	if id == "" {
		return ClientKeyInfo{}, false
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, info := range a.keys {
		if info.ID == id {
			return info, true
		}
	}
	return ClientKeyInfo{}, false
}

func (a *Auth) signTTL(claims TTLClaims) (string, error) {
	if a == nil || len(a.Secret) == 0 {
		return "", errors.New("session secret manquant")
	}
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	p := base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, a.Secret)
	mac.Write([]byte(header + "." + p))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return header + "." + p + "." + sig, nil
}

func randomJTI() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}
