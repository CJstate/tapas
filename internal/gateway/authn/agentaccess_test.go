package authn_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/nebari-dev/javo/internal/auth/token"
	"github.com/nebari-dev/javo/internal/authz"
	"github.com/nebari-dev/javo/internal/config"
	ctrljobs "github.com/nebari-dev/javo/internal/controller/jobs"
	"github.com/nebari-dev/javo/internal/gateway/agenttoken"
	"github.com/nebari-dev/javo/internal/gateway/apitest"
	"github.com/nebari-dev/javo/internal/gateway/apps"
	"github.com/nebari-dev/javo/internal/gateway/authn"
	"github.com/nebari-dev/javo/internal/gateway/gatewaytest"
	"github.com/nebari-dev/javo/internal/gateway/jobs"
	"github.com/nebari-dev/javo/internal/model"
	"github.com/nebari-dev/javo/internal/reasons"
)

// agentRequestPath is a test route under /api/ whose handler calls
// authn.AgentRequest and says what it built.
const agentRequestPath = "/api/test/agent-request"

// agentRequestJSON is what the test route answers: the request built, or
// whether the error was ErrNoAgent and its text.
type agentRequestJSON struct {
	Person, Kind, ID, Service, TokenScope string
	NoAgent                               bool
	Err                                   string
}

// agentRequestFixture is a gateway with the test route and alice's and bob's
// apps:
//   - coder, deployer, modeller, trustee: private apps of coding-agent
//     templates (both caps, agentDeploy only, agentModel only, trusted only);
//   - reader: a private coder app with read API access;
//   - shared: a coder app shared with everyone signed in;
//   - plain: an app of a template with an API token and no agent caps;
//   - bobcoder: bob's private coder app;
//   - carolcoder: the private coder app of carol, who last signed in
//     longer ago than api.tokens.groupsMaxAge;
//
// and alice's job nightly, whose template gives its runs a token.
//
// It also mounts outside /api/ (RequireAgentToken):
//   - outsidePath: the caller handler behind RequireAgentToken;
//   - barePath: the caller handler behind no middleware;
//   - failingPath: the caller handler behind RequireAgentToken of an
//     Authenticator whose Agents always fails;
//   - anyScopePath: the same of an Authenticator whose Apps wants an app
//     token of any scope.
//
// calls counts the requests that reached the caller handler.
type agentRequestFixture struct {
	*apitest.Fixture
	alice *http.Cookie
	apps  map[string]*model.App
	job   model.Job
	calls *atomic.Int64
}

