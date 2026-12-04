package netprobe

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestDialReportsWhichURLsAnswer(t *testing.T) {
	up := httptest.NewServer(Listener())
	defer up.Close()
	down := httptest.NewServer(Listener())
	down.Close()

	got := Dial(context.Background(), up.URL, down.URL, time.Second)
	if !got.Control || got.Target {
		t.Fatalf("control up, target down: got %+v", got)
	}
	got = Dial(context.Background(), up.URL, up.URL, time.Second)
	if !got.Control || !got.Target {
		t.Fatalf("both up: got %+v", got)
	}
}

func TestDialTreatsNon2xxAsUnreachable(t *testing.T) {
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }))
	defer bad.Close()
	if got := Dial(context.Background(), bad.URL, bad.URL, time.Second); got.Control || got.Target {
		t.Fatalf("502 counted as reachable: %+v", got)
	}
}

// A port that answers is connected, one nothing listens on is refused:
// both mean the address was reached.
func TestConnectTellsHowAnAddressAnswered(t *testing.T) {
	t.Parallel()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	open := l.Addr().String()
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	shut := closed.Addr().String()
	closed.Close()
	defer l.Close()

	got := Connect(context.Background(), []string{open, shut}, time.Second)
	if got[open] != Connected || got[shut] != Refused {
		t.Errorf("Connect = %v, want %s connected and %s refused", got, open, shut)
	}
	for _, how := range []string{Connected, Refused} {
		if !Reached(how) {
			t.Errorf("Reached(%q) = false", how)
		}
	}
	for _, how := range []string{NoRoute, TimedOut, "failed: boom", ""} {
		if Reached(how) {
			t.Errorf("Reached(%q) = true", how)
		}
	}
}

// A name of the reserved top-level domain "invalid" never resolves.
func TestResolveLeavesOutNamesThatDoNotResolve(t *testing.T) {
	t.Parallel()
	if got := Resolve(context.Background(), []string{"nothing.invalid"}, 2*time.Second); len(got) != 0 {
		t.Errorf("Resolve = %v, want nothing", got)
	}
}

// A target refused twice in a row while the control answers is behind a
// policy the cluster applied late (the Amazon VPC CNI's standard mode). A
// target that answers for the whole period, one refused only once, and one
// refused while the control is down as well all still count as reached.
func TestSettleReportsTheAnswerTheTargetEndsOn(t *testing.T) {
	ok := func(n int) bool { return true }
	cases := []struct {
		name         string
		target       func(n int) bool // whether the target answers its nth request (from 1)
		control      func(n int) bool // whether the control answers its nth request
		wantReached  bool
		wantAnswered int
	}{
		{"refused from the second request on", func(n int) bool { return n == 1 }, ok, false, 1},
		{"answers three, then refused", func(n int) bool { return n <= 3 }, ok, false, 3},
		{"answers for the whole period", ok, ok, true, 0},
		{"refused once, then answers again", func(n int) bool { return n != 2 }, ok, true, 0},
		{"refused while the control is down too", func(n int) bool { return n == 1 }, func(n int) bool { return n == 1 }, true, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			serve := func(answer func(int) bool) *httptest.Server {
				var mu sync.Mutex
				n := 0
				return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					mu.Lock()
					n++
					up := answer(n)
					mu.Unlock()
					if !up {
						w.WriteHeader(http.StatusBadGateway)
						return
					}
					w.WriteHeader(http.StatusOK)
				}))
			}
			target, control := serve(tc.target), serve(tc.control)
			defer target.Close()
			defer control.Close()
			// The first request to each is Dial's.
			if out := Dial(context.Background(), control.URL, target.URL, time.Second); !out.Control || !out.Target {
				t.Fatalf("first requests not answered: %+v", out)
			}
			reached, answered := Settle(context.Background(), control.URL, target.URL, time.Second, 200*time.Millisecond, 20*time.Millisecond)
			if reached != tc.wantReached {
				t.Fatalf("reached %t, want %t", reached, tc.wantReached)
			}
			if !reached && answered != tc.wantAnswered {
				t.Fatalf("answered %d, want %d", answered, tc.wantAnswered)
			}
		})
	}
}
