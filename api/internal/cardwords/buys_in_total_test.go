package cardwords

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// Invariant: a Card that buys inside a total, with no figure for one purchase, says that first; any other Card's line is as it was
// Category: money, truth of what's signed
// Attack: "Buys up to €200 a purchase without asking you" of somebody who gave a week's total and no figure for one; or a Card signed
// before, with a figure of its own, that reads another way
// Refused: the total's own sentence, once; what's never paid for one keeps the line of a figure for each
func TestABudgetWithNoFigureForOneIsSaidFirst(t *testing.T) {
	w := words.Of(words.EN)
	paris, _ := time.LoadLocation("Europe/Paris")
	above := func(change func(*Purchase)) Purchase {
		p := Purchase{Mode: mandate.PurchaseAsksAbove, Currency: "EUR", Categories: []string{"book_stores"}, Zone: paris}
		change(&p)
		return p
	}
	for name, c := range map[string]struct {
		p     Purchase
		first string
		// has are the terms of its limits, whole.
		has []string
	}{
		"a week": {above(func(p *Purchase) { p.AloneUpTo, p.PerWeek = 20000, 20000 }), "Buys by itself up to €200 in any 7 days, with no limit for each purchase", nil},
		"a month, and a count": {above(func(p *Purchase) { p.AloneUpTo, p.PerMonth, p.PerDayCount = 20000, 20000, 3 }), "Buys by itself up to €200 in any 30 days, with no limit for each purchase",
			[]string{"3 purchases a day, Paris time"}},
		"a day, whose place is said": {above(func(p *Purchase) { p.AloneUpTo, p.PerDay, p.PerWeek = 5000, 5000, 20000 }), "Buys by itself up to €50 a day, with no limit for each purchase",
			[]string{"up to €50 a day, Paris time", "up to €200 in any 7 days"}},
		"and never one over €50":     {above(func(p *Purchase) { p.AloneUpTo, p.PerPurchase, p.PerWeek = 5000, 5000, 20000 }), "Buys up to €50 a purchase without asking you", []string{"up to €200 in any 7 days"}},
		"signed with its own figure": {above(func(p *Purchase) { p.AloneUpTo, p.PerWeek = 3000, 20000 }), "Buys up to €30 a purchase without asking you", []string{"up to €200 in any 7 days"}},
		"by a count and a figure":    {above(func(p *Purchase) { p.AloneUpTo, p.PerDayCount = 3000, 3 }), "Buys up to €30 a purchase without asking you", []string{"3 purchases a day, Paris time"}},
		"what it has bought by now":  {above(func(p *Purchase) { p.AloneUpTo, p.PerWeek, p.Bought = 20000, 20000, &Bought{Week: 15000} }), "Buys by itself up to €200 in any 7 days, with no limit for each purchase", []string{"Already counted: €150 of €200"}},
		"all of it bought":           {above(func(p *Purchase) { p.AloneUpTo, p.PerWeek, p.Bought = 20000, 20000, &Bought{Week: 20000} }), "Buys by itself up to €200 in any 7 days, with no limit for each purchase", []string{"Already counted: €200 of €200, so you're asked before the next purchase"}},
	} {
		terms, err := PurchaseTerms(c.p, w)
		if err != nil {
			t.Fatal(err)
		}
		var limits []string
		for _, one := range terms {
			if one.Kind == TermLimit {
				limits = append(limits, one.Words)
			}
			if one.Folded {
				t.Errorf("%s: %q is folded", name, one.Words)
			}
		}
		if terms[0].Words != c.first || terms[0].Kind != TermBuys || !slices.Equal(limits, c.has) {
			t.Errorf("%s:\n first %q\n want  %q\n limits %q\n want   %q", name, terms[0].Words, c.first, strings.Join(limits, " | "), strings.Join(c.has, " | "))
		}
		if !slices.ContainsFunc(terms, func(one Term) bool { return one.Words == w.PurchasePastAsks }) {
			t.Errorf("%s: nothing says that past it asks", name)
		}
	}
}
