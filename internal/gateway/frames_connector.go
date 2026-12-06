//go:build !local

package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/url"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nebari-dev/javo/internal/config"
	"github.com/nebari-dev/javo/internal/connectors"
	"github.com/nebari-dev/javo/internal/connectors/broker"
	"github.com/nebari-dev/javo/internal/connectors/client"
	"github.com/nebari-dev/javo/internal/gateway/agenttoken"
	"github.com/nebari-dev/javo/internal/gateway/authn"
	"github.com/nebari-dev/javo/internal/httpx"
	"github.com/nebari-dev/javo/internal/reasons"
)

// FramesConnectorSlug is the built-in Frames connector's short name: its
// tools are frames__list_frames, frames__get_frame, frames__create_frame and
// frames__update_frame on /mcp, and a
// connector policy rule matches it as input.where.connector == "frames".
const FramesConnectorSlug = "frames"

// framesConnectorID is the built-in connector's id. A plan records it, and
// applying the plan checks it again, so it must never change.
const framesConnectorID = "builtin-frames"

// framesConnector is Frames as a connector of the broker, from the frames
// section: the one way agents reach Frames. Its reads run at once; each
// write becomes a plan the person approves in the browser. Every call is
// checked against the connector policy.
func framesConnector(f config.FramesCfg) (connectors.Connector, bool) {
	endpoint, err := url.JoinPath(f.URL, "mcp")
	if err != nil || f.URL == "" {
		return connectors.Connector{}, false
	}
	return connectors.Connector{
		ID: framesConnectorID, Slug: FramesConnectorSlug, Name: "Frames", URL: endpoint,
		Enabled: true, AllowedGroups: []string{"*"}, Rev: "1",
		NotConnected: reasons.Msg(reasons.MsgFramesSignInAgain),
		ToolModes: map[string]connectors.ToolMode{
			"list_frames":  connectors.ToolRead,
			"get_frame":    connectors.ToolRead,
			"create_frame": connectors.ToolWrite,
			"update_frame": connectors.ToolWrite,
		},
	}, true
}

// withFrames is the connector registry with the built-in Frames connector
// first. A connector an admin added with the short name frames is hidden:
// the built-in one takes its name.
type withFrames struct {
	base   broker.Connectors
	frames connectors.Connector
}

func (w withFrames) ListEnabled(ctx context.Context) ([]connectors.Connector, error) {
	conns, err := w.base.ListEnabled(ctx)
	if err != nil {
		return nil, err
	}
	out := []connectors.Connector{w.frames}
	for _, c := range conns {
		if c.Slug == FramesConnectorSlug {
			slog.Warn("a connector named frames is hidden by the built-in Frames connector", "connector_id", c.ID)
			continue
		}
		out = append(out, c)
	}
	return out, nil
}

func (w withFrames) BySlug(ctx context.Context, slug string) (connectors.Connector, error) {
	if slug == FramesConnectorSlug {
		return w.frames, nil
	}
	return w.base.BySlug(ctx, slug)
}

// framesTokens gives the built-in Frames connector the person's Frames token
// from the agent token broker, through the caller's ServiceToken, and every
// other connector its bearer from base (the vault).
//
// An agent gets the token only when its app has the Frames cap, as on the
// Frames endpoint. A plan is applied in the person's browser session, with
// no app token: the person approved the exact call, and the agent that
// proposed it was checked when it was planned.
type framesTokens struct {
	base    connectors.TokenSource
	service string
}

var _ broker.CallerTokens = framesTokens{}

func (t framesTokens) Token(ctx context.Context, c connectors.Connector, subject string) (string, error) {
	if c.Slug == FramesConnectorSlug {
		return "", connectors.ErrNotConnected // needs the caller (TokenFor)
	}
	if t.base == nil {
		return "", connectors.ErrNotConnected
	}
	return t.base.Token(ctx, c, subject)
}

func (t framesTokens) TokenFor(ctx context.Context, c connectors.Connector, caller connectors.Caller) (string, error) {
	if c.Slug != FramesConnectorSlug {
		return t.Token(ctx, c, caller.Principal.ID)
	}
	agent := caller.Token.ID != ""
	if caller.ServiceToken == nil || agent && (!caller.Frames || caller.Token.App == nil || caller.Token.Job != "") {
		return "", connectors.ErrNotConnected
	}
	tok, err := caller.ServiceToken(ctx, t.service)
	if err != nil {
		if errors.Is(err, agenttoken.ErrSignInAgain) || errors.Is(err, agenttoken.ErrScopeTooLow) ||
			errors.Is(err, agenttoken.ErrOff) || errors.Is(err, agenttoken.ErrServiceNotListed) ||
			errors.Is(err, authn.ErrNoAgent) || errors.Is(err, authn.ErrNoSession) {
			return "", errors.Join(connectors.ErrNotConnected, err)
		}
		return "", err
	}
	return tok, nil
}

// Invalidate passes a refused token of another connector to base, so the
// vault can replace it. A refused Frames token is not replaced: the broker
// answers that the person is not connected.
func (t framesTokens) Invalidate(ctx context.Context, c connectors.Connector, subject, refused string) error {
	inv, ok := t.base.(interface {
		Invalidate(context.Context, connectors.Connector, string, string) error
	})
	if c.Slug == FramesConnectorSlug || !ok {
		return errors.New("gateway: the token cannot be replaced")
	}
	return inv.Invalidate(ctx, c, subject, refused)
}

// framesForwarder sends the built-in Frames connector's calls through
// frames, a client that may reach Frames' own host even when it is inside
// the cluster, and every other connector's through base, which reaches
// public addresses only.
type framesForwarder struct {
	base, frames client.Forwarder
	url          string
}

func (f framesForwarder) pick(t client.Target) client.Forwarder {
	if t.URL == f.url {
		return f.frames
	}
	return f.base
}

func (f framesForwarder) ListTools(ctx context.Context, t client.Target, bearer string) ([]*sdk.Tool, error) {
	return f.pick(t).ListTools(ctx, t, bearer)
}

func (f framesForwarder) CallTool(ctx context.Context, t client.Target, bearer, name string, args json.RawMessage) (*sdk.CallToolResult, error) {
	return f.pick(t).CallTool(ctx, t, bearer, name, args)
}

// framesClient reaches Frames at fc.URL: public addresses, and Frames' host
// over plain http or at a private address.
func framesClient(fc connectors.Connector, timeout time.Duration) client.Forwarder {
	g := httpx.Guard{PublicOnly: true}
	if u, err := url.Parse(fc.URL); err == nil {
		g.Internal = []string{u.Hostname()}
	}
	return &client.Client{HTTP: g.Client(), CallTimeout: timeout, ListTimeout: timeout}
}
