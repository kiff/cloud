package mandate

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/contract"
)

// A Card grammar that differs from KIFF's checks in any figure stops KIFF
// (the init in grammar.go): each plant below is refused.
func TestCardGrammarMatchesKIFFsChecks(t *testing.T) {
	if err := grammarMatches(contract.CardGrammar()); err != nil {
		t.Fatalf("the served grammar: %v", err)
	}
	plants := map[string]func(*contract.Grammar){
		"opens_max 7":               func(g *contract.Grammar) { v := 7; g.Bounds.OpensMax = &v },
		"title_max 61":              func(g *contract.Grammar) { v := 61; g.Bounds.TitleMaxCharacters = &v },
		"holders_max 21":            func(g *contract.Grammar) { v := 21; g.Bounds.HoldersMax = &v },
		"hold expiry 8 days":        func(g *contract.Grammar) { v := int64(8 * 24 * 3600); g.Bounds.HoldExpiryMaxSeconds = &v },
		"resource values 101":       func(g *contract.Grammar) { v := 101; g.Bounds.ResourceValuesMax = &v },
		"resource length 257":       func(g *contract.Grammar) { v := 257; g.Bounds.ResourceValueMaxBytes = &v },
		"opening value 65":          func(g *contract.Grammar) { v := 65; g.Bounds.OpeningValueMaxBytes = &v },
		"guard limit 20000":         func(g *contract.Grammar) { v := int64(20_000); g.Guard.Limit = &v },
		"guard window rolling":      func(g *contract.Grammar) { g.Guard.Window = "rolling_24h" },
		"guard measure effects":     func(g *contract.Grammar) { g.Guard.Measure = "effects" },
		"two guards a Card":         func(g *contract.Grammar) { v := 2; g.Guard.PerCardMax = &v },
		"zero count not asking":     func(g *contract.Grammar) { g.Bounds.ZeroCountAsksEveryCallOn = "refuse" },
		"refuse held for the owner": func(g *contract.Grammar) { v := true; g.OnExceed[1].HeldForOwner = &v },
		"owner not held":            func(g *contract.Grammar) { v := false; g.OnExceed[0].HeldForOwner = &v },
		"an on_exceed dropped":      func(g *contract.Grammar) { g.OnExceed = g.OnExceed[:1] },
		"a window dropped":          func(g *contract.Grammar) { g.Windows = g.Windows[:4] },
		"a window added": func(g *contract.Grammar) {
			g.Windows = append(g.Windows, contract.GrammarWindow{ID: "monthly", Resets: "rolling"})
		},
		"a quantity renamed":           func(g *contract.Grammar) { g.Quantities = []contract.GrammarQuantity{g.Quantities[0], {ID: "avg"}} },
		"rolling_24h of 1500 minutes":  func(g *contract.Grammar) { v := int64(1500); g.Windows[2].Minutes = &v },
		"calendar_day of 1380 minutes": func(g *contract.Grammar) { v := int64(1380); g.Windows[0].Minutes = &v },
		"lifetime with minutes":        func(g *contract.Grammar) { v := int64(60); g.Windows[4].Minutes = &v },
		"rolling_1h without minutes":   func(g *contract.Grammar) { g.Windows[1].Minutes = nil },
		"calendar_day rolling":         func(g *contract.Grammar) { g.Windows[0].Resets = "rolling" },
		"rolling_7d at midnight":       func(g *contract.Grammar) { g.Windows[3].Resets = "midnight_local" },
		"lifetime rolling":             func(g *contract.Grammar) { g.Windows[4].Resets = "rolling" },
		"count with a parameter":       func(g *contract.Grammar) { v := true; g.Quantities[0].Parameter = &v },
		"sum without a parameter":      func(g *contract.Grammar) { v := false; g.Quantities[1].Parameter = &v },
		"count per action":             func(g *contract.Grammar) { v := true; g.Quantities[0].PerAction = &v },
		"sum not per action":           func(g *contract.Grammar) { v := false; g.Quantities[1].PerAction = &v },
		"measures swapped":             func(g *contract.Grammar) { g.Measures[0].DefaultFor, g.Measures[1].DefaultFor = "sum", "count" },
	}
	// The served shapes as literals: with the file and KIFF tied, only a
	// literal catches both moving together.
	served := map[string]string{}
	for _, w := range contract.CardGrammar().Windows {
		served[w.ID] = w.Resets + " " + minutesText(w.Minutes)
	}
	for _, q := range contract.CardGrammar().Quantities {
		served[q.ID] = fmt.Sprintf("parameter %t per_action %t", *q.Parameter, *q.PerAction)
	}
	want := map[string]string{
		"calendar_day": "midnight_local 1440", "rolling_1h": "rolling 60", "rolling_24h": "rolling 1440",
		"rolling_7d": "rolling 10080", "lifetime": "never no",
		"count": "parameter false per_action false", "sum": "parameter true per_action true",
	}
	if fmt.Sprint(served) != fmt.Sprint(want) {
		t.Errorf("served shapes %v, want %v", served, want)
	}
	for name, plant := range plants {
		g := copyGrammar(contract.CardGrammar())
		plant(&g)
		if err := grammarMatches(g); err == nil {
			t.Errorf("%s: KIFF would start", name)
		}
	}
}

