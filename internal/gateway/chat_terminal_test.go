package gateway_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/nebari-dev/javo/internal/gateway/apitest"
	"github.com/nebari-dev/javo/internal/gateway/apps"
	"github.com/nebari-dev/javo/internal/model"
	"github.com/nebari-dev/javo/internal/reasons"
	"github.com/nebari-dev/javo/internal/workload"
)

// holdingBridge stands for a chat pod that hands conversations to a pi
// terminal app (chatbridge.RouteHold): once held, it answers a message or
// a history read through pi with the code "held" until released.
type holdingBridge struct {
	srv *httptest.Server

	mu   sync.Mutex
	got  []string
	held bool
	// busy answers a hold as a reply still streaming.
	busy bool
}

func newHoldingBridge(t *testing.T, owner string) *holdingBridge {
	b := &holdingBridge{}
	refuse := func(w http.ResponseWriter, code string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		fmt.Fprintf(w, `{"code":%q,"error":"x"}`, code)
	}
	b.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		b.mu.Lock()
		defer b.mu.Unlock()
		b.got = append(b.got, r.Method+" "+r.URL.Path)
		conv := "/v1/conversations/" + chatConv
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/conversations":
			fmt.Fprintf(w, `{"items":[{"id":%q,"title":"Plan the sales dashboard","createdAt":"2026-11-28T15:57:47Z","updatedAt":"2026-11-28T16:00:00Z"}]}`, chatConv)
		case r.Method == http.MethodPost && r.URL.Path == conv+"/hold":
			if b.busy {
				refuse(w, "busy")
				return
			}
			b.held = true
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodDelete && r.URL.Path == conv+"/hold":
			b.held = false
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == conv+"/saved":
			io.WriteString(w, `{"id":"`+chatConv+`","messages":[{"id":"m0","role":"user","parts":[{"type":"text","text":"from the file"}]}]}`)
		case b.held && (r.URL.Path == conv || r.URL.Path == conv+"/messages"):
			refuse(w, "held")
		case r.Method == http.MethodGet && r.URL.Path == conv:
			io.WriteString(w, `{"id":"`+chatConv+`","messages":[{"id":"m0","role":"user","parts":[{"type":"text","text":"through pi"}]}]}`)
		case r.URL.Path == conv+"/messages":
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, "data: {\"type\":\"start\",\"messageId\":\"m1\"}\n\ndata: {\"type\":\"finish\"}\n\ndata: [DONE]\n\n")
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(b.srv.Close)
	return b
}

func (b *holdingBridge) requests() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.got)
}

func (b *holdingBridge) set(fn func(*holdingBridge)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	fn(b)
}

func piAgentTemplate() *model.Template {
	t := apitest.AgentTemplate()
	t.Name, t.Spec.DisplayName, t.Spec.AgentDeploy, t.Spec.AgentModel = "pi", "pi coding agent", true, true
	return t
}

// terminalFixture is a gateway where alice has a running chat app, in the
// folder projects/starter, whose pod is b, and may start pi terminal apps.
func terminalFixture(t *testing.T) (*apitest.Fixture, *holdingBridge) {
	t.Helper()
	b := newHoldingBridge(t, apitest.LocalAlice())
	addr := func(_ context.Context, ref workload.Ref, _ int32) (string, error) {
		if ref.Owner != apitest.LocalAlice() {
			return "", fmt.Errorf("no pod for %s", ref.Owner)
		}
		return strings.TrimPrefix(b.srv.URL, "http://"), nil
	}
	chat := chatApp(apitest.LocalAlice(), "chat", "Running")
	chat.File = "projects/starter"
	f := apitest.New(t, apitest.Options{AppAddr: addr, Agent: apps.AgentConfig{Template: "pi"}},
		chatTemplate(), chat, piAgentTemplate())
	return f, b
}

type chatHistoryJSON struct {
	Messages []struct {
		Parts []map[string]any `json:"parts"`
	} `json:"messages"`
	Terminal *struct {
		Name, DisplayName, Phase string
		Holds                    bool
	} `json:"terminal"`
}

