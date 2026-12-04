package oidc

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

// Config holds OIDC settings from environment (no secrets in Git).
type Config struct {
	Enabled      bool
	Mock         bool
	Issuer       string
	ClientID     string
	ClientSecret string
	RedirectURI  string
	Scopes       string
}

// Client performs authorization-code exchange against discovery or mock.
type Client struct {
	Cfg    Config
	HTTP   *http.Client
	Mock   *MockProvider // optional
	Secret []byte
	ResolveRole func(groups []string, claimed store.Role) store.Role
}

func (c *Client) AuthURL(state, demoRole string) (string, error) {
	if !c.Cfg.Enabled {
		return "", fmt.Errorf("oidc disabled")
	}
	authEP := strings.TrimRight(c.Cfg.Issuer, "/") + "/oidc/authorize"
	if !c.Cfg.Mock {
		disc, err := c.discover()
		if err != nil {
			return "", err
		}
		authEP = disc.AuthorizationEndpoint
	}
	u, err := url.Parse(authEP)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", c.Cfg.ClientID)
	q.Set("redirect_uri", c.Cfg.RedirectURI)
	q.Set("scope", c.scope())
	q.Set("state", state)
	if c.Cfg.Mock && demoRole != "" {
		q.Set("demo_role", demoRole)
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func (c *Client) Exchange(code string) (sub string, email string, role store.Role, err error) {
	if c.Cfg.Mock && c.Mock != nil {
		form := url.Values{}
		form.Set("grant_type", "authorization_code")
		form.Set("code", code)
		form.Set("redirect_uri", c.Cfg.RedirectURI)
		form.Set("client_id", c.Cfg.ClientID)
		form.Set("client_secret", c.Cfg.ClientSecret)
		req, e := http.NewRequest(http.MethodPost, strings.TrimRight(c.Cfg.Issuer, "/")+"/oidc/token", strings.NewReader(form.Encode()))
		if e != nil {
			return "", "", "", e
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, e := c.http().Do(req)
		if e != nil {
			return "", "", "", e
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode >= 300 {
			return "", "", "", fmt.Errorf("token endpoint: %s", string(body))
		}
		var tok struct {
			IDToken string `json:"id_token"`
		}
		if e := json.Unmarshal(body, &tok); e != nil {
			return "", "", "", e
		}
		claims, e := c.Mock.ParseIDToken(tok.IDToken)
		if e != nil {
			return "", "", "", e
		}
		role = c.resolveRole(claims.Groups, mapRole(claims.UniflotRole))
		return claims.Sub, claims.Email, role, nil
	}

	disc, err := c.discover()
	if err != nil {
		return "", "", "", err
	}
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", c.Cfg.RedirectURI)
	form.Set("client_id", c.Cfg.ClientID)
	form.Set("client_secret", c.Cfg.ClientSecret)
	req, err := http.NewRequest(http.MethodPost, disc.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", "", "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.http().Do(req)
	if err != nil {
		return "", "", "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return "", "", "", fmt.Errorf("token endpoint: %s", string(body))
	}
	var tok struct {
		AccessToken string `json:"access_token"`
		IDToken     string `json:"id_token"`
	}
	if err := json.Unmarshal(body, &tok); err != nil {
		return "", "", "", err
	}
	// Fetch userinfo for role claim when using an external IdP.
	uiReq, err := http.NewRequest(http.MethodGet, disc.UserinfoEndpoint, nil)
	if err != nil {
		return "", "", "", err
	}
	uiReq.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	uiResp, err := c.http().Do(uiReq)
	if err != nil {
		return "", "", "", err
	}
	defer uiResp.Body.Close()
	uiBody, _ := io.ReadAll(uiResp.Body)
	var ui struct {
		Sub         string `json:"sub"`
		Email       string `json:"email"`
		Name        string `json:"name"`
		UniflotRole string `json:"uniflot_role"`
		Groups      []string `json:"groups"`
	}
	_ = json.Unmarshal(uiBody, &ui)
	if ui.Sub == "" {
		ui.Sub = "oidc-user"
	}
	if ui.Email == "" {
		ui.Email = ui.Name
	}
	return ui.Sub, ui.Email, c.resolveRole(ui.Groups, mapRole(ui.UniflotRole)), nil
}

type discovery struct {
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	UserinfoEndpoint      string `json:"userinfo_endpoint"`
}

func (c *Client) discover() (discovery, error) {
	url := strings.TrimRight(c.Cfg.Issuer, "/") + "/.well-known/openid-configuration"
	resp, err := c.http().Get(url)
	if err != nil {
		return discovery{}, err
	}
	defer resp.Body.Close()
	var d discovery
	if err := json.NewDecoder(resp.Body).Decode(&d); err != nil {
		return discovery{}, err
	}
	return d, nil
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 15 * time.Second}
}

func (c *Client) scope() string {
	if c.Cfg.Scopes != "" {
		return c.Cfg.Scopes
	}
	return "openid profile email"
}

func mapRole(v string) store.Role {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "administrateur", "admin":
		return store.RoleAdmin
	case "operateur", "opérateur", "operator":
		return store.RoleOperator
	case "utilisateur_chat", "chat", "user":
		return store.RoleChat
	default:
		return store.RoleOperator
	}
}

func (c *Client) resolveRole(groups []string, claimed store.Role) store.Role {
	if c != nil && c.ResolveRole != nil {
		return c.ResolveRole(groups, claimed)
	}
	return claimed
}
