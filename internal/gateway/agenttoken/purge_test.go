package agenttoken

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nebari-dev/javo/internal/ext/authprovider"
	"github.com/nebari-dev/javo/internal/model"
)

// short is PurgeOptions for a test that is not about the wait: a ready
// minter is never waited for.
var short = PurgeOptions{Every: 10 * time.Millisecond, Wait: 200 * time.Millisecond}

// timedCall is one RevokeOffline call of a timedMinter.
type timedCall struct {
	offline string
	at      time.Time
}

// timedMinter answers every RevokeOffline with answer and records when each
// call came: for the waits, where how many calls come depends on time. Mint
// fails the test.
type timedMinter struct {
	t      *testing.T
	answer func(offline string) error
	mu     sync.Mutex
	calls  []timedCall
}

func (m *timedMinter) Mint(context.Context, string, string, string) (authprovider.Minted, error) {
	m.t.Errorf("unexpected Mint call")
	return authprovider.Minted{}, errors.New("unexpected Mint call")
}

func (m *timedMinter) RevokeOffline(_ context.Context, offline string) error {
	m.mu.Lock()
	m.calls = append(m.calls, timedCall{offline, time.Now()})
	m.mu.Unlock()
	return m.answer(offline)
}

func (m *timedMinter) callsFor(offline string) []time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []time.Time
	for _, c := range m.calls {
		if c.offline == offline {
			out = append(out, c.at)
		}
	}
	return out
}

// purgedLine is the fields agent_token.purged must carry.
func purgedLine(rows, revoked, notRevoked, kept int) string {
	return fmt.Sprintf("rows=%d revoked=%d not_revoked=%d kept=%d", rows, revoked, notRevoked, kept)
}

// markRevoking stores offline for person and moves it to the waiting
// revocations, as a revoke (or, with system:cli, javo user remove) does.
func (f *fixture) markRevoking(a model.Actor, person, offline string) string {
	f.t.Helper()
	r := f.collect(person, offline)
	if _, err := f.rows.MarkRevoking(context.Background(), a, person); err != nil {
		f.t.Fatal(err)
	}
	return r.Sealed
}

