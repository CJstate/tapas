package helm

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nebari-dev/javo/internal/config"
)

func TestNodeEnvironmentsReachTheController(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"default is home", nil, "home"},
		{"node is passed through", []string{"--set", "config.environments.location=node"}, "node"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			out, err := render(t, tt.args...)
			if err != nil {
				t.Fatalf("render: %v\n%s", err, out)
			}
			path := filepath.Join(t.TempDir(), "config.yaml")
			if err := os.WriteFile(path, []byte(platformConfigMap(t, out).Data["config.yaml"]), 0o600); err != nil {
				t.Fatal(err)
			}
			p, err := config.Load(path)
			if err != nil {
				t.Fatalf("config.Load: %v", err)
			}
			if p.Environments.Location != tt.want {
				t.Errorf("location %q, want %q", p.Environments.Location, tt.want)
			}
		})
	}
}

func TestMirrorReachesTheController(t *testing.T) {
	t.Parallel()
	const url = "oci://m.ns.svc/channel-mirrors/conda-forge"
	tests := []struct {
		name string
		args []string
		want config.EnvironmentMirror
	}{
		{"default has no mirror", nil, config.EnvironmentMirror{}},
		{
			"a url loads with the trust defaults", []string{"--set", "config.environments.mirror.url=" + url},
			config.EnvironmentMirror{URL: url, TrustBundle: config.TrustBundle{ConfigMap: "nebari-trust-bundle", Key: "ca-certificates.crt"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			out, err := render(t, tt.args...)
			if err != nil {
				t.Fatalf("render: %v\n%s", err, out)
			}
			path := filepath.Join(t.TempDir(), "config.yaml")
			if err := os.WriteFile(path, []byte(platformConfigMap(t, out).Data["config.yaml"]), 0o600); err != nil {
				t.Fatal(err)
			}
			p, err := config.Load(path)
			if err != nil {
				t.Fatalf("config.Load: %v", err)
			}
			if p.Environments.Mirror != tt.want {
				t.Errorf("mirror %+v, want %+v", p.Environments.Mirror, tt.want)
			}
		})
	}
}
