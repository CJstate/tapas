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
