//go:build !local

package gateway_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/nebari-dev/javo/internal/auth/token"
	"github.com/nebari-dev/javo/internal/config"
	ctrljobs "github.com/nebari-dev/javo/internal/controller/jobs"
	"github.com/nebari-dev/javo/internal/ext/authprovider"
	"github.com/nebari-dev/javo/internal/frames"
	"github.com/nebari-dev/javo/internal/gateway"
	"github.com/nebari-dev/javo/internal/gateway/agenttoken"
	"github.com/nebari-dev/javo/internal/gateway/apitest"
	"github.com/nebari-dev/javo/internal/gateway/apps"
	"github.com/nebari-dev/javo/internal/gateway/authn"
	"github.com/nebari-dev/javo/internal/gateway/gatewaytest"
	"github.com/nebari-dev/javo/internal/gateway/jobs"
	"github.com/nebari-dev/javo/internal/model"
	"github.com/nebari-dev/javo/internal/reasons"
)

// fakeFramesServer stands in for Frames: a go-sdk server over httptest with
// Frames' four tools, recording the Authorization header of every request
// and each tool call with the Authorization header it came with. Each tool
// answers "frames:<tool>".
type fakeFramesServer struct {
	*httptest.Server
	mu       sync.Mutex
	auth     []string
	calls    []string
	callAuth []string
}

func newFakeFramesServer(t *testing.T) *fakeFramesServer {
	t.Helper()
	f := &fakeFramesServer{}
	server := sdk.NewServer(&sdk.Implementation{Name: "fake-frames", Version: "0"}, nil)
	for _, name := range append(slices.Clone(frames.Tools), frames.Refused...) {
		server.AddTool(&sdk.Tool{Name: name, InputSchema: json.RawMessage(`{"type":"object"}`)},
			func(_ context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
				f.mu.Lock()
				f.calls = append(f.calls, req.Params.Name)
				f.callAuth = append(f.callAuth, req.Extra.Header.Get("Authorization"))
				f.mu.Unlock()
				return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "frames:" + req.Params.Name}}}, nil
			})
	}
	h := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil)
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		f.mu.Unlock()
		if r.URL.Path != "/mcp" {
			http.NotFound(w, r)
			return
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(f.Close)
	return f
}

// seen is the Authorization headers of every request and the tool calls
// Frames received so far. A session's closing DELETE comes after its call
// returned (Q49), so only calls are counted between two points of a test.
func (f *fakeFramesServer) seen() (auth, calls []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.auth), slices.Clone(f.calls)
}

// callAuths is the Authorization header of each tool call so far.
func (f *fakeFramesServer) callAuths() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.callAuth)
}

// framesMinter is the identity provider as the broker sees it: Mint gives
// "frames-token-<offline>" for the audience asked, or err; it counts calls.
type framesMinter struct {
	mu    sync.Mutex
	err   error
	mints int
}

func (m *framesMinter) Mint(_ context.Context, offline, audience, _ string) (authprovider.Minted, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.mints++
	if m.err != nil {
		return authprovider.Minted{}, m.err
	}
	return authprovider.Minted{Token: "frames-token-" + offline, Expires: time.Now().Add(time.Hour), Audience: []string{audience}}, nil
}

func (*framesMinter) RevokeOffline(context.Context, string) error { return nil }

func (m *framesMinter) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.mints
}

// framesGroupsMaxAge is api.tokens.groupsMaxAge in the Frames fixture.
const framesGroupsMaxAge = 24 * time.Hour

// framesFixture is a gateway with Frames on, over a fake Frames and a broker
// whose minter is framesMinter. Its apps:
//   - framer, framer-read: alice's private apps of a template with only
//     agentFrames, with read-write and read API access;
//   - modeller, deployer, trustee: alice's private agent apps with only
//     agentModel, only agentDeploy, and only her trust;
//   - plain: alice's app of a template with an API token and no agent cap;
//   - shared: alice's agentFrames app shared with everyone signed in;
//   - bobframer: bob's agentFrames app;
//   - daveframer: the agentFrames app of dave, who kept no offline token;
//   - carolframer: the agentFrames app of carol, whose last sign-in is older
//     than api.tokens.groupsMaxAge (a paused token).
//
// alice and bob have kept offline tokens "off-alice" and "off-bob".
type framesFixture struct {
	*apitest.Fixture
	fake   *fakeFramesServer
	minter *framesMinter
	url    string
	apps   map[string]*model.App
}

