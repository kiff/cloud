package handlers

import (
	"os"
	"regexp"
	"slices"
	"testing"
)

// shownOnGrant is every field KIFF's draft view (GET /v1/me/agent-drafts/{id})
// writes on a drafted Card's grant for the apps to draw, never a term of the
// Card. kiff/tafs's money check reads a draft's Cards as this view shows them
// and sets aside exactly these names (runtime/src/cloud/rules.ts,
// KIFF_SHOWN_ON_GRANT); any other field on a grant is read as a term, and a
// money draft carrying it is refused. When cloud#656 added gate and gate_* here
// and tafs's list didn't have them, every money draft read back from KIFF was
// refused, the Cards the refusal prescribed included (the owner's "Coach gets
// stuck", kiff/tafs#3528). So a field added here is added to that list in the
// same change.
var shownOnGrant = []string{"app", "gate", "gate_else", "gate_from", "gate_limit", "gate_why", "kind_floor", "kind_known", "kind_unknown", "title", "tool_class"}

// A grant field a draft-view writer sets ("g[...] =", one or two on a line).
var grantWrite = regexp.MustCompile(`g\["([a-z_]+)"\](?:,\s*g\["([a-z_]+)"\])?\s*=[^=]`)

func TestEveryGrantFieldTheDraftViewWritesIsNamedForTafsCloud(t *testing.T) {
	src, err := os.ReadFile("card_kind_floor.go")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{"title": true} // withTitles (mandates.go): each grant's tool title
	for _, m := range grantWrite.FindAllStringSubmatch(string(src), -1) {
		for _, f := range m[1:] {
			if f != "" {
				got[f] = true
			}
		}
	}
	for f := range got {
		if !slices.Contains(shownOnGrant, f) {
			t.Errorf("withKindFloors writes %q on a drafted grant, and it isn't in shownOnGrant: add it there and to kiff/tafs runtime/src/cloud/rules.ts KIFF_SHOWN_ON_GRANT in the same change, or every money draft tafs cloud reads back is refused as money_cards", f)
		}
	}
	for _, f := range shownOnGrant {
		if !got[f] {
			t.Errorf("shownOnGrant names %q, which no draft-view writer sets any more: drop it here and from tafs cloud's KIFF_SHOWN_ON_GRANT", f)
		}
	}
}