func historyOf(t *testing.T, f *apitest.Fixture, c *http.Cookie) chatHistoryJSON {
	t.Helper()
	w := f.Do("GET", "/api/chat/conversations/"+chatConv, "", c)
	if w.Code != http.StatusOK {
		t.Fatalf("history: %d %s", w.Code, w.Body)
	}
	return apitest.Decode[chatHistoryJSON](t, w)
}

// setPhase records the controller's view of app: its phase.
func setPhase(t *testing.T, f *apitest.Fixture, app *model.App, phase string) {
	t.Helper()
	st := app.Status
	st.Phase, st.ObservedVersion = phase, app.Version
	if err := f.Db.Apps().SetStatus(context.Background(), app.ID, app.Version, st); err != nil {
		t.Fatal(err)
	}
}

// A conversation opened in a terminal app is held by it: chat stops its pi
// first, shows the conversation from its file, and takes no message until
// the app has stopped. Then chat lifts the bridge's hold and goes on.
// Starting the app again takes it back.
func TestChatConversationOpensInATerminal(t *testing.T) {
	f, b := terminalFixture(t)
	alice := f.LoginAlice()

	w := f.Do("POST", "/api/chat/conversations/"+chatConv+"/terminal", "", alice)
	if w.Code != http.StatusOK {
		t.Fatalf("open in terminal: %d %s", w.Code, w.Body)
	}
	name := apitest.Decode[apitest.WorkspaceJSON](t, w).Name
	app := f.GetWorkspace(apitest.LocalAlice(), name)
	if app.Template != "pi" || app.AgentConversation != chatConv || app.File != "projects/starter" || app.AgentPrompt != "" ||
		app.DisplayName != "Plan the sales dashboard" || app.Paused {
		t.Fatalf("terminal app %+v", app)
	}
	if !slices.Contains(b.requests(), "POST /v1/conversations/"+chatConv+"/hold") {
		t.Fatalf("chat's pi was not stopped first: %v", b.requests())
	}

	// Held: the history comes from the file, and a message is refused.
	h := historyOf(t, f, alice)
	if h.Terminal == nil || !h.Terminal.Holds || h.Terminal.Name != name || h.Terminal.DisplayName != "Plan the sales dashboard" {
		t.Fatalf("terminal %+v", h.Terminal)
	}
	if len(h.Messages) != 1 || h.Messages[0].Parts[0]["text"] != "from the file" {
		t.Errorf("history while held %+v, want the saved one", h.Messages)
	}
	w = f.Do("POST", "/api/chat/conversations/"+chatConv+"/messages", `{"text":"hi"}`, alice)
	if w.Code != http.StatusConflict || apitest.Decode[map[string]any](t, w)["reason"] != string(reasons.MsgChatHeld) {
		t.Fatalf("a message while held: %d %s", w.Code, w.Body)
	}

	// Opening it again starts the same app.
	w = f.Do("POST", "/api/chat/conversations/"+chatConv+"/terminal", "", alice)
	if w.Code != http.StatusOK || apitest.Decode[apitest.WorkspaceJSON](t, w).Name != name {
		t.Fatalf("open again: %d %s", w.Code, w.Body)
	}
	if n := f.WorkspaceCount(); n != 2 {
		t.Errorf("%d apps, want the chat app and one terminal app", n)
	}

	// Stopped, but its pod not yet gone: still held.
	if w := f.Do("POST", "/api/workspaces/"+name+"/stop", "", alice); w.Code != http.StatusOK {
		t.Fatalf("stop: %d %s", w.Code, w.Body)
	}
	setPhase(t, f, f.GetWorkspace(apitest.LocalAlice(), name), "Running")
	if h := historyOf(t, f, alice); h.Terminal == nil || !h.Terminal.Holds || h.Terminal.Phase != "Stopping" {
		t.Fatalf("while stopping: %+v", h.Terminal)
	}
	w = f.Do("POST", "/api/chat/conversations/"+chatConv+"/messages", `{"text":"hi"}`, alice)
	if w.Code != http.StatusConflict {
		t.Fatalf("a message while stopping: %d %s", w.Code, w.Body)
	}

	// Stopped: chat lifts the bridge's hold and sends.
	setPhase(t, f, f.GetWorkspace(apitest.LocalAlice(), name), "Stopped")
	if h := historyOf(t, f, alice); h.Terminal == nil || h.Terminal.Holds || h.Terminal.Phase != "Stopped" ||
		h.Messages[0].Parts[0]["text"] != "through pi" {
		t.Fatalf("once stopped: %+v %+v", h.Terminal, h.Messages)
	}
	w = f.Do("POST", "/api/chat/conversations/"+chatConv+"/messages", `{"text":"hi"}`, alice)
	if w.Code != http.StatusOK || !strings.HasSuffix(w.Body.String(), "data: [DONE]\n\n") {
		t.Fatalf("a message once stopped: %d %s", w.Code, w.Body)
	}
	if !slices.Contains(b.requests(), "DELETE /v1/conversations/"+chatConv+"/hold") {
		t.Errorf("the bridge's hold was not lifted: %v", b.requests())
	}

	// Starting the app again takes the conversation back.
	before := len(b.requests())
	if w := f.Do("POST", "/api/workspaces/"+name+"/start", "", alice); w.Code != http.StatusOK {
		t.Fatalf("start: %d %s", w.Code, w.Body)
	}
	if got := b.requests()[before:]; !slices.Contains(got, "POST /v1/conversations/"+chatConv+"/hold") {
		t.Errorf("starting the app did not take the conversation: %v", got)
	}
}

