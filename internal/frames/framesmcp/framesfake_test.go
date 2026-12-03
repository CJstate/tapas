package framesmcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// fakeCall is one tools/call Frames received.
type fakeCall struct {
	name string
	args json.RawMessage
}

// fakeFrames is a Frames stand-in: a go-sdk server over httptest, stateful as
// Frames' own handler is, that records the Authorization header, method and
// path of every HTTP request and each tool call. newFakeFrames sets its
// fields before it serves.
type fakeFrames struct {
	*httptest.Server

	// answer gives the result of a call; nil answers "frames:<tool>".
	answer func(name string) *sdk.CallToolResult
	// status answers every request with this status, wwwAuth and a body.
	status  int
	wwwAuth string
	// redirect answers every request with a 307 to this URL.
	redirect string
	// stallCall holds a tools/call, stallDelete a session DELETE, until the
	// request is cancelled or the test ends.
	stallCall, stallDelete bool

	release chan struct{}

	mu      sync.Mutex
	auth    []string
	methods []string
	paths   []string
	calls   []fakeCall
}

// fakeBody is what a refusing fake answers in its body; no log may carry it.
const fakeBody = "BODY-OF-FRAMES-ANSWER"

func newFakeFrames(t *testing.T, set func(*fakeFrames)) *fakeFrames {
	t.Helper()
	f := &fakeFrames{release: make(chan struct{})}
	if set != nil {
		set(f)
	}
	server := sdk.NewServer(&sdk.Implementation{Name: "fake-frames", Version: "0"}, nil)
	for _, name := range []string{"list_frames", "get_frame", "create_frame", "update_frame"} {
		server.AddTool(&sdk.Tool{Name: name, InputSchema: json.RawMessage(`{"type":"object"}`)},
			func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
				f.mu.Lock()
				f.calls = append(f.calls, fakeCall{name: req.Params.Name, args: req.Params.Arguments})
				f.mu.Unlock()
				if f.stallCall {
					select {
					case <-ctx.Done():
					case <-f.release:
					}
				}
				if f.answer != nil {
					return f.answer(req.Params.Name), nil
				}
				return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "frames:" + req.Params.Name}}}, nil
			})
	}
	mcp := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil)
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		f.methods = append(f.methods, r.Method)
		f.paths = append(f.paths, r.URL.Path)
		f.mu.Unlock()
		switch {
		case f.redirect != "":
			http.Redirect(w, r, f.redirect, http.StatusTemporaryRedirect)
		case f.status != 0:
			if f.wwwAuth != "" {
				w.Header().Set("WWW-Authenticate", f.wwwAuth)
			}
			http.Error(w, fakeBody, f.status)
		case r.Method == http.MethodDelete && f.stallDelete:
			select {
			case <-r.Context().Done():
			case <-f.release:
			}
		default:
			mcp.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(f.Server.Close)
	t.Cleanup(func() { close(f.release) })
	return f
}

// seen returns copies of what the fake recorded.
func (f *fakeFrames) seen() (auth, methods, paths []string, calls []fakeCall) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.auth...), append([]string(nil), f.methods...),
		append([]string(nil), f.paths...), append([]fakeCall(nil), f.calls...)
}
