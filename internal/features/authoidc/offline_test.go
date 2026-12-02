package authoidc_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nebari-dev/javo/internal/ext/authprovider"
)

// mintFixture is a ready provider for a confidential client and a live
// offline token at the fake provider.
func mintFixture(t *testing.T, timeout time.Duration) (*fixture, string) {
	t.Helper()
	return mintFixtureWith(t, timeout, nil)
}

// mintFixtureWith is mintFixture with before applied to the fake provider
// once it holds the client secret and before discovery.
func mintFixtureWith(t *testing.T, timeout time.Duration, before func(*op)) (*fixture, string) {
	t.Helper()
	o := newOP(t)
	secret := "secret-" + rand.Text()
	file := filepath.Join(t.TempDir(), "client-secret")
	if err := os.WriteFile(file, []byte(secret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	o.set(func() { o.clientSecret, o.issued = secret, append(o.issued, secret) })
	if before != nil {
		o.set(func() { before(o) })
	}
	c := oidcConfig(o)
	c.ClientSecretFile = file
	f := newFixtureFor(t, o, c, &http.Client{Timeout: timeout})
	f.waitReady()
	return f, o.offline()
}

// captureLogs sends the default logger to a buffer for the test.
func captureLogs(t *testing.T) *lockedBuffer {
	t.Helper()
	var buf lockedBuffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &buf
}

// noSecretIn fails the test when any value the provider handed out (tokens,
// the client secret, error bodies) is in text.
func noSecretIn(t *testing.T, o *op, what, text string) {
	t.Helper()
	o.mu.Lock()
	issued := slices.Clone(o.issued)
	o.mu.Unlock()
	if len(issued) == 0 {
		t.Fatal("test provider issued nothing")
	}
	for _, secret := range issued {
		if strings.Contains(text, secret) {
			t.Fatalf("a token, secret or response body is in the %s: %.12s...", what, secret)
		}
	}
}

func TestMintRefreshesThenExchangesWithTheFormValues(t *testing.T) {
	for _, tc := range []struct {
		name, audience, scope string
	}{
		{"the service's audience scope", "frames", "openid email frames-audience"},
		{"the default scope", "frames", "openid email"},
		{"another audience", "other-service", "openid email other-audience"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, offline := mintFixture(t, 2*time.Second)
			m, err := f.p.Mint(context.Background(), offline, tc.audience, tc.scope)
			if err != nil {
				t.Fatal(err)
			}
			o := f.op
			o.mu.Lock()
			defer o.mu.Unlock()
			if o.refreshes != 1 || len(o.exchanges) != 1 {
				t.Fatalf("%d refreshes and %d exchanges, want 1 and 1", o.refreshes, len(o.exchanges))
			}
			x := o.exchanges[0]
			want := map[string]string{
				"grant_type":         "urn:ietf:params:oauth:grant-type:token-exchange",
				"subject_token":      o.lastAccess,
				"subject_token_type": "urn:ietf:params:oauth:token-type:access_token",
				"audience":           tc.audience,
				"scope":              tc.scope,
			}
			for k, v := range want {
				if got := x[k]; len(got) != 1 || got[0] != v {
					t.Errorf("exchange form %s = %q, want %q", k, got, v)
				}
			}
			if _, ok := x["client_secret"]; ok {
				t.Error("the client secret is in the exchange form; it goes in the Authorization header")
			}
			if m.Token == "" || !slices.Contains(o.issued, m.Token) {
				t.Fatalf("minted token %.12q is not the one the exchange issued", m.Token)
			}
			if !slices.Equal(m.Audience, []string{tc.audience}) {
				t.Errorf("audience %q, want [%q]", m.Audience, tc.audience)
			}
			// The fake issues tokens with exp an hour after iat.
			if d := time.Until(m.Expires); d < 59*time.Minute || d > time.Hour {
				t.Errorf("expires in %v, want the issued exp, an hour from now", d)
			}
			if m.Offline == "" || m.Offline == offline || m.Offline != o.refresh {
				t.Errorf("offline token to keep is not the rotated one")
			}
		})
	}
}

// A provider that does not rotate leaves the token Mint was given as the one
// to keep.
func TestMintKeepsTheGivenOfflineTokenWhenNotRotated(t *testing.T) {
	f, offline := mintFixture(t, 2*time.Second)
	f.op.set(func() { f.op.refreshNoRotate = true })
	m, err := f.p.Mint(context.Background(), offline, "frames", "openid email")
	if err != nil {
		t.Fatal(err)
	}
	if m.Offline != offline {
		t.Fatal("the offline token to keep is not the one given")
	}
}

// Mint does not judge aud (the broker does): it returns it as issued.
func TestMintReturnsTheAudienceAsIssued(t *testing.T) {
	for _, tc := range []struct {
		name string
		aud  any
		want []string
	}{
		{"a string", "frames", []string{"frames"}},
		{"a one-element array", []string{"frames"}, []string{"frames"}},
		{"an array with another audience", []string{"frames", "account"}, []string{"frames", "account"}},
		{"another audience altogether", "other", []string{"other"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, offline := mintFixture(t, 2*time.Second)
			f.op.set(func() { f.op.exchangeAud = tc.aud })
			m, err := f.p.Mint(context.Background(), offline, "frames", "openid email frames-audience")
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(m.Audience, tc.want) {
				t.Fatalf("audience %q, want %q", m.Audience, tc.want)
			}
		})
	}
}

func TestMintBeforeDiscoveryIsUnavailable(t *testing.T) {
	o := newOP(t)
	o.set(func() { o.down = true })
	f := newFixtureFor(t, o, oidcConfig(o), &http.Client{Timeout: time.Second})
	m, err := f.p.Mint(context.Background(), "offline", "frames", "openid email")
	if !errors.Is(err, authprovider.ErrUnavailable) || m.Offline != "" {
		t.Fatalf("err %v, offline set %v", err, m.Offline != "")
	}
}

func TestMintFailures(t *testing.T) {
	otherKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		setup func(*op)
		want  error
		// refreshed: the refresh succeeded, so Offline must be set.
		refreshed bool
		exchanges int
	}{
		{"the refresh answers invalid_grant", func(o *op) {
			o.refreshStatus, o.refreshError = http.StatusBadRequest, "invalid_grant"
		}, authprovider.ErrRevoked, false, 0},
		{"the refresh answers another refusal", func(o *op) {
			o.refreshStatus, o.refreshError = http.StatusBadRequest, "invalid_client"
		}, authprovider.ErrUnavailable, false, 0},
		{"the refresh answers 503", func(o *op) {
			o.refreshStatus, o.refreshError = http.StatusServiceUnavailable, "temporarily_unavailable"
		}, authprovider.ErrUnavailable, false, 0},
		{"the refresh answers 500", func(o *op) {
			o.refreshStatus, o.refreshError = http.StatusInternalServerError, "server_error"
		}, authprovider.ErrUnavailable, false, 0},
		{"the refresh times out", func(o *op) { o.refreshDelay = 2 * time.Second }, authprovider.ErrUnavailable, false, 0},
		{"the refresh answers 302 to a page that answers 200", func(o *op) {
			o.refreshRedirect = http.StatusFound
		}, authprovider.ErrUnavailable, false, 0},
		{"the refresh answers 307 to a page that answers 200", func(o *op) {
			o.refreshRedirect = http.StatusTemporaryRedirect
		}, authprovider.ErrUnavailable, false, 0},
		{"the refreshed access token is not a JWT", func(o *op) { o.refreshAccessOpaque = true }, authprovider.ErrUnverifiable, true, 0},
		{"the exchange answers 400", func(o *op) {
			o.exchangeStatus, o.exchangeError = http.StatusBadRequest, "invalid_request"
		}, authprovider.ErrExchangeRefused, true, 1},
		{"the exchange answers 403", func(o *op) {
			o.exchangeStatus, o.exchangeError = http.StatusForbidden, "access_denied"
		}, authprovider.ErrExchangeRefused, true, 1},
		{"the exchange answers 401 for the client", func(o *op) {
			o.exchangeStatus, o.exchangeError = http.StatusUnauthorized, "invalid_client"
		}, authprovider.ErrExchangeRefused, true, 1},
		{"the exchange answers 429", func(o *op) {
			o.exchangeStatus, o.exchangeError = http.StatusTooManyRequests, "slow_down"
		}, authprovider.ErrExchangeRefused, true, 1},
		{"the exchange answers 500", func(o *op) {
			o.exchangeStatus, o.exchangeError = http.StatusInternalServerError, "server_error"
		}, authprovider.ErrExchangeRefused, true, 1},
		{"the exchange answers 503", func(o *op) {
			o.exchangeStatus, o.exchangeError = http.StatusServiceUnavailable, "temporarily_unavailable"
		}, authprovider.ErrExchangeRefused, true, 1},
		{"the exchange times out", func(o *op) { o.exchangeDelay = 2 * time.Second }, authprovider.ErrUnavailable, true, 1},
		{"the exchange connection is closed without an answer", func(o *op) { o.exchangeHangUp = true }, authprovider.ErrUnavailable, true, 1},
		{"the exchange answers 302 to a page that answers 200", func(o *op) {
			o.exchangeRedirect = http.StatusFound
		}, authprovider.ErrExchangeRefused, true, 1},
		{"the exchange answers 307 to a page that answers 200", func(o *op) {
			o.exchangeRedirect = http.StatusTemporaryRedirect
		}, authprovider.ErrExchangeRefused, true, 1},
		{"the exchange answers 200 with a body that is not JSON", func(o *op) { o.exchangeBody = "<html>ok</html>" }, authprovider.ErrUnverifiable, true, 1},
		{"the exchange answers 200 with no access token", func(o *op) { o.exchangeBody = `{"token_type":"Bearer"}` }, authprovider.ErrUnverifiable, true, 1},
		{"the issued token is not a JWT", func(o *op) { o.exchangeOpaque = true }, authprovider.ErrUnverifiable, true, 1},
		{"the issued token is signed with another key", func(o *op) { o.exchangeKey = otherKey }, authprovider.ErrUnverifiable, true, 1},
		{"the issued token is from another issuer", func(o *op) {
			o.exchangeMod = func(c map[string]any) { c["iss"] = "http://elsewhere.test/realms/x" }
		}, authprovider.ErrUnverifiable, true, 1},
		{"the issued token has expired", func(o *op) {
			o.exchangeMod = func(c map[string]any) { c["exp"] = time.Now().Add(-time.Minute).Unix() }
		}, authprovider.ErrUnverifiable, true, 1},
		{"the issued token names another subject", func(o *op) { o.exchangeSub = "u-mallory" }, authprovider.ErrUnverifiable, true, 1},
		{"the issued token names no subject", func(o *op) {
			o.exchangeMod = func(c map[string]any) { delete(c, "sub") }
		}, authprovider.ErrUnverifiable, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureLogs(t)
			f, offline := mintFixture(t, 500*time.Millisecond)
			f.op.set(func() { tc.setup(f.op) })
			m, err := f.p.Mint(context.Background(), offline, "frames", "openid email frames-audience")
			if !errors.Is(err, tc.want) {
				t.Fatalf("err %v, want %v", err, tc.want)
			}
			if m.Token != "" || m.Audience != nil || !m.Expires.IsZero() {
				t.Fatalf("a failed mint handed out a token: %+v", m.Audience)
			}
			f.op.mu.Lock()
			refreshed, exchanges, refreshes := f.op.refresh, len(f.op.exchanges), f.op.refreshes
			f.op.mu.Unlock()
			// One attempt: a failed refresh is not sent again (C2).
			if refreshes != 1 {
				t.Fatalf("%d refresh requests, want exactly 1", refreshes)
			}
			switch {
			case tc.refreshed && (m.Offline == "" || m.Offline != refreshed):
				t.Fatal("the refresh succeeded but the offline token to keep is not the rotated one")
			case !tc.refreshed && m.Offline != "":
				t.Fatal("the refresh failed but an offline token to keep was returned")
			}
			if exchanges != tc.exchanges {
				t.Fatalf("%d exchanges, want %d", exchanges, tc.exchanges)
			}
			f.op.mu.Lock()
			landings := f.op.landings
			f.op.mu.Unlock()
			if landings != 0 {
				t.Fatalf("a redirect was followed: the target got %d requests", landings)
			}
			noSecretIn(t, f.op, "error", err.Error())
			noSecretIn(t, f.op, "log", logs.String())
		})
	}
}

