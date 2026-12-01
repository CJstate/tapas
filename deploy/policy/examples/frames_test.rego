package tapas.rules.frames_test

import data.tapas.rules.frames

update := {
	"checkpoint": "tool_call",
	"phase": "propose",
	"who": {"person": "alice@example.com", "groups": []},
	"agent": {"name": "helper", "app": "helper-1", "token": "t-1", "scheduled": false},
	"where": {"connector": "frames", "tool": "update_frame", "mode": "write"},
	"what": {"arguments": {"id": "f-1", "body": "Use the Oxford comma."}},
	"findings": [],
}

approved(by) := object.union(update, {"phase": "apply", "approval": {"plan": "p-1", "by": by}})

test_a_change_needs_approval if {
	count(frames.require_approval) == 1 with input as update
}

test_a_create_needs_approval if {
	count(frames.require_approval) == 1 with input as object.union(update, {"where": {"connector": "frames", "tool": "create_frame", "mode": "write"}})
}

test_an_approved_change_goes_ahead if {
	count(frames.require_approval) == 0 with input as approved("alice@example.com")
}

test_reads_pass if {
	read := object.union(update, {"where": {"connector": "frames", "tool": "get_frame", "mode": "read"}})
	count(frames.require_approval) == 0 with input as read
}
