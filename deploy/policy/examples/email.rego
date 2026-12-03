package tapas.rules.email

# send is the tools that send an email from a person's mailbox.
send := {"send_email", "send_message", "send_draft"}

# METADATA
# title: Email sends need approval
# description: An email leaves the company in the person's name, so they approve each send in the browser first.
require_approval contains rego.metadata.rule() if {
	input.where.connector == "gmail"
	input.where.tool in send
	not input.approval
}
