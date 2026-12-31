package cardlines

import "testing"

// Invariant: a change that takes nothing out and may run a formula has a line of its own, in the group its calls get
// Category: honesty
// Attack: it's drawn as a delete, or folded into the plain changes that go ahead
func TestAChangeThatMayRunAFormulaHasItsOwnLine(t *testing.T) {
	lines, err := Draw([]Tool{
		{Category: "change", Action: "add_row", App: "Google Sheets", RunsText: true, Held: true},
		{Category: "change", Action: "clear_rows", App: "Google Sheets", Deletes: true, Held: true},
		{Category: "change", Action: "add_label", App: "Outlook"},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, l := range lines {
		if l.Category == "change" {
			got[l.Act] = l.Group + " " + l.Actions[0]
		}
	}
	want := map[string]string{"": GoesAhead + " add_label", Formula: AsksFirst + " add_row", Delete: AsksFirst + " clear_rows"}
	if len(got) != len(want) || got[""] != want[""] || got[Formula] != want[Formula] || got[Delete] != want[Delete] {
		t.Fatalf("lines %v, want %v", got, want)
	}
	// Said to be both, it's a delete: more is said by it.
	if both := (Tool{Deletes: true, RunsText: true}).act(); both != Delete {
		t.Fatalf("both: %q", both)
	}
}
