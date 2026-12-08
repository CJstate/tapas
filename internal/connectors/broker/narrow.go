package broker

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nebari-dev/javo/internal/connectors/client"
	"github.com/nebari-dev/javo/internal/reasons"
)

// Google's Calendar MCP server fails a whole list_events call when one event
// in its range is restricted by a Workspace DLP or AI-access rule
// (nebari-dev/tapas#151). Tapas cannot drop one event from the server's
// answer, so it asks again for halves of the range, and halves of the halves
// that still fail, until each restricted event sits in a short window. The
// events of every other window are answered together, and a note names the
// windows left out.

// rangedTool is a connector tool whose calls name a time range that can be
// split.
type rangedTool struct {
	catalogID, tool string
}

// rangedTools are the tools narrowed. Google's search_events has no range
// and get_event names one event, so neither can be.
var rangedTools = []rangedTool{{catalogID: "google-calendar", tool: "list_events"}}

// restrictedText is how Google's server says a policy restricts an event in
// the range.
const restrictedText = "restricted by dlp or grounding policies"

// Bounds of one narrowing. maxNarrowCalls is the most calls one agent call
// makes to the connector, the first included; a window is not split below
// minWindow; narrowParallel windows are asked at once.
const (
	maxNarrowCalls = 32
	minWindow      = 30 * time.Minute
	narrowParallel = 4
	// listPageSize is the page size of a narrowed call, Google's largest,
	// so a window rarely has a second page; one that does is split again.
	listPageSize = 250
	// defaultSpan is Google's range when a call gives no endTime.
	defaultSpan = 7 * 24 * time.Hour
)

// timeLayouts are the forms startTime and endTime are read in. A time is
// written back in the form it came in, so one given without an offset
// stays in the person's own time zone, as the server reads it.
var timeLayouts = []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02T15:04", dateOnly}

const dateOnly = "2006-01-02"

// window is a part of the range asked for, [start, end).
type window struct{ start, end time.Time }

// narrowable reports whether c is a call narrowing applies to.
func narrowable(c *call) bool {
	return c.phase == phaseCall && slices.Contains(rangedTools, rangedTool{c.conn.CatalogID, c.tool})
}

// restricted reports whether res is the server's policy refusal.
func restricted(res *sdk.CallToolResult) bool {
	if res == nil || !res.IsError {
		return false
	}
	for _, ct := range res.Content {
		if t, ok := ct.(*sdk.TextContent); ok && strings.Contains(strings.ToLower(t.Text), restrictedText) {
			return true
		}
	}
	return false
}

// narrowed answers c, whose first call came back restricted (first), by
// asking for parts of its range. A call without a startTime, or with a
// pageToken (which names a page of the whole range), cannot be narrowed:
// first is answered with a note saying how to ask instead.
func (b *Broker) narrowed(ctx context.Context, c *call, first *sdk.CallToolResult) *sdk.CallToolResult {
	n, ok := newNarrowing(c.args)
	if !ok {
		out := *first
		out.Content = append(slices.Clone(first.Content), &sdk.TextContent{Text: reasons.Msg(reasons.MsgConnectorRangeNotNarrowed)})
		return &out
	}
	n.call = func(ctx context.Context, args json.RawMessage) (*sdk.CallToolResult, error) {
		return b.c.Forwarder.CallTool(ctx, client.Target{URL: c.conn.URL}, c.bearer, c.tool, args)
	}
	res, err := n.run(ctx)
	c.upstreamCalls = n.calls
	if err != nil {
		return b.failed(c, err)
	}
	if res.IsError {
		c.outcome = outcomeToolError
		return res
	}
	c.outcome = outcomeOK
	return res
}

// narrowing is one split of a call's range.
type narrowing struct {
	args       map[string]json.RawMessage
	start, end time.Time
	// startLayout and endLayout are the forms the times came in.
	startLayout, endLayout string
	desc                   bool
	call                   func(context.Context, json.RawMessage) (*sdk.CallToolResult, error)
	// calls counts the calls to the connector, the first one included.
	calls int
}