// While a chat reply streams, the conversation is not handed over: no app
// is made, and a stopped terminal app is not started.
func TestChatTerminalIsRefusedWhileAReplyStreams(t *testing.T) {
	f, b := terminalFixture(t)
	alice := f.LoginAlice()
	w := f.Do("POST", "/api/chat/conversations/"+chatConv+"/terminal", "", alice)
	if w.Code != http.StatusOK {
		t.Fatalf("open in terminal: %d %s", w.Code, w.Body)
	}
	name := apitest.Decode[apitest.WorkspaceJSON](t, w).Name
	if w := f.Do("POST", "/api/workspaces/"+name+"/stop", "", alice); w.Code != http.StatusOK {
		t.Fatalf("stop: %d %s", w.Code, w.Body)
	}
	setPhase(t, f, f.GetWorkspace(apitest.LocalAlice(), name), "Stopped")

	b.set(func(b *holdingBridge) { b.busy = true })
	w = f.Do("POST", "/api/workspaces/"+name+"/start", "", alice)
	if w.Code != http.StatusConflict || apitest.Decode[map[string]any](t, w)["reason"] != string(reasons.MsgChatBusy) {
		t.Fatalf("start while replying: %d %s", w.Code, w.Body)
	}
	if !f.GetWorkspace(apitest.LocalAlice(), name).Paused {
		t.Error("the terminal app started while chat replied")
	}

	f.Do("DELETE", "/api/workspaces/"+name, "", alice)
	n := f.WorkspaceCount()
	w = f.Do("POST", "/api/chat/conversations/"+chatConv+"/terminal", "", alice)
	if w.Code != http.StatusConflict {
		t.Fatalf("open while replying: %d %s", w.Code, w.Body)
	}
	if f.WorkspaceCount() != n {
		t.Error("an app was made while chat replied")
	}
}

// Only a conversation chat saved opens in a terminal.
func TestChatTerminalOfAnUnknownConversation(t *testing.T) {
	f, _ := terminalFixture(t)
	w := f.Do("POST", "/api/chat/conversations/aaaaaaaa-2222-4333-8444-555555555555/terminal", "", f.LoginAlice())
	if w.Code != http.StatusNotFound {
		t.Fatalf("unknown conversation: %d %s", w.Code, w.Body)
	}
	if n := f.WorkspaceCount(); n != 1 {
		t.Errorf("%d apps, want the chat app only", n)
	}
}