// Q41, Q44, Q60, Q68, Q73, Q94, Q96, Journeys 4 and 9: one Purge with a
// minter that answers at once, or none.
func TestPurge(t *testing.T) {
	cli := model.Actor{System: model.SystemCLI}
	for _, tc := range []struct {
		name string
		// setup stores the rows and answers the sealed values written.
		setup   func(t *testing.T, f *fixture) []string
		noKey   bool
		noMint  bool
		answers []error
		sent    []string // the tokens sent, in order
		line    string   // the agent_token.purged fields; "" means no line
		audits  int      // agent_access.revoke rows by system:gateway Purge adds
		blocked string   // a person whose block must still be there
	}{
		{
			name: "live rows, each revoked before its delete",
			setup: func(t *testing.T, f *fixture) []string {
				return []string{f.collect("ada", "off-ada").Sealed, f.collect("bob", "off-bob").Sealed}
			},
			answers: []error{nil, nil}, sent: []string{"off-ada", "off-bob"},
			line: purgedLine(2, 2, 0, 0), audits: 2,
		},
		{
			name:    "no revocation endpoint",
			setup:   func(t *testing.T, f *fixture) []string { return []string{f.collect("ada", "off-ada").Sealed} },
			answers: []error{errNoEndpoint}, sent: []string{"off-ada"},
			line: purgedLine(1, 0, 1, 0), audits: 1,
		},
		{
			name: "a value that does not open",
			setup: func(t *testing.T, f *fixture) []string {
				s := sealOther(t, "ada", "off-ada")
				if _, err := f.rows.Put(context.Background(), "ada", s); err != nil {
					t.Fatal(err)
				}
				return []string{s}
			},
			line: purgedLine(1, 0, 0, 0), audits: 1,
		},
		{
			name: "no minter",
			setup: func(t *testing.T, f *fixture) []string {
				return []string{f.collect("ada", "off-ada").Sealed, f.markRevoking(actor, "bob", "off-bob")}
			},
			noMint: true,
			line:   purgedLine(2, 0, 0, 0), audits: 1,
		},
		{
			name: "no key",
			setup: func(t *testing.T, f *fixture) []string {
				return []string{f.collect("ada", "off-ada").Sealed, f.markRevoking(actor, "bob", "off-bob")}
			},
			noKey: true,
			line:  purgedLine(2, 0, 0, 0), audits: 1,
		},
		{
			name: "waiting revocations, a removal's among them, after the live rows",
			setup: func(t *testing.T, f *fixture) []string {
				a := f.markRevoking(actor, "ada", "off-ada-1")
				g := f.markRevoking(cli, "gone", "off-gone")
				l := f.collect("ada", "off-ada-2")
				return []string{a, g, l.Sealed}
			},
			answers: []error{nil, nil, errNoEndpoint}, sent: []string{"off-ada-2", "off-ada-1", "off-gone"},
			line: purgedLine(3, 2, 1, 0), audits: 1,
		},
		{
			name: "a waiting value that does not open",
			setup: func(t *testing.T, f *fixture) []string {
				s := sealOther(t, "ada", "off-ada")
				if _, err := f.rows.Put(context.Background(), "ada", s); err != nil {
					t.Fatal(err)
				}
				if _, err := f.rows.MarkRevoking(context.Background(), actor, "ada"); err != nil {
					t.Fatal(err)
				}
				return []string{s}
			},
			line: purgedLine(1, 0, 0, 0),
		},
		{
			name: "blocks are left",
			setup: func(t *testing.T, f *fixture) []string {
				if _, _, err := f.rows.Block(context.Background(), actor, "bob"); err != nil {
					t.Fatal(err)
				}
				return []string{f.collect("ada", "off-ada").Sealed}
			},
			answers: []error{nil}, sent: []string{"off-ada"},
			line: purgedLine(1, 1, 0, 0), audits: 1, blocked: "bob",
		},
		{
			name:  "both tables empty",
			setup: func(t *testing.T, f *fixture) []string { return nil },
		},
		{
			name: "only a block",
			setup: func(t *testing.T, f *fixture) []string {
				if _, _, err := f.rows.Block(context.Background(), actor, "bob"); err != nil {
					t.Fatal(err)
				}
				return nil
			},
			blocked: "bob",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureLogs(t)
			f := newFixture(t)
			sealed := tc.setup(t, f)
			before := len(f.audits())
			f.m.answerRevokes(tc.answers...)
			// Each token is asked about while its row is still there (Q68).
			h := hookMinter{fakeMinter: f.m, before: func(offline string) {
				if !f.hasRowWith(offline) {
					t.Errorf("the row of %q went before the provider was asked", offline)
				}
			}}
			var m authprovider.OfflineMinter = h
			if tc.noMint {
				m = nil
			}
			key := f.key
			if tc.noKey {
				key = nil
			}
			if err := Purge(context.Background(), f.rows, key, m, short); err != nil {
				t.Fatalf("Purge = %v", err)
			}
			if got := f.m.revokeCalls(); fmt.Sprint(got) != fmt.Sprint(tc.sent) {
				t.Errorf("RevokeOffline calls %q, want %q", got, tc.sent)
			}
			if live, err := f.rows.List(context.Background()); err != nil || len(live) != 0 {
				t.Errorf("live rows %d, %v; want none", len(live), err)
			}
			if n := len(f.waiting()); n != 0 {
				t.Errorf("%d waiting rows, want none", n)
			}
			ev := f.audits()
			added := ev[:len(ev)-before]
			n := 0
			for _, e := range added {
				if e.Action == "agent_access.revoke" && e.Actor == model.SystemGateway {
					n++
				}
			}
			if n != tc.audits || len(added) != tc.audits {
				t.Errorf("Purge added %d audit rows, %d agent_access.revoke as system:gateway; want %d", len(added), n, tc.audits)
			}
			lines := logs.lines("agent_token.purged")
			switch {
			case tc.line == "" && len(lines) != 0:
				t.Errorf("agent_token.purged lines %q, want none", lines)
			case tc.line != "" && (len(lines) != 1 || !containsField(lines[0], tc.line)):
				t.Errorf("agent_token.purged lines %q, want one with %q", lines, tc.line)
			}
			if tc.blocked != "" {
				if b, err := f.rows.Blocked(context.Background(), tc.blocked); err != nil || !b {
					t.Errorf("Blocked(%s) = %v, %v; want the block left", tc.blocked, b, err)
				}
			}
			secrets := append(sealed, "off-ada", "off-ada-1", "off-ada-2", "off-bob", "off-gone")
			noSecretIn(t, "logs", logs.String(), secrets...)
			noSecretIn(t, "audit rows", fmt.Sprintf("%+v", ev), secrets...)
		})
	}
}