func newAgentRequestFixture(t *testing.T) agentRequestFixture {
	t.Helper()
	tpl := func(name string, deploy, mdl bool) *model.Template {
		x := apitest.CodingAgentTemplate()
		x.Name, x.Spec.DisplayName, x.Spec.AgentDeploy, x.Spec.AgentModel = name, name, deploy, mdl
		return x
	}
	app := func(owner, short, template string) *model.App {
		a := gatewaytest.Workspace(short, owner, short)
		a.Template = template
		return a
	}
	apps := map[string]*model.App{
		"coder":      app(apitest.LocalAlice(), "coder", "coder"),
		"deployer":   app(apitest.LocalAlice(), "deployer", "deploy-only"),
		"modeller":   app(apitest.LocalAlice(), "modeller", "model-only"),
		"trustee":    app(apitest.LocalAlice(), "trustee", "trust-only"),
		"reader":     app(apitest.LocalAlice(), "reader", "coder"),
		"shared":     app(apitest.LocalAlice(), "shared", "coder"),
		"plain":      app(apitest.LocalAlice(), "plain", "agent"),
		"bobcoder":   app(apitest.PersonID("bob"), "bobcoder", "coder"),
		"carolcoder": app(apitest.PersonID("carol"), "carolcoder", "coder"),
	}
	apps["reader"].APIAccess = model.APIAccessRead
	apps["shared"].Sharing = model.Sharing{Access: model.AccessSignedIn}
	jobTpl := apitest.JobTemplateObj()
	jobTpl.Spec.APIToken = true
	objs := []any{
		apitest.CodingAgentTemplate(), tpl("deploy-only", true, false), tpl("model-only", false, true), tpl("trust-only", false, false),
		apitest.AgentTemplate(), jobTpl, apitest.JobObj(apitest.LocalAlice(), "nightly"),
	}
	for _, a := range apps {
		objs = append(objs, a)
	}
	people := []apitest.TestPerson{{Username: "bob"}, apitest.SignedIn("carol", time.Now().Add(-2*fixtureGroupsMaxAge))}
	f := apitest.New(t, apitest.Options{Engines: apitest.TestEngines(), People: people, GroupsMaxAge: fixtureGroupsMaxAge}, objs...)
	huma.Register(f.Srv.API, huma.Operation{OperationID: "testAgentRequest", Method: http.MethodGet, Path: agentRequestPath},
		func(ctx context.Context, _ *struct{}) (*struct{ Body agentRequestJSON }, error) {
			req, err := authn.AgentRequest(ctx, "frames")
			out := &struct{ Body agentRequestJSON }{Body: agentRequestJSON{
				Person: req.Person, Kind: req.Agent.Kind, ID: req.Agent.ID, Service: req.Service, TokenScope: string(req.TokenScope),
			}}
			if err != nil {
				out.Body.NoAgent, out.Body.Err = errors.Is(err, authn.ErrNoAgent), err.Error()
			}
			return out, nil
		})
	huma.Register(f.Srv.API, huma.Operation{OperationID: "testCaller", Method: http.MethodGet, Path: callerAPIPath},
		func(ctx context.Context, _ *struct{}) (*struct{ Body callerJSON }, error) {
			return &struct{ Body callerJSON }{Body: callerOf(ctx)}, nil
		})
	calls := &atomic.Int64{}
	caller := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(callerOf(r.Context())); err != nil {
			t.Error(err)
		}
	})
	auth := outsideAuthenticator(f)
	f.Srv.Handle(outsidePath, auth.RequireAgentToken(caller))
	f.Srv.Handle(barePath, caller)
	failing := outsideAuthenticator(f)
	failing.Agents = func(context.Context, token.App) (authn.AgentCaps, error) {
		return authn.AgentCaps{}, errors.New("the apps table is gone")
	}
	f.Srv.Handle(failingPath, failing.RequireAgentToken(caller))
	anyScope := outsideAuthenticator(f)
	anyScope.Apps = func(context.Context, token.App, token.Scope) (bool, error) { return true, nil }
	f.Srv.Handle(anyScopePath, anyScope.RequireAgentToken(caller))
	alice := f.LoginAlice()
	for _, a := range apps {
		*a = *f.GetWorkspace(a.Owner, a.Name)
	}
	if _, err := f.Db.Apps().SetTrust(context.Background(), model.Actor{Person: apitest.LocalAlice()}, apps["trustee"].ID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	job, err := f.Db.Jobs().GetByOwnerName(context.Background(), apitest.LocalAlice(), "nightly")
	if err != nil {
		t.Fatal(err)
	}
	return agentRequestFixture{Fixture: f, alice: alice, apps: apps, job: job, calls: calls}
}

// ask calls the test route with the bearer token text (none when "") and the
// cookie c (none when nil).
func (f agentRequestFixture) ask(text string, c *http.Cookie) agentRequestJSON {
	f.T.Helper()
	rec := f.Do("GET", agentRequestPath, "", c)
	if text != "" {
		rec = f.Bearer("GET", agentRequestPath, "", text, c)
	}
	if rec.Code != http.StatusOK {
		f.T.Fatalf("the test route: %d %s", rec.Code, rec.Body)
	}
	got := apitest.Decode[agentRequestJSON](f.T, rec)
	if text != "" && strings.Contains(rec.Body.String(), text) {
		f.T.Fatal("the answer carries the token")
	}
	return got
}

func (f agentRequestFixture) personal(owner string, scope token.Scope) string {
	f.T.Helper()
	text, _, err := f.Tokens.Create(context.Background(), model.Actor{Person: owner}, token.Token{Name: "laptop", Owner: owner, Scope: scope})
	if err != nil {
		f.T.Fatal(err)
	}
	return text
}

