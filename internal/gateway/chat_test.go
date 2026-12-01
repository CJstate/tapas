package gateway_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/nebari-dev/javo/internal/auth/token"
	"github.com/nebari-dev/javo/internal/gateway/apitest"
	"github.com/nebari-dev/javo/internal/gateway/gatewaytest"
	"github.com/nebari-dev/javo/internal/model"
	"github.com/nebari-dev/javo/internal/reasons"
	"github.com/nebari-dev/javo/internal/workload"
)

const chatConv = "11111111-2222-4333-8444-555555555555"

// fakeBridge stands for one person's chat pod (internal/chatbridge). It
// records the requests it gets and answers with what the test set.
type fakeBridge struct {
	owner string
	srv   *httptest.Server

	mu   sync.Mutex
	got  []string
	body []string

	// stream is the body of a message's answer; status and code, when set,
	// answer it with a bridge error instead.
	stream      string
	contentType string
	status      int
	code        string
	history     string
}

func newFakeBridge(t *testing.T, owner string) *fakeBridge {
	b := &fakeBridge{owner: owner, contentType: "text/event-stream"}
	b.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		b.mu.Lock()
		b.got = append(b.got, r.Method+" "+r.URL.Path)
		b.body = append(b.body, string(body))
		b.mu.Unlock()
		if b.status != 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(b.status)
			fmt.Fprintf(w, `{"code":%q,"error":"x"}`, b.code)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/conversations":
			fmt.Fprintf(w, `{"items":[{"id":%q,"title":"%s's chat","createdAt":"2026-11-28T15:57:47Z","updatedAt":"2026-11-28T16:00:00Z"},{"id":"../../etc","title":"bad id"}]}`, chatConv, owner)
		case r.Method == http.MethodGet:
			io.WriteString(w, b.history)
		case strings.HasSuffix(r.URL.Path, "/messages"):
			w.Header().Set("Content-Type", b.contentType)
			io.WriteString(w, b.stream)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(b.srv.Close)
	return b
}

func (b *fakeBridge) requests() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.got...)
}

func chatTemplate() *model.Template {
	t := gatewaytest.Template("chat", "chat")
	t.Spec.Port, t.Spec.Category, t.Spec.BasePath = 7681, model.CategoryAgents, "Strip"
	t.Spec.APIToken = true
	return t
}

func chatApp(owner, name, phase string) *model.App {
	app := gatewaytest.App(owner, name)
	app.Template = "chat"
	app.Status.Phase = phase
	return app
}

// chatFixture is a gateway where alice and bob each have a running chat app
// whose pod is their own fake bridge.
func chatFixture(t *testing.T, objs ...any) (*apitest.Fixture, map[string]*fakeBridge) {
	t.Helper()
	alice, bob := apitest.LocalAlice(), "bob-1"
	bridges := map[string]*fakeBridge{alice: newFakeBridge(t, alice), bob: newFakeBridge(t, bob)}
	addr := func(_ context.Context, ref workload.Ref, port int32) (string, error) {
		if port != 7681 {
			return "", fmt.Errorf("port %d", port)
		}
		b, ok := bridges[ref.Owner]
		if !ok {
			return "", fmt.Errorf("no pod for %s", ref.Owner)
		}
		return strings.TrimPrefix(b.srv.URL, "http://"), nil
	}
	objs = append([]any{chatTemplate(), chatApp(alice, "chat", "Running"), chatApp(bob, "chat", "Running")}, objs...)
	return apitest.New(t, apitest.Options{AppAddr: addr}, objs...), bridges
}

