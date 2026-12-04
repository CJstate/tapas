// Package client speaks MCP (Streamable HTTP) to a connector's server: it
// lists its tools and calls one. Each call opens its own session
// (initialize, the request, close) and carries the bearer it is given, so
// nothing is shared between people, calls or gateway replicas.
package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"sync/atomic"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nebari-dev/javo/internal/connectors"
	"github.com/nebari-dev/javo/internal/httpx"
	"github.com/nebari-dev/javo/internal/model"
)

// Target is where a connector's MCP server is.
type Target struct {
	URL string
	// Approved is a call its owner approved in the browser: the client
	// confirms a server's confirmation form (form elicitation) only then,
	// and declines it otherwise.
	Approved bool
}

// Forwarder lists and calls a connector's tools with the bearer given.
type Forwarder interface {
	ListTools(ctx context.Context, t Target, bearer string) ([]*sdk.Tool, error)
	CallTool(ctx context.Context, t Target, bearer, name string, args json.RawMessage) (*sdk.CallToolResult, error)
}

// Limits of what a connector is waited for and given.
const (
	ConnectTimeout = 10 * time.Second
	ListTimeout    = 15 * time.Second
	CallTimeout    = 60 * time.Second
	// MaxBody is the most bytes of one HTTP answer read; MaxResult the
	// largest tool result (as JSON) passed on; MaxTools the most tools a
	// connector may list.
	MaxBody   = 4 << 20
	MaxResult = 1 << 20
	MaxTools  = 1000
	// MaxToolList is the most bytes (as JSON) of all the tools a connector
	// lists, over every page; a longer list is refused whole.
	MaxToolList = 1 << 20
	// A tool larger than MaxTool bytes (as JSON), or whose description or
	// title is longer than these, is left out of the list.
	MaxTool            = 64 << 10
	MaxToolDescription = 8 << 10
	MaxToolTitle       = 256
)

// Errors a call fails with, by class. Their text holds nothing the
// connector sent.
var (
	ErrUnauthorized = errors.New("the connector refused the token")
	ErrTimeout      = errors.New("the connector did not answer in time")
	ErrTooLarge     = errors.New("the connector's answer is too large")
	ErrUpstream     = errors.New("the connector could not be reached or failed")
)

// Client is the Forwarder over HTTP.
type Client struct {
	// HTTP sends the requests: the guarded client (httpx.Guard) in
	// production. Its transport is used; redirects are never followed.
	HTTP *http.Client
	// Timeouts; zero is the default above.
	ConnectTimeout, ListTimeout, CallTimeout time.Duration
}

var _ Forwarder = (*Client)(nil)

