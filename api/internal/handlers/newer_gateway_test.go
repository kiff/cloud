package handlers

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"

	"github.com/kiff/cloud/api/internal/domain"
)

// Invariant: a gateway that's newer than this api never has its calls refused for a name this api doesn't know, and nobody else gets that
// Category: availability, authority
// Attack: at each deploy the gateway goes first, and every call that carries its new name is refused until the api follows; or a caller
// that isn't KIFF's gateway hides a parameter behind such a name
// Refused: on the gateway's signed call the name is gone and all else is as it was, its class too; anywhere else it stays, to be refused
func TestANameOfANewerGatewayIsSetAside(t *testing.T) {
	signed, gateway := withGatewaySigned(context.Background()), domain.Spec{Domain: gatewayDomain}
	for name, c := range map[string]struct {
		ctx  context.Context
		spec domain.Spec
		sent map[string]any
		left []string
	}{
		"beside its class":         {signed, gateway, map[string]any{GatewayClassParam: "write", "kiff_from_next_year": "x", "note": "hi"}, []string{"note"}},
		"with no class":            {signed, gateway, map[string]any{"kiff_from_next_year": true, "amount": 5}, []string{"amount"}},
		"none of it":               {signed, gateway, map[string]any{GatewayClassParam: "write", "note": "hi"}, []string{"note"}},
		"not signed":               {context.Background(), gateway, map[string]any{"kiff_from_next_year": "x", "note": "hi"}, []string{"kiff_from_next_year", "note"}},
		"not signed, with a class": {context.Background(), gateway, map[string]any{GatewayClassParam: "write", "kiff_from_next_year": "x"}, []string{"kiff_from_next_year"}},
		"in a domain of their own": {signed, domain.Spec{Domain: "refunds"}, map[string]any{"kiff_from_next_year": "x"}, []string{"kiff_from_next_year"}},
	} {
		before := len(c.sent)
		class, prop := takeClass(c.ctx, c.spec, kiffproposal.ActionProposal{Parameters: c.sent})
		if len(prop.Parameters) != len(c.left) || len(c.sent) != before {
			t.Errorf("%s: left %v, and the caller's own has %d of %d", name, prop.Parameters, len(c.sent), before)
		}
		for _, k := range c.left {
			if _, ok := prop.Parameters[k]; !ok {
				t.Errorf("%s: %s is gone", name, k)
			}
		}
		if _, said := c.sent[GatewayClassParam]; said && c.ctx == signed && class.class != "write" {
			t.Errorf("%s: its class reads %q", name, class.class)
		}
	}
}

// Every name the gateway may send has somebody here who reads it: a new one that nobody took would be set aside in silence.
func TestEachNameOfTheGatewaysIsRead(t *testing.T) {
	var names []string
	files, _ := filepath.Glob("../../../contract/*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(parsed, func(n ast.Node) bool {
			if v, ok := n.(*ast.ValueSpec); ok {
				for i, id := range v.Names {
					if i < len(v.Values) && strings.HasPrefix(id.Name, "Param") {
						if lit, ok := v.Values[i].(*ast.BasicLit); ok && strings.HasPrefix(lit.Value, `"kiff_`) {
							names = append(names, id.Name)
						}
					}
				}
			}
			return true
		})
	}
	if len(names) < 25 {
		t.Fatalf("only %v", names)
	}
	var code strings.Builder
	here, _ := filepath.Glob("*.go")
	for _, f := range here {
		if b, err := os.ReadFile(f); err == nil && !strings.HasSuffix(f, "_test.go") {
			code.Write(b)
		}
	}
	for _, name := range names {
		if !strings.Contains(code.String(), "contract."+name+"\n") && !strings.Contains(code.String(), "contract."+name+"]") {
			t.Errorf("nobody here reads contract.%s", name)
		}
	}
}
