package store_test

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"sync"
	"testing"
	"time"

	"github.com/nebari-dev/javo/internal/model"
	"github.com/nebari-dev/javo/internal/store"
	"github.com/nebari-dev/javo/internal/store/storetest"
)

// A person's lock key is the same on every call and every replica: FNV-1a
// over a fixed prefix and the name.
func TestPersonLockKeyIsStable(t *testing.T) {
	t.Parallel()
	fnv1a := func(s string) int64 {
		h := fnv.New64a()
		_, _ = h.Write([]byte(s))
		return int64(h.Sum64())
	}
	tests := []struct {
		name   string
		person string
		want   int64 // 0: only checked against the prefixed hash
	}{
		{name: "a plain name has a pinned key", person: "alice", want: 6798124447958868665},
		{name: "the empty name has a pinned key", person: "", want: 251618083271498607},
		{name: "a name with spaces", person: "bob smith"},
		{name: "a name with non-ASCII letters", person: "zoë"},
		{name: "an email-shaped name", person: "carol@example.org"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := store.PersonLockKey(tt.person)
			if again := store.PersonLockKey(tt.person); again != got {
				t.Fatalf("key %d then %d", got, again)
			}
			if want := fnv1a("javo person offline tokens" + tt.person); got != want {
				t.Errorf("key %d, want %d (FNV-1a of the prefix and the name)", got, want)
			}
			if got == fnv1a(tt.person) {
				t.Errorf("key %d is the bare name's hash: no prefix", got)
			}
			if tt.want != 0 && got != tt.want {
				t.Errorf("key %d, want %d", got, tt.want)
			}
		})
	}
	if store.PersonLockKey("alice") == store.PersonLockKey("bob") {
		t.Error("alice and bob share a key")
	}
}

