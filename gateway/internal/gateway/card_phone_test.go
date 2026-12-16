package gateway_test

import (
	"strings"
	"testing"

	"github.com/kiff/cloud/gateway/internal/gateway"
	"github.com/kiff/cloud/gateway/internal/kiffapi"
)

// A phone line's claim is limited on the Card in credits, the unit its relay
// registers, never in a currency: the person sees "up to 2000 credits per
// call", as the line is priced (design §0b).
func TestAPhoneClaimsLimitReadsInCredits(t *testing.T) {
	r := newRig(t)
	claim := gateway.Tool{Name: "phone_number_claim", Description: "Claim a phone line for this taf's door",
		UpstreamURL: "http://relay.test/mcp", UpstreamTool: "phone_number_claim", App: "phone",
		AmountArg: "credits", AmountUnit: "credits"}
	r.gw.Catalog = catalog{claim}
	r.api.card = kiffapi.AgentCard{AgentID: "coding-agent", Cards: []kiffapi.Card{{
		ID: "mdt-desk", OnExceed: "owner",
		Grants: []kiffapi.CardGrant{{Action: "phone_number_claim",
			PerActionMax: []kiffapi.PerActionMax{{Quantity: "sum(credits)", Max: 2000}}}},
		Limits: []kiffapi.CardLimit{{Quantity: "sum(credits)", Limit: 4000, Window: "calendar_day", Unit: "credits", Status: "ok"}},
	}}}
	got := descriptions(t, r)["phone_number_claim"]
	for _, want := range []string{"up to 2000 credits per call", "a total of 4000 credits today"} {
		if !strings.Contains(got, want) {
			t.Errorf("the claim's Card line %q doesn't say %q", got, want)
		}
	}
	for _, money := range []string{"EUR", "USD", "€", "$"} {
		if strings.Contains(got, money) {
			t.Errorf("the claim's Card line names money (%s): %q", money, got)
		}
	}
}
