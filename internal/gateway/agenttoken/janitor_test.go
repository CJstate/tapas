package agenttoken

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/nebari-dev/javo/internal/ext/authprovider"
	"github.com/nebari-dev/javo/internal/model"
	"github.com/nebari-dev/javo/internal/store"
)

// errRefused is RevokeOffline's answer for an endpoint that refused the
// token with a 401: ErrUnavailable under Q102, not a final answer.
var errRefused = fmt.Errorf("%w: revocation endpoint answered 401", authprovider.ErrUnavailable)

var gatewayActor = model.Actor{System: model.SystemGateway}

// hookMinter runs before ahead of each RevokeOffline it passes on to the
// fake: something another replica or a sign-in does while the provider is
// asked.
type hookMinter struct {
	*fakeMinter
	before func(offline string)
}

func (h hookMinter) RevokeOffline(ctx context.Context, offline string) error {
	if h.before != nil {
		h.before(offline)
	}
	return h.fakeMinter.RevokeOffline(ctx, offline)
}

// audits is every agent_access audit row, newest first.
func (f *fixture) audits() []store.AuditEvent {
	f.t.Helper()
	all, err := f.db.Audit().List(context.Background(), 1000)
	if err != nil {
		f.t.Fatal(err)
	}
	var out []store.AuditEvent
	for _, e := range all {
		if strings.HasPrefix(e.Action, "agent_access.") {
			out = append(out, e)
		}
	}
	return out
}

// gatewayRevokes counts the agent_access.revoke rows by system:gateway for
// person.
func gatewayRevokes(events []store.AuditEvent, person string) int {
	n := 0
	for _, e := range events {
		if e.Action == "agent_access.revoke" && e.Actor == model.SystemGateway && e.ObjectName == person {
			n++
		}
	}
	return n
}

// sealOther seals offline for person with another key: a value that does
// not open with the fixture's key.
func sealOther(t *testing.T, person, offline string) string {
	t.Helper()
	sealed, err := vault{key: newKey(t)}.seal(person, offline)
	if err != nil {
		t.Fatal(err)
	}
	return sealed
}

// expire moves the broker's clock past MaxAge for every row collected so far.
func (f *fixture) expire() { f.clock.add(maxAge + time.Hour) }

// Q75, Q79, Q73, Q102, Journey 4: what one sweep does with a live row,
// by its age and the provider's answer.
func TestSweepLiveRows(t *testing.T) {
	for _, tc := range []struct {
		name     string
		expired  bool
		opens    bool
		answer   []error // RevokeOffline's scripted answers; nil means no call is expected
		wantGone bool
		warns    int
		status   string // what the warning names
	}{
		{name: "past MaxAge, a 2xx", expired: true, opens: true, answer: []error{nil}, wantGone: true},
		{name: "within MaxAge", expired: false, opens: true},
		{name: "past MaxAge, does not open", expired: true, opens: false, wantGone: true},
		{name: "past MaxAge, unavailable", expired: true, opens: true, answer: []error{errDown}, warns: 1, status: "503"},
		{name: "past MaxAge, refused", expired: true, opens: true, answer: []error{errRefused}, warns: 1, status: "401"},
		{name: "past MaxAge, no revocation endpoint", expired: true, opens: true, answer: []error{errNoEndpoint}, wantGone: true, warns: 1, status: "no revocation endpoint"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureLogs(t)
			f := newFixture(t)
			var row store.OfflineToken
			if tc.opens {
				row = f.collect("ada", "off-ada")
			} else {
				if _, err := f.rows.Put(context.Background(), "ada", sealOther(t, "ada", "off-ada")); err != nil {
					t.Fatal(err)
				}
				row = f.row("ada")
			}
			if tc.expired {
				f.expire()
			}
			f.m.answerRevokes(tc.answer...)
			f.b.cache.put("ada", frames.Name, row.Gen, Issued{Token: "svc-ada", Expires: f.clock.now().Add(time.Hour)}, f.clock.now())

			n, err := f.b.Sweep(context.Background())
			if err != nil {
				t.Fatalf("Sweep = %v", err)
			}
			want := 0
			if tc.wantGone {
				want = 1
			}
			if n != want {
				t.Errorf("Sweep = %d, want %d", n, want)
			}
			calls := f.m.revokeCalls()
			if len(calls) != len(tc.answer) || len(calls) == 1 && calls[0] != "off-ada" {
				t.Errorf("RevokeOffline calls %q, want %d with the stored token", calls, len(tc.answer))
			}
			_, gerr := f.rows.Get(context.Background(), "ada")
			if gone := errors.Is(gerr, store.ErrNotFound); gone != tc.wantGone {
				t.Errorf("row gone = %v (%v), want %v", gone, gerr, tc.wantGone)
			}
			ev := f.audits()
			if got := gatewayRevokes(ev, "ada"); got != want || len(ev) != want {
				t.Errorf("%d agent_access rows, %d agent_access.revoke as system:gateway; want %d", len(ev), got, want)
			}
			if f.cached("ada") == tc.wantGone {
				t.Errorf("cached = %v; want the entries dropped only when the row went", f.cached("ada"))
			}
			warns := warnLines(logs)
			if len(warns) != tc.warns {
				t.Fatalf("%d warnings, want %d: %q", len(warns), tc.warns, warns)
			}
			if tc.warns == 1 && !strings.Contains(warns[0], tc.status) {
				t.Errorf("the warning %q does not name %q", warns[0], tc.status)
			}
			if n := len(f.waiting()); n != 0 {
				t.Errorf("%d waiting revocations, want none", n)
			}
			noSecretIn(t, "logs", logs.String(), "off-ada", row.Sealed, "svc-ada")
			noSecretIn(t, "audit rows", fmt.Sprintf("%+v", ev), "off-ada", row.Sealed)
		})
	}
}

