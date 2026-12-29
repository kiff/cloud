package cardwords

import (
	"slices"
	"strings"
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

// Invariant: a line that says that more asks is marked so, and no other is
// Category: truth
// Attack: a taf that refunds up to a figure by itself reads as one that nothing of asks, since its one line goes ahead
// Refused: the mark on a figure past which calls are refused, on KIFF's own stop, and on a line with no figure
func TestALineSaysThatPastItsFigureItAsks(t *testing.T) {
	en := words.Of(words.EN)
	each := Grant{Action: "refund_charge", PerAction: []PerAction{{Quantity: "sum(amount)", Max: 2000, Unit: "EUR", Scale: 2}}}
	day := Aggregate{Quantity: "count", Limit: 20, Window: "calendar_day"}
	own := Aggregate{Quantity: "count", Limit: 10000, Window: "calendar_day", Origin: string(mandate.OriginGuard)}
	buys := Grant{Action: "buy", Purchase: &Purchase{Mode: mandate.PurchaseAsksAbove, Currency: "EUR", AloneUpTo: 3000, PerPurchase: 3000}}
	for name, c := range map[string]struct {
		card Card
		want int
	}{
		"a figure and a total, and it asks":    {Card{OnExceed: mandate.OnExceedOwner, Grants: []Grant{each}, Aggregates: []Aggregate{day, own}}, 2},
		"a figure and a total, and it refuses": {Card{OnExceed: mandate.OnExceedRefuse, Grants: []Grant{each}, Aggregates: []Aggregate{day}}, 0},
		"KIFF's own stop alone":                {Card{OnExceed: mandate.OnExceedOwner, Grants: []Grant{{Action: "read_charge"}}, Aggregates: []Aggregate{own}}, 0},
		"it buys alone up to a figure":         {Card{OnExceed: mandate.OnExceedRefuse, Grants: []Grant{buys}}, 1},
	} {
		said, err := Say(c.card, nil, en)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		n := 0
		for _, l := range said {
			if l.AsksPast {
				n++
			}
			if l.Total > 0 || len(l.Terms) == 0 {
				if says := strings.Contains(l.Words, en.MoreAsksFirst) || strings.HasSuffix(l.Words, en.ThenAsks); says != l.AsksPast {
					t.Errorf("%s: %q is marked %v", name, l.Words, l.AsksPast)
				}
			}
		}
		if n != c.want {
			t.Errorf("%s: %d lines are marked, want %d: %+v", name, n, c.want, said)
		}
	}
}
