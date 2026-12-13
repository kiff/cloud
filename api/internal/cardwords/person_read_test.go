package cardwords

import (
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// A read the person signed on a tool no rule knows says so on the Card, and
// says what KIFF does with it: it runs on its own only where the grant opens
// it and the Card counts its calls; anywhere else it asks each time. A read
// below anything but irreversible has no words, so no Card signs it.
// Category: authority
// Attack: a Card lowers an unknown tool to a read in silence, or says it runs on its own when nothing counts it
// Refused: the Card's line names the read, and says it asks each time unless the grant is opened and counted
func TestAPersonsReadIsWordedOnTheCard(t *testing.T) {
	w := words.Of(words.EN)
	g := Grant{Action: "STRIPE_API_DETAILS", Kind: mandate.ClassRead, Class: mandate.ClassIrreversible,
		Opens: []Opening{{Class: mandate.ClassIrreversible}}}
	counted := Card{Grants: []Grant{g}, Aggregates: []Aggregate{{Quantity: "count", Limit: 20, Window: "calendar_day"}}}
	line, err := youSaid(g, "Stripe details", counted, w)
	if err != nil || line != "You said “Stripe details” only reads. It runs on its own, for this job." {
		t.Errorf("opened and counted: %q, %v", line, err)
	}
	for name, c := range map[string]Card{
		"no count":       {Grants: []Grant{g}},
		"count per item": {Grants: []Grant{g}, Aggregates: []Aggregate{{Quantity: "count", Limit: 20, Window: "calendar_day", Per: "customer"}}},
		"a count of 0":   {Grants: []Grant{g}, Aggregates: []Aggregate{{Quantity: "count", Limit: 0, Window: "calendar_day"}}},
	} {
		if line, err := youSaid(g, "Stripe details", c, w); err != nil || line != "You said “Stripe details” only reads. It asks you each time." {
			t.Errorf("%s: %q, %v", name, line, err)
		}
	}
	unopened := g
	unopened.Opens = nil
	if line, _ := youSaid(unopened, "Stripe details", counted, w); line != "You said “Stripe details” only reads. It asks you each time." {
		t.Errorf("not opened: %q", line)
	}
	if !Worded(mandate.ClassRead, mandate.ClassIrreversible) {
		t.Error("a read lowered from irreversible has no words")
	}
	for _, class := range []string{mandate.ClassDelete, mandate.ClassMoney, mandate.ClassWrite} {
		if Worded(mandate.ClassRead, class) {
			t.Errorf("a read lowered from %s has words", class)
		}
	}
	// Every language that says a lowered kind in its own words says a
	// person's read in them too.
	en := words.Of(words.EN).KindYouSaidOnlyReads("X")
	enNoDelete := words.Of(words.EN).KindYouSaidNoDelete("X")
	codes := append([]words.Lang{}, words.All...)
	for code := range words.EmailMore {
		codes = append(codes, words.Lang(code))
	}
	codes = append(codes, "pt-BR")
	for _, code := range codes {
		if code == words.EN || words.Of(code).KindYouSaidNoDelete("X") == enNoDelete {
			continue
		}
		if f := words.Of(code).KindYouSaidOnlyReads; f == nil || f("X") == en {
			t.Errorf("%s says a person's read in English", code)
		}
	}
}