// containsField reports whether line carries fields, in order.
func containsField(line, fields string) bool {
	return strings.Contains(line, " "+fields)
}

// hasRowWith reports whether a live or waiting row holds offline.
func (f *fixture) hasRowWith(offline string) bool {
	f.t.Helper()
	live, err := f.rows.List(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	for _, r := range live {
		if v, err := f.b.vault.open(r.Person, r.Sealed); err == nil && v == offline {
			return true
		}
	}
	for _, w := range f.waiting() {
		if v, err := f.b.vault.open(w.Person, w.Sealed); err == nil && v == offline {
			return true
		}
	}
	return false
}

// Q44: a row another replica deleted while the provider was asked writes
// no second audit row.
func TestPurgeRowAlreadyGone(t *testing.T) {
	f := newFixture(t)
	f.collect("ada", "off-ada")
	h := hookMinter{fakeMinter: f.m, before: func(string) {
		if ok, err := f.rows.Delete(context.Background(), gatewayActor, "ada"); err != nil || !ok {
			t.Errorf("the other replica's Delete = %v, %v", ok, err)
		}
	}}
	f.m.answerRevokes(nil)
	if err := Purge(context.Background(), f.rows, f.key, h, short); err != nil {
		t.Fatalf("Purge = %v", err)
	}
	if got := gatewayRevokes(f.audits(), "ada"); got != 1 {
		t.Errorf("%d agent_access.revoke rows, want the other replica's one", got)
	}
}

// Q68, Q72: a minter that is not ready at first and ready later: every
// token is revoked and every row deleted, live and waiting.
func TestPurgeWaitsForTheMinter(t *testing.T) {
	logs := captureLogs(t)
	f := newFixture(t)
	f.collect("ada", "off-ada")
	f.collect("bob", "off-bob")
	f.markRevoking(actor, "carol", "off-carol")
	start := time.Now()
	m := &timedMinter{t: t, answer: func(string) error {
		if time.Since(start) < 80*time.Millisecond {
			return errDown
		}
		return nil
	}}
	if err := Purge(context.Background(), f.rows, f.key, m, PurgeOptions{Every: 10 * time.Millisecond, Wait: 5 * time.Second}); err != nil {
		t.Fatalf("Purge = %v", err)
	}
	if live, _ := f.rows.List(context.Background()); len(live) != 0 {
		t.Errorf("%d live rows left", len(live))
	}
	if n := len(f.waiting()); n != 0 {
		t.Errorf("%d waiting rows left", n)
	}
	if n := len(m.callsFor("off-ada")); n < 2 {
		t.Errorf("the first row was asked %d times, want it asked again until the minter was ready", n)
	}
	for _, tok := range []string{"off-bob", "off-carol"} {
		if n := len(m.callsFor(tok)); n != 1 {
			t.Errorf("%s asked %d times, want once (the minter was ready by then)", tok, n)
		}
	}
	if lines := logs.lines("agent_token.purged"); len(lines) != 1 || !containsField(lines[0], purgedLine(3, 3, 0, 0)) {
		t.Errorf("agent_token.purged lines %q", lines)
	}
	if got := gatewayRevokes(f.audits(), "ada") + gatewayRevokes(f.audits(), "bob"); got != 2 {
		t.Errorf("%d agent_access.revoke rows for the live rows, want 2", got)
	}
}

// Q68, Q72, Q102: a minter that stays unavailable, or refuses, past the
// wait: the asks are Every apart and stop once Wait has passed since the
// run began, later rows are asked once, every row is kept with no audit
// row and counted kept, and a second run with a ready minter finishes.
func TestPurgeKeepsRowsPastTheWait(t *testing.T) {
	for _, tc := range []struct {
		name   string
		answer error
	}{
		{"unavailable", errDown},
		{"refused", errRefused},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureLogs(t)
			f := newFixture(t)
			a := f.collect("ada", "off-ada")
			b := f.collect("bob", "off-bob")
			c := f.markRevoking(actor, "carol", "off-carol")
			before := len(f.audits())
			const every, wait = 20 * time.Millisecond, 150 * time.Millisecond
			m := &timedMinter{t: t, answer: func(string) error { return tc.answer }}
			start := time.Now()
			if err := Purge(context.Background(), f.rows, f.key, m, PurgeOptions{Every: every, Wait: wait}); err != nil {
				t.Fatalf("Purge = %v", err)
			}
			asks := m.callsFor("off-ada")
			if len(asks) < 2 {
				t.Fatalf("the first row was asked %d times, want it asked again while it waited", len(asks))
			}
			for i := 1; i < len(asks); i++ {
				if d := asks[i].Sub(asks[i-1]); d < every {
					t.Errorf("asks %d and %d are %v apart, want at least %v", i-1, i, d, every)
				}
			}
			last := asks[len(asks)-1].Sub(start)
			if last <= wait-every || last > wait+100*time.Millisecond {
				t.Errorf("the last ask came %v after the start, want it within an interval of the wait %v", last, wait)
			}
			for _, tok := range []string{"off-bob", "off-carol"} {
				if n := len(m.callsFor(tok)); n != 1 {
					t.Errorf("%s asked %d times, want once: the wait is one for the whole run", tok, n)
				}
			}
			if f.stored("ada") != "off-ada" || f.stored("bob") != "off-bob" || len(f.waiting()) != 1 {
				t.Fatal("rows went although the provider could not be asked")
			}
			if n := len(f.audits()); n != before {
				t.Errorf("%d audit rows, want the %d from before", n, before)
			}
			if lines := logs.lines("agent_token.purged"); len(lines) != 1 || !containsField(lines[0], purgedLine(3, 0, 0, 3)) {
				t.Errorf("agent_token.purged lines %q", lines)
			}
			noSecretIn(t, "logs", logs.String(), "off-ada", "off-bob", "off-carol", a.Sealed, b.Sealed, c)

			f.m.answerRevokes(nil, nil, nil)
			if err := Purge(context.Background(), f.rows, f.key, f.m, short); err != nil {
				t.Fatalf("the second Purge = %v", err)
			}
			if live, _ := f.rows.List(context.Background()); len(live) != 0 || len(f.waiting()) != 0 {
				t.Error("the second run left rows")
			}
			if got := gatewayRevokes(f.audits(), "ada") + gatewayRevokes(f.audits(), "bob"); got != 2 {
				t.Errorf("%d agent_access.revoke rows, want 2", got)
			}
		})
	}
}