func TestChatReachesOnlyTheCallersOwnPod(t *testing.T) {
	f, bridges := chatFixture(t)
	alice, bob := f.LoginAlice(), f.Session("bob-1")

	for _, c := range []struct {
		cookie *http.Cookie
		owner  string
	}{{alice, apitest.LocalAlice()}, {bob, "bob-1"}} {
		w := f.Do("GET", "/api/chat/conversations", "", c.cookie)
		if w.Code != http.StatusOK {
			t.Fatalf("list: %d %s", w.Code, w.Body)
		}
		var out struct {
			Items []struct{ ID, Title string } `json:"items"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		if len(out.Items) != 1 || out.Items[0].Title != c.owner+"'s chat" || out.Items[0].ID != chatConv {
			t.Errorf("%s sees %+v: want their own conversation only, and no bad id", c.owner, out.Items)
		}
	}
	if got := bridges[apitest.LocalAlice()].requests(); len(got) != 1 {
		t.Errorf("alice's pod got %v", got)
	}
	if got := bridges["bob-1"].requests(); len(got) != 1 {
		t.Errorf("bob's pod got %v", got)
	}

	// No part of the request names an owner or an app: bob loading or
	// stopping alice's conversation id reaches his own pod.
	bridges["bob-1"].history = `{"id":"` + chatConv + `","messages":[]}`
	f.Do("GET", "/api/chat/conversations/"+chatConv, "", bob)
	f.Do("POST", "/api/chat/conversations/"+chatConv+"/stop", "", bob)
	if got := bridges[apitest.LocalAlice()].requests(); len(got) != 1 {
		t.Errorf("bob's requests reached alice's pod: %v", got)
	}
}

func TestChatWithAPersonalToken(t *testing.T) {
	f, bridges := chatFixture(t)
	c := f.LoginAlice()
	tok := f.NewToken(c, `{"name":"cli","scope":"read-write"}`)
	bridges[apitest.LocalAlice()].stream = "data: {\"type\":\"start\",\"messageId\":\"m1\"}\n\ndata: {\"type\":\"finish\"}\n\ndata: [DONE]\n\n"
	w := f.Bearer("POST", "/api/chat/conversations/"+chatConv+"/messages", `{"text":"hi"}`, tok.Token, nil)
	if w.Code != http.StatusOK || !strings.HasSuffix(w.Body.String(), "data: [DONE]\n\n") {
		t.Fatalf("send with a personal token: %d %s", w.Code, w.Body)
	}
	b := bridges[apitest.LocalAlice()]
	if b.body[0] != `{"text":"hi"}` {
		t.Errorf("the bridge got %q", b.body[0])
	}
}

func TestChatRefusesAnAppsToken(t *testing.T) {
	f, bridges := chatFixture(t)
	_ = f.LoginAlice()
	text, _, err := f.Tokens.Create(context.Background(), model.Actor{Person: apitest.LocalAlice()}, token.Token{
		Name: "chat", Owner: apitest.LocalAlice(), Scope: token.ScopeReadWrite,
		App: &token.App{Namespace: gatewaytest.Namespace, Name: f.GetWorkspace(apitest.LocalAlice(), "chat").ObjectName(), Short: "chat"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []struct{ method, path, body string }{
		{"GET", "/api/chat/conversations", ""},
		{"GET", "/api/chat/conversations/" + chatConv, ""},
		{"POST", "/api/chat/conversations/" + chatConv + "/messages", `{"text":"hi"}`},
		{"POST", "/api/chat/conversations/" + chatConv + "/stop", ""},
	} {
		if w := f.Bearer(r.method, r.path, r.body, text, nil); w.Code != http.StatusForbidden {
			t.Errorf("%s %s with an app's token: %d %s", r.method, r.path, w.Code, w.Body)
		}
	}
	if got := bridges[apitest.LocalAlice()].requests(); len(got) != 0 {
		t.Errorf("an app's token reached the chat pod: %v", got)
	}
}

func TestChatWithoutARunningChatApp(t *testing.T) {
	f := apitest.New(t, apitest.Options{AppAddr: func(context.Context, workload.Ref, int32) (string, error) { return "127.0.0.1:1", nil }},
		chatTemplate(), chatApp("bob-1", "chat", "Stopped"), gatewaytest.Workspace("sales", apitest.LocalAlice(), "Sales"))
	w := f.Do("GET", "/api/chat/conversations", "", f.LoginAlice())
	if w.Code != http.StatusNotFound || apitest.Decode[apitest.Problem](t, w).Title != reasons.Msg(reasons.MsgChatNoApp) {
		t.Errorf("no chat app: %d %s", w.Code, w.Body)
	}
	w = f.Do("GET", "/api/chat/conversations", "", f.Session("bob-1"))
	if w.Code != http.StatusConflict || apitest.Decode[apitest.Problem](t, w).Title != reasons.Msg(reasons.MsgChatNotRunning) {
		t.Errorf("a stopped chat app: %d %s", w.Code, w.Body)
	}
}

func TestChatStreamPassesOnlyKnownChunks(t *testing.T) {
	f, bridges := chatFixture(t)
	b := bridges[apitest.LocalAlice()]
	b.stream = strings.Join([]string{
		`data: {"type":"start","messageId":"m1"}`,
		`data: not json`,
		`data: {"type":"text-start","id":"t1"}`,
		`: a comment`,
		`data: {"type":"text-delta","id":"t1","delta":"<b>hi</b>"}`,
		`data: {"type":"data-planted","data":{"x":1}}`,
		`data: {"type":"text-end","id":"t1"}`,
		`data: {"type":"finish","finishReason":"stop"}`,
		`data: {"type":"text-delta","id":"t1","delta":"after the finish"}`,
		`data: [DONE]`,
	}, "\n\n") + "\n\n"
	w := f.Do("POST", "/api/chat/conversations/"+chatConv+"/messages", `{"text":"hi"}`, f.LoginAlice())
	if w.Code != http.StatusOK {
		t.Fatalf("send: %d %s", w.Code, w.Body)
	}
	if got := w.Header().Get("Content-Type"); got != "text/event-stream" {
		t.Errorf("content type %q", got)
	}
	if got := w.Header().Get("X-Vercel-Ai-Ui-Message-Stream"); got != "v1" {
		t.Errorf("stream header %q", got)
	}
	want := strings.Join([]string{
		`data: {"messageId":"m1","type":"start"}`,
		`data: {"id":"t1","type":"text-start"}`,
		// Re-encoded, with < and > escaped.
		`data: {"delta":"\u003cb\u003ehi\u003c/b\u003e","id":"t1","type":"text-delta"}`,
		`data: {"id":"t1","type":"text-end"}`,
		`data: {"finishReason":"stop","type":"finish"}`,
		`data: [DONE]`,
	}, "\n\n") + "\n\n"
	if w.Body.String() != want {
		t.Errorf("stream:\n%s\nwant:\n%s", w.Body, want)
	}
}

func TestChatStreamThatBreaksOffIsEnded(t *testing.T) {
	f, bridges := chatFixture(t)
	bridges[apitest.LocalAlice()].stream = "data: {\"type\":\"start\",\"messageId\":\"m1\"}\n\ndata: {\"type\":\"text-start\",\"id\":\"t1\"}\n\n"
	w := f.Do("POST", "/api/chat/conversations/"+chatConv+"/messages", `{"text":"hi"}`, f.LoginAlice())
	body := w.Body.String()
	if !strings.Contains(body, `"type":"error"`) || !strings.Contains(body, `{"finishReason":"error","type":"finish"}`) || !strings.HasSuffix(body, "data: [DONE]\n\n") {
		t.Errorf("a broken stream is not ended:\n%s", body)
	}
}

func TestChatRefusesAPodAnswerThatIsNotAStream(t *testing.T) {
	f, bridges := chatFixture(t)
	b := bridges[apitest.LocalAlice()]
	b.contentType, b.stream = "text/html", "<script>alert(1)</script>"
	w := f.Do("POST", "/api/chat/conversations/"+chatConv+"/messages", `{"text":"hi"}`, f.LoginAlice())
	if w.Code != http.StatusBadGateway || strings.Contains(w.Body.String(), "<script>") {
		t.Errorf("html from the pod: %d %s", w.Code, w.Body)
	}
}

func TestChatBridgeErrors(t *testing.T) {
	for _, c := range []struct {
		status int
		code   string
		want   int
		title  string
	}{
		{http.StatusConflict, "busy", http.StatusConflict, reasons.Msg(reasons.MsgChatBusy)},
		{http.StatusNotFound, "not-found", http.StatusNotFound, reasons.Msg(reasons.MsgChatNotFound)},
		{http.StatusTooManyRequests, "too-many", http.StatusTooManyRequests, reasons.Msg(reasons.MsgChatTooMany)},
		{http.StatusBadGateway, "pi-failed", http.StatusBadGateway, reasons.Msg(reasons.MsgChatUnavailable)},
		{http.StatusForbidden, "refused", http.StatusBadGateway, reasons.Msg(reasons.MsgChatUnavailable)},
	} {
		f, bridges := chatFixture(t)
		bridges[apitest.LocalAlice()].status, bridges[apitest.LocalAlice()].code = c.status, c.code
		w := f.Do("POST", "/api/chat/conversations/"+chatConv+"/messages", `{"text":"hi"}`, f.LoginAlice())
		if w.Code != c.want || apitest.Decode[apitest.Problem](t, w).Title != c.title {
			t.Errorf("bridge %d %s: %d %s", c.status, c.code, w.Code, w.Body)
		}
	}
}

func TestChatValidatesTheRequest(t *testing.T) {
	f, bridges := chatFixture(t)
	c := f.LoginAlice()
	for _, r := range []struct{ path, body string }{
		{"/api/chat/conversations/NOT-A-UUID/messages", `{"text":"hi"}`},
		{"/api/chat/conversations/" + chatConv + "/messages", `{"text":""}`},
		{"/api/chat/conversations/" + chatConv + "/messages", `{"text":"   "}`},
		{"/api/chat/conversations/" + chatConv + "/messages", `{"text":"` + strings.Repeat("a", 100_001) + `"}`},
	} {
		if w := f.Do("POST", r.path, r.body, c); w.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s %.30s: %d %s", r.path, r.body, w.Code, w.Body)
		}
	}
	if w := f.Do("GET", "/api/chat/conversations/..%2F..%2Fetc", "", c); w.Code != http.StatusUnprocessableEntity && w.Code != http.StatusNotFound {
		t.Errorf("a path for an id: %d", w.Code)
	}
	if got := bridges[apitest.LocalAlice()].requests(); len(got) != 0 {
		t.Errorf("refused requests reached the pod: %v", got)
	}
}

func TestChatHistoryLeavesOutWhatTheBrowserDoesNotShow(t *testing.T) {
	f, bridges := chatFixture(t)
	bridges[apitest.LocalAlice()].history = `{"id":"` + chatConv + `","messages":[
		{"id":"m0","role":"system","parts":[{"type":"text","text":"You are an expert coding assistant"}]},
		{"id":"m1","role":"user","parts":[{"type":"text","text":"hi"}]},
		{"id":"m2","role":"assistant","parts":[{"type":"step-start"},{"type":"data-x","data":1},{"type":"text","text":"hello","state":"done"}],
		 "metadata":{"usage":{"inputTokens":5,"outputTokens":2,"totalTokens":7}}}]}`
	w := f.Do("GET", "/api/chat/conversations/"+chatConv, "", f.LoginAlice())
	if w.Code != http.StatusOK {
		t.Fatalf("get: %d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "expert coding assistant") || strings.Contains(w.Body.String(), "data-x") {
		t.Errorf("history %s", w.Body)
	}
	var h struct {
		Messages []struct {
			Role     string
			Parts    []map[string]any
			Metadata struct{ Usage struct{ TotalTokens int } }
		}
	}
	_ = json.Unmarshal(w.Body.Bytes(), &h)
	if len(h.Messages) != 2 || len(h.Messages[1].Parts) != 2 || h.Messages[1].Metadata.Usage.TotalTokens != 7 {
		t.Errorf("history %+v", h.Messages)
	}
}

func chatStatus(t *testing.T, f *apitest.Fixture, c *http.Cookie) map[string]any {
	t.Helper()
	w := f.Do("GET", "/api/chat/status", "", c)
	if w.Code != http.StatusOK {
		t.Fatalf("status: %d %s", w.Code, w.Body)
	}
	if cc := w.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("status Cache-Control %q", cc)
	}
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return out
}

func TestChatStatus(t *testing.T) {
	f := apitest.New(t, apitest.Options{}, chatTemplate(), chatApp("bob-1", "chat", "Stopped"))
	got := chatStatus(t, f, f.LoginAlice())
	if got["enabled"] != true || got["template"] != "chat" || got["app"] != nil {
		t.Errorf("alice, with no chat app: %v", got)
	}
	got = chatStatus(t, f, f.Session("bob-1"))
	app, _ := got["app"].(map[string]any)
	if got["enabled"] != true || app["name"] != "chat" || app["phase"] != "Stopped" {
		t.Errorf("bob, with a stopped chat app: %v", got)
	}
}

func TestChatStatusWithoutAChatTemplateToUse(t *testing.T) {
	tpl := chatTemplate()
	tpl.Spec.AllowedUsers = []string{"bob-1"}
	f := apitest.New(t, apitest.Options{}, tpl)
	if got := chatStatus(t, f, f.Session("carol-1")); got["enabled"] != false || got["template"] != nil {
		t.Errorf("carol may not use the chat template: %v", got)
	}
	if got := chatStatus(t, f, f.Session("bob-1")); got["enabled"] != true {
		t.Errorf("bob may: %v", got)
	}
}

func TestChatTurnedOff(t *testing.T) {
	f := apitest.New(t, apitest.Options{ChatOff: true, AppAddr: func(context.Context, workload.Ref, int32) (string, error) { return "127.0.0.1:1", nil }},
		chatTemplate(), chatApp(apitest.LocalAlice(), "chat", "Running"))
	c := f.LoginAlice()
	if got := chatStatus(t, f, c); got["enabled"] != false || got["app"] != nil {
		t.Errorf("status with chat off: %v", got)
	}
	w := f.Do("GET", "/api/chat/conversations", "", c)
	if w.Code != http.StatusNotFound || apitest.Decode[apitest.Problem](t, w).Title != reasons.Msg(reasons.MsgChatOff) {
		t.Errorf("list with chat off: %d %s", w.Code, w.Body)
	}
}

func TestHiddenTemplateIsListedAsHidden(t *testing.T) {
	tpl := chatTemplate()
	tpl.Spec.Hidden = true
	f := apitest.New(t, apitest.Options{}, tpl)
	w := f.Do("GET", "/api/templates", "", f.LoginAlice())
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"hidden":true`) {
		t.Errorf("templates: %d %s", w.Code, w.Body)
	}
}
