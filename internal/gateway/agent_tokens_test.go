package gateway_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/nebari-dev/javo/internal/auth/session"
	"github.com/nebari-dev/javo/internal/ext/authprovider"
	"github.com/nebari-dev/javo/internal/gateway/agenttoken"
	"github.com/nebari-dev/javo/internal/gateway/apitest"
	"github.com/nebari-dev/javo/internal/identity"
)

// mountCatcher is a provider that keeps the host it is mounted on, so a
// test can ask the gateway's real mounter what a sign-in would.
type mountCatcher struct{ host authprovider.Mounter }

func (*mountCatcher) ID() string { return "catcher" }
func (*mountCatcher) Option() authprovider.LoginOption {
	return authprovider.LoginOption{ID: "catcher"}
}
func (c *mountCatcher) Mount(m authprovider.Mounter) { c.host = m }
func (*mountCatcher) Revalidate(_ context.Context, s session.Session) (identity.Claims, session.Session, error) {
	return identity.Claims{}, s, nil
}

// revokingMinter answers every RevokeOffline; Mint is never called here.
type revokingMinter struct{}

func (revokingMinter) Mint(context.Context, string, string, string) (authprovider.Minted, error) {
	return authprovider.Minted{}, authprovider.ErrUnavailable
}
func (revokingMinter) RevokeOffline(context.Context, string) error { return nil }

// Slice 15, Task 17 review: Config.AgentTokens reaches the Authenticator.
// With it nil (the switch off) the host keeps no token and reads nothing,
// not even the person: an unknown subject is no error. With a broker the
// signing-in person's token is kept.
func TestConfigAgentTokensReachesSignIn(t *testing.T) {
	for _, tc := range []struct {
		name       string
		minter     authprovider.OfflineMinter // nil: the switch off
		subject    string
		wantWanted bool
		wantErr    error // KeepOfflineToken's
		wantActive bool
	}{
		{name: "switch off, an unknown subject", subject: "sub-nobody", wantErr: agenttoken.ErrOff},
		{name: "switch off, a known person", subject: "sub-bob", wantErr: agenttoken.ErrOff},
		{name: "switch on, a known person", minter: revokingMinter{}, subject: "sub-bob", wantWanted: true, wantActive: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			catcher := &mountCatcher{}
			f := apitest.New(t, apitest.Options{
				Extra:       []authprovider.Provider{catcher},
				People:      []apitest.TestPerson{apitest.SignedIn("bob", time.Time{})},
				AgentTokens: tc.minter,
			})
			if (f.AgentTokens != nil) != (tc.minter != nil) {
				t.Fatalf("Fixture.AgentTokens %v with minter %v", f.AgentTokens, tc.minter)
			}
			ctx := context.Background()
			c := identity.Claims{Issuer: apitest.TestIssuer, Subject: tc.subject}
			wanted, err := catcher.host.WantsOfflineToken(ctx, c)
			if err != nil || wanted != tc.wantWanted {
				t.Fatalf("WantsOfflineToken = %v, %v; want %v, nil", wanted, err, tc.wantWanted)
			}
			err = catcher.host.KeepOfflineToken(ctx, c, "off-bob")
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("KeepOfflineToken = %v, want %v", err, tc.wantErr)
			}
			if f.AgentTokens == nil {
				return
			}
			bob, err := f.People.BySubject(ctx, apitest.TestIssuer, "sub-bob")
			if err != nil {
				t.Fatal(err)
			}
			s, err := f.AgentTokens.Status(ctx, bob.Name)
			if err != nil || s.Active != tc.wantActive {
				t.Fatalf("Status = %+v, %v; want Active %v", s, err, tc.wantActive)
			}
		})
	}
}
