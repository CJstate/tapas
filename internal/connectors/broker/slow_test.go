package broker_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nebari-dev/javo/internal/connectors"
	"github.com/nebari-dev/javo/internal/connectors/client"
	"github.com/nebari-dev/javo/internal/connectors/registry"
)

// timingOut is a forwarder whose lists fail as a connector that does not
// answer would, counting them.
type timingOut struct {
	mu    sync.Mutex
	lists int
}

func (f *timingOut) ListTools(context.Context, client.Target, string) ([]*sdk.Tool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lists++
	return nil, client.ErrTimeout
}

func (f *timingOut) CallTool(context.Context, client.Target, string, string, json.RawMessage) (*sdk.CallToolResult, error) {
	return nil, client.ErrTimeout
}

func (f *timingOut) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lists
}

// A connector whose list failed is not asked again for a while: each
// tools/list and call would otherwise wait out its timeouts again.
func TestAFailedListIsRememberedForAWhile(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	now := time.Unix(1_000_000, 0)
	clock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	fwd := &timingOut{}
	f := newFixture(t, options{forwarder: fwd, now: clock})
	f.b.Tools(ctx, alice())
	f.b.Tools(ctx, alice())
	res := call(t, f, alice(), "fake__echo", `{}`)
	if !res.IsError || !strings.Contains(text(t, res), "in time") {
		t.Fatalf("call %+v", res)
	}
	if n := fwd.count(); n != 1 {
		t.Fatalf("listed %d times, want 1", n)
	}
	mu.Lock()
	now = now.Add(time.Minute)
	mu.Unlock()
	f.b.Tools(ctx, alice())
	if n := fwd.count(); n != 2 {
		t.Fatalf("a minute later listed %d times, want 2", n)
	}
}

// meeting is a forwarder whose lists each wait until want of them have
// started, so connectors listed one after another never all answer.
type meeting struct {
	want    int
	mu      sync.Mutex
	started int
	all     chan struct{}
}

func (m *meeting) ListTools(ctx context.Context, t client.Target, _ string) ([]*sdk.Tool, error) {
	m.mu.Lock()
	if m.started++; m.started == m.want {
		close(m.all)
	}
	m.mu.Unlock()
	select {
	case <-m.all:
		return []*sdk.Tool{{Name: "echo", InputSchema: map[string]any{"type": "object"}}}, nil
	case <-time.After(2 * time.Second):
		return nil, client.ErrTimeout
	}
}

func (m *meeting) CallTool(context.Context, client.Target, string, string, json.RawMessage) (*sdk.CallToolResult, error) {
	return nil, client.ErrUpstream
}

// Connectors are listed at the same time, so a slow one does not add its
// wait to every other's; the tools still come in the connectors' order.
func TestConnectorsAreListedTogether(t *testing.T) {
	t.Parallel()
	m := &meeting{want: 3, all: make(chan struct{})}
	f := newFixture(t, options{forwarder: m})
	for _, slug := range []string{"beta", "alpha"} {
		if _, err := f.reg.Create(ctx, admin, registry.Input{
			Slug: slug, Name: slug, URL: f.fake.URL, Enabled: true, AllowedGroups: []string{"*"},
			ToolModes: map[string]connectors.ToolMode{"echo": connectors.ToolRead},
		}); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	for _, tl := range f.b.Tools(ctx, alice()) {
		got = append(got, tl.Name)
	}
	if strings.Join(got, ",") != "alpha__echo,beta__echo,fake__echo" {
		t.Fatalf("tools %v", got)
	}
}
