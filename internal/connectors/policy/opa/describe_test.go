package opa_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/nebari-dev/javo/internal/connectors/policy"
	"github.com/nebari-dev/javo/internal/connectors/policy/opa"
)

func rulesOf(t *testing.T, files map[string]string) policy.RuleSet {
	t.Helper()
	return loaded(t, files).Rules()
}

func conditions(r policy.Rule) [][2]string {
	out := make([][2]string, len(r.Conditions))
	for i, c := range r.Conditions {
		out[i] = [2]string{c.Text, c.Rego}
	}
	return out
}

func TestRulesAreDescribedWithTheirChecksInWords(t *testing.T) {
	rs := rulesOf(t, map[string]string{"greenhouse.rego": recruitingOnly, "email.rego": emailApproval})
	if rs.Revision == "" || rs.Failed != nil || len(rs.Files) != 2 || len(rs.Rules) != 2 {
		t.Fatalf("rule set = %+v", rs)
	}
	email, gh := rs.Rules[0], rs.Rules[1]
	if email.ID != "email.rego:6" || email.Package != "tapas.rules.email" || email.Effect != policy.RequireApproval ||
		email.Title != "Email sends need approval" || !reflect.DeepEqual(email.Connectors, []string{"gmail"}) || !reflect.DeepEqual(email.Tools, []string{"send_email"}) {
		t.Errorf("email = %+v", email)
	}
	if want := [][2]string{
		{"The connector is gmail", `input.where.connector == "gmail"`},
		{"The tool is send_email", `input.where.tool == "send_email"`},
		{"The call is not approved yet", "not input.approval"},
	}; !reflect.DeepEqual(conditions(email), want) {
		t.Errorf("email conditions = %q", conditions(email))
	}
	if !strings.HasPrefix(email.Source, "# METADATA\n# title: Email sends need approval") || !strings.HasSuffix(email.Source, "not input.approval\n}") {
		t.Errorf("email source = %q", email.Source)
	}
	if gh.Effect != policy.Deny || !reflect.DeepEqual(gh.Connectors, []string{"greenhouse"}) || gh.Tools != nil ||
		conditions(gh)[1] != [2]string{"The person is not in the recruiting group", `not "recruiting" in input.who.groups`} {
		t.Errorf("greenhouse = %+v", gh)
	}
}

func TestChecksWithoutWordsKeepTheirRego(t *testing.T) {
	rs := rulesOf(t, map[string]string{"r.rego": `package tapas.rules.slack

write := {"post_message", "add_reaction"}

# METADATA
# title: Slack posts outside hours
# description: Posts after hours wait for a person.
require_approval contains rego.metadata.rule() if {
	input.where.connector in {"slack", "teams"}
	input.where.tool in write
	"read" != input.where.mode
	"admins" in input.who.groups
	count(input.what.arguments) > 2
}
`})
	r := rs.Rules[0]
	if !reflect.DeepEqual(r.Connectors, []string{"slack", "teams"}) || !reflect.DeepEqual(r.Tools, []string{"add_reaction", "post_message"}) {
		t.Errorf("about = %q %q", r.Connectors, r.Tools)
	}
	if want := [][2]string{
		{"The connector is one of slack, teams", `input.where.connector in {"slack", "teams"}`},
		{"The tool is one of add_reaction, post_message", "input.where.tool in write"},
		{"The tool's mode is not read", `"read" != input.where.mode`},
		{"The person is in the admins group", `"admins" in input.who.groups`},
		{"", "count(input.what.arguments) > 2"},
	}; !reflect.DeepEqual(conditions(r), want) {
		t.Errorf("conditions = %q", conditions(r))
	}
}

func TestCustomWhenTakesThePlaceOfTheDerivedChecks(t *testing.T) {
	rs := rulesOf(t, map[string]string{"r.rego": `package tapas.rules.drive

# METADATA
# title: Large Drive uploads need approval
# description: Big files leave the company, so a person approves them.
# custom:
#   when:
#     - The connector is Google Drive
#     - The file is over 10 MB
require_approval contains rego.metadata.rule() if {
	"drive" == input.where.connector
	input.what.arguments.size > 10000000
}
`})
	r := rs.Rules[0]
	if want := [][2]string{{"The connector is Google Drive", ""}, {"The file is over 10 MB", ""}}; !reflect.DeepEqual(conditions(r), want) {
		t.Errorf("conditions = %q", conditions(r))
	}
	if !reflect.DeepEqual(r.Connectors, []string{"drive"}) {
		t.Errorf("connectors = %q", r.Connectors)
	}
}

