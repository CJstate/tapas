package servercmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nebari-dev/javo/internal/auth/session"
	"github.com/nebari-dev/javo/internal/auth/token"
	"github.com/nebari-dev/javo/internal/capacity"
	"github.com/nebari-dev/javo/internal/cli/wiring"
	"github.com/nebari-dev/javo/internal/config"
	"github.com/nebari-dev/javo/internal/core/registry"
	"github.com/nebari-dev/javo/internal/ext/authprovider"
	"github.com/nebari-dev/javo/internal/gateway"
	"github.com/nebari-dev/javo/internal/gateway/agenttoken"
	"github.com/nebari-dev/javo/internal/identity"
	"github.com/nebari-dev/javo/internal/model"
	"github.com/nebari-dev/javo/internal/netprobe"
	"github.com/nebari-dev/javo/internal/secrets"
	"github.com/nebari-dev/javo/internal/store"
	"github.com/nebari-dev/javo/internal/store/storetest"
)

// startMinter is a sign-in provider that can mint agent tokens. With
// hang, RevokeOffline never answers until its context ends, as a
// Keycloak that does not answer; otherwise it answers nil at once.
type startMinter struct {
	hang  bool
	asked chan struct{}
	// host is the mounter the gateway gave the provider.
	host authprovider.Mounter
}

func (*startMinter) ID() string                       { return "oidc" }
func (*startMinter) Option() authprovider.LoginOption { return authprovider.LoginOption{ID: "oidc"} }
func (m *startMinter) Mount(h authprovider.Mounter)   { m.host = h }
func (*startMinter) Revalidate(_ context.Context, s session.Session) (identity.Claims, session.Session, error) {
	return identity.Claims{}, s, nil
}
func (*startMinter) Mint(context.Context, string, string, string) (authprovider.Minted, error) {
	return authprovider.Minted{}, authprovider.ErrUnavailable
}
func (m *startMinter) RevokeOffline(ctx context.Context, _ string) error {
	select {
	case m.asked <- struct{}{}:
	default:
	}
	if m.hang {
		<-ctx.Done()
		return ctx.Err()
	}
	return nil
}

// The Start row, Q41, Q43, Q75, Q106: with the switch on, start builds the
// broker and its janitor sweeps after the first wait; with it off, start
// gives no broker and Purge runs beside it, so a minter that never answers
// does not hold start; a missing setting fails start.
func TestStartAgentTokens(t *testing.T) {
	short := agentTokenRuns{
		janitorFirst: 10 * time.Millisecond, janitorEvery: time.Hour,
		purge: agenttoken.PurgeOptions{Every: 10 * time.Millisecond, Wait: time.Minute},
	}
	for _, tc := range []struct {
		name       string
		enabled    bool
		hang       bool
		noMinter   bool
		waiting    bool // the stored row waits for revocation, as after a revoke
		wantBroker bool
		wantErr    string
		wantGone   bool // the stored row goes: Purge or the janitor ran
	}{
		{name: "switch on: the janitor sweeps", enabled: true, waiting: true, wantBroker: true, wantGone: true},
		// Purge must not run with the switch on: it would end every live
		// token at each start.
		{name: "switch on: a fresh live row stays", enabled: true, wantBroker: true, wantGone: false},
		{name: "switch on with no provider that can mint fails", enabled: true, noMinter: true, wantErr: "auth.oidc"},
		{name: "switch off: Purge ends the stored tokens", wantGone: true},
		{name: "switch off with a minter that never answers still starts", hang: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			db := storetest.New(t)
			key, err := secrets.NewKey()
			if err != nil {
				t.Fatal(err)
			}
			m := &startMinter{hang: tc.hang, asked: make(chan struct{}, 1)}
			seed, err := agenttoken.New(agenttoken.Config{Rows: db.OfflineTokens(), Key: key, Minter: m, MaxAge: time.Hour})
			if err != nil {
				t.Fatal(err)
			}
			if err := seed.Keep(ctx, "ada", "off-ada"); err != nil {
				t.Fatal(err)
			}
			if tc.waiting {
				if _, err := db.OfflineTokens().MarkRevoking(ctx, model.Actor{Person: "ada"}, "ada"); err != nil {
					t.Fatal(err)
				}
			}
			providers := registry.New[authprovider.Provider]()
			if !tc.noMinter {
				providers.Register(m)
			}

			done := make(chan struct{})
			var b *agenttoken.Broker
			go func() {
				defer close(done)
				b, err = startAgentTokens(ctx, startPlatform(t, tc.enabled), db, key, providers, short)
			}()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("start was held")
			}
			switch {
			case tc.wantErr == "" && err != nil:
				t.Fatalf("startAgentTokens = %v", err)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Fatalf("startAgentTokens error %v, want one naming %s", err, tc.wantErr)
			}
			if (b != nil) != tc.wantBroker {
				t.Fatalf("broker %v, want one: %v", b, tc.wantBroker)
			}
			if tc.wantErr != "" {
				return
			}
			if tc.hang {
				select {
				case <-m.asked:
				case <-time.After(5 * time.Second):
					t.Fatal("Purge never asked the minter")
				}
			}
			if gone := rowsGone(t, db, tc.wantGone); gone != tc.wantGone {
				t.Fatalf("the stored row went: %v, want %v", gone, tc.wantGone)
			}
		})
	}
}

