//go:build frames

package framesmcp

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// direct connects to Frames itself, without a token (dev mode).
func direct(t *testing.T, base string) *sdk.ClientSession {
	t.Helper()
	endpoint, err := url.JoinPath(base, "mcp")
	if err != nil {
		t.Fatal(err)
	}
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "frames-it", Version: "0"}, nil).Connect(context.Background(),
		&sdk.StreamableClientTransport{Endpoint: endpoint, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
	if err != nil {
		t.Fatalf("connect to Frames: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// These tests need nebari-frames running in dev mode with its dev fixture:
// scripts/test/frames-integration.sh builds the pinned commit, starts it and
// sets FRAMES_URL.
func TestIntegrationFramesSchemasMatchAndCallsForward(t *testing.T) {
	base := os.Getenv("FRAMES_URL")
	if base == "" {
		t.Skip("FRAMES_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	frames := direct(t, base)
	theirs, err := frames.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("Frames' tools/list: %v", err)
	}
	ours := agent(t, NewHandler(Config{URL: base, Timeout: 10 * time.Second, Tokens: tokenFunc(giveSecret), Version: "it"}))
	mine, err := ours.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("framesmcp's tools/list: %v", err)
	}
	schemas := map[string]any{}
	for _, tool := range theirs.Tools {
		schemas[tool.Name] = tool.InputSchema
	}
	for _, tool := range mine.Tools {
		want, ok := schemas[tool.Name]
		if !ok {
			t.Errorf("Frames has no tool %s", tool.Name)
			continue
		}
		if !sameJSON(t, tool.InputSchema, want) {
			got, _ := json.Marshal(tool.InputSchema)
			w, _ := json.Marshal(want)
			t.Errorf("%s: the input schema drifted from Frames'.\n framesmcp: %s\n Frames:    %s", tool.Name, got, w)
		}
	}

	// list_frames through framesmcp's client answers what Frames answers.
	wantList, err := frames.CallTool(ctx, &sdk.CallToolParams{Name: "list_frames"})
	if err != nil {
		t.Fatalf("Frames' list_frames: %v", err)
	}
	gotList, err := ours.CallTool(ctx, &sdk.CallToolParams{Name: "list_frames"})
	if err != nil {
		t.Fatalf("list_frames through framesmcp: %v", err)
	}
	if gotList.IsError || !sameJSON(t, gotList.Content, wantList.Content) {
		t.Fatalf("list_frames through framesmcp: got isError %v, %q; want %q", gotList.IsError, text(t, gotList), text(t, wantList))
	}

	// get_frame of the first Frame listed ("- name@version: description").
	first := strings.TrimPrefix(strings.SplitN(text(t, wantList), "\n", 2)[0], "- ")
	name, _, ok := strings.Cut(first, "@")
	if !ok || name == "" {
		t.Fatalf("the dev fixture lists no Frame: %q", text(t, wantList))
	}
	args := map[string]any{"name": name}
	wantFrame, err := frames.CallTool(ctx, &sdk.CallToolParams{Name: "get_frame", Arguments: args})
	if err != nil {
		t.Fatalf("Frames' get_frame: %v", err)
	}
	gotFrame, err := ours.CallTool(ctx, &sdk.CallToolParams{Name: "get_frame", Arguments: args})
	if err != nil {
		t.Fatalf("get_frame through framesmcp: %v", err)
	}
	if gotFrame.IsError || wantFrame.IsError || unstamped(text(t, gotFrame)) != unstamped(text(t, wantFrame)) {
		t.Errorf("get_frame %s through framesmcp: got isError %v; Frames' isError %v; or the content differs", name, gotFrame.IsError, wantFrame.IsError)
	}
}

// unstamped drops the "> Resolved at:" line Frames stamps on each answer
// (backend/internal/mcp/compose.go:39), so two reads compare equal.
func unstamped(md string) string {
	var keep []string
	for _, line := range strings.Split(md, "\n") {
		if !strings.HasPrefix(line, "> Resolved at:") {
			keep = append(keep, line)
		}
	}
	return strings.Join(keep, "\n")
}
