package cardlines

import "testing"

// A tool only looks where every line about it says so: on one line that reads and another that sends, it doesn't, whichever
// comes first, and one that no line is about isn't said to.
func TestOnlyLookedIsSaidByEveryLineOfATool(t *testing.T) {
	line := func(category string, actions ...string) Line { return Line{Category: category, Actions: actions} }
	for _, c := range []struct {
		name  string
		lines []Line
		want  bool
	}{
		{"reads", []Line{line("read", "Read_Charge"), line("money", "refund_charge")}, true},
		{"reads and searches", []Line{line("read", "read_charge"), line("search", "read_charge")}, true},
		{"reads, then lets something out", []Line{line("read", "read_charge"), line("data_out", "read_charge")}, false},
		{"lets something out, then reads", []Line{line("data_out", "read_charge"), line("read", "read_charge")}, false},
		{"unclear", []Line{line("unclear", "read_charge")}, false},
		{"on no line", []Line{line("read", "list_refunds")}, false},
		{"no lines", nil, false},
	} {
		if got := OnlyLooked(c.lines, "read_charge"); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