// Q79: a row kept because the provider could not be asked is deleted by
// the next sweep once the provider answers.
func TestSweepKeptRowGoesNextRun(t *testing.T) {
	for _, tc := range []struct {
		name  string
		first error
	}{
		{"unavailable", errDown},
		{"refused", errRefused},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.collect("ada", "off-ada")
			f.expire()
			f.m.answerRevokes(tc.first, nil)
			if n, err := f.b.Sweep(context.Background()); err != nil || n != 0 {
				t.Fatalf("first Sweep = %d, %v; want 0, nil", n, err)
			}
			if n := len(f.audits()); n != 0 {
				t.Fatalf("%d audit rows after a kept row, want 0", n)
			}
			if n, err := f.b.Sweep(context.Background()); err != nil || n != 1 {
				t.Fatalf("second Sweep = %d, %v; want 1, nil", n, err)
			}
			if f.stored("ada") != "" {
				t.Error("the row is still there after the provider answered")
			}
			if got := gatewayRevokes(f.audits(), "ada"); got != 1 {
				t.Errorf("%d agent_access.revoke rows, want 1", got)
			}
			if got := f.m.revokeCalls(); len(got) != 2 || got[0] != "off-ada" || got[1] != "off-ada" {
				t.Errorf("RevokeOffline calls %q, want the token twice", got)
			}
		})
	}
}

// Q75: a sign-in that replaces the row between the sweep's read and its
// delete keeps the new row, and no audit row is written.
func TestSweepKeepsARowASignInReplaced(t *testing.T) {
	f := newFixture(t)
	f.collect("ada", "off-ada")
	f.expire()
	h := hookMinter{fakeMinter: f.m, before: func(string) {
		if err := f.b.Keep(context.Background(), "ada", "off-ada-2"); err != nil {
			t.Error(err)
		}
	}}
	b := f.broker(f.key, h, f.clock)
	f.m.answerRevokes(nil)
	n, err := b.Sweep(context.Background())
	if err != nil || n != 0 {
		t.Fatalf("Sweep = %d, %v; want 0, nil", n, err)
	}
	if got := f.stored("ada"); got != "off-ada-2" {
		t.Errorf("stored %q, want the new sign-in's token", got)
	}
	if n := len(f.audits()); n != 0 {
		t.Errorf("%d audit rows, want 0", n)
	}
}

