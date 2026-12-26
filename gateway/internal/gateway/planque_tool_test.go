package gateway

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kiff/cloud/contract"
)

// PlanqueTool is one of planque's tools as the gateway holds it once planque has registered it, on a grant of its own: from the
// case both sides test (contract.Registered), and never typed in by a test. Approved says that its connection has its yes, which
// puts its reviewed profile in force.
func PlanqueTool(t *testing.T, id string, approved bool) Tool {
	t.Helper()
	SetPlanqueURLs([]string{testPlanque})
	t.Cleanup(func() { SetPlanqueURLs(nil) })
	r, err := contract.Registered(id, testPlanque+"/mcp/acc_1/grt_1")
	if err != nil {
		t.Fatal(err)
	}
	var revision *int64
	if approved {
		revision = new(int64)
		*revision = 1
	}
	return Tool{Name: r.Name, Description: r.Description, UpstreamURL: r.URL, UpstreamTool: r.Tool, VendorTool: r.VendorTool, App: r.App, Mode: r.Mode, Audience: r.Audience,
		ReadOnly: r.ReadOnly, IdempotencyArg: r.IdempotencyArg, AmountArg: r.AmountArg, ResourceArg: r.ResourceArg, FixedArgs: r.FixedArgs, ReviewedEffect: approved, ProfileRevision: revision}
}

// byHand are the test files that make a tool of planque's browser by hand, each with why. Twice a test held an app's name that
// planque never sends, and was green for a tool that nobody has.
var byHand = map[string]string{
	"browser_rows_test.go":             "under its app, beside the tool as it's registered",
	"class_steps_test.go":              "what the table says of a step, which waits for the app: planque sends none",
	"provenance_test.go":               "the same, for a step in the person's own words",
	"worst_class_internal_test.go":     "a row with a condition, whatever the tool",
	"get_form_e2e_test.go":             "what the table says of a form that only reads, which waits for the app",
	"box_search_words_e2e_test.go":     "the same, for a search in the person's own words",
	"records_ask_e2e_test.go":          "a value from the records beside a step that the app would let go",
	"sealed_fill_e2e_test.go":          "a sealed value, whatever the class",
	"clicks_of_a_purchase_e2e_test.go": "a server that isn't planque's says the app, and gets nothing by it",
}

// Invariant: a test of what KIFF does with planque's browser takes the tool as planque registers it
// Category: truth of our tests
// Attack: a tool typed in with a field that planque never sends: the test is green, and the change it covers does nothing for
// anybody
func TestABrowsersToolIsNotMadeByHand(t *testing.T) {
	found := map[string]bool{}
	for _, dir := range []string{".", "../../../api/internal/e2e"} {
		files, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if !strings.HasSuffix(f.Name(), "_test.go") {
				continue
			}
			set := token.NewFileSet()
			file, err := parser.ParseFile(set, filepath.Join(dir, f.Name()), nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(file, func(n ast.Node) bool {
				kv, ok := n.(*ast.KeyValueExpr)
				if !ok || !isBrowserApp(kv) {
					return true
				}
				found[f.Name()] = true
				if byHand[f.Name()] == "" {
					t.Errorf("%s: a tool of planque's browser under an app: take it from PlanqueTool or contract.Registered, or say in byHand why not", set.Position(kv.Pos()))
				}
				return true
			})
		}
	}
	for name := range byHand {
		if !found[name] {
			t.Errorf("%s makes none by hand any more: take it out of byHand", name)
		}
	}
}

// isBrowserApp says whether kv is App: "browser" or "app": "browser".
func isBrowserApp(kv *ast.KeyValueExpr) bool {
	value, ok := kv.Value.(*ast.BasicLit)
	if !ok || value.Value != `"browser"` {
		return false
	}
	switch k := kv.Key.(type) {
	case *ast.Ident:
		return k.Name == "App"
	case *ast.BasicLit:
		return k.Value == `"app"`
	}
	return false
}
