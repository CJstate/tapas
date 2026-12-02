package chatbridge

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func send(t *testing.T, method, url string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

// finishReply sends a message and reads its reply to the end.
func finishReply(t *testing.T, url, text string) {
	t.Helper()
	resp := post(t, url+"/v1/conversations/"+convID+"/messages", `{"text":"`+text+`"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("message: status %d", resp.StatusCode)
	}
	if _, done := readStream(t, resp.Body); !done {
		t.Fatal("the reply did not finish")
	}
}

// A held conversation has no pi of the bridge's: holding it stops the one
// running, and nothing starts another until it is released. Meanwhile its
// saved messages are read from the file.
func TestHoldStopsPiUntilReleased(t *testing.T) {
	f := &fakePi{t: t, sessions: t.TempDir(), reply: recordedReply(t, "reply-with-tool.jsonl")}
	b, srv := newBridge(t, f, nil)
	finishReply(t, srv.URL, "hello")

	hold := post(t, srv.URL+"/v1/conversations/"+convID+"/hold", "")
	hold.Body.Close()
	if hold.StatusCode != http.StatusNoContent {
		t.Fatalf("hold: status %d", hold.StatusCode)
	}
	b.mu.Lock()
	running, closing := len(b.convs), len(b.closing)
	b.mu.Unlock()
	if running != 0 || closing != 0 {
		t.Fatalf("after hold: %d pi running, %d stopping", running, closing)
	}

	again := post(t, srv.URL+"/v1/conversations/"+convID+"/messages", `{"text":"more"}`)
	if again.StatusCode != http.StatusConflict || errorCode(t, again) != CodeHeld {
		t.Errorf("a message while held: status %d", again.StatusCode)
	}
	read := send(t, http.MethodGet, srv.URL+"/v1/conversations/"+convID)
	if read.StatusCode != http.StatusConflict || errorCode(t, read) != CodeHeld {
		t.Errorf("history through pi while held: status %d", read.StatusCode)
	}
	if n := f.startCount(); n != 1 {
		t.Fatalf("%d pi started, want 1", n)
	}
	var h History
	if code := get(t, srv.URL+"/v1/conversations/"+convID+"/saved", &h); code != http.StatusOK || len(h.Messages) == 0 {
		t.Fatalf("saved while held: status %d, %d messages", code, len(h.Messages))
	}

	// Holding twice is not an error.
	twice := post(t, srv.URL+"/v1/conversations/"+convID+"/hold", "")
	twice.Body.Close()
	if twice.StatusCode != http.StatusNoContent {
		t.Errorf("hold again: status %d", twice.StatusCode)
	}

	rel := send(t, http.MethodDelete, srv.URL+"/v1/conversations/"+convID+"/hold")
	rel.Body.Close()
	if rel.StatusCode != http.StatusNoContent {
		t.Fatalf("release: status %d", rel.StatusCode)
	}
	finishReply(t, srv.URL, "again")
	if n := f.startCount(); n != 2 {
		t.Fatalf("%d pi started, want 2", n)
	}
}

// A conversation replying, or in use by any request, is not handed over.
func TestHoldIsRefusedWhileAReplyStreams(t *testing.T) {
	f := heldPi(t)
	_, srv := newBridge(t, f, nil)
	resp := post(t, srv.URL+"/v1/conversations/"+convID+"/messages", `{"text":"Write a 600 word essay"}`)
	defer resp.Body.Close()
	done := make(chan struct{})
	go func() { readStream(t, resp.Body); close(done) }()
	waitFor(t, func() bool { return replyingNow(t, srv.URL) == 1 })

	hold := post(t, srv.URL+"/v1/conversations/"+convID+"/hold", "")
	if hold.StatusCode != http.StatusConflict || errorCode(t, hold) != CodeBusy {
		t.Fatalf("hold while replying: status %d", hold.StatusCode)
	}

	stop := post(t, srv.URL+"/v1/conversations/"+convID+"/stop", "")
	stop.Body.Close()
	<-done
	waitFor(t, func() bool { return replyingNow(t, srv.URL) == 0 })
	ok := post(t, srv.URL+"/v1/conversations/"+convID+"/hold", "")
	ok.Body.Close()
	if ok.StatusCode != http.StatusNoContent {
		t.Fatalf("hold after the reply: status %d", ok.StatusCode)
	}
}

// Hold answers only once the bridge's pi has exited: the terminal app is
// started after that.
func TestHoldWaitsForPiToExit(t *testing.T) {
	dir := t.TempDir()
	f := &fakePi{t: t, sessions: dir, exitHold: make(chan struct{})}
	f.save(convID, "hello")
	b := New(Config{Start: f.start, Sessions: dir, Wait: 5 * time.Second, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	defer b.Close()
	c, err := b.acquire(context.Background(), convID, false)
	if err != nil {
		t.Fatal(err)
	}
	b.release(c)

	srv := httptestServer(t, b)
	answered := make(chan int, 1)
	go func() {
		resp := post(t, srv+"/v1/conversations/"+convID+"/hold", "")
		resp.Body.Close()
		answered <- resp.StatusCode
	}()
	select {
	case code := <-answered:
		t.Fatalf("hold answered %d while pi was still running", code)
	case <-time.After(100 * time.Millisecond):
	}
	close(f.exitHold)
	if code := <-answered; code != http.StatusNoContent {
		t.Fatalf("hold: status %d", code)
	}
}

func TestHoldAnUnknownConversation(t *testing.T) {
	f := &fakePi{t: t, sessions: t.TempDir()}
	_, srv := newBridge(t, f, nil)
	resp := post(t, srv.URL+"/v1/conversations/"+convID+"/hold", "")
	if resp.StatusCode != http.StatusNotFound || errorCode(t, resp) != CodeNotFound {
		t.Errorf("hold: status %d", resp.StatusCode)
	}
	if code := get(t, srv.URL+"/v1/conversations/"+convID+"/saved", nil); code != http.StatusNotFound {
		t.Errorf("saved: status %d", code)
	}
}

// The saved messages are the branch pi continues: back from the file's last
// entry, so a message left on another branch is not shown. Lines that are
// not JSON, and entries that are not messages, are skipped.
func TestSavedReadsTheCurrentBranch(t *testing.T) {
	dir := t.TempDir()
	entry := func(id, parent string, msg map[string]any) string {
		e := map[string]any{"type": "message", "id": id, "parentId": nil, "message": msg}
		if parent != "" {
			e["parentId"] = parent
		}
		if msg == nil {
			e = map[string]any{"type": "label", "id": id, "parentId": parent, "targetId": "a"}
		}
		b, _ := json.Marshal(e)
		return string(b)
	}
	user := func(text string) map[string]any { return map[string]any{"role": "user", "content": text} }
	file := strings.Join([]string{
		`{"type":"session","version":3,"id":"` + convID + `","cwd":"/home/user"}`,
		entry("a", "", user("one")),
		entry("b", "a", map[string]any{"role": "assistant", "content": []map[string]any{{"type": "text", "text": "two"}}}),
		entry("c", "b", user("left behind")),
		`not json`,
		entry("d", "b", user("three")),
		entry("e", "d", nil),
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(dir, "2026-12-01T10-00-00-000Z_"+convID+".jsonl"), []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	f := &fakePi{t: t, sessions: dir}
	_, srv := newBridge(t, f, nil)
	var h History
	if code := get(t, srv.URL+"/v1/conversations/"+convID+"/saved", &h); code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	var texts []string
	for _, m := range h.Messages {
		texts = append(texts, m.Role+":"+textOf(m))
	}
	if got, want := strings.Join(texts, " "), "user:one assistant:two user:three"; got != want {
		t.Errorf("messages %q, want %q", got, want)
	}
	if n := f.startCount(); n != 0 {
		t.Errorf("%d pi started to read a saved conversation", n)
	}
}

func httptestServer(t *testing.T, b *Bridge) string {
	t.Helper()
	srv := httptest.NewServer(b.Handler())
	t.Cleanup(srv.Close)
	return srv.URL
}
