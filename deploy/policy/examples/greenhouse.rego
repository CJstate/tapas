package tapas.rules.greenhouse

# METADATA
# title: Only recruiting uses Greenhouse
# description: Greenhouse holds candidates' personal data, so only people in the recruiting group may use it through an agent.
deny contains rego.metadata.rule() if {
	input.where.connector == "greenhouse"
	not "recruiting" in input.who.groups
}
