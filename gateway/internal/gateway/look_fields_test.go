package gateway

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The looks that were on the lists before each had its line in looks.tsv: how many, and the SHA-256 of their names, sorted,
// a line each. The number goes down and never up, and a name that leaves takes both with it, so none comes in where one left.
const (
	readBefore      = 986
	readBeforeNames = "77afc5727e7341425d0bba8cfaaf8d00777271af4ca5c59d5096e8cdfa8162e3"
)

// Invariant: a look opens with what its vendor says its answer holds beside it, where anybody can read it again
// Category: authority
// Attack: a tool is put on an app's list of looks on the word of whoever added it, and its answer hands over a way in
// Refused: each has its line in scripts/look_fields/looks.tsv (the vendor's description and the call in it, or the page two
// people read), which look_fields.py reads and prints the fields of; those from before that are named, and are no more
func TestEveryLookHasWhatItsVendorSaysOfItsAnswer(t *testing.T) {
	lines := func(file string) []string {
		b, err := os.ReadFile("../../../scripts/look_fields/" + file)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for l := range strings.Lines(string(b)) {
			if l = strings.TrimRight(l, "\r\n"); l != "" && l[0] != '#' {
				out = append(out, l)
			}
		}
		return out
	}
	said := map[string]string{}
	call := regexp.MustCompile(`^[A-Z0-9_]+\thttps://\S+\t((GET|POST)\t\S+|page)$`)
	for _, l := range lines("looks.tsv") {
		tool, _, _ := strings.Cut(l, "\t")
		if !call.MatchString(l) || said[tool] != "" {
			t.Errorf("looks.tsv: a line that can't be read, or a tool there twice: %q", l)
		}
		said[tool] = "looks.tsv"
	}
	before := lines("read_before.txt")
	names := sha256.Sum256([]byte(strings.Join(slices.Sorted(slices.Values(before)), "\n")))
	if got := hex.EncodeToString(names[:]); len(before) != readBefore || got != readBeforeNames {
		t.Errorf("read_before.txt names %d looks (%s), and is pinned at %d: a new one has its line in looks.tsv, and one that left takes the number down", len(before), got, readBefore)
	}
	for _, tool := range before {
		if said[tool] != "" {
			t.Errorf("%s is in %s and in read_before.txt: it leaves the second", tool, said[tool])
		}
		said[tool] = "read_before.txt"
	}
	if tablesOnce.Do(loadTables); tablesErr != nil {
		t.Fatal(tablesErr)
	}
	for app, looks := range looksOnly {
		for _, tool := range looks {
			if said[tool] == "" {
				t.Errorf("%s: %s is a look with no line in scripts/look_fields/looks.tsv: add it, run look_fields.py %s, and name in its row what lets its holder in", app, tool, tool)
			}
			delete(said, tool)
		}
	}
	for tool, file := range said {
		t.Errorf("%s names %s, which is on no app's list of looks", file, tool)
	}
}
