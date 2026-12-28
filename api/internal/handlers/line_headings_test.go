package handlers

import (
	"encoding/json"
	"testing"

	"github.com/kiff/cloud/api/internal/cardlines"
)

// Invariant: the small line beside a Card's line never names a kind that the Card itself rules out
// Category: truth
// Attack: a Card lets its taf add an event only with no guest, and beside "with no guest" stands "Send or publish", what the tool could do
// Refused: a tool opened for one value of a call says no kind beside its line; any other says its own, on an approval
func TestALabelNeverSaysWhatItsCardRulesOut(t *testing.T) {
	cards := json.RawMessage(`[{"grants":[{"action":"CAL_ADD","opens":[{"class":"irreversible","argument":"attendees","value":""}]},{"action":"mail_send","opens":[{"class":"irreversible"}]},{"action":"mail_list"}]}]`)
	narrowed := narrowedTools(cards)
	for _, c := range []struct {
		line cardlines.Line
		want string
	}{
		{cardlines.Line{Category: "send", Tool: "Add an event", Actions: []string{"cal_add"}}, ""},
		{cardlines.Line{Category: "send", Tool: "Send a mail", Actions: []string{"mail_send"}}, "Send or publish"},
		{cardlines.Line{Category: "send", Actions: []string{"cal_add", "mail_send"}}, ""},
		{cardlines.Line{Category: "read", Actions: []string{"mail_list"}}, "Read"},
		{cardlines.Line{Category: "closed", Group: cardlines.Cant}, ""},
	} {
		if got := saysKind(c.line, narrowed, wordsIn(langEN)); got != c.want {
			t.Errorf("%+v: %q, want %q", c.line, got, c.want)
		}
	}
	if got := narrowedTools(nil); len(got) != 0 {
		t.Errorf("no Cards: %v", got)
	}
}
