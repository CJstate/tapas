package framesmcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nebari-dev/javo/internal/frames"
	"github.com/nebari-dev/javo/internal/reasons"
)

// secret is the Frames token the fake source gives; no result, log line or
// failure message may carry it.
const secret = "frames-token-s3cret"

type tokenFunc func(ctx context.Context) (string, error)

func (f tokenFunc) Token(ctx context.Context) (string, error) { return f(ctx) }

func giveSecret(context.Context) (string, error) { return secret, nil }

// syncBuffer is a log sink the handler's goroutines may write to.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func captureLogs(t *testing.T) *syncBuffer {
	t.Helper()
	buf := &syncBuffer{}
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return buf
}

// agent connects a go-sdk client, as pi or Claude Code would, to h.
func agent(t *testing.T, h http.Handler) *sdk.ClientSession {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "agent", Version: "0"}, nil).Connect(context.Background(),
		&sdk.StreamableClientTransport{Endpoint: srv.URL, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func text(t *testing.T, res *sdk.CallToolResult) string {
	t.Helper()
	if len(res.Content) != 1 {
		t.Fatalf("content: got %d items, want 1", len(res.Content))
	}
	tc, ok := res.Content[0].(*sdk.TextContent)
	if !ok {
		t.Fatalf("content: got %T, want text", res.Content[0])
	}
	return tc.Text
}

func TestCallTool(t *testing.T) {
	const timeout = 300 * time.Millisecond
	// slack is what a call may take past timeout and still count as "within".
	const slack = 700 * time.Millisecond
	unavailable := reasons.Msg(reasons.MsgFramesUnavailable)
	big := func(n int) func(string) *sdk.CallToolResult {
		return func(string) *sdk.CallToolResult {
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: strings.Repeat("a", n)}}}
		}
	}
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Errorf("a redirect to another host carried an Authorization header")
		}
		http.NotFound(w, r)
	}))
	defer elsewhere.Close()
	// challenger answers 401 with a Bearer challenge, as Frames would; reached
	// only by a redirect, so the token was never sent to it.
	challenger := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token", error_description="no token"`)
		http.Error(w, fakeBody, http.StatusUnauthorized)
	}))
	defer challenger.Close()

	tests := []struct {
		name   string
		tool   string
		args   string // the agent's arguments; go-sdk clients send {} for none
		frames func(*fakeFrames)
		down   bool   // Frames' address answers nothing
		suffix string // appended to Frames' address
		tokens frames.TokenSource

		wantText    string // "" checks the fake's own answer
		wantLen     int    // >0: the text has this length instead
		wantIsError bool
		// wantForward: Frames saw one tools/call of tool with args.
		wantForward bool
		// wantNoRequest: Frames saw no HTTP request at all.
		wantNoRequest bool
		wantLog       []string
		wantNoLog     []string
	}{
		{
			name: "list_frames reaches Frames with the source's token", tool: "list_frames", args: `{}`,
			wantText: "frames:list_frames", wantForward: true,
		},
		{
			name: "get_frame passes the same arguments", tool: "get_frame",
			args:     `{"name":"style","version":"1.0.0","source":true}`,
			wantText: "frames:get_frame", wantForward: true,
		},
		{
			name: "a trailing slash on the address is joined once", tool: "list_frames", args: `{}`, suffix: "/",
			wantText: "frames:list_frames", wantForward: true,
		},
		{
			name: "Frames' isError comes back unchanged", tool: "get_frame", args: `{"name":"nope"}`,
			frames: func(f *fakeFrames) {
				f.answer = func(string) *sdk.CallToolResult {
					return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: "frame not found: nope"}}}
				}
			},
			wantText: "frame not found: nope", wantIsError: true, wantForward: true,
		},
		{
			name: "create_frame is refused without calling Frames", tool: "create_frame", args: `{"name":"x","version":"1.0.0"}`,
			wantText: reasons.Msg(reasons.MsgFramesWritesNeedApproval), wantIsError: true, wantNoRequest: true,
		},
		{
			name: "update_frame is refused without calling Frames", tool: "update_frame", args: `{"name":"x","version":"1.0.1"}`,
			wantText: reasons.Msg(reasons.MsgFramesWritesNeedApproval), wantIsError: true, wantNoRequest: true,
		},
		{
			name: "a Refusal shows its text", tool: "list_frames", args: `{}`,
			tokens: tokenFunc(func(context.Context) (string, error) {
				return "", &frames.Refusal{Message: reasons.Msg(reasons.MsgFramesSignInAgain)}
			}),
			wantText: reasons.Msg(reasons.MsgFramesSignInAgain), wantIsError: true, wantNoRequest: true,
		},
		{
			name: "a wrapped Refusal shows its text", tool: "get_frame", args: `{"name":"style"}`,
			tokens: tokenFunc(func(context.Context) (string, error) {
				return "", fmt.Errorf("broker: %w", &frames.Refusal{Message: reasons.Msg(reasons.MsgFramesNotForThisApp)})
			}),
			wantText: reasons.Msg(reasons.MsgFramesNotForThisApp), wantIsError: true, wantNoRequest: true,
		},
		{
			name: "any other token error shows the generic text", tool: "list_frames", args: `{}`,
			tokens: tokenFunc(func(context.Context) (string, error) {
				return "", errors.New("mint failed near " + secret)
			}),
			wantText: unavailable, wantIsError: true, wantNoRequest: true,
		},
		{
			name: "the token source is not bounded by the timeout", tool: "list_frames", args: `{}`,
			tokens: tokenFunc(func(ctx context.Context) (string, error) {
				select {
				case <-time.After(2 * timeout):
					return secret, nil
				case <-ctx.Done():
					return "", ctx.Err()
				}
			}),
			wantText: "frames:list_frames", wantForward: true,
		},
		{
			name: "Frames down", tool: "list_frames", args: `{}`, down: true,
			wantText: unavailable, wantIsError: true,
		},
		{
			name: "a 401 from Frames logs frames.token_refused", tool: "list_frames", args: `{}`,
			frames: func(f *fakeFrames) {
				f.status = http.StatusUnauthorized
				f.wwwAuth = `Bearer error="invalid_token", error_description="token audience \"tapas\" not accepted", resource_metadata="http://frames/.well-known/oauth-protected-resource"`
			},
			wantText: unavailable, wantIsError: true,
			wantLog: []string{
				"frames.token_refused", `token audience \"tapas\" not accepted`,
				"agentTokens.services[].audience", "OIDC_MCP_AUDIENCE", "OIDC provider",
			},
		},
		{
			name: "a 401 without a description still logs frames.token_refused", tool: "list_frames", args: `{}`,
			frames: func(f *fakeFrames) {
				f.status = http.StatusUnauthorized
				f.wwwAuth = `Bearer`
			},
			wantText: unavailable, wantIsError: true,
			wantLog: []string{"frames.token_refused", "OIDC_MCP_AUDIENCE"},
		},
		{
			name: "another error from Frames", tool: "list_frames", args: `{}`,
			frames:   func(f *fakeFrames) { f.status = http.StatusInternalServerError },
			wantText: unavailable, wantIsError: true,
			wantNoLog: []string{"frames.token_refused"},
		},
		{
			name: "an answer over 1 MiB", tool: "list_frames", args: `{}`,
			frames:   func(f *fakeFrames) { f.answer = big(maxAnswer + 1) },
			wantText: reasons.Msg(reasons.MsgFramesAnswerTooLarge), wantIsError: true, wantForward: true,
		},
		{
			name: "an answer just under 1 MiB comes back whole", tool: "list_frames", args: `{}`,
			frames:  func(f *fakeFrames) { f.answer = big(maxAnswer - 4096) },
			wantLen: maxAnswer - 4096, wantForward: true,
		},
		{
			name: "Frames stalls on the call", tool: "list_frames", args: `{}`,
			frames:   func(f *fakeFrames) { f.stallCall = true },
			wantText: unavailable, wantIsError: true, wantForward: true,
		},
		{
			name: "Frames stalls on Close", tool: "list_frames", args: `{}`,
			frames:   func(f *fakeFrames) { f.stallDelete = true },
			wantText: "frames:list_frames", wantForward: true,
		},
		{
			name: "a redirect to another host carries no token", tool: "list_frames", args: `{}`,
			frames:   func(f *fakeFrames) { f.redirect = elsewhere.URL + "/mcp" },
			wantText: unavailable, wantIsError: true,
		},
		{
			name: "a 401 after a redirect elsewhere is not a token refusal", tool: "list_frames", args: `{}`,
			frames:   func(f *fakeFrames) { f.redirect = challenger.URL + "/mcp" },
			wantText: unavailable, wantIsError: true,
			wantNoLog: []string{"frames.token_refused"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logs := captureLogs(t)
			fake := newFakeFrames(t, tt.frames)
			base := fake.URL
			if tt.down {
				base = "http://127.0.0.1:1"
			}
			tokens := tt.tokens
			if tokens == nil {
				tokens = tokenFunc(giveSecret)
			}
			cs := agent(t, NewHandler(Config{URL: base + tt.suffix, Timeout: timeout, Tokens: tokens, Version: "test"}))

			params := &sdk.CallToolParams{Name: tt.tool, Arguments: json.RawMessage(tt.args)}
			start := time.Now()
			res, err := cs.CallTool(context.Background(), params)
			took := time.Since(start)
			if err != nil {
				t.Fatalf("CallTool: got a Go error, want a tool result: %v", err)
			}
			if limit := 2*timeout + slack; took > limit {
				t.Errorf("took %v, want under %v", took, limit)
			}
			got := text(t, res)
			if tt.wantLen > 0 {
				if len(got) != tt.wantLen {
					t.Errorf("text: got %d bytes, want %d", len(got), tt.wantLen)
				}
			} else if got != tt.wantText {
				t.Errorf("text: got %q, want %q", got, tt.wantText)
			}
			if res.IsError != tt.wantIsError {
				t.Errorf("isError: got %v, want %v", res.IsError, tt.wantIsError)
			}

			auth, methods, paths, calls := fake.seen()
			if tt.wantNoRequest && len(methods) != 0 {
				t.Errorf("Frames saw %d requests (%v), want none", len(methods), methods)
			}
			if tt.wantForward {
				if len(calls) != 1 || calls[0].name != tt.tool {
					t.Fatalf("Frames' calls: got %d, want one of %s", len(calls), tt.tool)
				}
				if string(calls[0].args) != tt.args {
					t.Errorf("arguments: got %s, want %q", calls[0].args, tt.args)
				}
			}
			if len(methods) > 0 && !tt.down {
				for i, a := range auth {
					if a != "Bearer "+secret {
						t.Errorf("request %d (%s) reached Frames without the source's token", i, methods[i])
					}
				}
				if slices.Contains(methods, http.MethodGet) {
					t.Errorf("the client asked Frames for a standalone SSE stream (methods %v)", methods)
				}
				for _, p := range paths {
					if p != "/mcp" {
						t.Errorf("path: got %q, want /mcp", p)
					}
				}
			}

			out := logs.String()
			for _, w := range tt.wantLog {
				if !strings.Contains(out, w) {
					t.Errorf("log lacks %q:\n%s", w, out)
				}
			}
			for _, w := range tt.wantNoLog {
				if strings.Contains(out, w) {
					t.Errorf("log has %q:\n%s", w, out)
				}
			}
			if strings.Contains(out, fakeBody) {
				t.Errorf("a log line carries Frames' answer body")
			}
			if strings.Contains(out, secret) || strings.Contains(got, secret) {
				t.Errorf("a log line or the tool result carries the token")
			}
			if n := strings.Count(out, "frames.token_refused"); n > 1 {
				t.Errorf("frames.token_refused logged %d times, want once", n)
			}
		})
	}
}

