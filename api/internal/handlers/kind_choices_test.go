package handlers

import (
	"slices"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// jsonStrs reads a list of strings as a view holds it: as written ([]string) or
// read back from JSON ([]any).
func jsonStrs(v any) []string {
	switch l := v.(type) {
	case []string:
		return l
	case []any:
		out := make([]string, 0, len(l))
		for _, s := range l {
			out = append(out, jsonStr(s))
		}
		return out
	}
	return nil
}

// What a person may sign a grant as is KIFF's to serve (kind_choices), so every app
// offers the same kinds: from the tool's floor up to delete, a money tool money
// alone, and on a read floor "it only reads", then the class and stricter but never a
// write: exactly what issuing takes (kindBelowFloor), checked against it below.
func TestKindChoicesRunFromTheFloorUp(t *testing.T) {
	for _, c := range []struct {
		floor, class string
		want         []string
	}{
		{"", "money", []string{"money"}},
		{"money", "money", []string{"money"}},
		{"read", "money", []string{"money"}},
		{"read", "read", []string{"read", "irreversible", "delete"}},
		{"write", "write", []string{"write", "irreversible", "delete"}},
		{"write", "irreversible", []string{"write", "irreversible", "delete"}},
		{"", "irreversible", []string{"irreversible", "delete"}},
		{"delete", "delete", []string{"delete"}},
		{"read", "write", []string{"read", "irreversible", "delete"}},
		{"read", "irreversible", []string{"read", "irreversible", "delete"}},
		{"read", "delete", []string{"read", "delete"}},
		{"read", "", nil},
		{"", "", nil},
		{"", "launch", nil},
		{"read", "launch", nil},
	} {
		if got := kindChoices(c.floor, c.class); !slices.Equal(got, c.want) {
			t.Errorf("floor %q, class %q: %v, want %v", c.floor, c.class, got, c.want)
		}
	}
	// On a grant: from what it shows, and none (an old list taken off) when it shows no class.
	g := map[string]any{"tool_class": "delete", "kind_floor": "read"}
	if withKindChoices(g); !slices.Equal(jsonStrs(g["kind_choices"]), []string{"read", "delete"}) {
		t.Errorf("a read floor under delete: %v", g)
	}
	g = map[string]any{"kind_floor": "read", "kind_choices": []string{"read"}}
	if withKindChoices(g); g["kind_choices"] != nil {
		t.Errorf("no class, yet choices: %v", g)
	}
	// Every kind offered is one issuing takes, and every kind of the class or stricter
	// that issuing takes is offered: one rule, for each class and floor KIFF stores.
	// (Issuing also takes money on any tool, and a kind under the class on a read floor,
	// neither of which a person is offered: "it only reads", or the class and stricter.)
	all := append([]string{mandate.ClassMoney}, kindLadder...)
	for _, class := range all {
		for _, floor := range all {
			if mandate.ClassRank(floor) > mandate.ClassRank(class) {
				continue
			}
			classes := map[string]tooloutcome.ToolClass{"tool": {Class: class, Floor: floor}}
			offered := kindChoices(floor, class)
			for _, kind := range all {
				m := mandate.Mandate{Domain: gatewayDomain, Grants: []mandate.Grant{{Action: "tool", Kind: kind, KindFrom: "person"}}}
				issued := kindBelowFloor(m, classes) == ""
				if slices.Contains(offered, kind) && !issued {
					t.Errorf("class %s, floor %s: %s is offered, and issuing refuses it", class, floor, kind)
				}
				if issued && !slices.Contains(offered, kind) && kind != mandate.ClassMoney && mandate.ClassRank(kind) >= mandate.ClassRank(class) {
					t.Errorf("class %s, floor %s: issuing takes %s, and it isn't offered (%v)", class, floor, kind, offered)
				}
			}
		}
	}
	// Each list is its own: changing one served list never changes the next.
	a := kindChoices("write", "write")
	a[0] = "delete"
	if kindChoices("write", "write")[0] != "write" {
		t.Error("the served lists share one ladder")
	}
}
