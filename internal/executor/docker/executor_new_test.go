package docker

import (
	"net/http"
	"strings"
	"testing"

	"github.com/nebari-dev/javo/internal/executor/executortest"
)

// An Executor is not made on a daemon that is too old, that lacks the
// runtime asked for, or that has no gateway container.
func TestNewExecutorRefuses(t *testing.T) {
	api := MinAPI
	c := fake(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/version":
			reply(w, http.StatusOK, map[string]string{"Version": "29.0", "ApiVersion": api})
		case strings.HasSuffix(r.URL.Path, "/info"):
			reply(w, http.StatusOK, map[string]any{"Runtimes": map[string]any{"runc": nil}})
		case strings.HasSuffix(r.URL.Path, "/containers/gw/json"):
			reply(w, http.StatusOK, map[string]string{"Id": "gw"})
		case strings.HasSuffix(r.URL.Path, "/containers/json"), strings.HasSuffix(r.URL.Path, "/networks"):
			reply(w, http.StatusOK, []any{})
		default:
			fail(w, http.StatusNotFound, "No such container")
		}
	})
	good := Options{Client: c, Secrets: &executortest.Secrets{}, Gateway: "gw", RunnerImage: "example.com/javo:1"}
	x, err := NewExecutor(t.Context(), good)
	if err != nil {
		t.Fatalf("a daemon that has it all: %v", err)
	}
	x.Close()

	for want, change := range map[string]func(*Options){
		"no runtime \"runsc\"": func(o *Options) { o.Runtime = "runsc" },
		"gateway container":    func(o *Options) { o.Gateway = "absent" },
		"no runner image":      func(o *Options) { o.RunnerImage = "" },
		"no secrets":           func(o *Options) { o.Secrets = nil },
		"no gateway container": func(o *Options) { o.Gateway = "" },
		"no client":            func(o *Options) { o.Client = nil },
		"the proxy must be":    func(o *Options) { o.Proxy = "javo:3128" },
	} {
		o := good
		change(&o)
		if _, err := NewExecutor(t.Context(), o); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want an error about %q, got %v", want, err)
		}
	}
	api = "1.40"
	if _, err := NewExecutor(t.Context(), good); err == nil || !strings.Contains(err.Error(), "too old") {
		t.Errorf("an old daemon: %v", err)
	}
}

// A new Executor puts the gateway back on the networks of the workloads an
// earlier gateway left running before it adopts them, and refuses to start
// when the daemon will not let it join one.
func TestNewExecutorRejoinsBeforeAdopting(t *testing.T) {
	for name, refuse := range map[string]bool{"joins": false, "refused": true} {
		t.Run(name, func(t *testing.T) {
			d := &networks{have: map[string]map[string]any{
				"left": {
					"Name": "left", "Id": "id-left", "Driver": "bridge", "Internal": true, "EnableIPv6": false,
					"Options": map[string]string{gatewayMode: "isolated"}, "Labels": map[string]string{LabelManaged: "true"},
					"Containers": map[string]any{"id-app": map[string]string{"Name": "app"}},
				},
			}}
			var order []string
			c := fake(t, func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/version":
					reply(w, http.StatusOK, map[string]string{"Version": "29.0", "ApiVersion": MinAPI})
				case strings.HasSuffix(r.URL.Path, "/info"):
					reply(w, http.StatusOK, map[string]any{"Runtimes": map[string]any{"runc": nil}})
				case strings.HasSuffix(r.URL.Path, "/containers/gw/json"):
					reply(w, http.StatusOK, map[string]string{"Id": "gw"})
				case strings.HasSuffix(r.URL.Path, "/containers/json"):
					order = append(order, "adopt")
					reply(w, http.StatusOK, []any{})
				case strings.HasSuffix(r.URL.Path, "/connect"):
					order = append(order, "connect")
					if refuse {
						fail(w, http.StatusInternalServerError, "no room on the bridge")
						return
					}
					d.ServeHTTP(w, r)
				case strings.Contains(r.URL.Path, "/networks"):
					d.ServeHTTP(w, r)
				default:
					fail(w, http.StatusNotFound, "No such container")
				}
			})
			x, err := NewExecutor(t.Context(), Options{Client: c, Secrets: &executortest.Secrets{}, Gateway: "gw", RunnerImage: "example.com/javo:1"})
			if refuse {
				if err == nil || !strings.Contains(err.Error(), `network "left"`) {
					t.Fatalf("want an error naming the network, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			x.Close()
			if len(order) < 2 || order[0] != "connect" || order[1] != "adopt" {
				t.Fatalf("calls %v, want connect before adopt", order)
			}
		})
	}
}
