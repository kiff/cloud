package gateway

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"strings"
	"testing"
)

// raiseApp only raises: a tool registered straight to a vendor's own server
// (appHosts) keeps the rules class wherever its app's table would class it
// lower, and every opening still reads the tool's own app.
func TestAVendorHostNeverLowersAClass(t *testing.T) {
	pin := json.RawMessage(`{"stripe_api_operation_id":"GetCustomers"}`)
	relay := Tool{Name: "list_customers", UpstreamTool: "list_customers", VendorTool: "stripe_api_read", App: "stripe", ReadOnly: true, Universal: true, FixedArgs: pin}
	if c, _ := relay.ClassBy(); c != ClassRead {
		t.Fatalf("through the relay the pinned customers read is %s, want read for this test to mean anything", c)
	}
	for _, readOnly := range []bool{true, false} {
		for _, universal := range []bool{true, false} {
			direct := Tool{Name: "list_customers", UpstreamTool: "stripe_api_read", ReadOnly: readOnly, Universal: universal, UpstreamURL: "https://mcp.stripe.com/", FixedArgs: pin}
			elsewhere := direct
			elsewhere.UpstreamURL = "https://tools.example/"
			dc, dby := direct.ClassBy()
			ec, eby := elsewhere.ClassBy()
			if dc != ec || dby != eby || direct.ClassFloor(dc, dby) != elsewhere.ClassFloor(ec, eby) {
				t.Errorf("readOnly %v, universal %v: on Stripe's own server %s by %q, on any other server %s by %q", readOnly, universal, dc, dby, ec, eby)
			}
		}
	}
}

func TestRaiseAppReadsOnlyTheVendorsOwnHost(t *testing.T) {
	for url, want := range map[string]string{
		"https://mcp.stripe.com/":                  "stripe",
		"https://MCP.Stripe.com/v1":                "stripe",
		"https://mcp.stripe.com:443/":              "stripe",
		"https://mcp.stripe.com:0443/":             "stripe",
		"https://mcp.stripe.com:00443/":            "stripe",
		"https://mcp.stripe.com./":                 "stripe",
		"https://MCP.STRIPE.COM.:443/x":            "stripe",
		"http://mcp.stripe.com/":                   "",
		"https://mcp.stripe.com:8443/":             "",
		"https://mcp.stripe.com:4430/":             "",
		"https://mcp.stripe.com../":                "",
		"https://" + "u" + "@" + "mcp.stripe.com/": "",
		"https://mcp.stripe.com.example/":          "",
		"https://evil.example/mcp.stripe.com":      "",
		"":                                         "",
	} {
		if got := (Tool{UpstreamURL: url}).raiseApp(); got != want {
			t.Errorf("%q: raiseApp %q, want %q", url, got, want)
		}
	}
	if got := (Tool{App: "shopify", UpstreamURL: "https://mcp.stripe.com/"}).raiseApp(); got != "shopify" {
		t.Errorf("a tool's own app comes first: %q", got)
	}
}

// raiseApp may be read only by the checks that can only add an ask. A class,
// an opening or a lowering that read it would let a vendor's host lower what
// the rules class, so any other caller fails here.
func TestOnlyTheHandsOutChecksReadRaiseApp(t *testing.T) {
	allowed := map[string]bool{"handsOut": true, "handsOutOnCall": true, "MayHandOut": true}
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi fs.FileInfo) bool { return !strings.HasSuffix(fi.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	callers := 0
	for _, p := range pkgs {
		for name, f := range p.Files {
			for _, d := range f.Decls {
				fn, ok := d.(*ast.FuncDecl)
				if !ok || fn.Body == nil {
					continue
				}
				ast.Inspect(fn.Body, func(n ast.Node) bool {
					if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "raiseApp" {
						callers++
						if !allowed[fn.Name.Name] {
							t.Errorf("%s: %s reads raiseApp; only the hands-out checks may", name, fn.Name.Name)
						}
					}
					return true
				})
			}
		}
	}
	if callers == 0 {
		t.Fatal("no caller of raiseApp found: the check reads nothing")
	}
}

// The app's hands_out_when rules raise a call on the owner's own connection
// to the vendor's server too (handsOutOnCall), and so the tool may hand out
// (MayHandOut, HandsOutCalls "some"); on any other server they don't apply.
func TestTheAppsHandsOutRulesApplyOnTheVendorsOwnHost(t *testing.T) {
	stripe := Tool{Name: "stripe_call", UpstreamTool: "stripe_api_execute", UpstreamURL: "https://mcp.stripe.com/"}
	elsewhere := stripe
	elsewhere.UpstreamURL = "https://tools.example/"
	secret := map[string]any{"expand": []any{"payload"}}
	if !stripe.handsOutOnCall(secret) {
		t.Error("on Stripe's own server, a call whose expand names payload doesn't hand out")
	}
	if !stripe.MayHandOut() || stripe.HandsOutCalls() == HandsOutNone {
		t.Errorf("on Stripe's own server the tool can't hand out: MayHandOut %v, HandsOutCalls %q", stripe.MayHandOut(), stripe.HandsOutCalls())
	}
	if stripe.handsOutOnCall(map[string]any{"expand": []any{"data"}}) {
		t.Error("a call that names nothing the rule names hands out")
	}
	if elsewhere.handsOutOnCall(secret) || elsewhere.MayHandOut() {
		t.Error("on another server, Stripe's rules applied")
	}
}
