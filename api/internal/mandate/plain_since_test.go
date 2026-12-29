package mandate_test

import (
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
)

// Invariant: a call that KIFF has come to tell is a plain change asks on each Card signed before that said its tool's calls ask
// Category: authority
// Attack: a booking runs under a Card whose page said "asks you each time", signed the week before, whether or not it opened the tool
// Refused: it waits for its owner; on a Card signed since, or one whose count let such calls run, it goes
func TestAPlainCallAsksOnTheCardsSignedBeforeKIFFCouldTell(t *testing.T) {
	told := base.Add(-time.Hour)
	card := func(signed time.Time, count int64, opens ...mandate.Opening) mandate.Mandate {
		m := spendMandate(500000)
		m.OnExceed, m.SignedAt = mandate.OnExceedOwner, signed
		m.Aggregates = nil
		if count > 0 {
			m.Aggregates = []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: count, Window: mandate.WindowCalendarDay}}
		}
		m.Grants[0].PerAction, m.Grants[0].Opens = nil, opens
		return m
	}
	before, after, open := told.Add(-time.Hour), told.Add(time.Minute), mandate.Opening{Class: mandate.ClassIrreversible}
	call := k4Req(mandate.ClassWrite, nil)
	since := call
	since.PlainSince = told
	second := card(before, 0, open)
	second.ID = "beside"
	for name, c := range map[string]struct {
		cards []mandate.Mandate
		call  mandate.Request
		asks  bool
	}{
		"signed before":                      {[]mandate.Mandate{card(before, 0, open)}, since, true},
		"signed before, and nothing opened":  {[]mandate.Mandate{card(before, 0)}, since, true},
		"signed before, its count lets them": {[]mandate.Mandate{card(before, 50, open)}, since, false},
		"signed since":                       {[]mandate.Mandate{card(after, 0, open)}, since, false},
		"signed since, one before beside it": {[]mandate.Mandate{card(after, 0, open), second}, since, true},
		"nobody knows when":                  {[]mandate.Mandate{card(time.Time{}, 0, open)}, since, true},
		"KIFF always could":                  {[]mandate.Mandate{card(before, 0, open)}, call, false},
	} {
		if got := mandate.CardsAnswer(c.cards, c.call, base); (got.OwnerAsk != "") != c.asks {
			t.Errorf("%s: asks %q", name, got.OwnerAsk)
		}
	}
}
