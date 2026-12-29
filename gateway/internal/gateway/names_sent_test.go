package gateway

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// namesSent is every name this gateway tells KIFF's api a fact of a call by. An api that doesn't know a name sets it aside, and a deploy
// or a way back has one of each for a while. So a fact never moves from one name to another: the new name is sent beside the old one, and
// the old one leaves this list and the code together, in a later release, once no api that reads it can be gone back to.
var namesSent = []string{
	"kiff_amount_arg", "kiff_amount_currency", "kiff_amount_unit", "kiff_amount_unverified", "kiff_case_read", "kiff_class", "kiff_class_args",
	"kiff_class_by", "kiff_class_floor", "kiff_class_reviewed", "kiff_class_was", "kiff_plain_since", "kiff_class_words", "kiff_each_call_why", "kiff_figure_arg", "kiff_figure_currency",
	"kiff_figure_places", "kiff_form_from", "kiff_form_to", "kiff_invoice_refused", "kiff_lost_before", "kiff_own_list", "kiff_owner_ask",
	"kiff_owner_ask_tool", "kiff_owner_ask_values", "kiff_reaches_by", "kiff_reaches_only", "kiff_reaches_unbound", "kiff_recipient_checked",
	"kiff_recipient_wrote_at", "kiff_said_of", "kiff_to_buy", "kiff_to_buy_says", "kiff_to_buy_at",
}

// notToTheAPI are the kiff_ names that the gateway sets elsewhere: what an agent writes beside a tool's own arguments, or an id it's
// answered with. None is a fact KIFF decides a call by.
var notToTheAPI = map[string]bool{"kiff_operation_id": true, "kiff_about": true, "kiff_reason": true, "kiff_request_id": true}

// Invariant: a fact the gateway tells KIFF goes on being told by the name an older api reads
// Category: authority
// Attack: a fact that holds a call is moved to a new name; the api a deploy hasn't reached yet, or one that's gone back to, sets the new name
// aside and never hears the old one, so it lets the call go
// Refused: a name that's no longer put on a call, and one that's sent and isn't on the list, turn this red
func TestEachNameOnceSentIsStillSent(t *testing.T) {
	sent := namesPutOnACall(t, ".", "../../../contract")
	listed := map[string]bool{}
	for _, name := range namesSent {
		listed[name] = true
		if !sent[name] {
			t.Errorf("%s isn't put on a call any more: an older api would decide without it", name)
		}
	}
	for name := range sent {
		if !listed[name] && !notToTheAPI[name] {
			t.Errorf("%s is put on a call and isn't on the list: add it, so that it can't stop unseen", name)
		}
	}
}

// namesPutOnACall are the kiff_ names that the gateway's own code sets as a key: m[name] = v, or a map written with it. A name is read
// through the constants that stand for it, here and in the contract.
func namesPutOnACall(t *testing.T, gateway, contract string) map[string]bool {
	t.Helper()
	parse := func(dir string) (files []*ast.File) {
		paths, _ := filepath.Glob(filepath.Join(dir, "*.go"))
		for _, p := range paths {
			if strings.HasSuffix(p, "_test.go") {
				continue
			}
			src, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			f, err := parser.ParseFile(token.NewFileSet(), p, src, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			files = append(files, f)
		}
		return files
	}
	means := map[string]string{} // a constant, as the gateway's code writes it, and its name
	value := func(e ast.Expr) string {
		switch e := e.(type) {
		case *ast.BasicLit:
			return strings.Trim(e.Value, `"`)
		case *ast.Ident:
			return means[e.Name]
		case *ast.SelectorExpr:
			if x, ok := e.X.(*ast.Ident); ok {
				return means[x.Name+"."+e.Sel.Name]
			}
		}
		return ""
	}
	constants := func(files []*ast.File, as string) {
		for _, f := range files {
			for _, d := range f.Decls {
				g, ok := d.(*ast.GenDecl)
				if !ok || g.Tok != token.CONST {
					continue
				}
				for _, s := range g.Specs {
					v := s.(*ast.ValueSpec)
					for i, id := range v.Names {
						if i < len(v.Values) {
							if name := value(v.Values[i]); strings.HasPrefix(name, "kiff_") {
								means[as+id.Name] = name
							}
						}
					}
				}
			}
		}
	}
	code := parse(gateway)
	constants(parse(contract), "contract.")
	constants(code, "")
	sent := map[string]bool{}
	put := func(key ast.Expr) {
		if name := value(key); strings.HasPrefix(name, "kiff_") {
			sent[name] = true
		}
	}
	for _, f := range code {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.AssignStmt:
				for _, l := range n.Lhs {
					if at, ok := l.(*ast.IndexExpr); ok {
						put(at.Index)
					}
				}
			case *ast.CompositeLit:
				if m, ok := n.Type.(*ast.MapType); ok {
					if v, ok := m.Value.(*ast.Ident); ok && v.Name == "any" {
						for _, e := range n.Elts {
							if kv, ok := e.(*ast.KeyValueExpr); ok {
								put(kv.Key)
							}
						}
					}
				}
			}
			return true
		})
	}
	return sent
}
