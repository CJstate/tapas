package podcmd

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nebari-dev/javo/internal/cli/clitest"
	"github.com/nebari-dev/javo/internal/cli/exitcode"
	"github.com/nebari-dev/javo/internal/cli/wiring"
	"github.com/nebari-dev/javo/internal/jobs/runner"
	"github.com/nebari-dev/javo/internal/workload"
)

func TestRunnerInstallCopiesTheBinary(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.Stat(self)
	if err != nil {
		t.Fatal(err)
	}
	to := filepath.Join(t.TempDir(), "bin", "javo")
	root := clitest.Root(NewRunner(wiring.Engines()))
	root.SetArgs([]string{"runner", "install", "--to", to})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	got, err := os.Stat(to)
	if err != nil {
		t.Fatal(err)
	}
	if got.Size() != want.Size() || got.Mode().Perm() != 0o755 {
		t.Errorf("installed size %d mode %v, want size %d mode 0755", got.Size(), got.Mode().Perm(), want.Size())
	}
}

// With a mirror the tools step also writes pixi's config, carried in
// TAPAS_PIXI_CONFIG, to DIR/config.toml for every user of the pod to read;
// without the variable it writes none.
func TestRunnerInstallWritesPixisConfig(t *testing.T) {
	const conf = "[mirrors]\n\"https://conda.anaconda.org/conda-forge\" = [\n  \"oci://m.ns.svc/channel-mirrors/conda-forge\",\n  \"https://conda.anaconda.org/conda-forge\",\n]\n"
	for _, tc := range []struct {
		name string
		env  string // TAPAS_PIXI_CONFIG; "" leaves it unset
		want string // config.toml; "" for no file
	}{
		{"a mirror", base64.StdEncoding.EncodeToString([]byte(conf)), conf},
		{"no mirror", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.env != "" {
				t.Setenv("TAPAS_PIXI_CONFIG", tc.env)
			} else {
				t.Setenv("TAPAS_PIXI_CONFIG", "")
				_ = os.Unsetenv("TAPAS_PIXI_CONFIG")
			}
			dir := t.TempDir()
			to, pixiDir := filepath.Join(dir, "javo"), filepath.Join(dir, "pixi")
			root := clitest.Root(NewRunner(wiring.Engines()))
			root.SetArgs([]string{"runner", "install", "--to", to, "--pixi-config", pixiDir})
			if err := root.Execute(); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(to); err != nil {
				t.Errorf("the binary was not copied: %v", err)
			}
			file := filepath.Join(pixiDir, "config.toml")
			got, err := os.ReadFile(file)
			if tc.want == "" {
				if !os.IsNotExist(err) {
					t.Fatalf("%s: %q, %v, want no file", file, got, err)
				}
				return
			}
			if err != nil || string(got) != tc.want {
				t.Fatalf("%s: %q, %v, want %q", file, got, err, tc.want)
			}
			if fi, err := os.Stat(file); err != nil || fi.Mode().Perm() != 0o644 {
				t.Fatalf("%s mode %v, %v, want 0644", file, fi.Mode().Perm(), err)
			}
		})
	}
}

// A TAPAS_PIXI_CONFIG that is not base64 fails the step and says why.
func TestRunnerInstallRefusesABrokenPixiConfig(t *testing.T) {
	t.Setenv("TAPAS_PIXI_CONFIG", "not base64!")
	dir := t.TempDir()
	root := clitest.Root(NewRunner(wiring.Engines()))
	root.SetArgs([]string{"runner", "install", "--to", filepath.Join(dir, "javo"), "--pixi-config", filepath.Join(dir, "pixi")})
	if err := root.Execute(); err == nil || !strings.Contains(err.Error(), "TAPAS_PIXI_CONFIG") {
		t.Fatalf("err = %v, want one naming TAPAS_PIXI_CONFIG", err)
	}
}

func TestRunnerReturnsTheRunExitCode(t *testing.T) {
	home := t.TempDir()
	t.Setenv("JAVO_RUN", `{"Definition":"d","Engine":"papermill","Source":"missing.ipynb"}`)
	t.Setenv("JAVO_RUN_ID", "r1")
	root := clitest.Root(NewRunner(wiring.Engines()))
	root.SetArgs([]string{"runner", "--home", home, "--termination-log", filepath.Join(home, "term")})
	err := root.Execute()
	var ee exitcode.Error
	if !errors.As(err, &ee) || ee.Code != runner.ExitSourceMissing {
		t.Fatalf("err = %v, want exit code %d", err, runner.ExitSourceMissing)
	}
}

func TestRunnerBrokenSpecFailsWithReasonAndTemplateExitCode(t *testing.T) {
	cases := []struct{ name, run, runID string }{
		{"JAVO_RUN unset", "", "r1"},
		{"JAVO_RUN not JSON", "{", "r1"},
		{"JAVO_RUN_ID unset", `{"Definition":"d","Engine":"command"}`, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			term := filepath.Join(home, "term")
			t.Setenv("JAVO_RUN", c.run)
			t.Setenv("JAVO_RUN_ID", c.runID)
			root := clitest.Root(NewRunner(wiring.Engines()))
			root.SetArgs([]string{"runner", "--home", home, "--termination-log", term})
			err := root.Execute()
			var ee exitcode.Error
			if !errors.As(err, &ee) || ee.Code != runner.ExitTemplateError {
				t.Fatalf("err = %v, want exit code %d", err, runner.ExitTemplateError)
			}
			b, err := os.ReadFile(term)
			if err != nil || !strings.Contains(string(b), `"reason":"TemplateInvalid"`) {
				t.Errorf("termination message = %q, err %v", b, err)
			}
		})
	}
}

// Where the platform has no fixed file for the termination message, the
// executor names one in JAVO_TERMINATION_LOG, and the runner writes there.
func TestRunnerWritesTheTerminationMessageWhereItIsTold(t *testing.T) {
	home := t.TempDir()
	term := filepath.Join(home, "term")
	t.Setenv(workload.EnvTerminationLog, term)
	t.Setenv("JAVO_RUN", "{")
	t.Setenv("JAVO_RUN_ID", "r1")
	root := clitest.Root(NewRunner(wiring.Engines()))
	root.SetArgs([]string{"runner", "--home", home})
	if err := root.Execute(); err == nil {
		t.Fatal("a broken spec ran")
	}
	if b, err := os.ReadFile(term); err != nil || !strings.Contains(string(b), `"reason":"TemplateInvalid"`) {
		t.Errorf("termination message = %q, err %v", b, err)
	}
}
