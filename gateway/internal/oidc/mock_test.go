package oidc_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/vincenttisseront/uniflot/gateway/internal/oidc"
)

func TestMockOIDCAuthorizeAndExchange(t *testing.T) {
	mux := http.NewServeMux()
	mock := oidc.NewMock("http://issuer", "cid", "csecret", []byte("sec"))
	mock.Mount(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mock.Issuer = srv.URL

	client := &oidc.Client{
		Cfg: oidc.Config{
			Enabled: true, Mock: true, Issuer: srv.URL,
			ClientID: "cid", ClientSecret: "csecret",
			RedirectURI: "http://app/callback",
		},
		Mock: mock,
		HTTP: srv.Client(),
	}
	authURL, err := client.AuthURL("st1", "operateur")
	if err != nil {
		t.Fatal(err)
	}
	// Follow redirect manually without auto-follow to capture code.
	req, _ := http.NewRequest(http.MethodGet, authURL, nil)
	res, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusFound {
		t.Fatalf("want 302 got %d", res.StatusCode)
	}
	loc := res.Header.Get("Location")
	u, err := url.Parse(loc)
	if err != nil {
		t.Fatal(err)
	}
	code := u.Query().Get("code")
	if code == "" {
		t.Fatalf("no code in %s", loc)
	}
	sub, email, role, err := client.Exchange(code)
	if err != nil {
		t.Fatal(err)
	}
	if sub == "" || email == "" {
		t.Fatalf("empty claims sub=%s email=%s", sub, email)
	}
	if string(role) != "operateur" {
		t.Fatalf("role=%s", role)
	}
	// discovery
	dres, err := srv.Client().Get(srv.URL + "/.well-known/openid-configuration")
	if err != nil {
		t.Fatal(err)
	}
	defer dres.Body.Close()
	body, _ := io.ReadAll(dres.Body)
	if !strings.Contains(string(body), "authorization_endpoint") {
		t.Fatalf("discovery body=%s", body)
	}
}