// startPlatform is a platform with agentTokens.enabled as given and, for
// the switch, a client secret file and one service.
func startPlatform(t *testing.T, enabled bool) config.Platform {
	t.Helper()
	file := filepath.Join(t.TempDir(), "client-secret")
	if err := os.WriteFile(file, []byte("s"), 0o600); err != nil {
		t.Fatal(err)
	}
	var p config.Platform
	p.Auth.OIDC = &config.OIDC{Issuer: "http://idp.test/realms/javo", ClientID: "javo", ClientSecretFile: file}
	p.AgentTokens = config.AgentTokensCfg{Enabled: enabled, Services: []config.AgentTokenService{
		{Name: "frames", Audience: "frames-api", Scope: "openid email", MinTokenScope: "read"},
	}}
	p.API.Tokens.GroupsMaxAge.Duration = 7 * 24 * time.Hour
	return p
}

// rowsGone reports whether no live or waiting row is left: when want, it
// waits up to 5 seconds for them to go; otherwise it waits 200 ms and
// looks once.
func rowsGone(t *testing.T, db *store.Store, want bool) bool {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	if !want {
		// Give what runs beside start time to delete the rows wrongly.
		time.Sleep(200 * time.Millisecond)
		deadline = time.Now()
	}
	for {
		live, err := db.OfflineTokens().List(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		waiting, err := db.OfflineTokens().Revoking(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		gone := len(live) == 0 && len(waiting) == 0
		if gone == want || time.Now().After(deadline) {
			return gone
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Slice 15 checkpoint C1: newGateway, which run builds the gateway with,
// hands the broker startAgentTokens made to the gateway, so a sign-in with
// the switch on stores the person's offline token; with the switch off
// the host keeps none.
func TestNewGatewayHandsTheBrokerToSignIn(t *testing.T) {
	for _, tc := range []struct {
		name       string
		enabled    bool
		wantErr    error // KeepOfflineToken's
		wantStored bool
	}{
		{name: "switch on", enabled: true, wantStored: true},
		{name: "switch off", enabled: false, wantErr: agenttoken.ErrOff},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			db := storetest.New(t)
			key, err := secrets.NewKey()
			if err != nil {
				t.Fatal(err)
			}
			people := db.People(store.IDRange{})
			bob, err := people.Ensure(ctx, store.Claims{Issuer: "http://idp.test/realms/javo", Subject: "sub-bob", Username: "bob"})
			if err != nil {
				t.Fatal(err)
			}
			m := &startMinter{asked: make(chan struct{}, 1)}
			providers := registry.New[authprovider.Provider]()
			providers.Register(m)
			platform := startPlatform(t, tc.enabled)
			_, err = newGateway(ctx, gateway.Config{
				Store: db, Providers: providers, People: people, API: platform.API,
				Sessions: &session.DBStore{Sessions: db.Sessions()}, Tokens: &token.DBStore{Tokens: db.Tokens()},
				Engines: wiring.Engines(), NetworkPolicy: &netprobe.Store{Facts: db.Facts()},
				Machines: capacity.Unknown{}, Diagnose: wiring.DiagnoseEngine(),
			}, platform, key, agentTokenRuns{janitorFirst: time.Hour, janitorEvery: time.Hour, purge: agenttoken.PurgeOptions{Every: 10 * time.Millisecond, Wait: time.Second}})
			if err != nil {
				t.Fatalf("newGateway = %v", err)
			}
			if m.host == nil {
				t.Fatal("the provider was not mounted")
			}
			c := identity.Claims{Issuer: "http://idp.test/realms/javo", Subject: "sub-bob"}
			if err := m.host.KeepOfflineToken(ctx, c, "off-bob"); !errors.Is(err, tc.wantErr) {
				t.Fatalf("KeepOfflineToken = %v, want %v", err, tc.wantErr)
			}
			_, err = db.OfflineTokens().Get(ctx, bob.Name)
			if stored := err == nil; stored != tc.wantStored {
				t.Fatalf("a token stored for bob: %v (%v), want %v", stored, err, tc.wantStored)
			}
		})
	}
}