// copyGrammar copies every pointer, so a plant never changes the served one.
func copyGrammar(g contract.Grammar) contract.Grammar {
	b, gd := *g.Bounds, *g.Guard
	g.Bounds, g.Guard = &b, &gd
	g.Windows = append([]contract.GrammarWindow(nil), g.Windows...)
	g.Quantities = append([]contract.GrammarQuantity(nil), g.Quantities...)
	for i := range g.Windows {
		if m := g.Windows[i].Minutes; m != nil {
			v := *m
			g.Windows[i].Minutes = &v
		}
	}
	for i := range g.Quantities {
		p, a := *g.Quantities[i].Parameter, *g.Quantities[i].PerAction
		g.Quantities[i].Parameter, g.Quantities[i].PerAction = &p, &a
	}
	g.Measures = append([]contract.GrammarMeasure(nil), g.Measures...)
	g.OnExceed = append([]contract.GrammarOnExceed(nil), g.OnExceed...)
	for i := range g.OnExceed {
		h := *g.OnExceed[i].HeldForOwner
		g.OnExceed[i].HeldForOwner = &h
	}
	return g
}

// Every bound the grammar serves, as Validate enforces it: the bound passes,
// one past it is refused. The figures are literals on purpose: with the
// grammar and KIFF tied together, only a literal catches both moving.
func TestValidateHoldsEveryServedBound(t *testing.T) {
	actions := []domain.ActionSpec{{Name: "refund", Parameters: []domain.ParameterSpec{{Name: "order_id", Type: "string"}}}}
	card := func(edit func(*Mandate)) Mandate {
		m := Mandate{Subject: "a", Grants: []Grant{{Action: "refund"}},
			Aggregates: []Aggregate{{Quantity: Quantity{Kind: KindCount}, Limit: 5, Window: WindowCalendarDay}}}
		edit(&m)
		return m
	}
	values := func(n, size int) []string {
		out := make([]string, n)
		for i := range out {
			s := fmt.Sprintf("%d", i)
			out[i] = s + strings.Repeat("x", size-len(s))
		}
		return out
	}
	holders := func(n int) []string {
		out := []string{"a"}
		for i := 1; i < n; i++ {
			out = append(out, fmt.Sprintf("h%d", i))
		}
		return out
	}
	opens := func(n, size int) []Opening {
		out := make([]Opening, n)
		for i := range out {
			out[i] = Opening{Class: ClassDelete, Argument: "order_id", Value: fmt.Sprintf("%d", i) + strings.Repeat("v", size-len(fmt.Sprintf("%d", i)))}
		}
		return out
	}
	rows := []struct {
		name     string
		at, past func(*Mandate)
	}{
		{"hold expiry 1 minute", func(m *Mandate) { m.HoldExpiry = time.Minute }, func(m *Mandate) { m.HoldExpiry = time.Minute - time.Second }},
		{"hold expiry 7 days", func(m *Mandate) { m.HoldExpiry = 7 * 24 * time.Hour }, func(m *Mandate) { m.HoldExpiry = 7*24*time.Hour + time.Second }},
		{"holders 20", func(m *Mandate) { m.Holders = holders(20) }, func(m *Mandate) { m.Holders = holders(21) }},
		{"resource values 100", func(m *Mandate) {
			m.Grants[0].Resources = &ResourceScope{Parameter: "order_id", Values: values(100, 8)}
		},
			func(m *Mandate) {
				m.Grants[0].Resources = &ResourceScope{Parameter: "order_id", Values: values(101, 8)}
			}},
		{"resource value 256", func(m *Mandate) {
			m.Grants[0].Resources = &ResourceScope{Parameter: "order_id", Values: values(1, 256)}
		},
			func(m *Mandate) {
				m.Grants[0].Resources = &ResourceScope{Parameter: "order_id", Values: values(1, 257)}
			}},
		// Bytes, not characters: "é" is two bytes in UTF-8.
		{"resource value 128 é (256 bytes)", func(m *Mandate) {
			m.Grants[0].Resources = &ResourceScope{Parameter: "order_id", Values: []string{strings.Repeat("é", 128)}}
		},
			func(m *Mandate) {
				m.Grants[0].Resources = &ResourceScope{Parameter: "order_id", Values: []string{strings.Repeat("é", 129)}}
			}},
		{"opening value 32 é (64 bytes)", func(m *Mandate) {
			m.Grants[0].Opens = []Opening{{Class: ClassDelete, Argument: "order_id", Value: strings.Repeat("é", 32)}}
		},
			func(m *Mandate) {
				m.Grants[0].Opens = []Opening{{Class: ClassDelete, Argument: "order_id", Value: strings.Repeat("é", 33)}}
			}},
		{"opens 6", func(m *Mandate) { m.Grants[0].Opens = opens(6, 4) }, func(m *Mandate) { m.Grants[0].Opens = opens(7, 4) }},
		{"opening value 64", func(m *Mandate) { m.Grants[0].Opens = opens(1, 64) }, func(m *Mandate) { m.Grants[0].Opens = opens(1, 65) }},
		{"one grant", func(*Mandate) {}, func(m *Mandate) { m.Grants = nil }},
		{"one total", func(*Mandate) {}, func(m *Mandate) { m.Aggregates = nil }},
		{"the guard at 10,000", func(m *Mandate) { m.Aggregates = append(m.Aggregates, KIFFGuard()) },
			func(m *Mandate) { g := KIFFGuard(); g.Limit = 10_001; m.Aggregates = append(m.Aggregates, g) }},
		{"one guard", func(m *Mandate) { m.Aggregates = append(m.Aggregates, KIFFGuard()) },
			func(m *Mandate) { m.Aggregates = append(m.Aggregates, KIFFGuard(), KIFFGuard()) }},
	}
	for _, r := range rows {
		if err := Validate(card(r.at), actions); err != nil {
			t.Errorf("%s: at the bound, refused: %v", r.name, err)
		}
		if err := Validate(card(r.past), actions); !errors.Is(err, ErrInvalidMandate) {
			t.Errorf("%s: past the bound, accepted (%v)", r.name, err)
		}
	}
	if _, err := CleanTitle(strings.Repeat("é", 60)); err != nil {
		t.Errorf("title of 60: %v", err)
	}
	if _, err := CleanTitle(strings.Repeat("é", 61)); !errors.Is(err, ErrInvalidMandate) {
		t.Errorf("title of 61 accepted (%v)", err)
	}
}

