package authn

import (
	"context"
	"errors"

	"github.com/nebari-dev/javo/internal/gateway/agenttoken"
)

// ErrNoAgent is AgentRequest's answer for a request that did not come with
// the token of a coding agent's app (Q38, Q45): a browser session, a
// personal API token, a job's token, a shared app's token or a non-agent
// app's token, or a request behind neither RequireUser nor
// RequireAgentToken.
var ErrNoAgent = errors.New("the request did not come with a coding agent's app token")

// AgentRequest is the one constructor of agenttoken.Request: a coding
// agent asking the broker for a token for service. Person is the person the
// request was authenticated as and Agent the app whose token it came with;
// TokenScope is that token's scope (Q67). It reads only the request context
// RequireUser (under /api/) or RequireAgentToken (any other mount) filled,
// so the caller sets none of them.
//
// It builds a request only when the request came with an app's token whose
// AgentCaps, read again on every request by Authenticator.Agents and
// narrowed by capsOf, have at least one of Deploy, Model or Trusted (Q57):
// the app is private and its template an agent template its owner may still
// use. Anything else is ErrNoAgent and the zero Request.
func AgentRequest(ctx context.Context, service string) (agenttoken.Request, error) {
	tok, ok := APIToken(ctx)
	if !ok || tok.App == nil {
		return agenttoken.Request{}, ErrNoAgent
	}
	caps, _ := ctx.Value(agentKey{}).(AgentCaps)
	if !caps.Deploy && !caps.Model && !caps.Trusted {
		return agenttoken.Request{}, ErrNoAgent
	}
	return agenttoken.Request{
		Person:     User(ctx).ID,
		Agent:      agenttoken.Agent{Kind: agenttoken.AgentApp, ID: tok.App.Namespace + "/" + tok.App.Name},
		Service:    service,
		TokenScope: tok.Scope,
	}, nil
}