// Q75: two replicas sweeping one row write one audit row: the second's
// DeleteGen finds the row gone.
func TestSweepTwoReplicasOneAuditRow(t *testing.T) {
	f := newFixture(t)
	f.collect("ada", "off-ada")
	f.expire()
	h := hookMinter{fakeMinter: f.m, before: func(string) {
		if n, err := f.b.Sweep(context.Background()); err != nil || n != 1 {
			t.Errorf("the first replica's Sweep = %d, %v; want 1, nil", n, err)
		}
	}}
	second := f.broker(f.key, h, f.clock)
	f.m.answerRevokes(nil, nil)
	n, err := second.Sweep(context.Background())
	if err != nil || n != 0 {
		t.Fatalf("the second replica's Sweep = %d, %v; want 0, nil", n, err)
	}
	if got := gatewayRevokes(f.audits(), "ada"); got != 1 {
		t.Errorf("%d agent_access.revoke rows, want 1", got)
	}
	if n, err := f.b.Sweep(context.Background()); err != nil || n != 0 {
		t.Errorf("a sweep after the row went = %d, %v; want 0 and no call", n, err)
	}
}

// Q87, Q94, Q95, Q96, Q102, Journey 4: waiting revocations, whatever their
// age, are sent and deleted without an audit row, or kept on
// ErrUnavailable and deleted by the next sweep; a value that does not open
// is deleted without a call; a live row within MaxAge stays.
func TestSweepWaitingRevocations(t *testing.T) {
	type setup func(t *testing.T, f *fixture) []string // the sealed values written
	revokeOnce := func(t *testing.T, f *fixture, person, offline string) string {
		t.Helper()
		r := f.collect(person, offline)
		if _, err := f.rows.MarkRevoking(context.Background(), actor, person); err != nil {
			t.Fatal(err)
		}
		return r.Sealed
	}
	for _, tc := range []struct {
		name   string
		setup  setup
		first  []error // the first sweep's answers
		second []error // the second sweep's answers; nil means no second sweep
		sent   []string
		gone1  int // Sweep's count, first run
		left1  int // waiting rows after the first run
		live   string
	}{
		{
			name:  "a revoke, sent and deleted",
			setup: func(t *testing.T, f *fixture) []string { return []string{revokeOnce(t, f, "ada", "off-ada")} },
			first: []error{nil}, sent: []string{"off-ada"}, gone1: 1,
		},
		{
			name:  "a revoke, no revocation endpoint",
			setup: func(t *testing.T, f *fixture) []string { return []string{revokeOnce(t, f, "ada", "off-ada")} },
			first: []error{errNoEndpoint}, sent: []string{"off-ada"}, gone1: 1,
		},
		{
			name:  "a revoke, unavailable then a 2xx",
			setup: func(t *testing.T, f *fixture) []string { return []string{revokeOnce(t, f, "ada", "off-ada")} },
			first: []error{errDown}, second: []error{nil}, sent: []string{"off-ada", "off-ada"}, gone1: 0, left1: 1,
		},
		{
			name: "revoke, sign in, revoke again, sign in again",
			setup: func(t *testing.T, f *fixture) []string {
				a := revokeOnce(t, f, "ada", "off-ada-1")
				b := revokeOnce(t, f, "ada", "off-ada-2")
				c := f.collect("ada", "off-ada-3")
				return []string{a, b, c.Sealed}
			},
			first: []error{nil, nil}, sent: []string{"off-ada-1", "off-ada-2"}, gone1: 2, live: "off-ada-3",
		},
		{
			name: "javo user remove, the person no longer in people",
			setup: func(t *testing.T, f *fixture) []string {
				r := f.collect("gone", "off-gone")
				if _, err := f.rows.MarkRevoking(context.Background(), model.Actor{System: model.SystemCLI}, "gone"); err != nil {
					t.Fatal(err)
				}
				return []string{r.Sealed}
			},
			first: []error{nil}, sent: []string{"off-gone"}, gone1: 1,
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
			gone1: 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureLogs(t)
			f := newFixture(t)
			sealed := tc.setup(t, f)
			// The clock is not moved: a live row is within MaxAge and stays.
			auditBefore := len(f.audits())
			f.m.answerRevokes(tc.first...)
			n, err := f.b.Sweep(context.Background())
			if err != nil || n != tc.gone1 {
				t.Fatalf("Sweep = %d, %v; want %d, nil", n, err, tc.gone1)
			}
			if got := len(f.waiting()); got != tc.left1 {
				t.Fatalf("%d waiting rows after the first sweep, want %d", got, tc.left1)
			}
			if tc.second != nil {
				f.m.answerRevokes(tc.second...)
				if n, err := f.b.Sweep(context.Background()); err != nil || n != 1 {
					t.Fatalf("second Sweep = %d, %v; want 1, nil", n, err)
				}
				if got := len(f.waiting()); got != 0 {
					t.Fatalf("%d waiting rows after the second sweep, want 0", got)
				}
			}
			if got := f.m.revokeCalls(); fmt.Sprint(got) != fmt.Sprint(tc.sent) {
				t.Errorf("RevokeOffline calls %q, want %q", got, tc.sent)
			}
			if got := len(f.audits()); got != auditBefore {
				t.Errorf("%d audit rows after the sweeps, want the %d the revokes wrote", got, auditBefore)
			}
			if tc.live != "" {
				if got := f.stored("ada"); got != tc.live {
					t.Errorf("live row %q, want %q kept", got, tc.live)
				}
			}
			noSecretIn(t, "logs", logs.String(), append(sealed, "off-ada", "off-ada-1", "off-ada-2", "off-ada-3", "off-gone")...)
		})
	}
}

