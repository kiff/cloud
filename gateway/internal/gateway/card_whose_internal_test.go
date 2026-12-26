package gateway

import (
	"strings"
	"testing"

	"github.com/kiff/cloud/gateway/internal/kiffapi"
)

// Invariant: an agent with one tool for two accounts is told which this is, by the name its owner signed
// Category: words
// Attack: two shops' tools with one name and one description: the agent takes one for the other
// Refused: each says its account; where nothing says which, the agent goes on with its work and guesses no account; one account's tool is as it was
func TestAToolSaysWhichAccountItIsFor(t *testing.T) {
	card := kiffapi.AgentCard{AgentID: "a", Cards: []kiffapi.Card{{ID: "m", OnExceed: "owner", Grants: []kiffapi.CardGrant{{Action: "list_charges_ojjr"}, {Action: "list_charges_xeai"}, {Action: "post_message"}}}},
		ToolNames: map[string]string{"list_charges_ojjr": "List charges · Demo Shop", "list_charges_xeai": ""}}
	one := card
	one.ToolNames = nil
	for name, says := range map[string]string{"list_charges_ojjr": "“List charges · Demo Shop”: use it for that account alone, and say which by that name.",
		"LIST_CHARGES_XEAI": "nothing here says which is which. Work that uses them both goes on as before. Never say, or guess, which account one of them is: where that matters, say you can't tell, and that Coach can name them if the owner asks.", "post_message": ""} {
		got, before := withCardLine("Lists.", card, Tool{Name: name}), withCardLine("Lists.", one, Tool{Name: name})
		if says == "" && got != before || !strings.HasPrefix(got, before) || !strings.HasSuffix(got, says) {
			t.Errorf("%s: %q", name, got)
		}
	}
}
