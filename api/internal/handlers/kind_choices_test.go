package handlers

import (
	"slices"
	"testing"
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
// alone, and a read floor below the class "it only reads" or the class and stricter,
// never a kind between, which issuing refuses (kindBelowFloor).
func TestKindChoicesRunFromTheFloorUp(t *testing.T) {
	for _, c := range []struct {
		floor, class string
		want         []string
	}{
		{"", "money", []string{"money"}},
		{"money", "money", []string{"money"}},
		{"read", "money", []string{"money"}},
		{"read", "read", []string{"read", "write", "irreversible", "delete"}},
		{"write", "write", []string{"write", "irreversible", "delete"}},
		{"write", "irreversible", []string{"write", "irreversible", "delete"}},
		{"", "irreversible", []string{"irreversible", "delete"}},
		{"delete", "delete", []string{"delete"}},
		{"read", "write", []string{"read", "write", "irreversible", "delete"}},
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
	// Each list is its own: changing one served list never changes the next.
	a := kindChoices("write", "write")
	a[0] = "delete"
	if kindChoices("write", "write")[0] != "write" {
		t.Error("the served lists share one ladder")
	}
}