func (f agentRequestFixture) jobToken() string {
	f.T.Helper()
	text, _, err := f.Tokens.Create(context.Background(), model.Actor{System: model.SystemController}, token.Token{
		Name: "job nightly", Owner: f.job.Owner, Scope: token.ScopeReadWrite, Job: f.job.ID,
	})
	if err != nil {
		f.T.Fatal(err)
	}
	return text
}

// agentID is the Agent.ID AgentRequest gives the app's token.
func agentID(a *model.App) string { return a.Namespace + "/" + a.ObjectName() }

// AgentRequest builds a request only for the token of a coding agent's app
// (Q38, Q45, Q57): the person and the agent come from that token, and its
// scope rides along (Q67). Everything else is ErrNoAgent with nothing built.
func TestAgentRequestOnlyForACodingAgentsAppToken(t *testing.T) {
	t.Parallel()
	f := newAgentRequestFixture(t)
	alice, bob := apitest.LocalAlice(), apitest.PersonID("bob")
	built := func(person, app string, scope token.Scope) agentRequestJSON {
		return agentRequestJSON{Person: person, Kind: agenttoken.AgentApp, ID: agentID(f.apps[app]), Service: "frames", TokenScope: string(scope)}
	}
	for _, tc := range []struct {
		name   string
		bearer func() string
		cookie *http.Cookie
		want   agentRequestJSON // zero: ErrNoAgent
	}{
		{name: "a coding agent's app token", bearer: func() string { return f.AppToken(f.apps["coder"], token.ScopeReadWrite) },
			want: built(alice, "coder", token.ScopeReadWrite)},
		{name: "an agent with agentDeploy only", bearer: func() string { return f.AppToken(f.apps["deployer"], token.ScopeReadWrite) },
			want: built(alice, "deployer", token.ScopeReadWrite)},
		{name: "an agent with agentModel only", bearer: func() string { return f.AppToken(f.apps["modeller"], token.ScopeReadWrite) },
			want: built(alice, "modeller", token.ScopeReadWrite)},
		{name: "an agent its owner trusts and nothing else", bearer: func() string { return f.AppToken(f.apps["trustee"], token.ScopeReadWrite) },
			want: built(alice, "trustee", token.ScopeReadWrite)},
		{name: "the token's scope rides along", bearer: func() string { return f.AppToken(f.apps["reader"], token.ScopeRead) },
			want: built(alice, "reader", token.ScopeRead)},
		{name: "bob's agent with alice's cookie is bob's", bearer: func() string { return f.AppToken(f.apps["bobcoder"], token.ScopeReadWrite) }, cookie: f.alice,
			want: built(bob, "bobcoder", token.ScopeReadWrite)},
		{name: "a browser session", cookie: f.alice},
		{name: "a personal API token", bearer: func() string { return f.personal(alice, token.ScopeReadWrite) }},
		{name: "a personal admin token", bearer: func() string { return f.personal(alice, token.ScopeAdmin) }},
		{name: "a shared app's token", bearer: func() string { return f.AppToken(f.apps["shared"], token.ScopeReadWrite) }},
		{name: "a non-agent app's token", bearer: func() string { return f.AppToken(f.apps["plain"], token.ScopeReadWrite) }},
		{name: "a job's token", bearer: func() string { return f.jobToken() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var text string
			if tc.bearer != nil {
				text = tc.bearer()
			}
			got := f.ask(text, tc.cookie)
			if tc.want == (agentRequestJSON{}) {
				if !got.NoAgent || got.Person != "" || got.Kind != "" || got.ID != "" || got.Service != "" || got.TokenScope != "" {
					t.Fatalf("got %+v, want ErrNoAgent and nothing built", got)
				}
				return
			}
			if got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

// Caps and ownership are read on every request: an agent app shared after
// its token was made is refused on the next request.
func TestAgentRequestStopsOnceTheAppIsShared(t *testing.T) {
	t.Parallel()
	f := newAgentRequestFixture(t)
	app := f.apps["coder"]
	text := f.AppToken(app, token.ScopeReadWrite)
	if got := f.ask(text, nil); got.NoAgent || got.Person != apitest.LocalAlice() {
		t.Fatalf("before sharing: %+v", got)
	}
	if _, err := f.Db.Apps().UpdateSpec(context.Background(), model.Actor{Person: app.Owner}, app.ID, app.Version, func(a *model.App) error {
		a.Sharing = model.Sharing{Access: model.AccessSignedIn}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got := f.ask(text, nil); !got.NoAgent || got.Person != "" {
		t.Fatalf("after sharing: %+v, want ErrNoAgent", got)
	}
}

// Behind neither RequireUser nor RequireAgentToken there is no caller:
// every call is ErrNoAgent (Q66).
func TestAgentRequestWithoutTheMiddlewareIsNoAgent(t *testing.T) {
	t.Parallel()
	req, err := authn.AgentRequest(context.Background(), "frames")
	if !errors.Is(err, authn.ErrNoAgent) || req != (agenttoken.Request{}) {
		t.Fatalf("got %+v, %v; want ErrNoAgent and nothing built", req, err)
	}
}

// fixtureGroupsMaxAge is api.tokens.groupsMaxAge in the agent request
// fixture, for the gateway and for outsideAuthenticator alike.
const fixtureGroupsMaxAge = 30 * 24 * time.Hour

// Paths of the agent request fixture: callerAPIPath is under /api/ (behind
// the gateway's own RequireUser); the others are mounts of their own.
const (
	callerAPIPath = "/api/test/caller"
	outsidePath   = "/test/agent-request"
	barePath      = "/test/no-middleware"
	failingPath   = "/test/agents-fail"
	anyScopePath  = "/test/any-scope"
)

// callerJSON is what a handler sees of its caller through the authn
// accessors, and what AgentRequest builds there.
type callerJSON struct {
	Request                                    agentRequestJSON
	User                                       authz.Principal
	TokenID                                    string
	Trusted, ViaAgentToken, ViaAgentModelToken bool
}

func callerOf(ctx context.Context) callerJSON {
	out := callerJSON{
		User: authn.User(ctx), Trusted: authn.Trusted(ctx),
		ViaAgentToken: authn.ViaAgentToken(ctx), ViaAgentModelToken: authn.ViaAgentModelToken(ctx),
	}
	if tok, ok := authn.APIToken(ctx); ok {
		out.TokenID = tok.ID
	}
	req, err := authn.AgentRequest(ctx, "frames")
	out.Request = agentRequestJSON{Person: req.Person, Kind: req.Agent.Kind, ID: req.Agent.ID, Service: req.Service, TokenScope: string(req.TokenScope)}
	if err != nil {
		out.Request.NoAgent, out.Request.Err = errors.Is(err, authn.ErrNoAgent), err.Error()
	}
	return out
}

// outsideAuthenticator is an Authenticator over f's people, token store and
// database, with the token checks gateway.NewServer gives its own
// (internal/gateway/server.go:280-285): the app and job checks, the agent
// caps of apps.AgentTokens with trust allowed, and the fixture's roles and
// groupsMaxAge. TestRequireAgentTokenAnswersAsRequireUser shows it agrees
// with the gateway's on every token kind.
func outsideAuthenticator(f *apitest.Fixture) *authn.Authenticator {
	var roles config.Roles
	roles.PlatformAdmin.Groups = []string{"javo-admins"}
	return &authn.Authenticator{
		People: f.People, Roles: roles, Sessions: f.Store, Tokens: f.Tokens, GroupsMaxAge: fixtureGroupsMaxAge,
		Apps: apps.AppTokenWanted(f.Db), Jobs: jobs.JobTokenWanted(f.Db),
		Agents: apps.AgentTokens(f.Db, ctrljobs.PeopleAccess{People: f.People, Roles: roles}, apps.TrustPolicy{Config: true, DB: f.Db}, time.Now),
	}
}

// send makes a request to path with method, the bearer token text (no
// Authorization header when "") and the cookie c (none when nil).
func (f agentRequestFixture) send(method, path, text string, c *http.Cookie) *httptest.ResponseRecorder {
	f.T.Helper()
	if text != "" {
		return f.Bearer(method, path, "", text, c)
	}
	return f.Do(method, path, "", c)
}

// caller is what the caller handler at path saw, which must have answered 200.
func (f agentRequestFixture) caller(method, path, text string, c *http.Cookie) callerJSON {
	f.T.Helper()
	rec := f.send(method, path, text, c)
	if rec.Code != http.StatusOK {
		f.T.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
	}
	if text != "" && strings.Contains(rec.Body.String(), text) {
		f.T.Fatal("the answer carries the token")
	}
	return apitest.Decode[callerJSON](f.T, rec)
}

// Outside /api/, RequireAgentToken gives a handler the same picture of the
// caller as RequireUser gives under /api/ for one bearer token (Q66): the
// person, the token's record and the agent caps, so AgentRequest answers
// row for row as it does under /api/, and User, APIToken, Trusted,
// ViaAgentToken and ViaAgentModelToken answer the same. A live token that
// is not a coding agent's reaches the handler with zero caps and is not
// refused (Q71). Without the middleware, every row is ErrNoAgent.
func TestRequireAgentTokenAnswersAsRequireUser(t *testing.T) {
	t.Parallel()
	f := newAgentRequestFixture(t)
	alice, bob := apitest.LocalAlice(), apitest.PersonID("bob")
	built := func(person, app string, scope token.Scope) agentRequestJSON {
		return agentRequestJSON{Person: person, Kind: agenttoken.AgentApp, ID: agentID(f.apps[app]), Service: "frames", TokenScope: string(scope)}
	}
	for _, tc := range []struct {
		name   string
		bearer func() string
		cookie *http.Cookie
		owner  string
		want   agentRequestJSON // zero: ErrNoAgent
	}{
		{name: "a coding agent's app token", bearer: func() string { return f.AppToken(f.apps["coder"], token.ScopeReadWrite) },
			owner: alice, want: built(alice, "coder", token.ScopeReadWrite)},
		{name: "an agent with agentDeploy only", bearer: func() string { return f.AppToken(f.apps["deployer"], token.ScopeReadWrite) },
			owner: alice, want: built(alice, "deployer", token.ScopeReadWrite)},
		{name: "an agent with agentModel only", bearer: func() string { return f.AppToken(f.apps["modeller"], token.ScopeReadWrite) },
			owner: alice, want: built(alice, "modeller", token.ScopeReadWrite)},
		{name: "an agent its owner trusts and nothing else", bearer: func() string { return f.AppToken(f.apps["trustee"], token.ScopeReadWrite) },
			owner: alice, want: built(alice, "trustee", token.ScopeReadWrite)},
		{name: "the token's scope rides along", bearer: func() string { return f.AppToken(f.apps["reader"], token.ScopeRead) },
			owner: alice, want: built(alice, "reader", token.ScopeRead)},
		{name: "bob's agent with alice's cookie is bob's", bearer: func() string { return f.AppToken(f.apps["bobcoder"], token.ScopeReadWrite) }, cookie: f.alice,
			owner: bob, want: built(bob, "bobcoder", token.ScopeReadWrite)},
		{name: "a personal API token", bearer: func() string { return f.personal(alice, token.ScopeReadWrite) }, owner: alice},
		{name: "a personal admin token", bearer: func() string { return f.personal(alice, token.ScopeAdmin) }, owner: alice},
		{name: "a shared app's token", bearer: func() string { return f.AppToken(f.apps["shared"], token.ScopeReadWrite) }, owner: alice},
		{name: "a non-agent app's token", bearer: func() string { return f.AppToken(f.apps["plain"], token.ScopeReadWrite) }, owner: alice},
		{name: "a job's token", bearer: func() string { return f.jobToken() }, owner: alice},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := tc.bearer()
			live, err := f.Tokens.Authenticate(context.Background(), text)
			if err != nil {
				t.Fatal(err)
			}
			outside := f.caller(http.MethodGet, outsidePath, text, tc.cookie)
			if under := f.caller(http.MethodGet, callerAPIPath, text, tc.cookie); !reflect.DeepEqual(outside, under) {
				t.Fatalf("outside /api/:\n%+v\nunder /api/:\n%+v", outside, under)
			}
			if outside.User.ID != tc.owner || outside.TokenID != live.ID {
				t.Fatalf("user %q, token %q; want %q, %q", outside.User.ID, outside.TokenID, tc.owner, live.ID)
			}
			if tc.want == (agentRequestJSON{}) {
				r := outside.Request
				if !r.NoAgent || r.Person != "" || r.Kind != "" || r.ID != "" || r.Service != "" || r.TokenScope != "" {
					t.Fatalf("got %+v, want ErrNoAgent and nothing built", r)
				}
				if outside.Trusted || outside.ViaAgentToken || outside.ViaAgentModelToken {
					t.Fatalf("got %+v, want zero caps", outside)
				}
			} else if outside.Request != tc.want {
				t.Fatalf("got %+v, want %+v", outside.Request, tc.want)
			}
			bare := f.caller(http.MethodGet, barePath, text, tc.cookie)
			if !bare.Request.NoAgent || bare.User.ID != "" || bare.TokenID != "" {
				t.Fatalf("without the middleware: %+v, want ErrNoAgent and no caller", bare)
			}
		})
	}
}

// RequireAgentToken answers 401 invalid_token, with the reason, for a
// request with no bearer token or one that is not live, and does not call
// the handler; it never reads a cookie.
func TestRequireAgentTokenRefusesWhatIsNotALiveToken(t *testing.T) {
	t.Parallel()
	f := newAgentRequestFixture(t)
	alice := apitest.LocalAlice()
	past := time.Now().Add(-time.Hour)
	for _, tc := range []struct {
		name   string
		bearer func() string // nil: no Authorization header
		header string        // an Authorization header sent as it is, in place of bearer
		cookie *http.Cookie
		want   reasons.MessageCode
	}{
		{name: "no bearer token", want: reasons.MsgTokenInvalid},
		{name: "a browser session's cookie alone", cookie: f.alice, want: reasons.MsgTokenInvalid},
		{name: "another scheme", header: "Basic YWxpY2U6YWxpY2UtcGFzc3dvcmQ=", want: reasons.MsgTokenInvalid},
		{name: "an empty bearer token with alice's cookie", header: "Bearer ", cookie: f.alice, want: reasons.MsgTokenInvalid},
		{name: "an unknown token", bearer: func() string { return "not-a-token" }, want: reasons.MsgTokenInvalid},
		{name: "a revoked token", bearer: func() string {
			text := f.personal(alice, token.ScopeReadWrite)
			tok, err := f.Tokens.Authenticate(context.Background(), text)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.Tokens.Revoke(context.Background(), model.Actor{Person: alice}, alice, tok.ID); err != nil {
				t.Fatal(err)
			}
			return text
		}, want: reasons.MsgTokenInvalid},
		{name: "an expired token", bearer: func() string {
			text, _, err := f.Tokens.Create(context.Background(), model.Actor{Person: alice}, token.Token{Name: "old", Owner: alice, Scope: token.ScopeReadWrite, ExpiresAt: &past})
			if err != nil {
				t.Fatal(err)
			}
			return text
		}, want: reasons.MsgTokenInvalid},
		{name: "a token its app no longer wants", bearer: func() string { return f.AppToken(f.apps["coder"], token.ScopeRead) }, want: reasons.MsgTokenInvalid},
		{name: "a token paused by groupsMaxAge", bearer: func() string { return f.AppToken(f.apps["carolcoder"], token.ScopeReadWrite) }, want: reasons.MsgTokenSignInAgain},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, outsidePath, nil)
			var text string
			switch {
			case tc.header != "":
				r.Header.Set("Authorization", tc.header)
			case tc.bearer != nil:
				text = tc.bearer()
				r.Header.Set("Authorization", "Bearer "+text)
			}
			if tc.cookie != nil {
				r.AddCookie(tc.cookie)
			}
			before := f.calls.Load()
			rec := httptest.NewRecorder()
			f.Srv.ServeHTTP(rec, r)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("got %d %s, want 401", rec.Code, rec.Body)
			}
			if got := rec.Header().Get("WWW-Authenticate"); got != `Bearer error="invalid_token"` {
				t.Fatalf("WWW-Authenticate %q", got)
			}
			if p := apitest.Decode[apitest.Problem](t, rec); p.Title != reasons.Msg(tc.want) {
				t.Fatalf("title %q, want %q", p.Title, reasons.Msg(tc.want))
			}
			if f.calls.Load() != before {
				t.Fatal("the handler was called")
			}
			if text != "" && strings.Contains(rec.Body.String(), text) {
				t.Fatal("the answer carries the token")
			}
		})
	}
}

