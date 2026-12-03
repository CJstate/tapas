package tapas.rules.greenhouse_test

import data.tapas.rules.greenhouse

call(groups) := {
	"checkpoint": "tool_call",
	"phase": "read",
	"who": {"person": "alice@example.com", "groups": groups},
	"where": {"connector": "greenhouse", "tool": "list_candidates", "mode": "read"},
	"what": {"arguments": {}},
	"findings": [],
}

test_recruiting_may_read if {
	count(greenhouse.deny) == 0 with input as call(["recruiting"])
}

test_others_are_denied_with_a_reason if {
	some d in greenhouse.deny with input as call(["sales"])
	d.title == "Only recruiting uses Greenhouse"
}

test_no_groups_is_denied if {
	count(greenhouse.deny) == 1 with input as call([])
}

test_other_connectors_are_not_affected if {
	count(greenhouse.deny) == 0 with input as object.union(call([]), {"where": {"connector": "slack", "tool": "post", "mode": "write"}})
}
