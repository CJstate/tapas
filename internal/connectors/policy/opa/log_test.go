package opa

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Broken rules pushed again after a revert to the good ones are logged
// again: the revert forgets the broken files.
func TestBrokenRulesPushedAgainAfterARevertAreLogged(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	dir := t.TempDir()
	set := func(src string) {
		if err := os.WriteFile(filepath.Join(dir, "a.rego"), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	good := `package tapas.rules.a

# METADATA
# title: No Greenhouse
# description: Nobody uses Greenhouse.
deny contains rego.metadata.rule() if {
	input.where.connector == "greenhouse"
}
`
	broken := "package tapas.rules.a\n\ndeny contains if {"
	e := New(Config{Dir: dir})
	ctx := context.Background()
	for i, src := range []string{good, broken, good, broken} {
		logs.Reset()
		set(src)
		e.reloadLogged(ctx)
		if src == good && e.Revision() == "" {
			t.Fatalf("push %d of good rules did not load: %s", i, logs.String())
		}
		if src == broken && !strings.Contains(logs.String(), "level=ERROR") {
			t.Fatalf("push %d of broken rules logged %q", i, logs.String())
		}
	}
}
