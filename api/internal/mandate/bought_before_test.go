package mandate

import (
	"slices"
	"testing"
	"time"
)

// Invariant: what counts toward a Card that buys, beside its own, is what an ended Card of the same holder bought by the same tool, in the
// same currency
// Category: money
// Attack: a budget goes and comes back on a Card of its own, and begins at nought; or a Card that still stands, somebody else's, another
// shop's tool or another currency is counted, and a purchase that was given is asked about
func TestWhatEndedCardsBoughtCountsAndNoOthers(t *testing.T) {
	now, over := togetherAt, togetherAt.Add(-time.Hour)
	card := func(id string, change func(*Mandate)) Mandate {
		m := Mandate{ID: id, Subject: "rae", Domain: "gateway", Grants: []Grant{{Action: "pay", Purchase: &PurchaseRule{Mode: PurchaseAsksAbove, Currency: "EUR", AloneUpTo: 10000, PerWeek: 10000}}}}
		if change != nil {
			change(&m)
		}
		return m
	}
	ended := func(m *Mandate) { m.RevokedAt = &over }
	cards := []Mandate{
		card("ended", ended),
		card("ran out", func(m *Mandate) { m.ValidUntil = now }),
		card("stands", nil),
		card("going", nil),
		card("another's", func(m *Mandate) { ended(m); m.Subject = "sam" }),
		card("another tool", func(m *Mandate) { ended(m); m.Grants[0].Action = "pay_two" }),
		card("in dollars", func(m *Mandate) {
			ended(m)
			m.Grants = []Grant{{Action: "pay", Purchase: &PurchaseRule{Currency: "USD"}}}
		}),
		card("by a count", func(m *Mandate) { ended(m); m.Grants = []Grant{{Action: "pay"}} }),
		card("itself", ended),
	}
	got := BoughtBefore(cards, card("itself", nil), "pay", "EUR", func(id string) bool { return id == "going" }, now)
	if want := []string{"ended", "going", "ran out"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	if got := BoughtBefore(cards, card("itself", nil), "pay", "EUR", nil, now); slices.Contains(got, "going") {
		t.Errorf("a Card that stands is counted: %q", got)
	}
}
