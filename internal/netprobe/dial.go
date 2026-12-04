package netprobe

import (
	"context"
	"net/http"
	"time"
)

// Outcome is what the dialer pod saw: whether the control URL (the gateway,
// which the cluster must let it reach) and the target URL (the listener in
// the apps namespace, which the cluster must refuse) answered. The dialer
// writes it as its termination message.
//
// The Docker probe's dialer also says how each address it was told to
// connect to answered (TCP, see Connect) and which names resolved
// (Resolved): on Docker more than one listener must be out of reach.
type Outcome struct {
	Control bool `json:"control"`
	Target  bool `json:"target"`
	// Answered is how many requests the target answered before the dialer
	// saw it refused while settling (see Settle); zero when it did not settle.
	Answered int               `json:"answered,omitempty"`
	TCP      map[string]string `json:"tcp,omitempty"`
	Resolved []string          `json:"resolved,omitempty"`
}

// Listener answers every request with 200. It runs in the listener pod.
func Listener() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
}

// Dial requests both URLs, each within timeout, and reports which gave a
// 2xx answer.
func Dial(ctx context.Context, control, target string, timeout time.Duration) Outcome {
	return Outcome{Control: reaches(ctx, control, timeout), Target: reaches(ctx, target, timeout)}
}

// Settle requests target again every interval while it answers, for at
// most settle after the first request (which Dial made), and reports
// whether it still answers and how many requests it answered. Call it after
// a Dial whose target answered: a cluster can apply NetworkPolicy to a new
// pod a few seconds after it starts (the Amazon VPC CNI's standard mode), so
// a target that answers at first and is then refused is behind an enforced
// policy, and one that answers for the whole period is not.
//
// Refused means twice in a row, each time with control answering, so one
// lost request or a moment of network trouble does not read as a policy. A
// target that answers again resets the count. Anything short of that ends
// as reached, the answer that keeps a loginless app from starting.
func Settle(ctx context.Context, control, target string, timeout, settle, interval time.Duration) (reached bool, answered int) {
	deadline := time.Now().Add(settle)
	answered = 1
	refused := 0
	for time.Now().Add(interval).Before(deadline) {
		select {
		case <-ctx.Done():
			return true, answered
		case <-time.After(interval):
		}
		switch {
		case reaches(ctx, target, timeout):
			answered++
			refused = 0
		case !reaches(ctx, control, timeout):
			// The network failed both: this round proves nothing.
			refused = 0
		default:
			if refused++; refused == 2 {
				return false, answered
			}
		}
	}
	return true, answered
}

func reaches(ctx context.Context, url string, timeout time.Duration) bool {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 300
}
