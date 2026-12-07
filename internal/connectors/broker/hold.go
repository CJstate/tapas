package broker

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nebari-dev/javo/internal/plans"
	"github.com/nebari-dev/javo/internal/reasons"
)

// Plans is how the broker follows a plan a held call waits on.
type Plans interface {
	Get(ctx context.Context, owner, id string) (plans.Plan, error)
	Withdraw(ctx context.Context, owner, id, reason string) error
}

// How often a held call reads its plan again, and how often it tells the
// caller it still waits (which also keeps the caller's own timeout from
// ending the call).
const (
	defaultHoldPoll = time.Second
	defaultHoldPing = 10 * time.Second
)

// withdrawTimeout bounds withdrawing a plan whose caller has gone.
const withdrawTimeout = 10 * time.Second

// hold is a call kept open until its plan is decided.
type hold struct {
	// id is the plan's handle, as the caller was given it.
	id string
	// got receives what the approved call answered, from Apply.
	got chan *sdk.CallToolResult
}

// holds are the calls this process keeps open, by their plan's stored id.
type holds struct {
	mu sync.Mutex
	m  map[string]chan *sdk.CallToolResult
}

// add starts a hold on the plan stored as row.
func (h *holds) add(row string) chan *sdk.CallToolResult {
	ch := make(chan *sdk.CallToolResult, 1)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.m == nil {
		h.m = map[string]chan *sdk.CallToolResult{}
	}
	h.m[row] = ch
	return ch
}

func (h *holds) drop(row string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.m, row)
}

// deliver gives res, what the approved call of the plan stored as row
// answered, to the call that waits on it here, if one does.
func (h *holds) deliver(row string, res *sdk.CallToolResult) {
	h.mu.Lock()
	ch := h.m[row]
	h.mu.Unlock()
	if ch == nil || res == nil {
		return
	}
	select {
	case ch <- res:
	default:
	}
}

// await keeps c open until its plan is decided, for a caller that asked to
// wait (Caller.Notify). held is the plan as a caller that does not wait is
// answered; its text is what the caller is told first, so it can show the
// plan to its person, and again every ping. The answer is then what the
// approved call answered, as the connector gave it, or a tool error saying
// the person declined, nobody decided in time, or the approved call failed.
// A caller that cannot be told gets held, as if it had not asked. When the
// caller goes before the decision the plan is withdrawn, so nothing is left
// for the person to approve that nobody waits for.
func (b *Broker) await(ctx context.Context, c *call, held *sdk.CallToolResult) *sdk.CallToolResult {
	text := ""
	if len(held.Content) > 0 {
		if t, ok := held.Content[0].(*sdk.TextContent); ok {
			text = t.Text
		}
	}
	if err := c.caller.Notify(ctx, text); err != nil {
		return held
	}
	poll, ping := b.c.HoldPoll, b.c.HoldPing
	if poll <= 0 {
		poll = defaultHoldPoll
	}
	if ping <= 0 {
		ping = defaultHoldPing
	}
	tick := time.NewTicker(poll)
	defer tick.Stop()
	owner, pinged := c.caller.Principal.ID, time.Now()
	for {
		select {
		case <-ctx.Done():
			wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), withdrawTimeout)
			defer cancel()
			if err := b.c.Plans.Withdraw(wctx, owner, c.hold.id, reasons.Msg(reasons.MsgConnectorCallWithdrawn)); err != nil {
				slog.Error("withdraw a plan nobody waits for", "connector", c.conn.Slug, "err", err)
			}
			return toolError(reasons.Msg(reasons.MsgConnectorCallWithdrawn))
		case res := <-c.hold.got:
			return res
		case <-tick.C:
		}
		p, err := b.c.Plans.Get(ctx, owner, c.hold.id)
		switch {
		case errors.Is(err, plans.ErrNotFound):
			// Swept after it expired.
			return toolError(reasons.Msg(reasons.MsgConnectorCallNotDecided))
		case err != nil:
			continue
		}
		switch p.State {
		case plans.Rejected:
			return toolError(reasons.Msg(reasons.MsgConnectorCallDeclined))
		case plans.Expired:
			return toolError(reasons.Msg(reasons.MsgConnectorCallNotDecided))
		case plans.Applied, plans.Failed:
			// Apply delivers before the plan leaves Applying, so an answer
			// made in this process is already here. One made elsewhere
			// (another replica) is not: only how it ended is known.
			select {
			case res := <-c.hold.got:
				return res
			default:
			}
			if p.State == plans.Applied {
				return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: reasons.Msg(reasons.MsgConnectorCallApproved)}}}
			}
			if p.Error != "" {
				return toolError(p.Error)
			}
			return toolError(reasons.Msg(reasons.MsgConnectorCallFailed))
		}
		if time.Since(pinged) >= ping {
			pinged = time.Now()
			_ = c.caller.Notify(ctx, text)
		}
	}
}

// toolError is a tool error with text, for a call whose audit row is
// already written.
func toolError(text string) *sdk.CallToolResult {
	return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: text}}}
}