// On Postgres a write for a person waits for whoever holds that person's
// advisory lock, and a write for another person does not.
func TestPersonLockWaitsForTheHolder(t *testing.T) {
	t.Parallel()
	if storetest.Engine() != store.EnginePostgres {
		t.Skip("the advisory lock is Postgres only; SQLite's write transactions are already serial")
	}
	ctx := context.Background()
	s := storetest.New(t)

	holder, err := s.DB().Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close()
	if _, err := holder.ExecContext(ctx, "SELECT pg_advisory_lock($1)", store.PersonLockKey("alice")); err != nil {
		t.Fatal(err)
	}

	aliceDone := make(chan error, 1)
	go func() { aliceDone <- s.MutatePerson(ctx, "alice", func() error { return nil }) }()

	bobDone := make(chan error, 1)
	go func() { bobDone <- s.MutatePerson(ctx, "bob", func() error { return nil }) }()
	select {
	case err := <-bobDone:
		if err != nil {
			t.Fatalf("bob: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("bob's write waited on alice's lock")
	}

	select {
	case err := <-aliceDone:
		t.Fatalf("alice's write finished while her lock was held (err %v)", err)
	case <-time.After(300 * time.Millisecond):
	}

	if _, err := holder.ExecContext(ctx, "SELECT pg_advisory_unlock($1)", store.PersonLockKey("alice")); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-aliceDone:
		if err != nil {
			t.Fatalf("alice: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("alice's write still waits after the lock was released")
	}
}

// A person's write runs its function and commits on both engines, and an
// error from the function rolls it back.
func TestMutatePersonRunsTheWrite(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tests := []struct {
		name    string
		fnErr   error
		wantErr bool
	}{
		{name: "a write that succeeds returns nil"},
		{name: "a write that fails returns its error", fnErr: context.Canceled, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := storetest.New(t)
			ran := false
			err := s.MutatePerson(ctx, "alice", func() error { ran = true; return tt.fnErr })
			if !ran {
				t.Fatal("the write's function did not run")
			}
			if (err != nil) != tt.wantErr {
				t.Fatalf("err %v, want error %v", err, tt.wantErr)
			}
		})
	}
}

// The lease clock is the database's now, in Unix milliseconds.
func TestLeaseClockIsTheDatabaseNowInMillis(t *testing.T) {
	t.Parallel()
	s := storetest.New(t)
	got, err := s.DBNowMillis(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if d := got - time.Now().UnixMilli(); d < -1000 || d > 1000 {
		t.Errorf("database now %d is %d ms from Go's now", got, d)
	}
}

// Migration 28 adds the offline token tables, and its Down removes them.
func TestMigration00028(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := storetest.Open(t, storetest.Config(t))
	tables := []string{"person_offline_tokens", "person_offline_revocations", "person_agent_blocks"}
	exists := func(table string) bool {
		var n int
		return s.DB().QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&n) == nil
	}

	if err := s.MigrateTo(ctx, 27); err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		if exists(table) {
			t.Errorf("%s exists before migration 28", table)
		}
	}

	if err := s.MigrateTo(ctx, 28); err != nil {
		t.Fatal(err)
	}
	inserts := []struct {
		name  string
		query string
		args  []any
	}{
		{name: "a token row without a lease", query: `INSERT INTO person_offline_tokens (person, sealed, rev, gen, collected_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			args: []any{"alice", "v1.x", "rev-1", "gen-1", int64(1), int64(2)}},
		{name: "a waiting revocation", query: `INSERT INTO person_offline_revocations (id, gen, person, sealed, requested_at) VALUES (?, ?, ?, ?, ?)`,
			args: []any{"id-1", "gen-1", "alice", "v1.x", int64(3)}},
		{name: "a second waiting revocation with the same gen", query: `INSERT INTO person_offline_revocations (id, gen, person, sealed, requested_at) VALUES (?, ?, ?, ?, ?)`,
			args: []any{"id-2", "gen-1", "alice", "v1.y", int64(4)}},
		{name: "a block", query: `INSERT INTO person_agent_blocks (person, blocked_by, blocked_at) VALUES (?, ?, ?)`,
			args: []any{"alice", "admin", int64(5)}},
	}
	for _, in := range inserts {
		storetest.Exec(t, s, in.query, in.args...)
	}
	var lease int64
	if err := s.DB().QueryRowContext(ctx, "SELECT refreshing_until FROM person_offline_tokens").Scan(&lease); err != nil {
		t.Fatal(err)
	}
	if lease != 0 {
		t.Errorf("refreshing_until %d, want the default 0", lease)
	}
	var waiting int
	if err := s.DB().QueryRowContext(ctx, "SELECT COUNT(*) FROM person_offline_revocations").Scan(&waiting); err != nil {
		t.Fatal(err)
	}
	if waiting != 2 {
		t.Errorf("%d waiting revocations, want 2", waiting)
	}

	if err := s.MigrateDownTo(ctx, 27); err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		if exists(table) {
			t.Errorf("%s exists after migration 28's Down", table)
		}
	}
}

// waiting is the person's rows in person_offline_revocations, read straight
// from the table (Revoking is a later slice's).
type waitingRow struct{ id, gen, sealed string }

func waitingFor(t *testing.T, s *store.Store, person string) []waitingRow {
	t.Helper()
	q := "SELECT id, gen, sealed FROM person_offline_revocations WHERE person = ? ORDER BY id"
	if storetest.Engine() == store.EnginePostgres {
		q = "SELECT id, gen, sealed FROM person_offline_revocations WHERE person = $1 ORDER BY id"
	}
	rows, err := s.DB().QueryContext(ctx, q, person)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []waitingRow
	for rows.Next() {
		var w waitingRow
		if err := rows.Scan(&w.id, &w.gen, &w.sealed); err != nil {
			t.Fatal(err)
		}
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// lastAudit is the newest audit row, or the zero event when there is none.
func lastAudit(t *testing.T, s *store.Store) store.AuditEvent {
	t.Helper()
	events, err := s.Audit().List(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) == 0 {
		return store.AuditEvent{}
	}
	return events[0]
}

func putToken(t *testing.T, s *store.Store, person, sealed string) store.OfflineToken {
	t.Helper()
	if _, err := s.OfflineTokens().Put(ctx, person, sealed); err != nil {
		t.Fatalf("Put(%s): %v", person, err)
	}
	tok, err := s.OfflineTokens().Get(ctx, person)
	if err != nil {
		t.Fatalf("Get(%s): %v", person, err)
	}
	return tok
}

var admin = model.Actor{Person: "admin"}

// Put stores exactly the value it was given with a new rev and a new gen,
// and Get answers it; a person with no row is ErrNotFound.
func TestOfflineTokensPutStoresTheValueGiven(t *testing.T) {
	t.Parallel()
	s := storetest.New(t)
	if _, err := s.OfflineTokens().Get(ctx, "alice"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("Get before any Put = %v, want ErrNotFound", err)
	}
	before := time.Now().Add(-time.Second)
	first := putToken(t, s, "alice", "v1.first")
	if first.Person != "alice" || first.Sealed != "v1.first" || first.Rev == "" || first.Gen == "" {
		t.Fatalf("first row %+v", first)
	}
	if first.CollectedAt.Before(before) || !first.CollectedAt.Equal(first.UpdatedAt) {
		t.Errorf("collected %v, updated %v", first.CollectedAt, first.UpdatedAt)
	}
	if first.RefreshingUntil.After(time.Now()) {
		t.Errorf("a new row has a lease until %v", first.RefreshingUntil)
	}
	second := putToken(t, s, "alice", "v1.second")
	if second.Sealed != "v1.second" || second.Rev == first.Rev || second.Gen == first.Gen {
		t.Fatalf("second Put kept the rev or gen: %+v after %+v", second, first)
	}
	if n := auditCount(t, s); n != 0 {
		t.Errorf("%d audit rows after collections, want 0", n)
	}
}

// Rotate is a compare-and-swap on rev: it writes a new rev and keeps the gen;
// a stale rev is ErrConflict and a person with no row is ErrNotFound.
func TestOfflineTokensRotate(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		staleOf bool // rotate with a rev that is no longer the row's
		deleted bool // delete the row first
		wantErr error
	}{
		{name: "rotating with the row's rev writes a new rev and keeps the gen"},
		{name: "rotating with an old rev is a conflict", staleOf: true, wantErr: store.ErrConflict},
		{name: "rotating after a delete is not found", deleted: true, wantErr: store.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := storetest.New(t)
			tok := putToken(t, s, "alice", "v1.a")
			rev := tok.Rev
			if tt.staleOf {
				newRev, err := s.OfflineTokens().Rotate(ctx, "alice", tok.Rev, "v1.b")
				if err != nil {
					t.Fatal(err)
				}
				tok.Rev, tok.Sealed = newRev, "v1.b"
			}
			if tt.deleted {
				if _, err := s.OfflineTokens().Delete(ctx, admin, "alice"); err != nil {
					t.Fatal(err)
				}
			}
			newRev, err := s.OfflineTokens().Rotate(ctx, "alice", rev, "v1.c")
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Rotate = %q, %v; want %v", newRev, err, tt.wantErr)
			}
			got, gerr := s.OfflineTokens().Get(ctx, "alice")
			if tt.deleted {
				if !errors.Is(gerr, store.ErrNotFound) {
					t.Fatalf("Get after a refused rotate of a deleted row = %+v, %v", got, gerr)
				}
				return
			}
			if gerr != nil {
				t.Fatal(gerr)
			}
			if tt.wantErr != nil {
				if got.Rev != tok.Rev || got.Sealed != tok.Sealed {
					t.Errorf("a refused rotate changed the row: %+v", got)
				}
				return
			}
			if newRev == "" || newRev == rev || got.Rev != newRev || got.Sealed != "v1.c" || got.Gen != tok.Gen {
				t.Errorf("after Rotate: new rev %q, row %+v; first %+v", newRev, got, tok)
			}
			if !got.CollectedAt.Equal(tok.CollectedAt) {
				t.Errorf("Rotate moved collected_at from %v to %v", tok.CollectedAt, got.CollectedAt)
			}
		})
	}
}

// Rotate clears the refresh lease as it writes the new rev.
func TestOfflineTokensRotateClearsTheLease(t *testing.T) {
	t.Parallel()
	s := storetest.New(t)
	tok := putToken(t, s, "alice", "v1.a")
	storetest.Exec(t, s, "UPDATE person_offline_tokens SET refreshing_until = ? WHERE person = ?", time.Now().Add(time.Hour).UnixMilli(), "alice")
	if got, _ := s.OfflineTokens().Get(ctx, "alice"); !got.RefreshingUntil.After(time.Now()) {
		t.Fatalf("the lease was not set: %+v", got)
	}
	if _, err := s.OfflineTokens().Rotate(ctx, "alice", tok.Rev, "v1.b"); err != nil {
		t.Fatal(err)
	}
	got, err := s.OfflineTokens().Get(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if got.RefreshingUntil.UnixMilli() != 0 {
		t.Errorf("lease %v after Rotate, want cleared", got.RefreshingUntil)
	}
}

// A delete and a new collection give a new rev and a new gen, so neither
// repeats for a person.
func TestOfflineTokensRecollectAfterDeleteHasNewRevAndGen(t *testing.T) {
	t.Parallel()
	s := storetest.New(t)
	first := putToken(t, s, "alice", "v1.a")
	if ok, err := s.OfflineTokens().Delete(ctx, admin, "alice"); err != nil || !ok {
		t.Fatalf("Delete = %v, %v", ok, err)
	}
	second := putToken(t, s, "alice", "v1.a")
	if second.Rev == first.Rev || second.Gen == first.Gen {
		t.Errorf("re-collection kept rev or gen: %+v then %+v", first, second)
	}
}

// Delete writes agent_access.revoke in its transaction when a row went, and
// nothing when there was none; DeleteRev deletes only the row with that rev
// and is never audited.
func TestOfflineTokensDelete(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		put       bool
		byRev     string // "" Delete; "row" DeleteRev with the row's rev; else that rev
		want      bool
		wantAudit bool
	}{
		{name: "deleting a row audits the revoke", put: true, want: true, wantAudit: true},
		{name: "deleting when there is no row answers false and audits nothing"},
		{name: "deleting by the row's rev deletes it without an audit row", put: true, byRev: "row", want: true},
		{name: "deleting by another rev leaves the row", put: true, byRev: "other"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := storetest.New(t)
			var tok store.OfflineToken
			if tt.put {
				tok = putToken(t, s, "alice", "v1.a")
			}
			var got bool
			var err error
			switch tt.byRev {
			case "":
				got, err = s.OfflineTokens().Delete(ctx, admin, "alice")
			case "row":
				got, err = s.OfflineTokens().DeleteRev(ctx, "alice", tok.Rev)
			default:
				got, err = s.OfflineTokens().DeleteRev(ctx, "alice", tt.byRev)
			}
			if err != nil || got != tt.want {
				t.Fatalf("delete = %v, %v; want %v", got, err, tt.want)
			}
			_, gerr := s.OfflineTokens().Get(ctx, "alice")
			if stillThere := gerr == nil; stillThere != (tt.put && !tt.want) {
				t.Errorf("row there after delete: %v (Get err %v)", stillThere, gerr)
			}
			n := auditCount(t, s)
			if !tt.wantAudit {
				if n != 0 {
					t.Errorf("%d audit rows, want 0", n)
				}
				return
			}
			e := lastAudit(t, s)
			if n != 1 || e.Action != "agent_access.revoke" || e.ObjectKind != "person" || e.ObjectName != "alice" || e.Actor != "admin" {
				t.Errorf("%d audit rows, newest %+v", n, e)
			}
		})
	}
}

// List answers every live row, and Expired only those collected before the
// time given.
func TestOfflineTokensListAndExpired(t *testing.T) {
	t.Parallel()
	s := storetest.New(t)
	old := time.Now().Add(-48 * time.Hour)
	for _, p := range []string{"alice", "bob", "carol"} {
		putToken(t, s, p, "v1."+p)
	}
	storetest.Exec(t, s, "UPDATE person_offline_tokens SET collected_at = ? WHERE person = ?", old.UnixMilli(), "bob")
	// A waiting row is not a live token: neither List nor Expired answers it.
	if _, _, err := s.OfflineTokens().Block(ctx, admin, "carol"); err != nil {
		t.Fatal(err)
	}
	names := func(toks []store.OfflineToken) []string {
		var out []string
		for _, tok := range toks {
			out = append(out, tok.Person)
		}
		return out
	}
	tests := []struct {
		name string
		call func() ([]store.OfflineToken, error)
		want []string
	}{
		{name: "List answers every live row", call: func() ([]store.OfflineToken, error) { return s.OfflineTokens().List(ctx) },
			want: []string{"alice", "bob"}},
		{name: "Expired answers rows collected before the time", call: func() ([]store.OfflineToken, error) {
			return s.OfflineTokens().Expired(ctx, time.Now().Add(-24*time.Hour))
		}, want: []string{"bob"}},
		{name: "Expired before the oldest collection answers none", call: func() ([]store.OfflineToken, error) {
			return s.OfflineTokens().Expired(ctx, old.Add(-time.Hour))
		}},
		{name: "Expired at the oldest collection answers none: before is strict", call: func() ([]store.OfflineToken, error) {
			return s.OfflineTokens().Expired(ctx, time.UnixMilli(old.UnixMilli()))
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.call()
			if err != nil {
				t.Fatal(err)
			}
			if fmt.Sprint(names(got)) != fmt.Sprint(tt.want) {
				t.Errorf("got %v, want %v", names(got), tt.want)
			}
			for _, tok := range got {
				if tok.Sealed != "v1."+tok.Person || tok.Rev == "" || tok.Gen == "" {
					t.Errorf("row %+v", tok)
				}
			}
		})
	}
}

// DeleteGen deletes and audits only when the gen is the row's; after a Put
// replaced the row, or another caller deleted it, it answers false with no
// audit row.
func TestOfflineTokensDeleteGen(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		after func(t *testing.T, s *store.Store)
		want  bool
	}{
		{name: "the row's gen deletes it and audits the revoke", want: true},
		{name: "a gen a Put replaced deletes nothing", after: func(t *testing.T, s *store.Store) { putToken(t, s, "alice", "v1.b") }},
		{name: "a row another caller deleted answers false", after: func(t *testing.T, s *store.Store) {
			if _, err := s.OfflineTokens().DeleteRev(ctx, "alice", mustGet(t, s, "alice").Rev); err != nil {
				t.Fatal(err)
			}
		}},
	}
	janitor := model.Actor{System: "gateway"}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := storetest.New(t)
			gen := putToken(t, s, "alice", "v1.a").Gen
			if tt.after != nil {
				tt.after(t, s)
			}
			got, err := s.OfflineTokens().DeleteGen(ctx, janitor, "alice", gen)
			if err != nil || got != tt.want {
				t.Fatalf("DeleteGen = %v, %v; want %v", got, err, tt.want)
			}
			n := auditCount(t, s)
			if !tt.want {
				if n != 0 {
					t.Errorf("%d audit rows, want 0", n)
				}
				return
			}
			if _, err := s.OfflineTokens().Get(ctx, "alice"); !errors.Is(err, store.ErrNotFound) {
				t.Errorf("Get after DeleteGen = %v", err)
			}
			e := lastAudit(t, s)
			if n != 1 || e.Action != "agent_access.revoke" || e.ObjectName != "alice" || e.Actor != "gateway" || e.Via != "system" {
				t.Errorf("%d audit rows, newest %+v", n, e)
			}
		})
	}
}

func mustGet(t *testing.T, s *store.Store, person string) store.OfflineToken {
	t.Helper()
	tok, err := s.OfflineTokens().Get(ctx, person)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// Block sets the block, moves the live row into person_offline_revocations
// unchanged with a new id, and audits agent_access.revoke, together; with no
// live row it still sets the block and audits.
func TestOfflineTokensBlock(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		put       bool
		wantMoved bool
	}{
		{name: "blocking a person with a token moves the token", put: true, wantMoved: true},
		{name: "blocking a person with no token moves nothing and still audits"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := storetest.New(t)
			var tok store.OfflineToken
			if tt.put {
				tok = putToken(t, s, "alice", "v1.AbC+/= byte for byte")
			}
			moved, ok, err := s.OfflineTokens().Block(ctx, admin, "alice")
			if err != nil || ok != tt.wantMoved {
				t.Fatalf("Block = %+v, %v, %v; want moved %v", moved, ok, err, tt.wantMoved)
			}
			if blocked, err := s.OfflineTokens().Blocked(ctx, "alice"); err != nil || !blocked {
				t.Fatalf("Blocked = %v, %v", blocked, err)
			}
			if _, err := s.OfflineTokens().Get(ctx, "alice"); !errors.Is(err, store.ErrNotFound) {
				t.Errorf("Get after Block = %v, want ErrNotFound", err)
			}
			waiting := waitingFor(t, s, "alice")
			if !tt.wantMoved {
				if len(waiting) != 0 || moved != (store.OfflineRevocation{}) {
					t.Errorf("moved %+v, waiting %+v; want none", moved, waiting)
				}
			} else {
				want := waitingRow{id: moved.ID, gen: tok.Gen, sealed: tok.Sealed}
				if len(waiting) != 1 || waiting[0] != want {
					t.Errorf("waiting %+v, want [%+v]", waiting, want)
				}
				if moved.ID == "" || moved.ID == tok.Rev || moved.ID == tok.Gen || moved.Person != "alice" ||
					moved.Gen != tok.Gen || moved.Sealed != tok.Sealed || moved.RequestedAt.IsZero() {
					t.Errorf("moved %+v from %+v", moved, tok)
				}
				if _, err := s.OfflineTokens().Rotate(ctx, "alice", tok.Rev, "v1.b"); !errors.Is(err, store.ErrNotFound) {
					t.Errorf("Rotate after Block = %v, want ErrNotFound", err)
				}
			}
			e := lastAudit(t, s)
			if n := auditCount(t, s); n != 1 || e.Action != "agent_access.revoke" || e.ObjectKind != "person" || e.ObjectName != "alice" || e.Actor != "admin" {
				t.Errorf("%d audit rows, newest %+v", n, e)
			}
		})
	}
}

// A Put for a blocked person writes no live row, adds one waiting row holding
// exactly the value given with a new gen and id, answers it with ErrBlocked
// and writes no audit row; after Unblock a Put stores a live row again.
func TestOfflineTokensPutForABlockedPerson(t *testing.T) {
	t.Parallel()
	s := storetest.New(t)
	if _, _, err := s.OfflineTokens().Block(ctx, admin, "alice"); err != nil {
		t.Fatal(err)
	}
	audits := auditCount(t, s)
	var gens []string
	for i, sealed := range []string{"v1.refused-1", "v1.refused-2"} {
		w, err := s.OfflineTokens().Put(ctx, "alice", sealed)
		if !errors.Is(err, store.ErrBlocked) {
			t.Fatalf("Put %d for a blocked person = %+v, %v; want ErrBlocked", i, w, err)
		}
		if w.ID == "" || w.Gen == "" || w.Person != "alice" || w.Sealed != sealed || w.RequestedAt.IsZero() {
			t.Errorf("waiting row %+v", w)
		}
		gens = append(gens, w.Gen)
		if _, err := s.OfflineTokens().Get(ctx, "alice"); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("Get after a refused Put = %v, want ErrNotFound", err)
		}
		waiting := waitingFor(t, s, "alice")
		if len(waiting) != i+1 || waiting[i] != (waitingRow{id: w.ID, gen: w.Gen, sealed: sealed}) {
			t.Errorf("waiting %+v after refused Put %d (%+v)", waiting, i, w)
		}
	}
	if gens[0] == gens[1] {
		t.Errorf("two refused collections share gen %s", gens[0])
	}
	if n := auditCount(t, s); n != audits {
		t.Errorf("%d audit rows after refused Puts, want %d", n, audits)
	}

	if ok, err := s.OfflineTokens().Unblock(ctx, admin, "alice"); err != nil || !ok {
		t.Fatalf("Unblock = %v, %v", ok, err)
	}
	if w, err := s.OfflineTokens().Put(ctx, "alice", "v1.allowed"); err != nil || w != (store.OfflineRevocation{}) {
		t.Fatalf("Put after Unblock = %+v, %v", w, err)
	}
	if got := mustGet(t, s, "alice"); got.Sealed != "v1.allowed" || got.Gen == gens[0] || got.Gen == gens[1] {
		t.Errorf("live row after Unblock %+v", got)
	}
	if n := len(waitingFor(t, s, "alice")); n != 2 {
		t.Errorf("%d waiting rows after a live Put, want the 2 refused ones kept", n)
	}
}

// Unblock audits agent_access.unblock only when a block went.
func TestOfflineTokensUnblock(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		blocked bool
		want    bool
	}{
		{name: "unblocking a blocked person audits the unblock", blocked: true, want: true},
		{name: "unblocking a person with no block answers false and audits nothing"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := storetest.New(t)
			if tt.blocked {
				if _, _, err := s.OfflineTokens().Block(ctx, admin, "alice"); err != nil {
					t.Fatal(err)
				}
			}
			before := auditCount(t, s)
			got, err := s.OfflineTokens().Unblock(ctx, admin, "alice")
			if err != nil || got != tt.want {
				t.Fatalf("Unblock = %v, %v; want %v", got, err, tt.want)
			}
			if blocked, err := s.OfflineTokens().Blocked(ctx, "alice"); err != nil || blocked {
				t.Errorf("Blocked after Unblock = %v, %v", blocked, err)
			}
			n := auditCount(t, s)
			if !tt.want {
				if n != before {
					t.Errorf("%d audit rows, want %d", n, before)
				}
				return
			}
			e := lastAudit(t, s)
			if n != before+1 || e.Action != "agent_access.unblock" || e.ObjectKind != "person" || e.ObjectName != "alice" || e.Actor != "admin" {
				t.Errorf("%d audit rows, newest %+v", n, e)
			}
		})
	}
}

// Blocked is per person.
func TestOfflineTokensBlockedIsPerPerson(t *testing.T) {
	t.Parallel()
	s := storetest.New(t)
	if _, _, err := s.OfflineTokens().Block(ctx, admin, "alice"); err != nil {
		t.Fatal(err)
	}
	for person, want := range map[string]bool{"alice": true, "bob": false} {
		if got, err := s.OfflineTokens().Blocked(ctx, person); err != nil || got != want {
			t.Errorf("Blocked(%s) = %v, %v; want %v", person, got, err, want)
		}
	}
	if w, err := s.OfflineTokens().Put(ctx, "bob", "v1.bob"); err != nil || w != (store.OfflineRevocation{}) {
		t.Errorf("Put for an unblocked person = %+v, %v", w, err)
	}
}

// Two Puts for one person at once both succeed and leave exactly one live
// row, the one the later commit wrote: its value and a gen neither earlier.
func TestOfflineTokensConcurrentPutsLeaveOneRow(t *testing.T) {
	t.Parallel()
	s := storetest.New(t)
	for i := range 20 {
		person := fmt.Sprintf("p%d", i)
		start := make(chan struct{})
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for j := range 2 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, errs[j] = s.OfflineTokens().Put(ctx, person, fmt.Sprintf("v1.%d", j))
			}()
		}
		close(start)
		wg.Wait()
		for j, err := range errs {
			if err != nil {
				t.Fatalf("%s: Put %d = %v", person, j, err)
			}
		}
		live, err := s.OfflineTokens().List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var rows []store.OfflineToken
		for _, tok := range live {
			if tok.Person == person {
				rows = append(rows, tok)
			}
		}
		if len(rows) != 1 || (rows[0].Sealed != "v1.0" && rows[0].Sealed != "v1.1") {
			t.Fatalf("%s: live rows %+v, want one of the two values", person, rows)
		}
		// The row is whole: a Rotate with its rev succeeds and keeps its gen.
		if _, err := s.OfflineTokens().Rotate(ctx, person, rows[0].Rev, "v1.r"); err != nil {
			t.Fatalf("%s: Rotate of the surviving row = %v", person, err)
		}
		if got := mustGet(t, s, person); got.Gen != rows[0].Gen {
			t.Errorf("%s: gen %s after Rotate, want %s", person, got.Gen, rows[0].Gen)
		}
	}
}

// On Postgres, a sign-in's Put and an admin's Block for one person started
// together never leave a live row for the blocked person: either the Put
// commits first and the Block moves its row, or the Put sees the block and
// adds a waiting row (Q100, Q109). Either way the token waits exactly once.
func TestOfflineTokensPutRacingBlockNeverLeavesALiveRow(t *testing.T) {
	t.Parallel()
	if storetest.Engine() != store.EnginePostgres {
		t.Skip("Postgres only: SQLite's write transactions are serial")
	}
	s := storetest.New(t)
	for i := range 200 {
		person := fmt.Sprintf("p%d", i)
		sealed := "v1." + person
		start := make(chan struct{})
		var wg sync.WaitGroup
		var putErr, blockErr error
		var moved bool
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_, putErr = s.OfflineTokens().Put(ctx, person, sealed)
		}()
		go func() {
			defer wg.Done()
			<-start
			_, moved, blockErr = s.OfflineTokens().Block(ctx, admin, person)
		}()
		close(start)
		wg.Wait()
		if blockErr != nil || (putErr != nil && !errors.Is(putErr, store.ErrBlocked)) {
			t.Fatalf("%s: Put = %v, Block = %v", person, putErr, blockErr)
		}
		if _, err := s.OfflineTokens().Get(ctx, person); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("%s: a blocked person has a live row (Get err %v, Put %v)", person, err, putErr)
		}
		waiting := waitingFor(t, s, person)
		if len(waiting) != 1 || waiting[0].sealed != sealed {
			t.Fatalf("%s: waiting %+v, want the one token", person, waiting)
		}
		if moved == errors.Is(putErr, store.ErrBlocked) {
			t.Fatalf("%s: Block moved %v and Put answered %v: exactly one should hold the token", person, moved, putErr)
		}
	}
}

// On Postgres every write method that names a person takes the person's
// advisory lock before any statement of its own: while another connection
// holds the lock it waits without having touched the offline token tables,
// the same method for another person finishes at once, and it finishes once
// the lock is released.
func TestOfflineTokensWritesTakeThePersonLockFirst(t *testing.T) {
	t.Parallel()
	if storetest.Engine() != store.EnginePostgres {
		t.Skip("the advisory lock is Postgres only; SQLite's write transactions are already serial")
	}
	tests := []struct {
		name string
		seed func(t *testing.T, s *store.Store, person string) seeded
		call func(s *store.Store, person string, sd seeded) error
	}{
		{name: "Put", call: func(s *store.Store, p string, _ seeded) error {
			_, err := s.OfflineTokens().Put(ctx, p, "v1.x")
			return err
		}},
		{name: "Rotate", seed: seedToken, call: func(s *store.Store, p string, sd seeded) error {
			_, err := s.OfflineTokens().Rotate(ctx, p, sd.rev, "v1.y")
			return err
		}},
		{name: "Delete", seed: seedToken, call: func(s *store.Store, p string, _ seeded) error {
			_, err := s.OfflineTokens().Delete(ctx, admin, p)
			return err
		}},
		{name: "DeleteRev", seed: seedToken, call: func(s *store.Store, p string, sd seeded) error {
			_, err := s.OfflineTokens().DeleteRev(ctx, p, sd.rev)
			return err
		}},
		{name: "DeleteGen", seed: seedToken, call: func(s *store.Store, p string, sd seeded) error {
			_, err := s.OfflineTokens().DeleteGen(ctx, admin, p, sd.gen)
			return err
		}},
		{name: "Block", seed: seedToken, call: func(s *store.Store, p string, _ seeded) error {
			_, _, err := s.OfflineTokens().Block(ctx, admin, p)
			return err
		}},
		{name: "Unblock", seed: func(t *testing.T, s *store.Store, p string) seeded {
			if _, _, err := s.OfflineTokens().Block(ctx, admin, p); err != nil {
				t.Fatal(err)
			}
			return seeded{}
		}, call: func(s *store.Store, p string, _ seeded) error {
			_, err := s.OfflineTokens().Unblock(ctx, admin, p)
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := storetest.New(t)
			sd := map[string]seeded{}
			for _, p := range []string{"alice", "bob"} {
				if tt.seed != nil {
					sd[p] = tt.seed(t, s, p)
				}
			}

			holder, err := s.DB().Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer holder.Close()
			key := store.PersonLockKey("alice")
			if _, err := holder.ExecContext(ctx, "SELECT pg_advisory_lock($1)", key); err != nil {
				t.Fatal(err)
			}

			aliceDone := make(chan error, 1)
			go func() { aliceDone <- tt.call(s, "alice", sd["alice"]) }()

			// Wait until alice's write is queued on the advisory lock.
			deadline := time.Now().Add(5 * time.Second)
			for {
				var waiting int
				if err := holder.QueryRowContext(ctx, `SELECT COUNT(*) FROM pg_locks
					WHERE locktype = 'advisory' AND NOT granted
					AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`).Scan(&waiting); err != nil {
					t.Fatal(err)
				}
				if waiting > 0 {
					break
				}
				select {
				case err := <-aliceDone:
					t.Fatalf("alice's write finished while her lock was held (err %v)", err)
				default:
				}
				if time.Now().After(deadline) {
					t.Fatal("alice's write never waited on the advisory lock")
				}
				time.Sleep(10 * time.Millisecond)
			}
			// While it waits it holds no lock on the offline token tables: it
			// ran no statement on them before taking the person's lock.
			var touched int
			if err := holder.QueryRowContext(ctx, `SELECT COUNT(*) FROM pg_locks
				WHERE locktype = 'relation' AND pid <> pg_backend_pid()
				AND database = (SELECT oid FROM pg_database WHERE datname = current_database())
				AND relation IN (SELECT oid FROM pg_class WHERE relname IN
					('person_offline_tokens', 'person_offline_revocations', 'person_agent_blocks', 'audit_events'))`).Scan(&touched); err != nil {
				t.Fatal(err)
			}
			if touched != 0 {
				t.Errorf("alice's write holds %d table locks while it waits for the person lock: a statement ran first", touched)
			}

			bobDone := make(chan error, 1)
			go func() { bobDone <- tt.call(s, "bob", sd["bob"]) }()
			select {
			case err := <-bobDone:
				if err != nil {
					t.Fatalf("bob: %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("bob's write waited on alice's lock")
			}

			if _, err := holder.ExecContext(ctx, "SELECT pg_advisory_unlock($1)", key); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-aliceDone:
				if err != nil {
					t.Fatalf("alice: %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("alice's write still waits after the lock was released")
			}
		})
	}
}

// seeded is what a lock test reads from the row it put first.
type seeded struct{ rev, gen string }

func seedToken(t *testing.T, s *store.Store, person string) seeded {
	t.Helper()
	tok := putToken(t, s, person, "v1."+person)
	return seeded{tok.Rev, tok.Gen}
}
