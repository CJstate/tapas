//go:build !local

package gateway_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/nebari-dev/javo/internal/auth/token"
	"github.com/nebari-dev/javo/internal/gateway/apitest"
	"github.com/nebari-dev/javo/internal/plans"
	"github.com/nebari-dev/javo/internal/reasons"
)

// framesWritesFixture is the Frames fixture with /mcp and connectors on, so
// Frames' writes go through the broker as the built-in Frames connector,
// checked against rules (file name to source; none is rules that deny
// nothing).
func framesWritesFixture(t *testing.T, rules map[string]string) (*framesFixture, *mcpFixture) {
	t.Helper()
	dir := ""
	if rules != nil {
		dir = t.TempDir()
		for name, src := range rules {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	f := newFramesFixture(t, func(o *apitest.Options) {
		o.Mcp, o.Connectors, o.ConnectorRules, o.PublicURL = true, true, dir, "https://tapas.example.org"
	})
	return f, &mcpFixture{Fixture: f.Fixture, url: f.url, alice: f.LoginAlice()}
}

// exampleFramesRules is the shipped example rule: Frames changes need
// approval.
func exampleFramesRules(t *testing.T) map[string]string {
	t.Helper()
	src, err := os.ReadFile("../../deploy/policy/examples/frames.rego")
	if err != nil {
		t.Fatal(err)
	}
	return map[string]string{"frames.rego": string(src)}
}

// decidePlan approves or rejects plan id as alice in her browser.
func decidePlan(t *testing.T, m *mcpFixture, id, verb string, want int) apitest.PlanJSON {
	t.Helper()
	w := m.Do("POST", "/api/plans/"+id+"/"+verb, "", m.alice)
	if w.Code != want {
		t.Fatalf("%s: %d %s, want %d", verb, w.Code, w.Body, want)
	}
	return apitest.Decode[apitest.PlanJSON](t, w)
}

// framesCalls is how many tool calls Frames received.
func framesCalls(f *framesFixture) int {
	_, calls := f.fake.seen()
	return len(calls)
}

// An agent with the Frames cap sees Frames' write tools on /mcp, and only
// those: the reads stay on the Frames endpoint.
func TestFramesWriteToolsOnMCP(t *testing.T) {
	t.Parallel()
	f, m := framesWritesFixture(t, exampleFramesRules(t))
	names := toolNames(t, m, f.AppToken(f.apps["framer"], token.ScopeReadWrite))
	if !names["frames__create_frame"] || !names["frames__update_frame"] {
		t.Fatalf("write tools missing: %v", names)
	}
	if names["frames__list_frames"] || names["frames__get_frame"] {
		t.Fatalf("read tools offered twice: %v", names)
	}
}

// Only an agent whose app has the Frames cap reaches Frames' writes: not
// one with another cap, and not a personal token.
func TestOnlyFramesAgentsSeeFramesWrites(t *testing.T) {
	t.Parallel()
	f, m := framesWritesFixture(t, exampleFramesRules(t))
	for name, tok := range map[string]string{
		"agentModel only": f.AppToken(f.apps["modeller"], token.ScopeReadWrite),
		"personal token":  f.personal(token.ScopeReadWrite),
	} {
		for tool := range toolNames(t, m, tok) {
			if len(tool) > 8 && tool[:8] == "frames__" {
				t.Fatalf("%s sees %s", name, tool)
			}
		}
	}
	res, text := callTool(t, m.connect(t, f.AppToken(f.apps["modeller"], token.ScopeReadWrite)), "frames__update_frame", map[string]any{"name": "style"})
	if !res.IsError || framesCalls(f) != 0 {
		t.Fatalf("agentModel only: %v %q, Frames calls %d", res.IsError, text, framesCalls(f))
	}
}

// A Frame change waits as a plan and never reaches Frames until its owner
// approves it in the browser. Then Frames gets it once, as the person, with
// exactly the approved arguments, and a second approval sends nothing.
func TestAFramesChangeIsSentOnceAfterApproval(t *testing.T) {
	t.Parallel()
	f, m := framesWritesFixture(t, exampleFramesRules(t))
	cs := m.connect(t, f.AppToken(f.apps["framer"], token.ScopeReadWrite))
	res, text := callTool(t, cs, "frames__update_frame", map[string]any{"name": "style", "content": "Use the Oxford comma."})
	var held struct{ PlanID, State string }
	if res.IsError || json.Unmarshal([]byte(text), &held) != nil || held.State != "awaiting_approval" {
		t.Fatalf("update_frame: %v %q", res.IsError, text)
	}
	if n := framesCalls(f); n != 0 {
		t.Fatalf("proposing reached Frames %d times", n)
	}

	if p := decidePlan(t, m, held.PlanID, "approve", http.StatusOK); p.State != plans.Applied {
		t.Fatalf("approved: %+v", p)
	}
	_, calls := f.fake.seen()
	auths := f.fake.callAuths()
	if !slices.Equal(calls, []string{"update_frame"}) || auths[len(auths)-1] != "Bearer frames-token-off-alice" {
		t.Fatalf("Frames got %v with %v", calls, auths)
	}
	decidePlan(t, m, held.PlanID, "approve", http.StatusConflict)
	if n := framesCalls(f); n != 1 {
		t.Fatalf("a second approval made %d calls", n)
	}
}

// A rule can deny Frames changes outright: the agent is told why and Frames
// is never called.
func TestARuleCanDenyFramesChanges(t *testing.T) {
	t.Parallel()
	f, m := framesWritesFixture(t, map[string]string{"deny.rego": `package tapas.rules.noframes

# METADATA
# title: No Frames changes
# description: Frames are changed in the Frames app only.
deny contains rego.metadata.rule() if input.where.connector == "frames"
`})
	cs := m.connect(t, f.AppToken(f.apps["framer"], token.ScopeReadWrite))
	res, text := callTool(t, cs, "frames__create_frame", map[string]any{"name": "new"})
	if !res.IsError || text != reasons.Msg(reasons.MsgConnectorDeniedByPolicy, "Frames are changed in the Frames app only") {
		t.Fatalf("create_frame: %v %q", res.IsError, text)
	}
	if n := framesCalls(f); n != 0 {
		t.Fatalf("a denied change reached Frames %d times", n)
	}
}

// The Frames endpoint still refuses write tools, and points the agent at
// the approved path when there is one.
func TestFramesEndpointPointsWritesAtTapas(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		on   bool
		want reasons.MessageCode
	}{
		"connectors on":  {on: true, want: reasons.MsgFramesWritesThroughTapas},
		"connectors off": {want: reasons.MsgFramesWritesNeedApproval},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFramesFixture(t, nil)
			if tc.on {
				f, _ = framesWritesFixture(t, exampleFramesRules(t))
			}
			cs := framesSession(t, f.url, f.AppToken(f.apps["framer"], token.ScopeReadWrite), nil)
			if isErr, text := toolText(t, cs, "update_frame", map[string]any{"name": "style"}); !isErr || text != reasons.Msg(tc.want) {
				t.Fatalf("update_frame: %v %q", isErr, text)
			}
			if n := framesCalls(f); n != 0 {
				t.Fatalf("Frames was called %d times", n)
			}
		})
	}
}
