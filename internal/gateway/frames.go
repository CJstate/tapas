//go:build !local

package gateway

import (
	"context"
	"errors"
	"net/http"

	"github.com/nebari-dev/javo/internal/config"
	"github.com/nebari-dev/javo/internal/frames"
	"github.com/nebari-dev/javo/internal/frames/framesmcp"
	"github.com/nebari-dev/javo/internal/gateway/agenttoken"
	"github.com/nebari-dev/javo/internal/gateway/authn"
	"github.com/nebari-dev/javo/internal/gateway/problem"
	"github.com/nebari-dev/javo/internal/reasons"
)

// serviceTokens is what the Frames endpoint needs of the agent token
// broker (*agenttoken.Broker).
type serviceTokens interface {
	Token(ctx context.Context, r agenttoken.Request) (agenttoken.Issued, error)
}

// brokerTokens is the Frames endpoint's frames.TokenSource: the Frames
// token of the person a request acts for, minted by the broker for service.
type brokerTokens struct {
	broker  serviceTokens
	service string
}

// Token builds the broker request from the request context RequireAgentToken
// filled (authn.AgentRequest) and asks the broker. The refusals the agent
// may read become a *frames.Refusal with the text the reasons list names;
// any other error, such as the caller having gone away, is returned as it
// is and the forwarder answers its generic text.
func (b brokerTokens) Token(ctx context.Context) (string, error) {
	req, err := authn.AgentRequest(ctx, b.service)
	if err != nil {
		return "", framesRefusal(err)
	}
	iss, err := b.broker.Token(ctx, req)
	if err != nil {
		return "", framesRefusal(err)
	}
	return iss.Token, nil
}

// framesRefusal maps an AgentRequest or broker error to the agent's text.
func framesRefusal(err error) error {
	var code reasons.MessageCode
	switch {
	case errors.Is(err, authn.ErrNoAgent), errors.Is(err, agenttoken.ErrScopeTooLow):
		code = reasons.MsgFramesNotForThisApp
	case errors.Is(err, agenttoken.ErrSignInAgain):
		code = reasons.MsgFramesSignInAgain
	case errors.Is(err, agenttoken.ErrUnavailable):
		code = reasons.MsgFramesUnavailable
	case errors.Is(err, agenttoken.ErrOff), errors.Is(err, agenttoken.ErrServiceNotListed):
		code = reasons.MsgFramesOff
	default:
		return err
	}
	return &frames.Refusal{Message: reasons.Msg(code)}
}

// requireFramesCap answers 403 to a request whose token is not a coding
// agent's with the Frames cap (Q41). It runs behind RequireAgentToken, which
// passes any live token on, and before MCP and the broker: AgentRequest
// alone would take an agent with another cap, and Frames' minTokenScope is
// read, so the broker would mint for it.
func requireFramesCap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !authn.ViaFramesToken(r.Context()) {
			problem.Write(w, http.StatusForbidden, reasons.Msg(reasons.MsgFramesNotForThisApp))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// mountFrames serves the Frames endpoint at frames.Route on mux: an agent's
// app token with the Frames cap reaches Frames' read tools with its
// person's Frames token from tokens. A binary built with the tag local
// carries none of it (frames_local.go).
func mountFrames(mux *http.ServeMux, a *authn.Authenticator, tokens serviceTokens, f config.FramesCfg, writes bool) {
	h := framesmcp.NewHandler(framesmcp.Config{
		URL: f.URL, Timeout: f.Timeout.Duration, Version: "v1alpha1",
		Tokens: brokerTokens{broker: tokens, service: f.Service}, Writes: writes,
	})
	mux.Handle(frames.Route, http.NewCrossOriginProtection().Handler(a.RequireAgentToken(requireFramesCap(h))))
}
