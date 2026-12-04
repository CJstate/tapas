package agenttoken

import (
	"go/ast"
	"go/parser"
	gotoken "go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// agenttokenPath is this package's import path.
const agenttokenPath = "github.com/nebari-dev/javo/internal/gateway/agenttoken"

// Only authn.AgentRequest builds a Request (Q45): no Go file outside
// internal/gateway/authn, except this package's own tests, has a Request
// composite literal, so no other code can name the person or the agent the
// broker mints for. The files are parsed, so comments and strings do not
// count, and an import under another name or a literal whose type is
// elided in a slice or map of Requests does.
func TestOnlyAuthnBuildsARequest(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..", "..")
	authnDir := filepath.Join(root, "internal", "gateway", "authn")
	ownDir := filepath.Join(root, "internal", "gateway", "agenttoken")
	// The broker's end-to-end test with the real OIDC provider (Slice 13)
	// builds a Request itself: it calls Broker.Token without an HTTP
	// request, so there is no context for authn.AgentRequest to read.
	// Exempt by its exact path only.
	endToEnd := filepath.Join(root, "internal", "features", "authoidc", "offline_test.go")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case "node_modules", ".git", "bin", ".dev":
				return filepath.SkipDir
			}
			if path == authnDir {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		own := filepath.Dir(path) == ownDir
		if own && strings.HasSuffix(path, "_test.go") || path == endToEnd {
			return nil
		}
		fset := gotoken.NewFileSet()
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		for _, pos := range requestLiterals(f, own) {
			t.Errorf("%s builds an agenttoken.Request; only authn.AgentRequest may", fset.Position(pos))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// requestLiterals are the places in f that build a Request with a composite
// literal. own is f being a file of this package, where the type is named
// without a qualifier.
func requestLiterals(f *ast.File, own bool) []gotoken.Pos {
	names := map[string]bool{}
	for _, imp := range f.Imports {
		p, err := strconv.Unquote(imp.Path.Value)
		if err != nil || p != agenttokenPath {
			continue
		}
		switch {
		case imp.Name == nil:
			names["agenttoken"] = true
		case imp.Name.Name == ".":
			own = true
		case imp.Name.Name != "_":
			names[imp.Name.Name] = true
		}
	}
	isRequest := func(e ast.Expr) bool {
		switch x := e.(type) {
		case *ast.SelectorExpr:
			id, ok := x.X.(*ast.Ident)
			return ok && names[id.Name] && x.Sel.Name == "Request"
		case *ast.Ident:
			return own && x.Name == "Request"
		}
		return false
	}
	// elemOf is the element type of a slice, array or map type, whose
	// element literals may leave their type out.
	elemOf := func(e ast.Expr) ast.Expr {
		for {
			switch x := e.(type) {
			case *ast.ArrayType:
				e = x.Elt
			case *ast.MapType:
				e = x.Value
			case *ast.StarExpr:
				e = x.X
			default:
				return e
			}
		}
	}
	var out []gotoken.Pos
	ast.Inspect(f, func(n ast.Node) bool {
		lit, ok := n.(*ast.CompositeLit)
		if !ok || lit.Type == nil {
			return true
		}
		if isRequest(lit.Type) {
			out = append(out, lit.Pos())
			return true
		}
		if elem := elemOf(lit.Type); elem != lit.Type && isRequest(elem) {
			for _, el := range lit.Elts {
				if kv, ok := el.(*ast.KeyValueExpr); ok {
					el = kv.Value
				}
				if u, ok := el.(*ast.UnaryExpr); ok && u.Op == gotoken.AND {
					el = u.X
				}
				if inner, ok := el.(*ast.CompositeLit); ok && inner.Type == nil {
					out = append(out, inner.Pos())
				}
			}
		}
		return true
	})
	return out
}

// requestLiterals finds a Request literal however it is written, and nothing
// in comments or strings.
func TestRequestLiteralsFindsEveryForm(t *testing.T) {
	t.Parallel()
	const head = "package p\n\nimport %s\"" + agenttokenPath + "\"\n\n"
	for _, tc := range []struct {
		name, alias, body string
		own               bool
		want              int
	}{
		{name: "a literal", body: `var r = agenttoken.Request{Person: "p"}`, want: 1},
		{name: "a pointer to one", body: `var r = &agenttoken.Request{}`, want: 1},
		{name: "inside a function", body: `func f() { _ = agenttoken.Request{Person: "p"} }`, want: 1},
		{name: "under another name", alias: "at ", body: `var r = at.Request{}`, want: 1},
		{name: "dot import", alias: ". ", body: `var r = Request{}`, want: 1},
		{name: "elided in a slice", body: `var r = []agenttoken.Request{{Person: "p"}, {}}`, want: 2},
		{name: "elided in a slice of pointers", body: `var r = []*agenttoken.Request{{Person: "p"}}`, want: 1},
		{name: "elided in a map", body: `var r = map[string]agenttoken.Request{"a": {Person: "p"}}`, want: 1},
		{name: "a comment", body: "// agenttoken.Request{Person: \"p\"}\nvar _ agenttoken.Agent", want: 0},
		{name: "a string", body: "var s = `agenttoken.Request{Person: \"p\"}`\nvar _ agenttoken.Agent", want: 0},
		{name: "the type alone", body: `var r agenttoken.Request`, want: 0},
		{name: "a zero value through a function", body: `func f() (agenttoken.Request, error) { return agenttoken.Request{}, nil }`, want: 1},
		{name: "another type of the package", body: `var a = agenttoken.Agent{Kind: "app"}`, want: 0},
		{name: "another package's Request", body: "var _ agenttoken.Agent\ntype other struct{}\nvar r = other{}", want: 0},
		{name: "this package's own file", body: "var _ agenttoken.Agent\nvar r = Request{}", own: true, want: 1},
		{name: "an unqualified Request elsewhere", body: "var _ agenttoken.Agent\ntype Request struct{}\nvar r = Request{}", want: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := strings.Replace(head, "%s", tc.alias, 1) + tc.body + "\n"
			f, err := parser.ParseFile(gotoken.NewFileSet(), "p.go", src, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			if got := len(requestLiterals(f, tc.own)); got != tc.want {
				t.Fatalf("%d literals, want %d in\n%s", got, tc.want, src)
			}
		})
	}
}