// newNarrowing reads the range of args; false when it cannot be split.
func newNarrowing(args json.RawMessage) (*narrowing, bool) {
	var obj map[string]json.RawMessage
	if json.Unmarshal(args, &obj) != nil {
		return nil, false
	}
	if _, paged := obj["pageToken"]; paged {
		return nil, false
	}
	n := &narrowing{args: obj, calls: 1}
	var ok bool
	if n.start, n.startLayout, ok = timeArg(obj, "startTime"); !ok {
		return nil, false
	}
	if _, given := obj["endTime"]; given {
		if n.end, n.endLayout, ok = timeArg(obj, "endTime"); !ok {
			return nil, false
		}
	} else {
		n.end, n.endLayout = n.start.Add(defaultSpan), n.startLayout
	}
	if !n.end.After(n.start) {
		return nil, false
	}
	var order string
	_ = json.Unmarshal(obj["orderBy"], &order)
	n.desc = order == "startTimeDesc"
	return n, true
}

// timeArg reads the time args[name] and the layout it is in.
func timeArg(args map[string]json.RawMessage, name string) (time.Time, string, bool) {
	var s string
	if json.Unmarshal(args[name], &s) != nil {
		return time.Time{}, "", false
	}
	for _, l := range timeLayouts {
		if t, err := time.Parse(l, s); err == nil {
			if l == dateOnly {
				// A window can start mid-day, which a date cannot say.
				l = dateOnly + "T15:04:05"
			}
			return t, l, true
		}
	}
	return time.Time{}, "", false
}

// windowResult is what asking for one window answered.
type windowResult struct {
	w   window
	res *sdk.CallToolResult
	err error
}

// run splits the range level by level: each window that is restricted, or
// has a second page, is halved for the next level, until it is minWindow
// or shorter or the calls run out. Those windows are withheld.
func (n *narrowing) run(ctx context.Context) (*sdk.CallToolResult, error) {
	level := halves(window{n.start, n.end})
	var read []windowResult
	var withheld []window
	for len(level) > 0 {
		budget := maxNarrowCalls - n.calls
		if budget < len(level) {
			withheld = append(withheld, level[budget:]...)
			level = level[:budget]
		}
		results := n.ask(ctx, level)
		n.calls += len(results)
		var next []window
		for _, r := range results {
			switch {
			case r.err != nil:
				return nil, r.err
			case restricted(r.res) || (!r.res.IsError && hasNextPage(r.res)):
				if r.w.end.Sub(r.w.start) <= minWindow {
					withheld = append(withheld, r.w)
				} else {
					next = append(next, halves(r.w)...)
				}
			case r.res.IsError:
				// Some other failure: answered as the connector gave it.
				return r.res, nil
			default:
				read = append(read, r)
			}
		}
		level = next
	}
	return n.merge(read, withheld)
}

// ask calls the connector for each window, narrowParallel at a time, and
// answers in the order of ws.
func (n *narrowing) ask(ctx context.Context, ws []window) []windowResult {
	out := make([]windowResult, len(ws))
	sem := make(chan struct{}, narrowParallel)
	var wg sync.WaitGroup
	for i, w := range ws {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			res, err := n.call(ctx, n.argsFor(w))
			out[i] = windowResult{w: w, res: res, err: err}
		}()
	}
	wg.Wait()
	return out
}

// argsFor is the call's arguments for w: its own times, the largest page.
func (n *narrowing) argsFor(w window) json.RawMessage {
	args := make(map[string]json.RawMessage, len(n.args)+2)
	for k, v := range n.args {
		args[k] = v
	}
	args["startTime"], _ = json.Marshal(w.start.Format(n.startLayout))
	args["endTime"], _ = json.Marshal(w.end.Format(n.endLayout))
	args["pageSize"] = json.RawMessage(strconv.Itoa(listPageSize))
	b, _ := json.Marshal(args) // raw messages that parsed: cannot fail
	return b
}

