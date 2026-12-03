package opa

import (
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/open-policy-agent/opa/v1/ast"

	"github.com/nebari-dev/javo/internal/connectors/policy"
)

// traceable is what tracing a rule needs: its package and imports, which
// its checks are read in, and its checks as parsed, copied before the
// compiler rewrites them. byBody is false when the rule's conditions are
// its custom.when, not its checks.
type traceable struct {
	pkg     *ast.Package
	imports []*ast.Import
	body    ast.Body
	byBody  bool
}

// describe is the deny and require_approval rules of the modules, for
// admins to read: their METADATA, where they are, their source and their
// checks, and what tracing each needs, by id. It changes nothing a
// decision reads.
func describe(files []ruleFile, modules map[string]*ast.Module) ([]policy.Rule, map[string]traceable) {
	var out []policy.Rule
	traces := map[string]traceable{}
	for _, f := range files {
		m := modules[f.name]
		lines := strings.Split(string(f.src), "\n")
		pkg := strings.TrimPrefix(m.Package.Path.String(), "data.")
		for _, r := range m.Rules {
			effect, ok := effectIn(r.Head.Ref())
			if !ok || len(r.Head.Ref()) != 1 {
				continue
			}
			pr, t, ok := describeRule(f.name, lines, pkg, m, r, policy.Effect(effect))
			if ok {
				traces[pr.ID] = t
			}
			out = append(out, pr)
		}
	}
	return out, traces
}

// describeRuleHook, when set (in tests), runs first in describeRule.
var describeRuleHook func(*ast.Rule)

// describeRule is one rule written up for admins, and what tracing it
// needs. The write-up only shows the rule, so it must never stop the rules
// from loading: a rule it cannot read (a panic) is logged and kept with its
// METADATA alone, no checks and no trace (ok false).
func describeRule(file string, lines []string, pkg string, m *ast.Module, r *ast.Rule, effect policy.Effect) (pr policy.Rule, t traceable, ok bool) {
	pr = policy.Rule{ID: fmt.Sprintf("%s:%d", file, r.Location.Row), Package: pkg, Effect: effect, File: file, Line: r.Location.Row}
	a := ruleAnnotation(r)
	if a != nil {
		pr.Title, pr.Description = a.Title, a.Description
	}
	base := pr
	defer func() {
		if p := recover(); p != nil {
			slog.Error("connector policy rule could not be written up for Settings; it is listed without its checks", "rule", base.ID, "panic", p)
			pr, t, ok = base, traceable{}, false
		}
	}()
	if describeRuleHook != nil {
		describeRuleHook(r)
	}
	pr.Source = ruleSource(lines, r, a)
	pr.Connectors, pr.Tools = about(m, r)
	when := customWhen(a)
	if when != nil {
		pr.Conditions = when
	} else {
		for _, e := range r.Body {
			pr.Conditions = append(pr.Conditions, condition(m, e))
		}
	}
	t = traceable{pkg: m.Package.Copy(), imports: copyImports(m.Imports), body: r.Body.Copy(), byBody: when == nil}
	return pr, t, true
}

func copyImports(in []*ast.Import) []*ast.Import {
	out := make([]*ast.Import, len(in))
	for i, im := range in {
		out[i] = im.Copy()
	}
	return out
}

// ruleAnnotation is r's METADATA of scope rule, nil if it has none.
func ruleAnnotation(r *ast.Rule) *ast.Annotations {
	for _, a := range r.Annotations {
		if a.Scope == "rule" {
			return a
		}
	}
	return nil
}

// ruleSource is r's lines of the file, from its METADATA comment (when it
// has one) to the end of its body.
func ruleSource(lines []string, r *ast.Rule, a *ast.Annotations) string {
	first := r.Location.Row
	if a != nil && a.Location != nil && a.Location.Row < first {
		first = a.Location.Row
	}
	last := r.Location.Row + strings.Count(string(r.Location.Text), "\n")
	if first < 1 || last > len(lines) || first > last {
		return string(r.Location.Text)
	}
	return strings.Join(lines[first-1:last], "\n")
}

// customWhen is the rule's METADATA custom.when, a list of the rule's
// checks in words, or nil when it has none or it is not a list of text.
func customWhen(a *ast.Annotations) []policy.Condition {
	if a == nil {
		return nil
	}
	list, ok := a.Custom["when"].([]any)
	if !ok || len(list) == 0 {
		return nil
	}
	out := make([]policy.Condition, 0, len(list))
	for _, v := range list {
		s, ok := v.(string)
		if !ok || strings.TrimSpace(s) == "" {
			return nil
		}
		out = append(out, policy.Condition{Text: strings.TrimSpace(s)})
	}
	return out
}

// subject is an input field a rule may compare: its words as a sentence's
// subject, and what it is about.
type subject struct {
	words string
	kind  policy.ConditionKind
}

var subjects = map[string]subject{
	"input.where.connector": {"The connector", policy.KindConnector},
	"input.where.tool":      {"The tool", policy.KindTool},
	"input.where.mode":      {"The tool's mode", policy.KindMode},
	"input.who.person":      {"The person", policy.KindPerson},
	"input.agent.name":      {"The agent", policy.KindAgent},
	"input.agent.app":       {"The agent's app", policy.KindAgent},
	"input.phase":           {"The phase", policy.KindPhase},
	"input.checkpoint":      {"The checkpoint", policy.KindPhase},
}

// condition is one expression of a rule's body, in words when it has one
// of the usual shapes, else only as its Rego.
func condition(m *ast.Module, e *ast.Expr) policy.Condition {
	c := policy.Condition{Rego: strings.TrimSpace(string(e.Location.Text))}
	if e.Negated && !strings.HasPrefix(c.Rego, "not ") {
		c.Rego = "not " + c.Rego
	}
	if len(e.With) > 0 {
		return c
	}
	w := words(m, e)
	if w.text != "" {
		c.Text, c.Kind, c.Negated, c.Values = w.text, w.kind, w.not, w.values
	}
	return c
}