// A successful mint logs nothing that holds a token or the client secret.
func TestMintLogsHoldNoTokens(t *testing.T) {
	logs := captureLogs(t)
	f, offline := mintFixture(t, 2*time.Second)
	if _, err := f.p.Mint(context.Background(), offline, "frames", "openid email frames-audience"); err != nil {
		t.Fatal(err)
	}
	noSecretIn(t, f.op, "log", logs.String())
}

// RevokeOffline's answers under Q102: only a 2xx is final, and a provider with
// no revocation endpoint is a plain error; everything else is ErrUnavailable,
// naming the status when an answer came, so the broker keeps the row waiting.
func TestRevokeOfflineAnswers(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*op)
		// notReady leaves discovery unfinished.
		notReady bool
		// want: nil, ErrUnavailable, or errPlain (an error that is not ErrUnavailable).
		want   error
		status int // the HTTP status the error text names; 0 for none
	}{
		{"200", nil, false, nil, 0},
		{"400", func(o *op) { o.revokeStatus = http.StatusBadRequest }, false, authprovider.ErrUnavailable, 400},
		{"401", func(o *op) { o.revokeStatus = http.StatusUnauthorized }, false, authprovider.ErrUnavailable, 401},
		{"401 for a wrong client secret", func(o *op) { o.clientSecret = "another-" + rand.Text() }, false, authprovider.ErrUnavailable, 401},
		{"403", func(o *op) { o.revokeStatus = http.StatusForbidden }, false, authprovider.ErrUnavailable, 403},
		{"429", func(o *op) { o.revokeStatus = http.StatusTooManyRequests }, false, authprovider.ErrUnavailable, 429},
		{"500", func(o *op) { o.revokeStatus = http.StatusInternalServerError }, false, authprovider.ErrUnavailable, 500},
		{"503", func(o *op) { o.revokeStatus = http.StatusServiceUnavailable }, false, authprovider.ErrUnavailable, 503},
		{"a closed connection", func(o *op) { o.revokeHangUp = true }, false, authprovider.ErrUnavailable, 0},
		{"a timeout", func(o *op) { o.revokeDelay = 2 * time.Second }, false, authprovider.ErrUnavailable, 0},
		{"discovery not finished", func(o *op) { o.down = true }, true, authprovider.ErrUnavailable, 0},
		{"no revocation_endpoint", func(o *op) { o.noRevocation = true }, false, errPlain, 0},
		{"a 302 to a page that answers 200", func(o *op) { o.revokeRedirect = http.StatusFound }, false, authprovider.ErrUnavailable, 302},
		{"a 307 to a page that answers 200", func(o *op) { o.revokeRedirect = http.StatusTemporaryRedirect }, false, authprovider.ErrUnavailable, 307},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureLogs(t)
			var f *fixture
			var offline string
			if tc.notReady {
				o := newOP(t)
				o.set(func() { tc.setup(o) })
				f = newFixtureFor(t, o, oidcConfig(o), &http.Client{Timeout: 500 * time.Millisecond})
				offline = o.offline()
			} else {
				f, offline = mintFixtureWith(t, 500*time.Millisecond, tc.setup)
			}
			err := f.p.RevokeOffline(context.Background(), offline)
			switch {
			case tc.want == nil:
				if err != nil {
					t.Fatalf("err %v, want nil", err)
				}
			case tc.want == errPlain:
				if err == nil || errors.Is(err, authprovider.ErrUnavailable) {
					t.Fatalf("err %v, want an error that is not ErrUnavailable", err)
				}
			default:
				if !errors.Is(err, tc.want) {
					t.Fatalf("err %v, want %v", err, tc.want)
				}
			}
			if want := "revocation endpoint answered " + strconv.Itoa(tc.status); tc.status != 0 && !strings.Contains(err.Error(), want) {
				t.Fatalf("err %q does not say %q", err, want)
			}
			f.op.mu.Lock()
			landings := f.op.landings
			f.op.mu.Unlock()
			if landings != 0 {
				t.Fatalf("a redirect was followed: the target got %d requests", landings)
			}
			if err != nil {
				noSecretIn(t, f.op, "error", err.Error())
			}
			noSecretIn(t, f.op, "log", logs.String())
		})
	}
}

