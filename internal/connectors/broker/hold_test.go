package broker_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nebari-dev/javo/internal/actions"
	"github.com/nebari-dev/javo/internal/connectors"
	"github.com/nebari-dev/javo/internal/model"
	"github.com/nebari-dev/javo/internal/plans"
	"github.com/nebari-dev/javo/internal/reasons"
)

// held is a write by a caller that asked to wait: the call, still open, and
// what the caller was told while it was.
type held struct {
	told chan string
	done chan *sdk.CallToolResult
	// id is the plan's handle, once the caller was told of it.
	id     string
	cancel context.CancelFunc
}

// hold calls fake__post as a caller that waits, storing the plan in f's
// plans as the plans route does, and returns once the caller was told of
// the plan.
func hold(t *testing.T, f *fixture) *held {
	t.Helper()
	h := &held{told: make(chan string, 64), done: make(chan *sdk.CallToolResult, 1)}
	c := writer()
	c.Propose = func(ctx context.Context, p actions.Proposal) (connectors.Proposed, error) {
		pl, err := as(f, c).Plan(ctx, p)
		if err != nil {
			return connectors.Proposed{}, &connectors.ProposalRefused{Text: err.Error()}
		}
		stored, err := f.plans.Create(ctx, "alice", plans.SourceMCPPrefix+"pi", plans.Requester{}, pl)
		if err != nil {
			return connectors.Proposed{}, err
		}
		return connectors.Proposed{ID: stored.ID, ApproveURL: "https://tapas.example.org/approvals/" + stored.ID}, nil
	}
	c.Notify = func(_ context.Context, message string) error {
		select {
		case h.told <- message:
		default:
		}
		return nil
	}
	cctx, cancel := context.WithCancel(ctx)
	h.cancel = cancel
	t.Cleanup(cancel)
	go func() {
		res, _ := f.b.Call(cctx, c, "fake__post", json.RawMessage(`{"text": "hello"}`))
		h.done <- res
	}()
	var mark struct{ PlanID, State string }
	select {
	case first := <-h.told:
		if json.Unmarshal([]byte(first), &mark) != nil || mark.State != "awaiting_approval" || mark.PlanID == "" {
			t.Fatalf("told %q", first)
		}
	case res := <-h.done:
		t.Fatalf("the call did not wait: %+v", res)
	case <-time.After(5 * time.Second):
		t.Fatal("the caller was not told of the plan")
	}
	h.id = mark.PlanID
	return h
}

func (h *held) result(t *testing.T) *sdk.CallToolResult {
	t.Helper()
	select {
	case res := <-h.done:
		return res
	case <-time.After(5 * time.Second):
		t.Fatal("the held call did not end")
		return nil
	}
}

// A caller that asked to wait gets what the approved call answered, as the
// connector gave it, once the person approves: not the plan.
func TestAHeldWriteAnswersWithTheApprovedCallsResult(t *testing.T) {
	t.Parallel()
	f := newFixture(t, options{})
	h := hold(t, f)
	select {
	case res := <-h.done:
		t.Fatalf("answered before the decision: %+v", res)
	case <-time.After(50 * time.Millisecond):
	}
	if len(f.fake.Calls()) != 0 {
		t.Fatalf("called before approval: %+v", f.fake.Calls())
	}
	if _, err := f.plans.Approve(ctx, model.Actor{Person: "alice"}, "alice", h.id, plans.Audit{}, as(f, owner()).Apply); err != nil {
		t.Fatal(err)
	}
	res := h.result(t)
	if res.IsError || strings.Contains(text(t, res), "awaiting_approval") || len(f.fake.Calls()) != 1 {
		t.Fatalf("result %+v, calls %+v", res, f.fake.Calls())
	}
	// While it waited, the caller was told again, so its own timeout does not end the call.
	if len(h.told) == 0 {
		t.Fatal("the caller was told only once")
	}
}

// The connector's own tool error reaches the caller that waited.
func TestAHeldWriteAnswersWithTheApprovedCallsError(t *testing.T) {
	t.Parallel()
	f := newFixture(t, options{})
	h := hold(t, f)
	f.fake.ToolError(true)
	if _, err := f.plans.Approve(ctx, model.Actor{Person: "alice"}, "alice", h.id, plans.Audit{}, as(f, owner()).Apply); err == nil {
		t.Fatal("the plan did not fail")
	}
	if res := h.result(t); !res.IsError || text(t, res) != "channel not found" {
		t.Fatalf("result %+v", res)
	}
}

func TestAHeldWriteThePersonDeclinesIsAToolError(t *testing.T) {
	t.Parallel()
	f := newFixture(t, options{})
	h := hold(t, f)
	if _, err := f.plans.Reject(ctx, model.Actor{Person: "alice"}, "alice", h.id, plans.Audit{}); err != nil {
		t.Fatal(err)
	}
	if res := h.result(t); !res.IsError || text(t, res) != reasons.Msg(reasons.MsgConnectorCallDeclined) || len(f.fake.Calls()) != 0 {
		t.Fatalf("result %+v, calls %+v", res, f.fake.Calls())
	}
}

func TestAHeldWriteNobodyDecidesIsAToolError(t *testing.T) {
	t.Parallel()
	f := newFixture(t, options{planTTL: 30 * time.Millisecond})
	h := hold(t, f)
	if res := h.result(t); !res.IsError || text(t, res) != reasons.Msg(reasons.MsgConnectorCallNotDecided) {
		t.Fatalf("result %+v", res)
	}
}

// A caller that goes before the decision leaves nothing to approve.
func TestAHeldWriteWhoseCallerGoesIsWithdrawn(t *testing.T) {
	t.Parallel()
	f := newFixture(t, options{})
	h := hold(t, f)
	h.cancel()
	if res := h.result(t); !res.IsError || text(t, res) != reasons.Msg(reasons.MsgConnectorCallWithdrawn) {
		t.Fatalf("result %+v", res)
	}
	p, err := f.plans.Get(ctx, "alice", h.id)
	if err != nil || p.State != plans.Failed || p.Error != reasons.Msg(reasons.MsgConnectorCallWithdrawn) {
		t.Fatalf("plan %+v, %v", p, err)
	}
	if _, err := f.plans.Approve(ctx, model.Actor{Person: "alice"}, "alice", h.id, plans.Audit{}, as(f, owner()).Apply); err == nil || len(f.fake.Calls()) != 0 {
		t.Fatalf("approved a withdrawn plan: %v, calls %+v", err, f.fake.Calls())
	}
}