// halves splits w in two at its middle, to the minute.
func halves(w window) []window {
	mid := w.start.Add(w.end.Sub(w.start) / 2).Truncate(time.Minute)
	if !mid.After(w.start) || !mid.Before(w.end) {
		return []window{w}
	}
	return []window{{w.start, mid}, {mid, w.end}}
}

// listing is a list_events answer: its fields as they came, its events.
type listing struct {
	fields map[string]json.RawMessage
	events []json.RawMessage
}

// listingOf reads res's object: its structured content, else its first
// text.
func listingOf(res *sdk.CallToolResult) (listing, bool) {
	var raw []byte
	if res.StructuredContent != nil {
		raw, _ = json.Marshal(res.StructuredContent)
	} else {
		for _, ct := range res.Content {
			if t, ok := ct.(*sdk.TextContent); ok {
				raw = []byte(t.Text)
				break
			}
		}
	}
	var l listing
	if json.Unmarshal(raw, &l.fields) != nil || l.fields == nil {
		return listing{}, false
	}
	if ev, ok := l.fields["events"]; ok && json.Unmarshal(ev, &l.events) != nil {
		return listing{}, false
	}
	return l, true
}

// hasNextPage reports whether res says there is another page.
func hasNextPage(res *sdk.CallToolResult) bool {
	l, ok := listingOf(res)
	if !ok {
		return false
	}
	var tok string
	_ = json.Unmarshal(l.fields["nextPageToken"], &tok)
	return tok != ""
}

// merge is one answer of the windows read, in the order asked, each event
// once (one that crosses a split is in both halves), and, when windows were
// withheld, a note naming them.
func (n *narrowing) merge(read []windowResult, withheld []window) (*sdk.CallToolResult, error) {
	slices.SortFunc(read, func(a, b windowResult) int { return a.w.start.Compare(b.w.start) })
	if n.desc {
		slices.Reverse(read)
	}
	var fields map[string]json.RawMessage
	events := []json.RawMessage{}
	seen := map[string]bool{}
	structured := false
	for _, r := range read {
		l, ok := listingOf(r.res)
		if !ok {
			return nil, client.ErrUpstream
		}
		if fields == nil {
			fields, structured = l.fields, r.res.StructuredContent != nil
		}
		for _, ev := range l.events {
			var id struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal(ev, &id)
			if id.ID != "" && seen[id.ID] {
				continue
			}
			seen[id.ID] = id.ID != ""
			events = append(events, ev)
		}
	}
	if fields == nil {
		fields = map[string]json.RawMessage{}
	}
	delete(fields, "nextPageToken")
	fields["events"], _ = json.Marshal(events)
	body, err := json.Marshal(fields)
	if err != nil {
		return nil, client.ErrUpstream
	}
	if len(body) > client.MaxResult {
		return nil, client.ErrTooLarge
	}
	out := &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: string(body)}}}
	if structured {
		out.StructuredContent = json.RawMessage(body)
	}
	if w := joined(withheld); len(w) > 0 {
		out.Content = append(out.Content, &sdk.TextContent{Text: reasons.Msg(reasons.MsgConnectorEventsWithheld, n.describe(w))})
	}
	return out, nil
}

// joined is ws in order with windows that touch made one.
func joined(ws []window) []window {
	ws = slices.Clone(ws)
	slices.SortFunc(ws, func(a, b window) int { return a.start.Compare(b.start) })
	var out []window
	for _, w := range ws {
		if k := len(out) - 1; k >= 0 && !w.start.After(out[k].end) {
			out[k].end = later(out[k].end, w.end)
			continue
		}
		out = append(out, w)
	}
	return out
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// describe names ws in the forms the times were given in.
func (n *narrowing) describe(ws []window) string {
	var b bytes.Buffer
	for i, w := range ws {
		if i > 0 {
			b.WriteString("; ")
		}
		b.WriteString(w.start.Format(n.startLayout) + " to " + w.end.Format(n.endLayout))
	}
	return b.String()
}
