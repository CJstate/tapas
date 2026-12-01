package tapas.rules.frames

# write is the Frames tools that change context the whole organisation
# reads.
write := {"create_frame", "update_frame"}

# METADATA
# title: Frames changes need approval
# description: A Frame is shared context the whole organisation reads, so a person approves each change to one in the browser.
require_approval contains rego.metadata.rule() if {
	input.where.connector == "frames"
	input.where.tool in write
	not input.approval
}

# METADATA
# title: Frames changes are approved by their owner
# description: A change to a Frame is made only with the approval of the person it is made for.
deny contains rego.metadata.rule() if {
	input.where.connector == "frames"
	input.where.tool in write
	input.approval.by != input.who.person
}
