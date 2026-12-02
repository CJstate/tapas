package agenttoken

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

// Journey 4: the column holds only sealed values, before and after a
// rotation, and the token is not in them.
func TestSealedColumnHoldsOnlySealedValues(t *testing.T) {
	f := newFixture(t)
	f.collect("ada", "off-ada")
	check := func(when string) {
		t.Helper()
		r := f.row("ada").Sealed
		if !strings.HasPrefix(r, sealedPrefix) {
			t.Errorf("%s: the column does not hold a %s value", when, sealedPrefix)
		}
		noSecretIn(t, "column", r, "off-ada")
	}
	check("collected")
	f.m.script(mintStep{m: minted("svc-ada", "off-ada-2")})
	if _, err := f.b.Token(context.Background(), req("ada")); err != nil {
		t.Fatal(err)
	}
	check("rotated")
	noSecretIn(t, "column", f.row("ada").Sealed, "off-ada-2")
	if f.stored("ada") != "off-ada-2" {
		t.Fatal("the rotated value does not open to the rotated token")
	}
}

// Journey 4: a value moved to another person's row, or opened with another
// key, does not open; Token treats it as no token, deletes the row and asks
// nothing.
func TestSealedValueIsBoundToPersonAndKey(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(f *fixture) *Broker
	}{
		{"moved to another person's row", func(f *fixture) *Broker {
			sealed, err := f.b.vault.seal("ada", "off-ada")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.rows.Put(context.Background(), "bob", sealed); err != nil {
				t.Fatal(err)
			}
			return f.b
		}},
		{"another key", func(f *fixture) *Broker {
			f.collect("bob", "off-bob")
			return f.broker(newKey(t), f.m, f.clock)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureLogs(t)
			f := newFixture(t)
			b := tc.setup(f)
			sealed := f.row("bob").Sealed
			_, err := b.Token(context.Background(), req("bob"))
			if !errors.Is(err, ErrSignInAgain) {
				t.Fatalf("Token = %v, want ErrSignInAgain", err)
			}
			if n := len(f.m.mintCalls()); n != 0 {
				t.Fatalf("%d Mint calls", n)
			}
			if f.stored("bob") != "" {
				t.Error("a row that does not open was kept")
			}
			noSecretIn(t, "log", logs.String(), "off-ada", "off-bob", sealed)
			noSecretIn(t, "error", err.Error(), "off-ada", "off-bob", sealed)
		})
	}
}

func TestVaultOpen(t *testing.T) {
	f := newFixture(t)
	v := f.b.vault
	sealed, err := v.seal("ada", "off-ada")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := v.open("ada", sealed); err != nil || got != "off-ada" {
		t.Fatalf("open = %q, %v", got, err)
	}
	other := vault{key: newKey(t)}
	ct, _ := strings.CutPrefix(sealed, sealedPrefix)
	for _, tc := range []struct {
		name, person, value string
		v                   vault
	}{
		{"another person", "bob", sealed, v},
		{"another key", "ada", sealed, other},
		{"no prefix", "ada", ct, v},
		{"clear text", "ada", "off-ada", v},
		{"not base64", "ada", sealedPrefix + "!!!", v},
		{"empty", "ada", "", v},
		{"truncated", "ada", sealedPrefix + base64.RawStdEncoding.EncodeToString([]byte("short")), v},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.v.open(tc.person, tc.value)
			if err == nil || got != "" {
				t.Fatalf("open = %q, %v; want an error", got, err)
			}
			noSecretIn(t, "error", err.Error(), "off-ada", sealed)
		})
	}
	if s, err := v.seal("ada", ""); err == nil {
		t.Fatalf("seal of an empty token = %q, want an error", s)
	}
}

// The associated data is a stored format (spec "Sealing"): the JSON of
// ["javo person offline token v1", person, "offline_token"], written out
// here so the test fails if the string drifts.
func TestVaultAssociatedDataIsTheSpecs(t *testing.T) {
	key := newKey(t)
	sealed, err := vault{key: key}.seal("ada", "off-ada")
	if err != nil {
		t.Fatal(err)
	}
	b64, ok := strings.CutPrefix(sealed, "v1.")
	if !ok {
		t.Fatalf("sealed value has no v1. prefix")
	}
	ct, err := base64.RawStdEncoding.DecodeString(b64)
	if err != nil {
		t.Fatal(err)
	}
	pt, err := key.Decrypt(ct, []byte(`["javo person offline token v1","ada","offline_token"]`))
	if err != nil || string(pt) != "off-ada" {
		t.Fatalf("the sealed value does not open with the spec's associated data: %v", err)
	}
}
