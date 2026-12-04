package opa

import "github.com/open-policy-agent/opa/v1/ast"

// SetDescribeRuleHook sets a function that runs first as each rule is
// written up, and restores the last one when the test ends.
func SetDescribeRuleHook(cleanup func(func()), hook func(title string)) {
	old := describeRuleHook
	describeRuleHook = func(r *ast.Rule) {
		if a := ruleAnnotation(r); a != nil {
			hook(a.Title)
		}
	}
	cleanup(func() { describeRuleHook = old })
}
