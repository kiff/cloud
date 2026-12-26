package handlers

import (
	"context"
	"testing"

	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// Invariant: a held step whose form goes to another site names both sites, whichever of its two reasons it asks for, and only
// where KIFF's own gateway said so
// Category: what leaves
// Attack: a caller outside the gateway that names the sites itself; one site without the other; the two names kept with the call as
// if they were the tool's own
// Refused: its reason is the one it had, and nothing of it is kept as an argument
func TestAHeldFormNamesTheSiteItGoesTo(t *testing.T) {
	const to, from = "pay.example", "shop.example"
	for _, lang := range []string{"en", "de", "fr", "es", "it", "pt", "nl", "pl", "ar", "he", "ko", "ja", "zh", "hu", "el", "ka"} {
		w := wordsIn(lang)
		line := w.HeldFormSentTo(to, from)
		if line == "" {
			t.Fatalf("%s has no line", lang)
		}
		for name, c := range map[string]struct {
			params   map[string]any
			unsigned bool
			code     string // what it asks for
			why      string
			want     string
		}{
			"KIFF can't tell what it does":      {params: map[string]any{GatewayFormToParam: to, GatewayFormFromParam: from}, code: words.OwnerAskUnknownMoney, want: line},
			"it carries their records":          {params: map[string]any{GatewayFormToParam: to, GatewayFormFromParam: from}, code: words.OwnerAskEachCall, why: eachCallWhyRecords, want: line},
			"its run asked for the hold":        {params: map[string]any{GatewayFormToParam: to, GatewayFormFromParam: from}, code: words.OwnerAskRunRecord, want: w.HeldRunRecord},
			"its own site":                      {params: map[string]any{GatewayFormToParam: from, GatewayFormFromParam: from}, code: words.OwnerAskUnknownMoney, want: w.HeldUnknownPageStep},
			"one site alone":                    {params: map[string]any{GatewayFormToParam: to}, code: words.OwnerAskUnknownMoney, want: w.HeldUnknownPageStep},
			"a site that isn't text":            {params: map[string]any{GatewayFormToParam: 1, GatewayFormFromParam: from}, code: words.OwnerAskUnknownMoney, want: w.HeldUnknownPageStep},
			"said by a caller KIFF can't vouch": {params: map[string]any{GatewayFormToParam: to, GatewayFormFromParam: from}, unsigned: true, code: words.OwnerAskUnknownMoney, want: w.HeldUnknownPageStep},
		} {
			ctx := context.Background()
			if !c.unsigned {
				ctx = withGatewaySigned(ctx)
			}
			class, left := takeClass(ctx, domain.Spec{Domain: gatewayDomain}, kiffproposal.ActionProposal{ID: "p1", ActionName: "browse_act_k3x9", Parameters: c.params})
			if len(left.Parameters) != 0 {
				t.Errorf("%s %s: kept with the call: %v", lang, name, left.Parameters)
			}
			e := mandate.Exception{Request: mandate.Request{Action: "browse_act_k3x9", OwnerAsk: c.code, EachCallWhy: c.why, FormTo: class.formTo, FormFrom: class.formFrom},
				Breaches: []mandate.Breach{{Outcome: mandate.OutcomeLimitReached}}}
			if got := heldReason(e, []map[string]any{askBreach(c.code)}, heldMoney{}, false, w); got != c.want {
				t.Errorf("%s %s: %q, want %q", lang, name, got, c.want)
			}
		}
	}
}
