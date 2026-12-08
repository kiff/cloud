package gateway

import (
	"strings"
	"testing"

	"github.com/kiff/cloud/gateway/internal/kiffapi"
)

// A grant KIFF refuses a class on until the owner opens it says so on the
// tool's Card line, the same line kiff_card reads, so an agent never reads
// the tool as granted and tells the person it may act; a grant with nothing
// closed reads as before, and another Card's closed class isn't this one's.
func TestCardLineSaysAClosedClassIsClosedUntilTheOwnerOpensIt(t *testing.T) {
	tool := Tool{Name: "browse_act"}
	card := kiffapi.AgentCard{AgentID: "a", Cards: []kiffapi.Card{
		{ID: "mdt-closed", Grants: []kiffapi.CardGrant{{Action: "browse_act", Closed: []string{"irreversible"}}, {Action: "other", Closed: []string{"money"}}}},
		{ID: "mdt-open", Grants: []kiffapi.CardGrant{{Action: "browse_act"}}},
	}}
	line := cardLine(card, tool, true)
	want := "Card mdt-closed covers this tool (its irreversible calls are closed on this Card until the owner opens them: KIFF refuses each one, so ask the owner to open irreversible calls on this Card first)"
	if !strings.Contains(line, want) {
		t.Errorf("line lacks the closed class:\n%s", line)
	}
	if strings.Contains(line, "money") {
		t.Errorf("another grant's closed class is on this tool's line:\n%s", line)
	}
	if !strings.Contains(line, "Card mdt-open covers this tool.") {
		t.Errorf("a Card with nothing closed reads differently:\n%s", line)
	}
}