// Design Risks, Q43: a context ended part-way leaves the rows not yet done,
// Purge returns the context's error, and a later run finishes.
func TestPurgeContextEnded(t *testing.T) {
	f := newFixture(t)
	f.collect("ada", "off-ada")
	f.markRevoking(actor, "bob", "off-bob")
	m := &timedMinter{t: t, answer: func(string) error { return errDown }}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- Purge(ctx, f.rows, f.key, m, PurgeOptions{Every: 10 * time.Millisecond, Wait: time.Minute})
	}()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Purge = %v, want the context's error", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Purge did not return when its context ended")
	}
	if f.stored("ada") != "off-ada" || len(f.waiting()) != 1 {
		t.Fatal("rows went although the provider was never asked")
	}
	if n := len(m.callsFor("off-bob")); n != 0 {
		t.Errorf("the waiting row was asked %d times after the context ended", n)
	}
	f.m.answerRevokes(nil, nil)
	if err := Purge(context.Background(), f.rows, f.key, f.m, short); err != nil {
		t.Fatalf("the second Purge = %v", err)
	}
	if live, _ := f.rows.List(context.Background()); len(live) != 0 || len(f.waiting()) != 0 {
		t.Error("the second run left rows")
	}
}

// Q72: zero PurgeOptions are 5 seconds and 2 minutes.
func TestPurgeOptionsDefaults(t *testing.T) {
	o := PurgeOptions{}.withDefaults()
	if o.Every != 5*time.Second || o.Wait != 2*time.Minute {
		t.Errorf("defaults %+v, want Every 5s, Wait 2m", o)
	}
	o = PurgeOptions{Every: time.Second, Wait: time.Minute}.withDefaults()
	if o.Every != time.Second || o.Wait != time.Minute {
		t.Errorf("set values changed: %+v", o)
	}
	if JanitorFirst != 2*time.Minute || JanitorEvery != time.Hour {
		t.Errorf("JanitorFirst %v, JanitorEvery %v; want 2m and 1h (Q106, Q110)", JanitorFirst, JanitorEvery)
	}
}