// The schemas of Frames' tools at the pinned commit; the frames-tagged
// integration test compares them with Frames' real handler.
var wantSchemas = map[string]string{
	"list_frames": `{"type":"object","additionalProperties":false}`,
	"get_frame": `{"type":"object","properties":{` +
		`"name":{"type":"string","description":"the Frame name, e.g. nebari-platform"},` +
		`"version":{"type":"string","description":"optional version; defaults to the latest"},` +
		`"source":{"type":"boolean","description":"when true, return only this Frame's own content without inherited content. Use this before update_frame; use the default (false) when reading a Frame as context"}},` +
		`"required":["name"],"additionalProperties":false}`,
}

func sameJSON(t *testing.T, a, b any) bool {
	t.Helper()
	norm := func(v any) string {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var x any
		if err := json.Unmarshal(raw, &x); err != nil {
			t.Fatal(err)
		}
		out, _ := json.Marshal(x)
		return string(out)
	}
	return norm(a) == norm(b)
}

func TestToolsList(t *testing.T) {
	cs := agent(t, NewHandler(Config{URL: "http://127.0.0.1:1", Timeout: time.Second, Tokens: tokenFunc(giveSecret)}))
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		t.Run(tool.Name, func(t *testing.T) {
			if !sameJSON(t, tool.InputSchema, json.RawMessage(wantSchemas[tool.Name])) {
				got, _ := json.Marshal(tool.InputSchema)
				t.Errorf("input schema: got %s, want %s", got, wantSchemas[tool.Name])
			}
			if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
				t.Errorf("ReadOnlyHint is not set")
			}
			for _, w := range []string{"Frames", "organization", "terminology", "style", "goals", "rules", "processes"} {
				if !strings.Contains(tool.Description, w) {
					t.Errorf("description lacks %q: %s", w, tool.Description)
				}
			}
			for _, write := range frames.Refused {
				if strings.Contains(tool.Description, write) {
					t.Errorf("description names the write tool %s", write)
				}
			}
		})
	}
	if !slices.Equal(names, frames.Tools) && !slices.Equal(names, []string{frames.Tools[1], frames.Tools[0]}) {
		t.Errorf("tools: got %v, want exactly %v", names, frames.Tools)
	}
}