// A read token reaches the handler whatever the method (Q67): what a scope
// may do on a consumer's route is the consumer's decision.
func TestRequireAgentTokenLeavesTheMethodToTheHandler(t *testing.T) {
	t.Parallel()
	f := newAgentRequestFixture(t)
	text := f.AppToken(f.apps["reader"], token.ScopeRead)
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete} {
		t.Run(method, func(t *testing.T) {
			got := f.caller(method, outsidePath, text, nil)
			want := agentRequestJSON{Person: apitest.LocalAlice(), Kind: agenttoken.AgentApp, ID: agentID(f.apps["reader"]), Service: "frames", TokenScope: string(token.ScopeRead)}
			if got.Request != want {
				t.Fatalf("got %+v, want %+v", got.Request, want)
			}
		})
	}
}

// RequireAgentToken records the token's last use, as /api/ does.
func TestRequireAgentTokenRecordsLastUse(t *testing.T) {
	t.Parallel()
	f := newAgentRequestFixture(t)
	text := f.AppToken(f.apps["coder"], token.ScopeReadWrite)
	tok, err := f.Tokens.Authenticate(context.Background(), text)
	if err != nil {
		t.Fatal(err)
	}
	if tok.LastUsedAt != nil {
		t.Fatalf("used before the request: %v", tok.LastUsedAt)
	}
	f.caller(http.MethodGet, outsidePath, text, nil)
	if tok, err = f.Tokens.Get(context.Background(), tok.ID); err != nil {
		t.Fatal(err)
	}
	if tok.LastUsedAt == nil {
		t.Fatal("the request's use was not recorded")
	}
}