func TestADecisionNamesTheRulesThatMadeIt(t *testing.T) {
	e := loaded(t, map[string]string{"greenhouse.rego": recruitingOnly, "email.rego": emailApproval})
	if d := check(t, e, input("ana", nil, "greenhouse", "x")); !reflect.DeepEqual(d.RuleIDs, []string{"greenhouse.rego:6"}) {
		t.Errorf("deny ids = %q", d.RuleIDs)
	}
	if d := check(t, e, input("ana", nil, "gmail", "send_email")); !reflect.DeepEqual(d.RuleIDs, []string{"email.rego:6"}) {
		t.Errorf("approval ids = %q", d.RuleIDs)
	}
	if d := check(t, e, input("ana", nil, "slack", "x")); d.RuleIDs != nil {
		t.Errorf("allow ids = %q", d.RuleIDs)
	}
}

func TestRulesSayWhatDidNotLoad(t *testing.T) {
	if rs := opa.New(opa.Config{Dir: t.TempDir()}).Rules(); rs.Revision != "" || rs.Rules != nil || rs.Failed != nil {
		t.Errorf("nothing loaded = %+v", rs)
	}
	dir := write(t, map[string]string{"greenhouse.rego": recruitingOnly})
	e := opa.New(opa.Config{Dir: dir})
	if err := e.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	good := e.Revision()
	put(t, dir, map[string]string{"broken.rego": "package tapas.rules.broken\n\ndeny contains"})
	if err := e.Reload(ctx); err == nil {
		t.Fatal("broken rules loaded")
	}
	rs := e.Rules()
	if rs.Revision != good || len(rs.Rules) != 1 || rs.Failed == nil || rs.Failed.Revision == good || !strings.Contains(rs.Failed.Error, "broken.rego") {
		t.Errorf("after a failed reload = %+v", rs)
	}
}

func TestChecksSayWhatTheyAreAbout(t *testing.T) {
	rs := rulesOf(t, map[string]string{"r.rego": `package tapas.rules.frames

write := {"create_frame", "update_frame"}

# METADATA
# title: Frames changes need approval
# description: A person approves each change.
require_approval contains rego.metadata.rule() if {
	input.where.connector == "frames"
	input.where.tool in write
	not "editors" in input.who.groups
	not input.approval
	count(input.what.arguments) > 0
}
`})
	type layout struct {
		Kind    policy.ConditionKind
		Negated bool
		Values  []string
	}
	var got []layout
	for _, c := range rs.Rules[0].Conditions {
		got = append(got, layout{c.Kind, c.Negated, c.Values})
	}
	want := []layout{
		{policy.KindConnector, false, []string{"frames"}},
		{policy.KindTool, false, []string{"create_frame", "update_frame"}},
		{policy.KindGroup, true, []string{"editors"}},
		{policy.KindApproval, true, nil},
		{"", false, nil},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("layout = %+v", got)
	}
}

// Writing a rule up only shows it: a rule the write-up cannot read is
// listed without its checks, and the rules still load and decide.
func TestARuleThatCannotBeWrittenUpStillLoadsAndDecides(t *testing.T) {
	opa.SetDescribeRuleHook(t.Cleanup, func(title string) {
		if title == "Only recruiting uses Greenhouse" {
			panic("cannot read this rule")
		}
	})
	e := loaded(t, map[string]string{"greenhouse.rego": recruitingOnly, "email.rego": emailApproval})
	rs := e.Rules()
	if len(rs.Rules) != 2 {
		t.Fatalf("rules = %+v", rs.Rules)
	}
	email, gh := rs.Rules[0], rs.Rules[1]
	if gh.ID != "greenhouse.rego:6" || gh.Title != "Only recruiting uses Greenhouse" || gh.Effect != policy.Deny || gh.Conditions != nil || gh.Source != "" {
		t.Errorf("the rule that could not be written up = %+v", gh)
	}
	if len(email.Conditions) != 3 {
		t.Errorf("the other rule = %+v", email)
	}
	if d := check(t, e, input("ana", nil, "greenhouse", "x")); d.Effect != policy.Deny || !reflect.DeepEqual(d.RuleIDs, []string{"greenhouse.rego:6"}) {
		t.Errorf("decision = %+v", d)
	}
	if _, err := e.Trace(ctx, input("ana", nil, "greenhouse", "x"), "greenhouse.rego:6"); !errors.Is(err, policy.ErrNoRule) {
		t.Errorf("trace of it: %v", err)
	}
}
