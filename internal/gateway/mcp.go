//go:build !local

package gateway

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/modelcontextprotocol/go-sdk/auth"

	"github.com/nebari-dev/javo/internal/actions"
	"github.com/nebari-dev/javo/internal/auth/token"
	"github.com/nebari-dev/javo/internal/authz"
	"github.com/nebari-dev/javo/internal/config"
	"github.com/nebari-dev/javo/internal/connectors"
	"github.com/nebari-dev/javo/internal/connectors/broker"
	"github.com/nebari-dev/javo/internal/connectors/client"
	"github.com/nebari-dev/javo/internal/gateway/apps"
	"github.com/nebari-dev/javo/internal/gateway/authn"
	"github.com/nebari-dev/javo/internal/gateway/problem"
	"github.com/nebari-dev/javo/internal/mcp"
	"github.com/nebari-dev/javo/internal/reasons"
)

// liveCaller is authn.Authenticator.LiveCaller.
type liveCaller func(context.Context, string) (token.Token, authz.Principal, authn.AgentCaps, error)

// tokenVerifier checks an MCP bearer token as the API does (live reports
// whether it works now). Its scope becomes the MCP scopes: write when it may
// propose changes; the API call each tool makes checks the owner and scope
// again. Who the token belongs to is recorded for the connectors' broker.
func tokenVerifier(live liveCaller, roles config.Roles) auth.TokenVerifier {
	return func(ctx context.Context, raw string, _ *http.Request) (*auth.TokenInfo, error) {
		tok, p, caps, err := live(ctx, raw)
		if errors.Is(err, token.ErrInvalid) {
			return nil, fmt.Errorf("%w: %v", auth.ErrInvalidToken, err)
		}
		if err != nil {
			return nil, err
		}
		info := &auth.TokenInfo{UserID: tok.Owner, Scopes: []string{mcp.ScopeRead}}
		if tok.Scope.Allows(http.MethodPost, token.PlansRoute) {
			info.Scopes = append(info.Scopes, mcp.ScopeWrite)
		}
		if tok.ExpiresAt != nil {
			info.Expiration = *tok.ExpiresAt
		}
		mcp.SetCaller(info, connectorCaller(p, roles, tok, caps))
		return info, nil
	}
}

// connectorCaller is who calls a connector: p with tok, whose app may act
// as a coding agent with caps.
func connectorCaller(p authz.Principal, roles config.Roles, tok token.Token, caps authn.AgentCaps) connectors.Caller {
	c := connectors.Caller{Principal: p, Roles: authz.RolesOf(p, roles), Token: tok, AgentApp: caps != (authn.AgentCaps{})}
	if c.AgentApp {
		c.Agent = tok.App.Short
	}
	return c
}

// requestCaller is who an API request calls a connector as: its token's
// owner with the token, or the person in their browser session.
func requestCaller(roles config.Roles) func(context.Context) connectors.Caller {
	return func(ctx context.Context) connectors.Caller {
		tok, _ := authn.APIToken(ctx)
		return connectorCaller(authn.User(ctx), roles, tok, authn.AgentCapsOf(ctx))
	}
}

// connectorBroker is the broker of connectors' tools; nil while connectors
// are off. A binary built with the tag local has none (mcp_local.go).
type connectorBroker = *broker.Broker

// newConnectorBroker is the one broker the MCP endpoint and the plans'
// connector-call action share.
func newConnectorBroker(cfg Config) connectorBroker {
	if cfg.Connectors == nil {
		return nil
	}
	return broker.New(broker.Config{
		Connectors: cfg.Connectors, Forwarder: &client.Client{HTTP: connectorHTTP(cfg)}, Tokens: cfg.ConnectorTokens, Audit: cfg.Store.Audit(), Policy: cfg.ConnectorPolicy,
		PublicURL: cfg.MCP.PublicURL, Now: cfg.Now, Plans: cfg.Plans,
	})
}

// connectorActions are the catalog actions b adds: connector-call.
func connectorActions(b connectorBroker, roles config.Roles) []actions.Action {
	if b == nil {
		return nil
	}
	return []actions.Action{refusalsAsProblems{b.Action(requestCaller(roles))}}
}

// refusalsAsProblems answers the broker's refusals as API problems: the
// broker says why a call was not made, and the status is chosen here. The
// action's other methods (its audit naming) pass through.
type refusalsAsProblems struct{ *broker.CallAction }

var _ apps.PlanAuditor = refusalsAsProblems{}

func (a refusalsAsProblems) Plan(ctx context.Context, p actions.Proposal) (actions.Planned, error) {
	pl, err := a.CallAction.Plan(ctx, p)
	return pl, problemOf(err)
}

func (a refusalsAsProblems) Apply(ctx context.Context, p actions.Proposal) error {
	return problemOf(a.CallAction.Apply(ctx, p))
}

// refusedStatus is the status each kind of broker refusal answers.
var refusedStatus = map[broker.Refused]int{
	broker.RefusedUnavailable:  http.StatusBadGateway,
	broker.RefusedForbidden:    http.StatusForbidden,
	broker.RefusedNotFound:     http.StatusNotFound,
	broker.RefusedChanged:      http.StatusConflict,
	broker.RefusedNotConnected: http.StatusConflict,
	broker.RefusedRejected:     http.StatusUnprocessableEntity,
}

// problemOf is err as an API problem when it is a broker refusal, and err
// unchanged otherwise.
func problemOf(err error) error {
	var r *broker.Refusal
	if !errors.As(err, &r) {
		return err
	}
	status, ok := refusedStatus[r.Kind]
	if !ok {
		status = http.StatusBadGateway
	}
	p := problem.New(status, r.Message)
	if r.Said != "" {
		// In the answer only: a problem's Error() is its title.
		p.Detail = reasons.Msg(reasons.MsgConnectorSaid, r.Message, r.Said)
	}
	return p
}

// mountMCP serves the agent endpoint at /mcp on mux, over the API mux
// serves, and the metadata that says where it is. With connectors on (cb),
// their tools are offered next to Tapas's own. A binary built with the tag
// local carries none of this (mcp_local.go).
func mountMCP(mux *http.ServeMux, doc *huma.OpenAPI, acts []actions.Info, a *authn.Authenticator, cfg Config, cb connectorBroker) {
	var b mcp.Broker
	if cb != nil {
		b = cb
	}
	mux.Handle(mcp.Route, mcp.NewHandler(mcp.Config{
		API: mux, Doc: doc, Actions: acts, Broker: b,
		Verify: tokenVerifier(a.LiveCaller, cfg.Roles), PublicURL: cfg.MCP.PublicURL, Version: "v1alpha1",
	}))
	mux.Handle("GET "+mcp.MetadataRoute, mcp.MetadataHandler(cfg.MCP.PublicURL))
}