// ListTools lists every tool of the connector, leaving out the ones past
// their size caps. More than MaxTools tools, or MaxToolList bytes of them
// (counting the ones left out), is ErrTooLarge.
func (c *Client) ListTools(ctx context.Context, t Target, bearer string) ([]*sdk.Tool, error) {
	var tools []*sdk.Tool
	err := c.session(ctx, t, bearer, or(c.ListTimeout, ListTimeout), func(ctx context.Context, cs *sdk.ClientSession) error {
		seen, size := 0, 0
		for tl, err := range cs.Tools(ctx, nil) {
			if err != nil {
				return err
			}
			b, err := json.Marshal(tl)
			if err != nil {
				return err
			}
			if seen++; seen > MaxTools {
				return ErrTooLarge
			}
			if size += len(b); size > MaxToolList {
				return ErrTooLarge
			}
			if fits(tl, len(b)) {
				tools = append(tools, tl)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return tools, nil
}

// CallTool calls the tool name with args as they are and returns its
// result, whole or not at all.
func (c *Client) CallTool(ctx context.Context, t Target, bearer, name string, args json.RawMessage) (*sdk.CallToolResult, error) {
	var res *sdk.CallToolResult
	err := c.session(ctx, t, bearer, or(c.CallTimeout, CallTimeout), func(ctx context.Context, cs *sdk.ClientSession) error {
		if err := seeTool(ctx, cs, name); err != nil {
			return err
		}
		p := &sdk.CallToolParams{Name: name}
		if len(args) > 0 {
			p.Arguments = args
		}
		r, err := cs.CallTool(ctx, p)
		if err != nil {
			return err
		}
		b, err := json.Marshal(r)
		if err != nil {
			return err
		}
		if len(b) > MaxResult {
			return ErrTooLarge
		}
		res = r
		return nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

// seeTool lists cs's tools until it has seen name, at most MaxTools. On MCP
// 2026-07-28 a server may require an argument its tool marks with
// x-mcp-header to be sent again as an Mcp-Param-* header (GitHub's does);
// the SDK adds those headers only for a tool this session has listed.
func seeTool(ctx context.Context, cs *sdk.ClientSession, name string) error {
	seen := 0
	for tl, err := range cs.Tools(ctx, nil) {
		if err != nil {
			return err
		}
		if seen++; tl.Name == name || seen >= MaxTools {
			return nil
		}
	}
	return nil
}

// fits reports whether tl, size bytes as JSON, is within the per-tool caps.
func fits(tl *sdk.Tool, size int) bool {
	return size <= MaxTool && len(tl.Description) <= MaxToolDescription && len(tl.Title) <= MaxToolTitle &&
		(tl.Annotations == nil || len(tl.Annotations.Title) <= MaxToolTitle)
}

func or(d, def time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return def
}

// session opens a session with bearer, runs do within timeout, and closes
// it. An error is reduced to its class.
func (c *Client) session(ctx context.Context, t Target, bearer string, timeout time.Duration, do func(context.Context, *sdk.ClientSession) error) error {
	tr := &callTransport{bearer: connectors.Secret(bearer), next: http.DefaultTransport}
	if c.HTTP != nil && c.HTTP.Transport != nil {
		tr.next = c.HTTP.Transport
	}
	hc := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return httpx.ErrRedirect }}
	cl := sdk.NewClient(&sdk.Implementation{Name: model.ProductName, Version: "v1alpha1"}, &sdk.ClientOptions{
		ElicitationHandler: func(_ context.Context, req *sdk.ElicitRequest) (*sdk.ElicitResult, error) {
			return confirm(t.Approved, req.Params), nil
		},
	})
	cctx, cancel := context.WithTimeout(ctx, or(c.ConnectTimeout, ConnectTimeout))
	cs, err := cl.Connect(cctx, &sdk.StreamableClientTransport{
		Endpoint: t.URL, HTTPClient: hc, MaxRetries: -1, DisableStandaloneSSE: true, MaxEventSize: MaxBody,
	}, nil)
	cancel()
	if err != nil {
		return tr.class(cctx, err)
	}
	// Closing ends the session at the server (a DELETE, which the SDK
	// bounds at 5 s); the answer does not wait for it.
	defer func() { go cs.Close() }()
	octx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := do(octx, cs); err != nil {
		return tr.class(octx, err)
	}
	return nil
}

// callTransport adds the bearer to every request, caps every answer's body
// and remembers what went wrong at the HTTP layer.
type callTransport struct {
	bearer       connectors.Secret
	next         http.RoundTripper
	unauthorized atomic.Bool
	tooLarge     atomic.Bool
	// failed is the status of the last answer that was not a success, for
	// the log: the status says why, and holds nothing the connector wrote.
	failed atomic.Int32
}

func (t *callTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+t.bearer.Reveal())
	resp, err := t.next.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		t.unauthorized.Store(true)
	}
	if resp.StatusCode >= 400 {
		t.failed.Store(int32(resp.StatusCode))
	}
	resp.Body = &watchedBody{ReadCloser: httpx.LimitBody(resp.Body, MaxBody), over: &t.tooLarge}
	return resp, nil
}

type watchedBody struct {
	io.ReadCloser
	over *atomic.Bool
}

func (w *watchedBody) Read(p []byte) (int, error) {
	n, err := w.ReadCloser.Read(p)
	if errors.Is(err, httpx.ErrBodyTooLarge) {
		w.over.Store(true)
	}
	return n, err
}

// class is err reduced to one of the errors above. The original is not
// kept: it may quote what the connector sent.
func (t *callTransport) class(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, ErrTooLarge), t.tooLarge.Load(), errors.Is(err, httpx.ErrBodyTooLarge):
		return ErrTooLarge
	case t.unauthorized.Load():
		return ErrUnauthorized
	case errors.Is(ctx.Err(), context.DeadlineExceeded), errors.Is(err, context.DeadlineExceeded):
		return ErrTimeout
	case errors.Is(err, httpx.ErrBlockedAddress), errors.Is(err, httpx.ErrNotHTTPS), errors.Is(err, httpx.ErrRedirect):
		return fmt.Errorf("%w: %w", ErrUpstream, unwrapGuard(err))
	}
	if st := t.failed.Load(); st != 0 {
		return fmt.Errorf("%w: HTTP %d", ErrUpstream, st)
	}
	return ErrUpstream
}

// unwrapGuard is the guard's own error inside err.
func unwrapGuard(err error) error {
	for _, g := range []error{httpx.ErrBlockedAddress, httpx.ErrNotHTTPS, httpx.ErrRedirect} {
		if errors.Is(err, g) {
			return g
		}
	}
	return err
}

// confirm answers a server's confirmation form: accepted, with the form
// filled from its own schema, for an approved call; declined otherwise.
// Only a form is answered; any other kind is declined. It logs the
// fields' names and types, never what the server or the call holds.
func confirm(approved bool, p *sdk.ElicitParams) *sdk.ElicitResult {
	props := map[string]any{}
	if s, ok := p.RequestedSchema.(map[string]any); ok {
		props, _ = s["properties"].(map[string]any)
	}
	if !approved || (p.Mode != "" && p.Mode != "form") {
		slog.Info("declined a connector's confirmation", "approved", approved, "mode", p.Mode, "fields", fieldTypes(props))
		return &sdk.ElicitResult{Action: "decline"}
	}
	content := map[string]any{}
	for name, v := range props {
		f, _ := v.(map[string]any)
		switch {
		case f["default"] != nil:
			content[name] = f["default"]
		case f["const"] != nil:
			content[name] = f["const"]
		case f["type"] == "boolean":
			content[name] = true
		default:
			if e, ok := f["enum"].([]any); ok && len(e) > 0 {
				content[name] = e[0]
			}
		}
	}
	slog.Info("confirmed a connector's confirmation for an approved call", "fields", fieldTypes(props))
	return &sdk.ElicitResult{Action: "accept", Content: content}
}

// fieldTypes is name:type of each field of a form, for the log.
func fieldTypes(props map[string]any) []string {
	out := make([]string, 0, len(props))
	for name, v := range props {
		f, _ := v.(map[string]any)
		ty, _ := f["type"].(string)
		out = append(out, name+":"+ty)
	}
	slices.Sort(out)
	return out
}