// Checkpoint C2: a row whose delete fails after the provider answered is
// still in the table, so it is counted kept and not revoked or
// not_revoked.
func TestPurgeCountsARowWhoseDeleteFailedAsKept(t *testing.T) {
	for _, tc := range []struct {
		name   string
		answer error
	}{
		{"a 2xx", nil},
		{"no revocation endpoint", errNoEndpoint},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureLogs(t)
			f := newFixture(t)
			f.collect("ada", "off-ada")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			// The context ends while the provider is asked, so the delete
			// that follows fails.
			h := hookMinter{fakeMinter: f.m, before: func(string) { cancel() }}
			f.m.answerRevokes(tc.answer)
			if err := Purge(ctx, f.rows, f.key, h, short); !errors.Is(err, context.Canceled) {
				t.Fatalf("Purge = %v, want the context's error", err)
			}
			if f.stored("ada") != "off-ada" {
				t.Fatal("the row went although its delete failed")
			}
			if lines := logs.lines("agent_token.purged"); len(lines) != 1 || !containsField(lines[0], purgedLine(1, 0, 0, 1)) {
				t.Errorf("agent_token.purged lines %q, want %q", lines, purgedLine(1, 0, 0, 1))
			}
		})
	}
}

// Owner 2026-12-02 (Slice 11 checkpoint C1): Purge deletes a live row by
// the gen List read, so a token that a replica still running with the
// switch on stores after the read is kept for the next start, with no
// audit row; a row nobody touched goes as before.
func TestPurgeDeletesByGen(t *testing.T) {
	for _, tc := range []struct {
		name string
		// between runs while the provider is asked, after List read the row.
		between    func(f *fixture)
		wantStored string // the token left in ada's row; "" means none
		wantAudits int
		wantLine   string // the agent_token.purged fields
	}{
		{
			name:       "a Put between List and the delete survives",
			between:    func(f *fixture) { f.collect("ada", "off-ada-new") },
			wantStored: "off-ada-new",
			wantAudits: 0,
			// The row is still in the table, so it is kept, not revoked.
			wantLine: purgedLine(1, 0, 0, 1),
		},
		{
			name:       "an untouched row goes",
			between:    func(*fixture) {},
			wantStored: "",
			wantAudits: 1,
			wantLine:   purgedLine(1, 1, 0, 0),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureLogs(t)
			f := newFixture(t)
			f.collect("ada", "off-ada")
			h := hookMinter{fakeMinter: f.m, before: func(string) { tc.between(f) }}
			f.m.answerRevokes(nil)
			if err := Purge(context.Background(), f.rows, f.key, h, short); err != nil {
				t.Fatalf("Purge = %v", err)
			}
			if got := f.m.revokeCalls(); fmt.Sprint(got) != fmt.Sprint([]string{"off-ada"}) {
				t.Errorf("RevokeOffline calls %q, want only the token List read", got)
			}
			if got := f.stored("ada"); got != tc.wantStored {
				t.Errorf("ada's stored token %q, want %q", got, tc.wantStored)
			}
			if got := gatewayRevokes(f.audits(), "ada"); got != tc.wantAudits {
				t.Errorf("%d agent_access.revoke rows by system:gateway, want %d", got, tc.wantAudits)
			}
			if lines := logs.lines("agent_token.purged"); len(lines) != 1 || !containsField(lines[0], tc.wantLine) {
				t.Errorf("agent_token.purged lines %q, want one with %q", lines, tc.wantLine)
			}
		})
	}
}
