package cardwords

import "testing"

// Invariant: a tool's title is one line of what a person sees, on every line of a Card
// Category: truth of what's signed
// Attack: an app's own title for a tool holds a line separator, a direction mark or another character nobody sees
// Refused: the title is written without it, on the line it stands on
func TestAToolsTitleIsOneLineOfWhatIsSeen(t *testing.T) {
	for name, title := range map[string]string{"a line separator": "Read\u2028mail", "a paragraph separator": "Read\u2029mail", "a new line": "Read\nmail",
		"a next line": "Read\u0085mail", "a direction mark": "Read \u202email", "an unseen sign": "Read \u2060mail", "a tag": "Read \U000e0041mail"} {
		if got := Name("list_mail", title); got != "Read mail" {
			t.Errorf("%s: %q", name, got)
		}
	}
	if got := Name("list_mail", "\u200b\u2028"); got != ToolWords("list_mail") {
		t.Errorf("a title with nothing to read in it: %q", got)
	}
	for _, title := range []string{"メールを読む", "قراءة البريد", "อ่านอีเมล", "मेल पढ़ें", "Refund (partial) at 100%"} {
		if got := Name("x", title); got != title {
			t.Errorf("%q is written %q", title, got)
		}
	}
}