func TestOffersNoResourcesOrPrompts(t *testing.T) {
	cs := agent(t, NewHandler(Config{URL: "http://127.0.0.1:1", Timeout: time.Second, Tokens: tokenFunc(giveSecret)}))
	caps := cs.InitializeResult().Capabilities
	if caps.Resources != nil || caps.Prompts != nil {
		t.Errorf("capabilities: resources %v, prompts %v; want neither", caps.Resources, caps.Prompts)
	}
	// go-sdk answers resources/list even without the capability; it must list nothing.
	if res, err := cs.ListResources(context.Background(), nil); err == nil && len(res.Resources) != 0 {
		t.Errorf("resources/list offers %d resources, want none", len(res.Resources))
	}
}

func TestStateless(t *testing.T) {
	srv := httptest.NewServer(NewHandler(Config{URL: "http://127.0.0.1:1", Timeout: time.Second, Tokens: tokenFunc(giveSecret)}))
	defer srv.Close()
	tests := []struct {
		name   string
		method string
		body   string
		want   int
	}{
		{"GET has no stream", http.MethodGet, "", http.StatusMethodNotAllowed},
		{"DELETE has no session", http.MethodDelete, "", http.StatusMethodNotAllowed},
		{"initialize opens no session", http.MethodPost, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"x","version":"0"}}}`, http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, _ := http.NewRequest(tt.method, srv.URL, strings.NewReader(tt.body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json, text/event-stream")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != tt.want {
				t.Errorf("status: got %d, want %d", resp.StatusCode, tt.want)
			}
			if id := resp.Header.Get("Mcp-Session-Id"); id != "" {
				t.Errorf("Mcp-Session-Id set: %q", id)
			}
		})
	}
}
