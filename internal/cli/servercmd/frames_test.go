package servercmd

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/nebari-dev/javo/internal/config"
)

// The start check of Frames runs beside start when Frames is on and never
// holds it: probeFrames returns at once even when Frames does not answer, and
// the check gives up at frames.timeout (its client has a timeout). With
// Frames off, Frames is not called.
func TestProbeFramesNeverHoldsStart(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		enabled  bool
		wantCall bool
	}{
		{name: "on", enabled: true, wantCall: true},
		{name: "off", enabled: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			called, gaveUp := make(chan struct{}, 1), make(chan struct{}, 1)
			release := make(chan struct{})
			frames := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called <- struct{}{}
				// Read the body, so the server notices the client hang up.
				_, _ = io.Copy(io.Discard, r.Body)
				select {
				case <-r.Context().Done():
					gaveUp <- struct{}{}
				case <-release:
				}
			}))
			t.Cleanup(func() { close(release); frames.Close() })
			p := config.Platform{Frames: config.FramesCfg{
				Enabled: tc.enabled, URL: frames.URL, Timeout: metav1.Duration{Duration: 200 * time.Millisecond}, Service: "frames",
			}}

			start := time.Now()
			probeFrames(context.Background(), p)
			if d := time.Since(start); d > 50*time.Millisecond {
				t.Fatalf("probeFrames held start for %v", d)
			}
			select {
			case <-called:
				if !tc.wantCall {
					t.Fatal("Frames was called while off")
				}
			case <-time.After(time.Second):
				if tc.wantCall {
					t.Fatal("Frames was not checked")
				}
				return
			}
			select {
			case <-gaveUp:
			case <-time.After(5 * time.Second):
				t.Fatal("the check did not give up at frames.timeout")
			}
		})
	}
}
