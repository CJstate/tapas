//go:build local

package servercmd

import (
	"strings"
	"testing"

	"github.com/nebari-dev/javo/internal/config"
)

// A local build leaves Frames out: a config with frames.enabled is refused
// by name, and one without it is not.
func TestRefuseLeftOutRefusesFrames(t *testing.T) {
	for _, tc := range []struct {
		name string
		p    config.Platform
		want string
	}{
		{"off", config.Platform{Frames: config.FramesCfg{URL: "http://frames:8080"}}, ""},
		{"on", config.Platform{Frames: config.FramesCfg{Enabled: true}}, "frames.enabled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := refuseLeftOut(tc.p)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("err = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), leftOut) {
				t.Fatalf("err = %v, want it to name %q and say %q", err, tc.want, leftOut)
			}
		})
	}
}
