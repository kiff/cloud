package cardrules

import (
	"encoding/json"
	"flag"
	"os"
	"slices"
	"testing"
)

var writeRules = flag.Bool("update-rules", false, "write contract/testdata/rules.json's digests again")

const rulesVectors = "../../../contract/testdata/rules.json"

// Invariant: rules make one digest wherever it's made, whatever order they came in, and another once anything they say differs
// Category: the yes is bound to what was agreed
// Attack: KIFF and the service that takes the yes disagree on the bytes, so a true draft is refused, or a changed one passes
// Refused: each example's digest is the shared file's, its rules and limits in the other order make the same one, and no two examples share one
func TestTheRulesDigestIsTheSharedOne(t *testing.T) {
	raw, err := os.ReadFile(rulesVectors)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		About string `json:"about"`
		Cases []struct {
			Name   string          `json:"name"`
			Rules  json.RawMessage `json:"rules"`
			Digest string          `json:"digest"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for i, c := range file.Cases {
		var rules []Rule
		if err := json.Unmarshal(c.Rules, &rules); err != nil {
			t.Fatal(err)
		}
		got, err := Digest(rules)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		if *writeRules {
			file.Cases[i].Digest = got
		} else if got != c.Digest {
			t.Errorf("%s: %s, want %s", c.Name, got, c.Digest)
		}
		slices.Reverse(rules)
		for _, r := range rules {
			slices.Reverse(r.Limits)
		}
		if other, _ := Digest(rules); other != got {
			t.Errorf("%s: another order, another digest", c.Name)
		}
		if was, ok := seen[got]; ok {
			t.Errorf("%s has the digest of %s", c.Name, was)
		}
		seen[got] = c.Name
	}
	if *writeRules {
		b, _ := json.MarshalIndent(file, "", "  ")
		if err := os.WriteFile(rulesVectors, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	small, capital := []Rule{{Tool: "pay", EachCall: Runs, Limits: []Limit{{Of: "sum(amount)", Most: 1, Currency: "eur", Window: Each, Past: PastAsks}}}}, []Rule{{Tool: "pay", EachCall: Runs, Limits: []Limit{{Of: "sum(amount)", Most: 1, Currency: "EUR", Window: Each, Past: PastAsks}}}}
	a, _ := Digest(small)
	if b, _ := Digest(capital); a != b || small[0].Limits[0].Currency != "eur" {
		t.Error("a currency's capitals change the digest, or the rules were written over")
	}
}