func newFramesFixture(t *testing.T, change func(*apitest.Options)) *framesFixture {
	t.Helper()
	fake := newFakeFramesServer(t)
	minter := &framesMinter{}
	tpl := func(name string, set func(*model.TemplateSpec)) *model.Template {
		x := apitest.CodingAgentTemplate()
		x.Name, x.Spec.DisplayName, x.Spec.AgentDeploy, x.Spec.AgentModel = name, name, false, false
		set(&x.Spec)
		return x
	}
	app := func(owner, short, template string) *model.App {
		a := gatewaytest.Workspace(short, owner, short)
		a.Template = template
		return a
	}
	list := map[string]*model.App{
		"framer":      app(apitest.LocalAlice(), "framer", "frames-only"),
		"framer-read": app(apitest.LocalAlice(), "framer-read", "frames-only"),
		"modeller":    app(apitest.LocalAlice(), "modeller", "model-only"),
		"deployer":    app(apitest.LocalAlice(), "deployer", "deploy-only"),
		"trustee":     app(apitest.LocalAlice(), "trustee", "trust-only"),
		"plain":       app(apitest.LocalAlice(), "plain", "agent"),
		"shared":      app(apitest.LocalAlice(), "shared", "frames-only"),
		"bobframer":   app(apitest.PersonID("bob"), "bobframer", "frames-only"),
		"daveframer":  app(apitest.PersonID("dave"), "daveframer", "frames-only"),
		"carolframer": app(apitest.PersonID("carol"), "carolframer", "frames-only"),
	}
	list["framer-read"].APIAccess = model.APIAccessRead
	list["shared"].Sharing = model.Sharing{Access: model.AccessSignedIn}
	jobTpl := apitest.JobTemplateObj()
	jobTpl.Spec.APIToken = true
	objs := []any{
		tpl("frames-only", func(s *model.TemplateSpec) { s.AgentFrames = true }),
		tpl("model-only", func(s *model.TemplateSpec) { s.AgentModel = true }),
		tpl("deploy-only", func(s *model.TemplateSpec) { s.AgentDeploy = true }),
		tpl("trust-only", func(*model.TemplateSpec) {}),
		apitest.AgentTemplate(), jobTpl, apitest.JobObj(apitest.LocalAlice(), "nightly"),
	}
	for _, a := range list {
		objs = append(objs, a)
	}
	o := apitest.Options{
		Engines: apitest.TestEngines(), GroupsMaxAge: framesGroupsMaxAge, AgentTokens: minter,
		People: []apitest.TestPerson{{Username: "bob"}, {Username: "dave"}, apitest.SignedIn("carol", time.Now().Add(-2*framesGroupsMaxAge))},
		Frames: config.FramesCfg{Enabled: true, URL: fake.URL, Timeout: metav1.Duration{Duration: 5 * time.Second}, Service: "frames"},
	}
	if change != nil {
		change(&o)
	}
	f := apitest.New(t, o, objs...)
	f.LoginAlice() // her person record, which her tokens name
	for _, a := range list {
		*a = *f.GetWorkspace(a.Owner, a.Name)
	}
	ctx := context.Background()
	if _, err := f.Db.Apps().SetTrust(ctx, model.Actor{Person: apitest.LocalAlice()}, list["trustee"].ID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if f.AgentTokens != nil {
		for person, offline := range map[string]string{apitest.LocalAlice(): "off-alice", apitest.PersonID("bob"): "off-bob"} {
			if err := f.AgentTokens.Keep(ctx, person, offline); err != nil {
				t.Fatal(err)
			}
		}
	}
	s := httptest.NewServer(f.Srv)
	t.Cleanup(s.Close)
	return &framesFixture{Fixture: f, fake: fake, minter: minter, url: s.URL, apps: list}
}

func (f *framesFixture) personal(scope token.Scope) string {
	f.T.Helper()
	text, _, err := f.Tokens.Create(context.Background(), model.Actor{Person: apitest.LocalAlice()}, token.Token{Name: "laptop", Owner: apitest.LocalAlice(), Scope: scope})
	if err != nil {
		f.T.Fatal(err)
	}
	return text
}

func (f *framesFixture) jobToken() string {
	f.T.Helper()
	job, err := f.Db.Jobs().GetByOwnerName(context.Background(), apitest.LocalAlice(), "nightly")
	if err != nil {
		f.T.Fatal(err)
	}
	text, _, err := f.Tokens.Create(context.Background(), model.Actor{System: model.SystemController}, token.Token{
		Name: "job nightly", Owner: job.Owner, Scope: token.ScopeReadWrite, Job: job.ID,
	})
	if err != nil {
		f.T.Fatal(err)
	}
	return text
}

// framesInit is an MCP initialize, the first thing an agent sends.
const framesInit = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"pi","version":"1"}}}`

// postFrames sends an initialize to the Frames endpoint at base with the
// bearer text (no header when "") and extra header pairs.
func postFrames(t *testing.T, base, bearer string, extra ...string) *http.Response {
	t.Helper()
	r, err := http.NewRequest(http.MethodPost, base+frames.Route, strings.NewReader(framesInit))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	if bearer != "" {
		r.Header.Set("Authorization", "Bearer "+bearer)
	}
	for i := 0; i+1 < len(extra); i += 2 {
		r.Header.Set(extra[i], extra[i+1])
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

// framesSession connects an MCP client to the Frames endpoint at base with
// the bearer token, through client's transport when it is set.
func framesSession(t *testing.T, base, bearer string, rt http.RoundTripper) *sdk.ClientSession {
	t.Helper()
	if rt == nil {
		rt = bearerTransport{bearer}
	}
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "pi", Version: "1"}, nil).Connect(context.Background(),
		&sdk.StreamableClientTransport{Endpoint: base + frames.Route, HTTPClient: &http.Client{Transport: rt}, MaxRetries: -1, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

// toolText calls the tool and returns whether it is an error and its text.
func toolText(t *testing.T, cs *sdk.ClientSession, name string, args map[string]any) (bool, string) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if len(res.Content) != 1 {
		t.Fatalf("%s: %d contents", name, len(res.Content))
	}
	return res.IsError, res.Content[0].(*sdk.TextContent).Text
}

// An agent app token with the Frames cap gets Frames' answer, forwarded with
// its own person's minted token. Everything else is refused before MCP is
// reached: no, unknown or paused token is 401 with a Bearer challenge (Q50);
// a live token without the Frames cap is 403 (Q41), even a read-write one
// whose app has another agent cap that authn.AgentRequest alone would admit,
// and neither the broker nor Frames is asked.
func TestFramesEndpointMount(t *testing.T) {
	t.Parallel()
	f := newFramesFixture(t, nil)
	t.Run("an agentFrames app token", func(t *testing.T) {
		cs := framesSession(t, f.url, f.AppToken(f.apps["framer"], token.ScopeReadWrite), nil)
		isErr, text := toolText(t, cs, "list_frames", nil)
		if isErr || text != "frames:list_frames" {
			t.Fatalf("list_frames = %v %q, want Frames' answer", isErr, text)
		}
		auth, _ := f.fake.seen()
		if len(auth) == 0 {
			t.Fatal("Frames was not called")
		}
		for _, a := range auth {
			if a != "Bearer frames-token-off-alice" {
				t.Fatalf("Frames got Authorization %q, want alice's minted token", a)
			}
		}
	})
	before := f.minter.count()
	_, beforeCalls := f.fake.seen()
	for _, tc := range []struct {
		name   string
		bearer func() string
		extra  []string
		want   int
	}{
		{name: "no token", bearer: func() string { return "" }, want: http.StatusUnauthorized},
		{name: "an unknown token", bearer: func() string { return "javo_notatoken" }, want: http.StatusUnauthorized},
		{name: "a paused token", bearer: func() string { return f.AppToken(f.apps["carolframer"], token.ScopeReadWrite) }, want: http.StatusUnauthorized},
		{name: "a personal token", bearer: func() string { return f.personal(token.ScopeReadWrite) }, want: http.StatusForbidden},
		{name: "a job's token", bearer: f.jobToken, want: http.StatusForbidden},
		{name: "an app without agent caps", bearer: func() string { return f.AppToken(f.apps["plain"], token.ScopeReadWrite) }, want: http.StatusForbidden},
		{name: "an agent with agentModel only", bearer: func() string { return f.AppToken(f.apps["modeller"], token.ScopeReadWrite) }, want: http.StatusForbidden},
		{name: "an agent with agentDeploy only", bearer: func() string { return f.AppToken(f.apps["deployer"], token.ScopeReadWrite) }, want: http.StatusForbidden},
		{name: "an agent its owner trusts only", bearer: func() string { return f.AppToken(f.apps["trustee"], token.ScopeReadWrite) }, want: http.StatusForbidden},
		{name: "a shared agentFrames app", bearer: func() string { return f.AppToken(f.apps["shared"], token.ScopeReadWrite) }, want: http.StatusForbidden},
		{name: "another site's page", bearer: func() string { return f.AppToken(f.apps["framer"], token.ScopeReadWrite) },
			extra: []string{"Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site"}, want: http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := postFrames(t, f.url, tc.bearer(), tc.extra...)
			if resp.StatusCode != tc.want {
				t.Fatalf("status %d, want %d", resp.StatusCode, tc.want)
			}
			if tc.want == http.StatusUnauthorized && !strings.HasPrefix(resp.Header.Get("WWW-Authenticate"), "Bearer") {
				t.Fatalf("WWW-Authenticate %q, want a Bearer challenge", resp.Header.Get("WWW-Authenticate"))
			}
		})
	}
	if n := f.minter.count(); n != before {
		t.Fatalf("the broker minted %d times for refused requests", n-before)
	}
	if _, calls := f.fake.seen(); len(calls) != len(beforeCalls) {
		t.Fatalf("Frames was called for refused requests: %v", calls[len(beforeCalls):])
	}
}

// Two people each reach Frames with their own minted token (Journey 3).
func TestFramesEndpointForwardsEachPersonsOwnToken(t *testing.T) {
	t.Parallel()
	f := newFramesFixture(t, nil)
	for _, tc := range []struct {
		app, want string
	}{
		{app: "framer", want: "Bearer frames-token-off-alice"},
		{app: "bobframer", want: "Bearer frames-token-off-bob"},
	} {
		before := len(f.fake.callAuths())
		cs := framesSession(t, f.url, f.AppToken(f.apps[tc.app], token.ScopeReadWrite), nil)
		if isErr, text := toolText(t, cs, "get_frame", map[string]any{"name": "style"}); isErr || text != "frames:get_frame" {
			t.Fatalf("%s: get_frame = %v %q", tc.app, isErr, text)
		}
		got := f.fake.callAuths()[before:]
		if len(got) != 1 || got[0] != tc.want {
			t.Fatalf("%s: Frames' call came with %q, want %q", tc.app, got, tc.want)
		}
	}
}

// The caps are read on every request (stateless, Q42): once the app is
// shared, its next request is 403.
func TestFramesEndpointRefusesAnAppOnceShared(t *testing.T) {
	t.Parallel()
	f := newFramesFixture(t, nil)
	tok := f.AppToken(f.apps["framer"], token.ScopeReadWrite)
	if resp := postFrames(t, f.url, tok); resp.StatusCode != http.StatusOK {
		t.Fatalf("while private: %d", resp.StatusCode)
	}
	a := f.apps["framer"]
	if _, err := f.Db.Apps().UpdateSpec(context.Background(), model.Actor{Person: apitest.LocalAlice()}, a.ID, a.Version, func(x *model.App) error {
		x.Sharing = model.Sharing{Access: model.AccessSignedIn}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if resp := postFrames(t, f.url, tok); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("once shared: %d, want 403", resp.StatusCode)
	}
}

// Each broker refusal reaches the agent as an isError result with its own
// text from the reasons list, and Frames is not called (Journey 18).
func TestFramesEndpointBrokerRefusalsReachTheAgent(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		change func(*apitest.Options)
		app    string
		scope  token.Scope
		want   reasons.MessageCode
	}{
		{name: "sign in again", app: "daveframer", scope: token.ScopeReadWrite, want: reasons.MsgFramesSignInAgain},
		{name: "unavailable", app: "framer", scope: token.ScopeReadWrite, want: reasons.MsgFramesUnavailable,
			change: func(o *apitest.Options) { o.AgentTokens.(*framesMinter).err = authprovider.ErrUnavailable }},
		{name: "scope too low", app: "framer-read", scope: token.ScopeRead, want: reasons.MsgFramesNotForThisApp,
			change: func(o *apitest.Options) {
				o.AgentTokenServices = []agenttoken.Service{{Name: "frames", Audience: "frames-api", Scope: "openid", MinScope: token.ScopeReadWrite}}
			}},
		{name: "service not listed", app: "framer", scope: token.ScopeReadWrite, want: reasons.MsgFramesOff,
			change: func(o *apitest.Options) { o.Frames.Service = "org-frames" }},
		{name: "agent tokens off", app: "framer", scope: token.ScopeReadWrite, want: reasons.MsgFramesOff,
			change: func(o *apitest.Options) { o.AgentTokens = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFramesFixture(t, tc.change)
			bearer := f.AppToken(f.apps[tc.app], tc.scope)
			cs := framesSession(t, f.url, bearer, nil)
			for _, tool := range frames.Tools {
				isErr, text := toolText(t, cs, tool, map[string]any{"name": "style"})
				if !isErr || text != reasons.Msg(tc.want) {
					t.Fatalf("%s = %v %q, want the %s text", tool, isErr, text, tc.want)
				}
				if strings.Contains(text, bearer) {
					t.Fatal("the answer carries the token")
				}
			}
			if auth, _ := f.fake.seen(); len(auth) != 0 {
				t.Fatalf("Frames was called: %v", auth)
			}
		})
	}
}

// Tool to scope (broker Design Risks, Q67, Q77): read and read-write agent
// tokens each read through both tools; each write tool is refused for every
// scope and Frames is not called.
func TestFramesEndpointToolToScope(t *testing.T) {
	t.Parallel()
	f := newFramesFixture(t, nil)
	for _, tc := range []struct {
		app   string
		scope token.Scope
	}{
		{app: "framer-read", scope: token.ScopeRead},
		{app: "framer", scope: token.ScopeReadWrite},
	} {
		t.Run(string(tc.scope), func(t *testing.T) {
			cs := framesSession(t, f.url, f.AppToken(f.apps[tc.app], tc.scope), nil)
			checkToolToScope(t, cs, f.fake)
		})
	}
}

// checkToolToScope: both read tools give Frames' answer; both write tools
// give the approval text and never reach Frames.
func checkToolToScope(t *testing.T, cs *sdk.ClientSession, fake *fakeFramesServer) {
	t.Helper()
	for _, tool := range frames.Tools {
		if isErr, text := toolText(t, cs, tool, map[string]any{"name": "style"}); isErr || text != "frames:"+tool {
			t.Fatalf("%s = %v %q, want Frames' answer", tool, isErr, text)
		}
	}
	for _, tool := range frames.Refused {
		if isErr, text := toolText(t, cs, tool, map[string]any{"name": "style", "content": "x"}); !isErr || text != reasons.Msg(reasons.MsgFramesWritesNeedApproval) {
			t.Fatalf("%s = %v %q, want the approval text", tool, isErr, text)
		}
	}
	if _, calls := fake.seen(); slices.ContainsFunc(calls, func(c string) bool { return slices.Contains(frames.Refused, c) }) {
		t.Fatalf("Frames got a write: %v", calls)
	}
}

// stubBroker is the broker as the Frames mount sees it: it records each
// request and answers err, or "minted-<person>".
type stubBroker struct {
	mu  sync.Mutex
	err error
	got []agenttoken.Request
}

func (b *stubBroker) Token(_ context.Context, r agenttoken.Request) (agenttoken.Issued, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.got = append(b.got, r)
	if b.err != nil {
		return agenttoken.Issued{}, b.err
	}
	return agenttoken.Issued{Token: "minted-" + r.Person, Expires: time.Now().Add(time.Hour)}, nil
}

// anyScopeMount serves mountFrames over broker on a mux of its own, with an
// Authenticator that checks tokens as the gateway's does but takes an app
// token of any scope (the controller makes only read and read-write ones).
func anyScopeMount(t *testing.T, f *framesFixture, broker *stubBroker, service string) string {
	t.Helper()
	var roles config.Roles
	roles.PlatformAdmin.Groups = []string{"javo-admins"}
	a := &authn.Authenticator{
		People: f.People, Roles: roles, Sessions: f.Store, Tokens: f.Tokens, GroupsMaxAge: framesGroupsMaxAge,
		Apps: func(context.Context, token.App, token.Scope) (bool, error) { return true, nil }, Jobs: jobs.JobTokenWanted(f.Db),
		Agents: apps.AgentTokens(f.Db, ctrljobs.PeopleAccess{People: f.People, Roles: roles}, apps.TrustPolicy{Config: true, DB: f.Db}, time.Now),
	}
	mux := http.NewServeMux()
	gateway.MountFrames(mux, a, broker, config.FramesCfg{Enabled: true, URL: f.fake.URL, Timeout: metav1.Duration{Duration: 5 * time.Second}, Service: service}, false)
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s.URL
}

// Every scope an agent token may have reads through both tools and is
// refused both writes, propose included; the broker is asked for the
// configured service with the person, the app and the token's scope.
func TestFramesEndpointToolToScopeEveryScope(t *testing.T) {
	t.Parallel()
	f := newFramesFixture(t, nil)
	broker := &stubBroker{}
	base := anyScopeMount(t, f, broker, "org-frames")
	a := f.apps["framer"]
	for _, scope := range []token.Scope{token.ScopeRead, token.ScopePropose, token.ScopeReadWrite} {
		t.Run(string(scope), func(t *testing.T) {
			cs := framesSession(t, base, f.AppToken(a, scope), nil)
			checkToolToScope(t, cs, f.fake)
			broker.mu.Lock()
			last := broker.got[len(broker.got)-1]
			broker.mu.Unlock()
			// Compared field by field: only authn.AgentRequest builds a
			// Request (agenttoken.TestOnlyAuthnBuildsARequest).
			if last.Person != apitest.LocalAlice() || last.Agent != (agenttoken.Agent{Kind: agenttoken.AgentApp, ID: a.Namespace + "/" + a.ObjectName()}) ||
				last.Service != "org-frames" || last.TokenScope != scope {
				t.Fatalf("the broker was asked %+v, want alice's app %s/%s for org-frames at %s", last, a.Namespace, a.ObjectName(), scope)
			}
		})
	}
}

// brokerTokens maps each broker error as the reasons list says; an error
// that is not one of them (a caller gone away, a store failure) gets the
// generic unavailable text from the forwarder.
func TestFramesEndpointMapsEveryBrokerError(t *testing.T) {
	t.Parallel()
	f := newFramesFixture(t, nil)
	for _, tc := range []struct {
		name string
		err  error
		want reasons.MessageCode
	}{
		{name: "off", err: agenttoken.ErrOff, want: reasons.MsgFramesOff},
		{name: "service not listed", err: agenttoken.ErrServiceNotListed, want: reasons.MsgFramesOff},
		{name: "sign in again", err: agenttoken.ErrSignInAgain, want: reasons.MsgFramesSignInAgain},
		{name: "unavailable", err: agenttoken.ErrUnavailable, want: reasons.MsgFramesUnavailable},
		{name: "scope too low", err: agenttoken.ErrScopeTooLow, want: reasons.MsgFramesNotForThisApp},
		{name: "wrapped sign in again", err: fmt.Errorf("mint: %w", agenttoken.ErrSignInAgain), want: reasons.MsgFramesSignInAgain},
		{name: "caller gone", err: context.Canceled, want: reasons.MsgFramesUnavailable},
		{name: "store failure", err: errors.New("agenttoken: read the stored token: disk on fire"), want: reasons.MsgFramesUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			base := anyScopeMount(t, f, &stubBroker{err: tc.err}, "frames")
			cs := framesSession(t, base, f.AppToken(f.apps["framer"], token.ScopeReadWrite), nil)
			if isErr, text := toolText(t, cs, "list_frames", nil); !isErr || text != reasons.Msg(tc.want) {
				t.Fatalf("list_frames = %v %q, want the %s text", isErr, text, tc.want)
			}
		})
	}
}

// The endpoint built from a loaded config (config.Parse, so the defaults are
// applied) forwards: frames.timeout reaches the forwarder as its 10s
// default, not zero, which would fail every call.
func TestFramesEndpointFromALoadedConfig(t *testing.T) {
	t.Parallel()
	fake := newFakeFramesServer(t)
	yaml := "urls:\n  uiHost: javo.example.com\nauth:\n  local:\n    enabled: false\n  oidc:\n    issuer: https://idp.example.com\n    clientID: javo\n" +
		"    clientSecretFile: /run/secrets/sekrit-value\n" +
		"agentTokens:\n  enabled: true\n  services:\n    - {name: frames, audience: frames-api, scope: 'openid email frames-audience', minTokenScope: read}\n" +
		"frames:\n  enabled: true\n  url: " + fake.URL + "\n"
	p, err := config.Parse("config.yaml", []byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	if p.Frames.Timeout.Duration != 10*time.Second {
		t.Fatalf("frames.timeout = %v, want the 10s default", p.Frames.Timeout.Duration)
	}
	f := newFramesFixture(t, func(o *apitest.Options) { o.Frames = p.Frames })
	cs := framesSession(t, f.url, f.AppToken(f.apps["framer"], token.ScopeReadWrite), nil)
	if isErr, text := toolText(t, cs, "list_frames", nil); isErr || text != "frames:list_frames" {
		t.Fatalf("list_frames = %v %q, want Frames' answer", isErr, text)
	}
	if auth, _ := fake.seen(); len(auth) == 0 {
		t.Fatal("the loaded config's Frames was not called")
	}
}

// podTransport sends each request straight to the gateway's handler as a
// pod's request reaches it in the cluster: Host is the internal host
// (JAVO_API_URL), the connection's local address is the gateway pod's own
// (a Service forwards to the pod IP), and the peer is another pod.
type podTransport struct {
	h      http.Handler
	host   string
	local  net.Addr
	bearer string
}

func (p podTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	ctx := context.WithValue(r.Context(), http.LocalAddrContextKey, p.local)
	r = r.Clone(ctx)
	r.Host, r.RemoteAddr = p.host, "10.244.2.9:40312"
	r.Header.Set("Authorization", "Bearer "+p.bearer)
	w := httptest.NewRecorder()
	p.h.ServeHTTP(w, r)
	return w.Result(), nil
}

// The internal host serves the Frames endpoint (Q38): an agent pod calling
// JAVO_API_URL + frames.Route gets Frames' answer, while apps have their own
// host and every other path there goes to the app proxy.
func TestFramesEndpointOnTheInternalHost(t *testing.T) {
	t.Parallel()
	const internal = "javo-gateway.javo-system.svc"
	f := newFramesFixture(t, func(o *apitest.Options) {
		o.Urls, o.InternalHost = pathURLs, internal
	})
	f.MountProxy("http://127.0.0.1:1")
	bearer := f.AppToken(f.apps["framer"], token.ScopeReadWrite)
	podIP := &net.TCPAddr{IP: net.ParseIP("10.244.1.7"), Port: 8080}
	cs := framesSession(t, "http://"+internal, bearer, podTransport{h: f.Srv, host: internal, local: podIP, bearer: bearer})
	if isErr, text := toolText(t, cs, "list_frames", nil); isErr || text != "frames:list_frames" {
		t.Fatalf("list_frames on the internal host = %v %q", isErr, text)
	}

	// go-sdk refuses a request whose listener is on loopback while its Host
	// is not (DNS rebinding protection, mcp/streamable.go:319-325 at
	// v1.8.0). The gateway listens on the pod's address in the cluster, so
	// this is never the internal host's case; it is shown here so a change
	// of either is seen.
	r := httptest.NewRequest(http.MethodPost, "http://"+internal+frames.Route, strings.NewReader(framesInit))
	r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8080}))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	r.Header.Set("Authorization", "Bearer "+bearer)
	w := httptest.NewRecorder()
	f.Srv.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "invalid Host header") {
		t.Fatalf("a loopback listener with the internal host: %d %s", w.Code, w.Body)
	}
}