// An error reading the agent caps is a 500, the handler is not called, and
// neither the answer nor the log carries the token. Not parallel: it
// captures the process's log.
func TestRequireAgentTokenFailsClosedWhenTheCapsCannotBeRead(t *testing.T) {
	f := newAgentRequestFixture(t)
	logs := apitest.CaptureLogs(t)
	text := f.AppToken(f.apps["coder"], token.ScopeReadWrite)
	before := f.calls.Load()
	rec := f.send(http.MethodGet, failingPath, text, nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("got %d %s, want 500", rec.Code, rec.Body)
	}
	if f.calls.Load() != before {
		t.Fatal("the handler was called")
	}
	if strings.Contains(rec.Body.String(), text) || strings.Contains(logs.String(), text) {
		t.Fatal("the answer or the log carries the token")
	}
	if !strings.Contains(logs.String(), "the apps table is gone") {
		t.Fatalf("the failure was not logged: %s", logs)
	}
}

// The caps are those of the token as it is held (capsOf): trust never
// raises a token's scope, so a trusted agent's token that is not read-write
// is not Trusted. The gateway's Apps check refuses such a token before
// that, so this mount wants app tokens of any scope.
func TestRequireAgentTokenNarrowsTheCapsToTheTokensScope(t *testing.T) {
	t.Parallel()
	f := newAgentRequestFixture(t)
	for _, tc := range []struct {
		scope   token.Scope
		trusted bool
	}{
		{scope: token.ScopeReadWrite, trusted: true},
		{scope: token.ScopeRead, trusted: false},
		{scope: token.ScopeAdmin, trusted: false},
	} {
		t.Run(string(tc.scope), func(t *testing.T) {
			got := f.caller(http.MethodGet, anyScopePath, f.AppToken(f.apps["trustee"], tc.scope), nil)
			if got.Trusted != tc.trusted || got.Request.NoAgent == tc.trusted {
				t.Fatalf("got %+v, want Trusted %v", got, tc.trusted)
			}
		})
	}
}
