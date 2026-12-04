package opa

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/open-policy-agent/opa/v1/ast"
	"github.com/open-policy-agent/opa/v1/rego"

	"github.com/nebari-dev/javo/internal/connectors/policy"
)

var _ policy.Tracer = (*Engine)(nil)

// Trace says how each check of the rule ruleID goes for in, with the
// rules loaded now: it asks whether the first check holds, then the first
// two, and so on, so a check that binds a name is asked with the checks
// before it. The first that does not hold failed, and those after it were
// skipped. A check that cannot be asked on its own (strict mode refuses a
// name bound and not yet used) is unknown, and so are those after it. It
// decides nothing: the rule's effect is Check's.
func (e *Engine) Trace(ctx context.Context, in policy.Input, ruleID string) (policy.Trace, error) {
	rs := e.cur.Load()
	if rs == nil {
		return policy.Trace{}, errors.New("no connector policy rules are loaded")
	}
	t, ok := rs.traces[ruleID]
	if !ok {
		return policy.Trace{}, policy.ErrNoRule
	}
	doc, err := inputValue(in)
	if err != nil {
		return policy.Trace{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, e.timeout)
	defer cancel()
	holds := func(n int) (bool, error) {
		q, err := rego.New(
			rego.ParsedQuery(t.body[:n].Copy()), rego.ParsedPackage(t.pkg), rego.ParsedImports(t.imports), rego.Compiler(rs.compiler),
			rego.Capabilities(capabilities()), rego.StrictBuiltinErrors(true), rego.SetRegoVersion(ast.RegoV1),
		).PrepareForEval(ctx)
		if err != nil {
			return false, err
		}
		out, err := q.Eval(ctx, rego.EvalParsedInput(doc))
		if err != nil {
			return false, fmt.Errorf("trace %s (revision %s): %s", ruleID, rs.revision, evalFailure(err))
		}
		// A comparison that is false answers with its value false, not
		// with no answer.
		for _, r := range out {
			if !slices.ContainsFunc(r.Expressions, func(x *rego.ExpressionValue) bool { return x.Value == false }) {
				return true, nil
			}
		}
		return false, nil
	}
	states := make([]policy.CheckState, len(t.body))
	held := true
	for i := range t.body {
		if !held {
			states[i] = policy.CheckSkipped
			continue
		}
		ok, err := holds(i + 1)
		switch {
		case err != nil:
			for j := i; j < len(states); j++ {
				states[j] = policy.CheckUnknown
			}
			// Whether the rule fired is still known: the whole body.
			all, err := holds(len(t.body))
			return policy.Trace{Held: all && err == nil, Checks: byBody(t, states)}, nil
		case ok:
			states[i] = policy.CheckHeld
		default:
			states[i], held = policy.CheckFailed, false
		}
	}
	return policy.Trace{Held: held, Checks: byBody(t, states)}, nil
}

// byBody is states when the rule's conditions are its checks, else nil.
func byBody(t traceable, states []policy.CheckState) []policy.CheckState {
	if !t.byBody {
		return nil
	}
	return states
}
