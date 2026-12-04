package tapas.rules.email_test

import data.tapas.rules.email

send := {
	"checkpoint": "tool_call",
	"phase": "propose",
	"who": {"person": "alice@example.com", "groups": []},
	"where": {"connector": "gmail", "tool": "send_email", "mode": "write"},
	"what": {"arguments": {"to": "bob@example.com", "subject": "Hi"}},
	"findings": [],
}

test_a_send_needs_approval if {
	some d in email.require_approval with input as send
	d.title == "Email sends need approval"
}

test_an_approved_send_goes_ahead if {
	count(email.require_approval) == 0 with input as object.union(send, {"phase": "apply", "approval": {"plan": "p-1", "by": "alice@example.com"}})
}

test_reading_mail_needs_no_approval if {
	count(email.require_approval) == 0 with input as object.union(send, {"where": {"connector": "gmail", "tool": "search", "mode": "read"}})
}
