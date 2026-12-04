package backup_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nebari-dev/javo/internal/backup"
	"github.com/nebari-dev/javo/internal/backup/restic/restictest"
	"github.com/nebari-dev/javo/internal/model"
	"github.com/nebari-dev/javo/internal/reasons"
	"github.com/nebari-dev/javo/internal/store"
	"github.com/nebari-dev/javo/internal/store/storetest"
)

var ctx = context.Background()

func dbFile(t *testing.T, dir, name, body string) string {
	t.Helper()
	f := filepath.Join(dir, name)
	if err := os.WriteFile(f, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

// Each backup file is copied to the bucket, only the newest Keep copies
// stay there, and the outcome is recorded for the Backups page.
func TestDatabaseCopiesGoToTheBucketAndAreRecorded(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	repo := restictest.New(t, "pw")
	at := time.Date(2026, 11, 2, 3, 0, 0, 0, time.UTC)
	c := backup.DatabaseCopier{Repo: repo, Facts: db.Facts(), Keep: 2, Now: func() time.Time { return at }, Dest: "s3://b/javo/database"}

	if _, ok, err := backup.LastDatabaseCopy(ctx, db.Facts()); err != nil || ok {
		t.Fatalf("before any copy: %v, %v", ok, err)
	}
	dir := t.TempDir()
	for _, name := range []string{"javo-1.db", "javo-2.db", "javo-3.db"} {
		if err := c.Copy(ctx, dbFile(t, dir, name, "body of "+name)); err != nil {
			t.Fatal(err)
		}
	}
	got, ok, err := backup.LastDatabaseCopy(ctx, db.Facts())
	if err != nil || !ok || got.File != "javo-3.db" || got.Snapshot == "" || !got.At.Equal(at) || got.Reason != "" {
		t.Fatalf("last copy = %+v, %v, %v", got, ok, err)
	}
	// What the run's log says about it: real numbers from the file and restic.
	if got.Size != int64(len("body of javo-3.db")) || got.Uploaded == 0 || got.Took <= 0 || got.Kept != 2 || got.Removed != 1 || got.Dest != "s3://b/javo/database" {
		t.Fatalf("copy details = %+v", got)
	}
	copies, err := c.List(ctx)
	if err != nil || len(copies) != 2 || copies[0].File() != "javo-3.db" {
		t.Fatalf("copies in the bucket: %+v, %v", copies, err)
	}
	var out bytes.Buffer
	if err := repo.Dump(ctx, copies[1].ID, copies[1].File(), &out); err != nil || out.String() != "body of javo-2.db" {
		t.Fatalf("dump = %q, %v", out.String(), err)
	}

	// A failed copy keeps the last good one and says why.
	c.Repo.Env = []string{"RESTIC_PASSWORD=wrong"}
	at = at.Add(24 * time.Hour)
	if err := c.Copy(ctx, dbFile(t, dir, "javo-4.db", "x")); err == nil {
		t.Fatal("copy with the wrong password worked")
	}
	got, _, err = backup.LastDatabaseCopy(ctx, db.Facts())
	if err != nil || got.File != "javo-3.db" || got.Reason != string(reasons.BackupWrongPassword) || !got.FailedAt.Equal(at) || len(got.Evidence) == 0 {
		t.Fatalf("after a failure: %+v, %v", got, err)
	}
}

const (
	liveSealed    = "v1.LIVE-SEALED-alice-5d0e7b21c94f8a3e6b10"
	waitingSealed = "v1.WAITING-SEALED-bob-c27f90ad3e1b6458d7e9"
)

// sqliteWithTokens is a migrated SQLite database with a block (carol) and
// what seed puts in it; seed nil gives a live offline token (alice) and a
// waiting revocation (bob).
func sqliteWithTokens(t *testing.T, seed func(*store.OfflineTokens)) *store.Store {
	t.Helper()
	s := storetest.Open(t, store.Config{Engine: store.EngineSQLite, Path: filepath.Join(t.TempDir(), "javo.db")})
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	tokens := s.OfflineTokens()
	if seed == nil {
		seed = func(tokens *store.OfflineTokens) {
			putToken(t, tokens, "alice", liveSealed)
			putWaiting(t, tokens, "bob", waitingSealed)
		}
	}
	seed(tokens)
	if _, _, err := tokens.Block(ctx, model.Actor{Person: "admin"}, "carol"); err != nil {
		t.Fatal(err)
	}
	return s
}

func putToken(t *testing.T, tokens *store.OfflineTokens, person, sealed string) {
	t.Helper()
	if _, err := tokens.Put(ctx, person, sealed); err != nil {
		t.Fatal(err)
	}
}

func putWaiting(t *testing.T, tokens *store.OfflineTokens, person, sealed string) {
	t.Helper()
	putToken(t, tokens, person, sealed)
	if _, err := tokens.MarkRevoking(ctx, model.Actor{Person: "admin"}, person); err != nil {
		t.Fatal(err)
	}
}

// vacuumCopy copies the database of s into dir/name with VACUUM INTO alone,
// as an admin's hand-made copy would be: nothing is emptied.
func vacuumCopy(t *testing.T, s *store.Store, dir, name string) string {
	t.Helper()
	file := filepath.Join(dir, name)
	storetest.Exec(t, s, "VACUUM INTO ?", file)
	return file
}

func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func fileHas(t *testing.T, file, value string) bool {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Contains(raw, []byte(value))
}

// A database copy in the bucket holds no offline token: the copier uploads a
// backup Tapas wrote as it is, and refuses, reading only, a SQLite file
// with a row in either token table (Q76, Q82, Q95).
func TestDatabaseCopiesHoldNoOfflineToken(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// file writes the file to copy into dir.
		file func(t *testing.T, dir string) string
		// refused is what the refusal says of the rows; empty means the copy works.
		refused string
		// tokenTables: the copy has the token tables and the block table
		// (it is from migration 00029 or later).
		tokenTables bool
	}{
		{
			name: "a backup Store.Backup wrote",
			file: func(t *testing.T, dir string) string {
				s := sqliteWithTokens(t, nil)
				// Not blind: a plain copy of the same database holds both values.
				plain := vacuumCopy(t, s, t.TempDir(), "plain.db")
				if !fileHas(t, plain, liveSealed) || !fileHas(t, plain, waitingSealed) {
					t.Fatal("test is blind: a plain copy does not hold the sealed values")
				}
				file := filepath.Join(dir, "javo-20261201T030000Z.db")
				if err := s.Backup(ctx, file); err != nil {
					t.Fatal(err)
				}
				return file
			},
			tokenTables: true,
		},
		{
			name: "a hand-made copy with a live token and a waiting revocation",
			file: func(t *testing.T, dir string) string {
				return vacuumCopy(t, sqliteWithTokens(t, nil), dir, "javo-by-hand.db")
			},
			refused: "2 in person_offline_tokens",
		},
		{
			name: "a hand-made copy with a live token only",
			file: func(t *testing.T, dir string) string {
				s := sqliteWithTokens(t, func(o *store.OfflineTokens) { putToken(t, o, "alice", liveSealed) })
				return vacuumCopy(t, s, dir, "javo-by-hand.db")
			},
			refused: "1 in person_offline_tokens",
		},
		{
			name: "a hand-made copy with a waiting revocation only",
			file: func(t *testing.T, dir string) string {
				s := sqliteWithTokens(t, func(o *store.OfflineTokens) { putWaiting(t, o, "bob", waitingSealed) })
				return vacuumCopy(t, s, dir, "javo-by-hand.db")
			},
			refused: "1 in person_offline_tokens",
		},
		{
			name: "a database from before migration 00029, without the tables",
			file: func(t *testing.T, dir string) string {
				s := sqliteWithTokens(t, func(*store.OfflineTokens) {})
				for _, table := range []string{"person_offline_tokens", "person_offline_revocations", "person_agent_blocks"} {
					storetest.Exec(t, s, "DROP TABLE "+table)
				}
				return vacuumCopy(t, s, dir, "javo-old.db")
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db := storetest.New(t)
			repo := restictest.New(t, "pw")
			c := backup.DatabaseCopier{Repo: repo, Facts: db.Facts(), Keep: 2}
			dir := t.TempDir()
			file := tc.file(t, dir)
			onDisk, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			beside := dirNames(t, dir)

			err = c.Copy(ctx, file)

			if got, err := os.ReadFile(file); err != nil || !bytes.Equal(got, onDisk) {
				t.Errorf("the file on disk changed (%v)", err)
			}
			if now := dirNames(t, dir); !slices.Equal(now, beside) {
				t.Errorf("files beside the backup: %v, before the copy %v", now, beside)
			}
			copies, lerr := c.List(ctx)
			if lerr != nil {
				t.Fatal(lerr)
			}
			last, _, lerr := backup.LastDatabaseCopy(ctx, db.Facts())
			if lerr != nil {
				t.Fatal(lerr)
			}

			if tc.refused != "" {
				if !errors.Is(err, store.ErrHoldsOfflineTokens) {
					t.Fatalf("copy err = %v, want ErrHoldsOfflineTokens", err)
				}
				if len(copies) != 0 {
					t.Errorf("%d copies in the bucket, want none", len(copies))
				}
				if last.Reason != string(reasons.BackupFailed) || last.FailedAt.IsZero() || last.Snapshot != "" || len(last.Evidence) == 0 {
					t.Fatalf("recorded copy = %+v, want a failed one", last)
				}
				evidence := strings.Join(last.Evidence, "\n")
				for _, want := range []string{filepath.Base(file), tc.refused, "not copied"} {
					if !strings.Contains(evidence, want) {
						t.Errorf("evidence %q does not say %q", evidence, want)
					}
				}
				for _, sealed := range []string{"LIVE-SEALED", "WAITING-SEALED"} {
					if strings.Contains(evidence, sealed) || strings.Contains(err.Error(), sealed) {
						t.Errorf("the refusal holds a sealed value: %q", evidence)
					}
				}
				return
			}

			if err != nil {
				t.Fatalf("copy: %v", err)
			}
			if len(copies) != 1 || last.Reason != "" || last.File != filepath.Base(file) || last.Size != int64(len(onDisk)) {
				t.Fatalf("copies %+v, recorded %+v", copies, last)
			}
			fetched := filepath.Join(t.TempDir(), "fetched.db")
			if err := c.Fetch(ctx, copies[0], fetched); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(fetched)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, onDisk) {
				t.Fatal("the copy fetched back is not byte for byte the file on disk")
			}
			if bytes.Contains(got, []byte(liveSealed)) || bytes.Contains(got, []byte(waitingSealed)) {
				t.Error("the copy in the bucket holds a sealed value's bytes")
			}
			err = store.ReadBackup(ctx, fetched, func(b *store.Store) error {
				if !tc.tokenTables {
					return nil
				}
				tokens := b.OfflineTokens()
				if live, err := tokens.List(ctx); err != nil || len(live) != 0 {
					t.Errorf("live tokens in the copy: %d, %v; want none", len(live), err)
				}
				if waiting, err := tokens.Revoking(ctx); err != nil || len(waiting) != 0 {
					t.Errorf("waiting revocations in the copy: %d, %v; want none", len(waiting), err)
				}
				if blocked, err := tokens.Blocked(ctx, "carol"); err != nil || !blocked {
					t.Errorf("carol blocked in the copy = %v, %v; want the block kept", blocked, err)
				}
				return nil
			})
			if err != nil {
				t.Fatalf("ReadBackup of the fetched copy: %v", err)
			}
		})
	}
}
