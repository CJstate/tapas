//go:build !local

package wiring

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"github.com/nebari-dev/javo/internal/auth/local"
	"github.com/nebari-dev/javo/internal/auth/session"
	"github.com/nebari-dev/javo/internal/config"
	"github.com/nebari-dev/javo/internal/ext/authprovider"
	"github.com/nebari-dev/javo/internal/identity"
	"github.com/nebari-dev/javo/internal/reasons"
)

func TestOIDCProviderIsRegisteredOnlyWhenConfigured(t *testing.T) {
	var p config.Platform
	p.Auth.Local.Enabled = true
	if _, ok := AuthProviders(p, &local.DBUsers{}, nil).Get("oidc"); ok {
		t.Fatal("oidc provider registered without auth.oidc")
	}
	p.Auth.OIDC = &config.OIDC{Issuer: "http://idp.test/realms/javo", ClientID: "javo"}
	r := AuthProviders(p, &local.DBUsers{}, nil)
	got, ok := r.Get("oidc")
	if !ok {
		t.Fatal("oidc provider missing with auth.oidc")
	}
	if c, ok := got.(interface{ Close() }); ok {
		c.Close()
	}
}

// signInOP is the smallest OpenID provider a sign-in completes against:
// discovery, its key and a token endpoint that answers any code with an
// ID token carrying the nonce the authorization request sent.
type signInOP struct {
	srv *httptest.Server
	key *rsa.PrivateKey
	mu  sync.Mutex
	// nonces are the nonces of the authorization requests, by code.
	nonces map[string]string
}

func newSignInOP(t *testing.T) *signInOP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	o := &signInOP{key: key, nonces: map[string]string{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		iss := o.srv.URL
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": iss, "authorization_endpoint": iss + "/auth", "token_endpoint": iss + "/token",
			"jwks_uri": iss + "/certs", "id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("GET /certs", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{
			{Key: &key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"},
		}})
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		o.mu.Lock()
		nonce := o.nonces[r.PostForm.Get("code")]
		o.mu.Unlock()
		now := time.Now()
		sig, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: key, KeyID: "k1"}},
			(&jose.SignerOptions{}).WithType("JWT"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		raw, err := jwt.Signed(sig).Claims(map[string]any{
			"iss": o.srv.URL, "aud": "javo", "sub": "u-ada", "preferred_username": "ada", "nonce": nonce,
			"iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
		}).Serialize()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "at", "token_type": "Bearer", "expires_in": 300, "id_token": raw,
		})
	})
	o.srv = httptest.NewServer(mux)
	t.Cleanup(o.srv.Close)
	return o
}

// authorize plays the browser's trip to the authorization endpoint and
// returns the code the provider sends back.
func (o *signInOP) authorize(t *testing.T, loc string) string {
	t.Helper()
	u, err := url.Parse(loc)
	if err != nil {
		t.Fatal(err)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	code := rand.Text()
	o.nonces[code] = u.Query().Get("nonce")
	return code
}

// signInHost is the host a provider mounts on: it serves the provider's
// routes, completes every sign-in, and would keep an offline token for
// anyone, recording whom it was asked about.
type signInHost struct {
	mux    *http.ServeMux
	mu     sync.Mutex
	wanted int
}

func (h *signInHost) API() huma.API                          { return nil }
func (h *signInHost) Handle(pattern string, hd http.Handler) { h.mux.Handle(pattern, hd) }
func (h *signInHost) Now() time.Time                         { return time.Now() }
func (h *signInHost) LimitLogin(context.Context, string) (func(bool), error) {
	return func(bool) {}, nil
}
func (h *signInHost) Reject(_ int, c reasons.MessageCode) error { return errors.New(reasons.Msg(c)) }
func (h *signInHost) Complete(context.Context, identity.Claims, session.Session) (authprovider.Signed, error) {
	return authprovider.Signed{Cookie: http.Cookie{Name: "javo_session", Value: "tok", Path: "/"}}, nil
}
func (h *signInHost) WantsOfflineToken(context.Context, identity.Claims) (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.wanted++
	return true, nil
}
func (h *signInHost) KeepOfflineToken(context.Context, identity.Claims, string) error { return nil }

func (h *signInHost) get(path string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	w := httptest.NewRecorder()
	h.mux.ServeHTTP(w, req)
	return w
}

// Checkpoint C3, the start call stacks: the OIDC provider AuthProviders
// builds follows a sign-in with the second request (an authorization
// request for offline_access with prompt=none) only with
// agentTokens.enabled, and can revoke either way, so Purge reaches
// Keycloak with the switch off (Q41).
func TestOIDCProviderCollectsOfflineTokensOnlyWithTheSwitch(t *testing.T) {
	for _, tc := range []struct {
		name       string
		enabled    bool
		wantSecond bool
	}{
		{name: "switch on", enabled: true, wantSecond: true},
		{name: "switch off", enabled: false, wantSecond: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := newSignInOP(t)
			var p config.Platform
			p.URLs = config.URLs{Scheme: "http", UIHost: "javo.test"}
			p.Auth.OIDC = &config.OIDC{Issuer: o.srv.URL, ClientID: "javo", UsernameClaim: "preferred_username"}
			p.AgentTokens.Enabled = tc.enabled
			providers := AuthProviders(p, &local.DBUsers{}, nil)
			got, ok := providers.Get("oidc")
			if !ok {
				t.Fatal("oidc provider missing")
			}
			defer got.(interface{ Close() }).Close()
			h := &signInHost{mux: http.NewServeMux()}
			got.Mount(h)
			select {
			case <-got.(interface{ Ready() <-chan struct{} }).Ready():
			case <-time.After(5 * time.Second):
				t.Fatal("discovery never succeeded")
			}

			start := h.get("/auth/oidc/start?next=/apps")
			if start.Code != http.StatusFound {
				t.Fatalf("start: %d %s", start.Code, start.Body)
			}
			loc := start.Header().Get("Location")
			var flow *http.Cookie
			for _, c := range start.Result().Cookies() {
				if strings.HasPrefix(c.Name, "javo_oidc_") {
					flow = c
				}
			}
			if flow == nil {
				t.Fatal("start set no flow cookie")
			}
			u, err := url.Parse(loc)
			if err != nil {
				t.Fatal(err)
			}
			code := o.authorize(t, loc)
			cb := h.get("/auth/oidc/callback?code="+code+"&state="+url.QueryEscape(u.Query().Get("state")), flow)
			if cb.Code != http.StatusFound {
				t.Fatalf("callback: %d %s", cb.Code, cb.Body)
			}
			next, err := url.Parse(cb.Header().Get("Location"))
			if err != nil {
				t.Fatal(err)
			}
			q := next.Query()
			second := strings.HasPrefix(next.String(), o.srv.URL+"/auth") &&
				slices.Contains(strings.Fields(q.Get("scope")), "offline_access") && q.Get("prompt") == "none"
			if second != tc.wantSecond {
				t.Errorf("after the sign-in the browser goes to %q; the second request: %v, want %v", next, second, tc.wantSecond)
			}
			if asked := h.wanted > 0; asked != tc.wantSecond {
				t.Errorf("the host was asked for an offline token %d times, want asked: %v", h.wanted, tc.wantSecond)
			}
			if !tc.wantSecond && next.String() != "/apps" {
				t.Errorf("after the sign-in the browser goes to %q, want /apps", next)
			}
			if m := OfflineMinter(providers); m == nil || m != got.(authprovider.OfflineMinter) {
				t.Errorf("OfflineMinter = %#v, want the OIDC provider", m)
			}
		})
	}
}
