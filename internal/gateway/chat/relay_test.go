package chat

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"
)

// endless is a stream that never ends a line.
type endless struct{}

func (endless) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'a'
	}
	return len(p), nil
}

// A chat app that never ends a line must not make the gateway read it all:
// the event is refused at maxEvent and the stream is ended for the browser.
func TestRelayEndsAnEventWithNoLineFeed(t *testing.T) {
	var out bytes.Buffer
	relay(&out, io.MultiReader(strings.NewReader("data: "), endless{}))
	got := out.String()
	if !strings.Contains(got, `"type":"error"`) || !strings.Contains(got, `"type":"finish"`) ||
		!strings.HasSuffix(got, "data: [DONE]\n\n") {
		t.Fatalf("relay did not end the stream: %q", got)
	}
}

// Events split across many buffer fills still arrive whole.
func TestRelayPassesALongEvent(t *testing.T) {
	long := strings.Repeat("x", 200<<10)
	in := `data: {"type":"start","messageId":"m"}` + "\n\n" +
		`data: {"type":"text-delta","id":"t","delta":"` + long + `"}` + "\n\n" +
		`data: {"type":"finish"}` + "\n\n" +
		"data: [DONE]\n\n"
	var out bytes.Buffer
	relay(&out, strings.NewReader(in))
	got := out.String()
	if !strings.Contains(got, long) || strings.Contains(got, `"type":"error"`) {
		t.Fatalf("long event was not passed on whole")
	}
}

// A chat app that goes quiet (pi thinking, a long tool call) still has the
// connection kept alive with comments, so a proxy does not close it.
func TestRelayKeepsAQuietStreamAlive(t *testing.T) {
	was := keepalive
	keepalive = 10 * time.Millisecond
	t.Cleanup(func() { keepalive = was })

	pr, pw := io.Pipe()
	go func() {
		_, _ = io.WriteString(pw, `data: {"type":"start","messageId":"m"}`+"\n\n")
		time.Sleep(60 * time.Millisecond)
		_, _ = io.WriteString(pw, `data: {"type":"finish"}`+"\n\n"+"data: [DONE]\n\n")
		_ = pw.Close()
	}()
	var out bytes.Buffer
	if !relay(&out, pr) {
		t.Fatalf("relay did not finish the reply: %q", out.String())
	}
	got := out.String()
	if !strings.Contains(got, ": keepalive\n\n") || !strings.HasSuffix(got, "data: [DONE]\n\n") {
		t.Fatalf("no keepalive while quiet: %q", got)
	}
}
