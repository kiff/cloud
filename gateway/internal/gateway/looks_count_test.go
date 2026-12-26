package gateway

import (
	"bufio"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
)

// Which looks ask, and what holds each one: every tool that 158 apps' published lists mark as one that only reads
// (testdata/looks.txt, read from the catalogue on 23 December 2026, app and name), classed as KIFF classes it before any
// answer's schema is known. The count is kept in testdata/looks-count.txt, so a change to a rule or a row says how many
// looks it opens or holds: run with LOOKS_COUNT=write, and read the difference.
//
// It counts tools, never calls. And a look that runs here can still be held for its answer (shapeHandsOut).
func TestWhatHoldsALook(t *testing.T) {
	f, err := os.Open("testdata/looks.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	count, all := map[string]int{}, 0
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		app, name, ok := strings.Cut(lines.Text(), " ")
		if !ok {
			t.Fatalf("testdata/looks.txt: %q isn't an app and a name", lines.Text())
		}
		all++
		count[whatHolds(app, name)]++
	}
	if err := lines.Err(); err != nil {
		t.Fatal(err)
	}
	by := make([]string, 0, len(count))
	for k := range count {
		by = append(by, k)
	}
	sort.Slice(by, func(i, j int) bool {
		return count[by[i]] > count[by[j]] || count[by[i]] == count[by[j]] && by[i] < by[j]
	})
	var b strings.Builder
	fmt.Fprintf(&b, "%d looks\n", all)
	for _, k := range by {
		fmt.Fprintf(&b, "%d %s\n", count[k], k)
	}
	const kept = "testdata/looks-count.txt"
	if os.Getenv("LOOKS_COUNT") == "write" {
		if err := os.WriteFile(kept, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(kept)
	if err != nil {
		t.Fatal(err)
	}
	if b.String() != string(want) {
		t.Errorf("what holds a look has changed. Run this test with LOOKS_COUNT=write, and say the difference in the pull request.\nnow:\n%s\nkept:\n%s", b.String(), want)
	}
}

// whatHolds is what makes a look ask: a reviewed row, a draft row, its name, or several of them; "runs" when nothing does.
func whatHolds(app, name string) string {
	x := Tool{Name: name, VendorTool: name, App: app, ReadOnly: true, Mode: ModeRelay, asked: true} // as one of planque's grants
	if c, _ := x.ClassBy(); c == ClassRead && !x.handsOut() {
		return "runs"
	}
	t := x.classedTool()
	var by []string
	class, reviewed := tableClass(t.App, t.Name)
	row, _ := tableEntry(t.App, t.Name)
	if reviewed && class != ClassRead || row.handsOut != "" {
		by = append(by, "a reviewed row")
	}
	if _, draft := draftEntry(t.App, t.Name); draft {
		by = append(by, "a draft row")
	}
	switch class, unknown := ruleClassBy(t); {
	case class == ClassRead:
	case unknown:
		by = append(by, "a verb no rule knows")
	case class == ClassWrite:
		by = append(by, "a verb that writes")
	default:
		by = append(by, "a word that says "+string(class))
	}
	if len(by) == 0 {
		return "held, and nothing here says why"
	}
	return strings.Join(by, " and ")
}