// Q75: waiting revocations of any age go: one requested long before the
// clock's now and one requested just now.
func TestSweepWaitingAnyAge(t *testing.T) {
	f := newFixture(t)
	f.collect("ada", "off-ada")
	if _, err := f.rows.MarkRevoking(context.Background(), actor, "ada"); err != nil {
		t.Fatal(err)
	}
	f.clock.add(365 * 24 * time.Hour)
	f.collect("bob", "off-bob")
	if _, err := f.rows.MarkRevoking(context.Background(), actor, "bob"); err != nil {
		t.Fatal(err)
	}
	f.m.answerRevokes(nil, nil)
	if n, err := f.b.Sweep(context.Background()); err != nil || n != 2 {
		t.Fatalf("Sweep = %d, %v; want 2, nil", n, err)
	}
	if n := len(f.waiting()); n != 0 {
		t.Errorf("%d waiting rows, want 0", n)
	}
}

// Q106: RunJanitor sweeps once first after it starts, then every every,
// and returns when its context ends. A nil broker returns at once.
func TestRunJanitor(t *testing.T) {
	f := newFixture(t)
	const first, every = 60 * time.Millisecond, 150 * time.Millisecond
	sweeps := make(chan time.Time, 10)
	h := hookMinter{fakeMinter: f.m, before: func(string) { sweeps <- time.Now() }}
	b := f.broker(f.key, h, f.clock)
	// Each sweep finds one waiting row and is told the provider is down,
	// so the row stays and every sweep makes exactly one call.
	f.collect("ada", "off-ada")
	if _, err := f.rows.MarkRevoking(context.Background(), actor, "ada"); err != nil {
		t.Fatal(err)
	}
	f.m.answerRevokes(errDown, errDown, errDown)

	ctx, cancel := context.WithCancel(context.Background())
	start := time.Now()
	done := make(chan struct{})
	go func() {
		b.RunJanitor(ctx, first, every)
		close(done)
	}()
	var at []time.Time
	for len(at) < 3 {
		select {
		case s := <-sweeps:
			at = append(at, s)
		case <-time.After(5 * time.Second):
			t.Fatalf("%d sweeps in 5s, want 3", len(at))
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("RunJanitor did not return when its context ended")
	}
	if d := at[0].Sub(start); d < first || d >= first+every {
		t.Errorf("first sweep %v after start, want %v (before the first interval passes)", d, first)
	}
	for i := 1; i < len(at); i++ {
		if d := at[i].Sub(at[i-1]); d < every-10*time.Millisecond {
			t.Errorf("sweep %d came %v after the one before, want about %v", i, d, every)
		}
	}
	select {
	case <-sweeps:
		t.Error("a sweep ran after the context ended")
	case <-time.After(every + 50*time.Millisecond):
	}

	var nb *Broker
	nb.RunJanitor(context.Background(), time.Millisecond, time.Millisecond)
	if n, err := nb.Sweep(context.Background()); n != 0 || err != nil {
		t.Errorf("Sweep on a nil broker = %d, %v", n, err)
	}
}