// worded is a check in words, and what a page needs to lay it out.
type worded struct {
	text   string
	kind   policy.ConditionKind
	not    bool
	values []string
}

func words(m *ast.Module, e *ast.Expr) worded {
	not := e.Negated
	switch {
	case isCall(e, ast.Equal) || isCall(e, ast.NotEqual):
		if isCall(e, ast.NotEqual) {
			not = !not
		}
		a, b := e.Operand(0), e.Operand(1)
		if _, ok := subjectOf(a); !ok {
			a, b = b, a
		}
		subj, ok := subjectOf(a)
		v, isText := text(m, b)
		if !ok || !isText {
			return worded{}
		}
		return worded{fmt.Sprintf("%s is %s%s", subj.words, notWord(not), v), subj.kind, not, []string{v}}
	case isCall(e, ast.Member):
		x, in := e.Operand(0), e.Operand(1)
		if ref, ok := in.Value.(ast.Ref); ok && ref.String() == "input.who.groups" {
			if g, ok := text(m, x); ok {
				return worded{fmt.Sprintf("The person is %sin the %s group", notWord(not), g), policy.KindGroup, not, []string{g}}
			}
			return worded{}
		}
		subj, ok := subjectOf(x)
		vals, isSet := texts(m, in)
		if !ok || !isSet {
			return worded{}
		}
		if len(vals) == 1 {
			return worded{fmt.Sprintf("%s is %s%s", subj.words, notWord(not), vals[0]), subj.kind, not, vals}
		}
		return worded{fmt.Sprintf("%s is %sone of %s", subj.words, notWord(not), strings.Join(vals, ", ")), subj.kind, not, vals}
	}
	if t, ok := e.Terms.(*ast.Term); ok {
		if ref, ok := t.Value.(ast.Ref); ok && ref.String() == "input.approval" {
			if not {
				return worded{"The call is not approved yet", policy.KindApproval, true, nil}
			}
			return worded{"The call is approved", policy.KindApproval, false, nil}
		}
	}
	return worded{}
}

// isCall reports whether e is a call of the two-operand built-in b.
func isCall(e *ast.Expr, b *ast.Builtin) bool {
	return e.IsCall() && len(e.Operands()) == 2 && e.Operator().Equal(b.Ref())
}

func notWord(not bool) string {
	if not {
		return "not "
	}
	return ""
}

// subjectOf is the words for an input field the rule compares.
func subjectOf(t *ast.Term) (subject, bool) {
	ref, ok := t.Value.(ast.Ref)
	if !ok {
		return subject{}, false
	}
	s, ok := subjects[ref.String()]
	return s, ok
}

// text is t as one word: a string, or the name of a rule of the package
// whose value is a string.
func text(m *ast.Module, t *ast.Term) (string, bool) {
	t = constant(m, t)
	if s, ok := t.Value.(ast.String); ok {
		return string(s), true
	}
	return "", false
}

// texts is t as a list of words: a set or array of strings, or a rule of
// the package whose value is one, sorted.
func texts(m *ast.Module, t *ast.Term) ([]string, bool) {
	t = constant(m, t)
	var out []string
	add := func(el *ast.Term) bool {
		s, ok := el.Value.(ast.String)
		out = append(out, string(s))
		return !ok
	}
	switch v := t.Value.(type) {
	case ast.Set:
		if v.Until(add) {
			return nil, false
		}
	case *ast.Array:
		if v.Until(add) {
			return nil, false
		}
	default:
		return nil, false
	}
	slices.Sort(out)
	return out, len(out) > 0
}

// constant is the value of the package's constant t names (write :=
// {...}), or t itself.
func constant(m *ast.Module, t *ast.Term) *ast.Term {
	v, ok := t.Value.(ast.Var)
	if !ok {
		return t
	}
	for _, r := range m.Rules {
		if r.Head.Name.Equal(v) && len(r.Head.Ref()) == 1 && r.Head.Value != nil && r.Head.Args == nil &&
			len(r.Body) == 1 && alwaysTrue(r.Body) && ast.IsConstant(r.Head.Value.Value) {
			return r.Head.Value
		}
	}
	return t
}

// alwaysTrue reports whether body is the true a constant's rule gets.
func alwaysTrue(body ast.Body) bool {
	t, ok := body[0].Terms.(*ast.Term)
	return ok && t.Equal(ast.BooleanTerm(true))
}

// about is the connectors and the tools r is about, read off its checks
// that are not negated: nil when they do not say.
func about(m *ast.Module, r *ast.Rule) (connectors, tools []string) {
	for _, e := range r.Body {
		if e.Negated {
			continue
		}
		switch {
		case isCall(e, ast.Equal):
			a, b := e.Operand(0), e.Operand(1)
			if _, ok := subjectOf(a); !ok {
				a, b = b, a
			}
			ref, _ := a.Value.(ast.Ref)
			v, ok := text(m, b)
			if !ok || ref == nil {
				continue
			}
			switch ref.String() {
			case "input.where.connector":
				connectors = []string{v}
			case "input.where.tool":
				tools = []string{v}
			}
		case isCall(e, ast.Member):
			ref, _ := e.Operand(0).Value.(ast.Ref)
			vals, ok := texts(m, e.Operand(1))
			if ref == nil || !ok {
				continue
			}
			switch ref.String() {
			case "input.where.connector":
				connectors = vals
			case "input.where.tool":
				tools = vals
			}
		}
	}
	return connectors, tools
}
