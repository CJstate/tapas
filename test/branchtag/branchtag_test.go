// Package branchtag tests scripts/build/branch-tag.sh, which turns a branch
// name into the image tag the branch image workflow pushes it under.
package branchtag

import (
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A docker tag: word characters, dots and dashes, not starting with a dot
// or a dash, at most 128 characters.
var dockerTag = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)

func tag(t *testing.T, branch string) string {
	t.Helper()
	out, err := exec.Command(filepath.Join("..", "..", "scripts", "build", "branch-tag.sh"), branch).CombinedOutput()
	if err != nil {
		t.Fatalf("branch-tag.sh %q: %v\n%s", branch, err, out)
	}
	return strings.TrimSuffix(string(out), "\n")
}

func TestBranchTag(t *testing.T) {
	cases := map[string]string{
		"main":             "main",
		"feat/connectors":  "feat-connectors",
		"ci/branch-images": "ci-branch-images",
		"Fix_UI.v2":        "Fix_UI.v2",
		"a//b":             "a--b",
		"user@host:wip#1":  "user-host-wip-1",
		"-leading":         "leading",
		".hidden/x":        "hidden-x",
		"--":               "branch",
		// Each byte of a non-ASCII character becomes a dash.
		"ün":                     "n",
		strings.Repeat("a", 200): strings.Repeat("a", 120),
	}
	for branch, want := range cases {
		got := tag(t, branch)
		if got != want {
			t.Errorf("branch %q: got %q, want %q", branch, got, want)
		}
		// The workflow also pushes <tag>-<7-character commit>.
		if full := got + "-0123456"; !dockerTag.MatchString(full) {
			t.Errorf("branch %q: %q is not a valid docker tag", branch, full)
		}
	}
}
