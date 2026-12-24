package gateway

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// readBefore is how many looks were on the lists before each had its line in looks.tsv: it goes down, and never up.
const readBefore = 986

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
	if len(before) > readBefore {
		t.Errorf("read_before.txt names %d looks and may name %d: a new one has its line in looks.tsv", len(before), readBefore)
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