// errPlain stands for "an error that is not ErrUnavailable" in the table.
var errPlain = errors.New("plain error")

// The revocation request is the one slice 1 sent to Keycloak: the offline
// token with token_type_hint=refresh_token, the client authenticated in the
// Authorization header, and afterwards the token no longer refreshes.
func TestRevokeOfflineSendsTheTokenWithClientAuthentication(t *testing.T) {
	f, offline := mintFixture(t, 2*time.Second)
	if err := f.p.RevokeOffline(context.Background(), offline); err != nil {
		t.Fatal(err)
	}
	o := f.op
	o.mu.Lock()
	revokes := slices.Clone(o.revokes)
	o.mu.Unlock()
	if len(revokes) != 1 {
		t.Fatalf("%d authenticated revocation requests, want 1", len(revokes))
	}
	r := revokes[0]
	if r.Get("token") != offline || r.Get("token_type_hint") != "refresh_token" {
		t.Errorf("revocation form token matches %v, token_type_hint %q", r.Get("token") == offline, r.Get("token_type_hint"))
	}
	if _, ok := r["client_secret"]; ok {
		t.Error("the client secret is in the revocation form; it goes in the Authorization header")
	}
	if _, err := f.p.Mint(context.Background(), offline, "frames", "openid email"); !errors.Is(err, authprovider.ErrRevoked) {
		t.Fatalf("Mint after the revocation: err %v, want ErrRevoked", err)
	}
}

