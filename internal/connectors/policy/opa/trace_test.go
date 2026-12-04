package opa_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/nebari-dev/javo/internal/connectors/policy"
	"github.com/nebari-dev/javo/internal/connectors/policy/opa"
)

const framesRule = `package tapas.rules.frames

write := {"create_frame", "update_frame"}

# METADATA
# title: Frames changes need approval
# description: A person approves each change.
require_approval contains rego.metadata.rule() if {
	input.where.connector == "frames"
	input.where.tool in write
	not input.approval
}
`

func trace(t *testing.T, e *opa.Engine, in policy.Input, id string) policy.Trace {
	t.Helper()
	tr, err := e.Trace(ctx, in, id)
	if err != nil {
		t.Fatalf("trace: %v", err)
	}
	return tr
}

func TestATraceSaysWhichCheckStoppedTheRule(t *testing.T) {
	e := loaded(t, map[string]string{"frames.rego": framesRule})
	const id = "frames.rego:8"
	H, F, S := policy.CheckHeld, policy.CheckFailed, policy.CheckSkipped
	approved := input("ana", nil, "frames", "create_frame")
	approved.Approval = &policy.Approval{Plan: "p", By: "ana"}
	for _, tc := range []struct {
		name string
		in   policy.Input
		want policy.Trace
	}{
		{"every check holds", input("ana", nil, "frames", "create_frame"), policy.Trace{Held: true, Checks: []policy.CheckState{H, H, H}}},
		{"another connector", input("ana", nil, "gmail", "create_frame"), policy.Trace{Checks: []policy.CheckState{F, S, S}}},
		{"a tool outside the set", input("ana", nil, "frames", "get_frame"), policy.Trace{Checks: []policy.CheckState{H, F, S}}},
		{"already approved", approved, policy.Trace{Checks: []policy.CheckState{H, H, F}}},
	} {
		if got := trace(t, e, tc.in, id); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %+v", tc.name, got)
		}
	}
	if _, err := e.Trace(ctx, input("ana", nil, "frames", "x"), "gone.rego:1"); !errors.Is(err, policy.ErrNoRule) {
		t.Errorf("unknown rule: %v", err)
	}
}

func TestATraceFollowsANameBoundByAnEarlierCheck(t *testing.T) {
	e := loaded(t, map[string]string{"r.rego": `package tapas.rules.big

# METADATA
# title: Big posts
# description: Long posts need approval.
require_approval contains rego.metadata.rule() if {
	n := count(input.what.arguments)
	n > 1
}
`})
	in := input("ana", nil, "slack", "post")
	in.What.Arguments = []byte(`{"a":1,"b":2}`)
	got := trace(t, e, in, "r.rego:6")
	if !got.Held || len(got.Checks) != 2 || got.Checks[1] != policy.CheckHeld {
		t.Errorf("trace = %+v", got)
	}
}

func TestATraceOfCustomWhenSaysOnlyWhetherItHeld(t *testing.T) {
	e := loaded(t, map[string]string{"r.rego": `package tapas.rules.drive

# METADATA
# title: Drive
# description: Drive needs approval.
# custom:
#   when:
#     - The connector is Google Drive
require_approval contains rego.metadata.rule() if input.where.connector == "drive"
`})
	if got := trace(t, e, input("ana", nil, "drive", "x"), "r.rego:9"); !got.Held || got.Checks != nil {
		t.Errorf("trace = %+v", got)
	}
}
