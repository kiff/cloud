package tenant_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/kiff/cloud/api/internal/tenant"
)

// shownNameVector is tafs's shared shown-name vector (vectors/shown-name.json,
// copied here byte for byte as testdata/shown-name.json): what a shown name
// is, the rule ParseShownName keeps and tafs cloud's shownNameOf reads again.
type shownNameVector struct {
	Cases []struct {
		ID    string  `json:"id"`
		In    string  `json:"in"`
		Shown *string `json:"shown"`
	} `json:"cases"`
}

// TestParseShownNameKeepsTheSharedVector runs every case of the vector: the
// name kept where shown is a string, and a refusal where it is null.
func TestParseShownNameKeepsTheSharedVector(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "shown-name.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v shownNameVector
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Cases) == 0 {
		t.Fatal("the vector has no cases")
	}
	seen := map[string]bool{}
	for _, c := range v.Cases {
		if seen[c.ID] {
			t.Errorf("%s: the id is used twice", c.ID)
		}
		seen[c.ID] = true
		got, ok := tenant.ParseShownName(c.In)
		switch {
		case c.Shown == nil && ok:
			t.Errorf("%s: %q is kept as %q, the vector refuses it", c.ID, c.In, got)
		case c.Shown != nil && !ok:
			t.Errorf("%s: %q is refused, the vector keeps %q", c.ID, c.In, *c.Shown)
		case c.Shown != nil && got != *c.Shown:
			t.Errorf("%s: %q is kept as %q, the vector keeps %q", c.ID, c.In, got, *c.Shown)
		}
	}
}