// A public client names itself in the form, as in the exchange.
func TestRevokeOfflinePublicClientSendsItsID(t *testing.T) {
	o := newOP(t)
	f := newFixtureFor(t, o, oidcConfig(o), &http.Client{Timeout: 2 * time.Second})
	f.waitReady()
	offline := o.offline()
	if err := f.p.RevokeOffline(context.Background(), offline); err != nil {
		t.Fatal(err)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.revokes) != 1 || o.revokes[0].Get("client_id") != opClientID || o.revokes[0].Get("token") != offline {
		t.Fatalf("revocation forms %d; want one with client_id %q and the token", len(o.revokes), opClientID)
	}
}

// Mint's refresh authenticates one way, in one attempt: a confidential client
// in the Authorization header with no secret in the form (as exchange and
// RevokeOffline do), a public client with its id in the form and no header.
func TestMintRefreshAuthentication(t *testing.T) {
	for _, tc := range []struct {
		name         string
		confidential bool
	}{
		{"a confidential client", true},
		{"a public client", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var f *fixture
			var offline string
			if tc.confidential {
				f, offline = mintFixture(t, 2*time.Second)
			} else {
				o := newOP(t)
				f = newFixtureFor(t, o, oidcConfig(o), &http.Client{Timeout: 2 * time.Second})
				f.waitReady()
				offline = o.offline()
			}
			if _, err := f.p.Mint(context.Background(), offline, "frames", "openid email"); err != nil {
				t.Fatal(err)
			}
			o := f.op
			o.mu.Lock()
			defer o.mu.Unlock()
			if len(o.refreshAuth) != 1 {
				t.Fatalf("%d refresh requests, want 1", len(o.refreshAuth))
			}
			got := o.refreshAuth[0]
			if _, ok := got.form["client_secret"]; ok {
				t.Error("the refresh form carries client_secret")
			}
			if tc.confidential {
				req := &http.Request{Header: http.Header{"Authorization": {got.authorization}}}
				id, pw, ok := req.BasicAuth()
				if !ok || id != opClientID || pw != o.clientSecret {
					t.Errorf("the refresh does not carry the client credentials in the Authorization header (basic auth %v, id %q)", ok, id)
				}
				return
			}
			if got.authorization != "" {
				t.Error("a public client's refresh has an Authorization header")
			}
			if got.form.Get("client_id") != opClientID {
				t.Errorf("a public client's refresh form has client_id %q, want %q", got.form.Get("client_id"), opClientID)
			}
		})
	}
}