// Every window KIFF's code knows is in the served file, and no other: the
// Window constants in this package's own source, and every case of
// Window.Start naming one of them, so a window added to the code without
// the file (or as a bare string in Start) fails here.
func TestCardGrammarListsEveryWindowInKIFFsCode(t *testing.T) {
	fset := token.NewFileSet()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	consts := map[string]string{} // identifier → value
	var startCases []ast.Expr
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.ValueSpec:
				if id, ok := n.Type.(*ast.Ident); ok && id.Name == "Window" {
					for i, nm := range n.Names {
						if lit, ok := n.Values[i].(*ast.BasicLit); ok {
							consts[nm.Name] = strings.Trim(lit.Value, `"`)
						}
					}
				}
			case *ast.FuncDecl:
				if n.Name.Name == "Start" && n.Recv != nil && len(n.Recv.List) == 1 {
					if id, ok := n.Recv.List[0].Type.(*ast.Ident); ok && id.Name == "Window" {
						ast.Inspect(n.Body, func(c ast.Node) bool {
							if cc, ok := c.(*ast.CaseClause); ok {
								startCases = append(startCases, cc.List...)
							}
							return true
						})
					}
				}
			}
			return true
		})
	}
	var code []string
	for _, v := range consts {
		code = append(code, v)
	}
	for _, c := range startCases {
		id, ok := c.(*ast.Ident)
		if !ok || consts[id.Name] == "" {
			t.Errorf("Window.Start has a case that isn't a Window constant: %s", fset.Position(c.Pos()))
		}
	}
	if len(startCases) != len(consts) {
		t.Errorf("Window.Start has %d cases for %d Window constants", len(startCases), len(consts))
	}
	var file []string
	for _, w := range contract.CardGrammar().Windows {
		file = append(file, w.ID)
	}
	slices.Sort(code)
	slices.Sort(file)
	if !slices.Equal(code, file) {
		t.Errorf("KIFF's code has windows %v; the served file %v", code, file)
	}
}
