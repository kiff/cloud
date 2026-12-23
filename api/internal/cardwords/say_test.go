package cardwords

import (
	"slices"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// Invariant: each of a Card's lines is a term its person reads, but for the few the lines by kind say already
// Category: authority
// Attack: money opens for one currency alone, or KIFF stops a taf that runs away, and the person reads neither, since nobody put that line on a list
// Refused: only a tool's bare name, an opening for every call, and "each call asks" or "is refused" are left to the lines by kind
func TestOnlyWhatALineByKindSaysIsLeftToIt(t *testing.T) {
	w := words.Of(words.EN)
	c := Card{OnExceed: mandate.OnExceedOwner,
		Grants: []Grant{
			{Action: "read_mail", Title: "Read mail"},
			{Action: "refund", Title: "Refund", Amount: "amount", PerAction: []PerAction{{Quantity: "sum(amount)", Max: 15000, Unit: "EUR", Scale: 2}},
				Opens: []Opening{{Class: mandate.ClassMoney, Argument: "currency", Value: "EUR"}}},
			{Action: "bin", Title: "Delete an event", Opens: []Opening{{Class: mandate.ClassDelete, EachAsks: true}}},
			{Action: "send", Title: "Send", Resources: &Resources{Parameter: "to", Values: []string{"ana@example.com"}}},
		},
		Aggregates: []Aggregate{
			{Quantity: "sum(amount)", Limit: 200000, Window: "calendar_day", Unit: "EUR", Scale: 2},
			{Quantity: "count", Limit: 0, Window: "calendar_day", Actions: []string{"bin"}},
			{Quantity: "count", Limit: mandate.GuardLimit, Window: "calendar_day", Origin: string(mandate.OriginGuard)},
		}}
	said, err := Say(c, nil, w)
	if err != nil {
		t.Fatal(err)
	}
	var byKind, terms []string
	for _, l := range said {
		if l.ByKind {
			byKind = append(byKind, l.Words)
		} else {
			terms = append(terms, l.Action+": "+l.Words)
		}
	}
	if want := []string{"Read mail", "Delete an event", w.OpensDelete, "Delete an event: " + w.EachCallAsks}; !slices.Equal(byKind, want) {
		t.Errorf("left to the lines by kind:\n%q\nwant\n%q", byKind, want)
	}
	want := []string{"refund: Refund: up to €150 each; more asks you first", "refund: " + w.OpensMoney + " · " + w.OnlyWhen("currency", "EUR"),
		"send: Send · only to: ana@example.com", ": €2,000 in total a day, then it asks you", ": " + w.KiffStopAsks, ": " + w.NoAnswerMinutes(10)}
	if !slices.Equal(terms, want) {
		t.Errorf("its terms:\n%q\nwant\n%q", terms, want)
	}
	c.OnExceed, c.Aggregates = "refuse", c.Aggregates[2:]
	if said, _ = Say(c, nil, w); said[len(said)-1].ByKind || said[len(said)-1].Words != w.KiffStopRefused {
		t.Errorf("KIFF's stop on a Card that refuses: %+v", said[len(said)-1])
	}
}
