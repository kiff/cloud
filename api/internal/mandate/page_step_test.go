package mandate

import (
	"testing"
	"time"

	"github.com/kiff/cloud/contract"
)

// Invariant: a search on a page goes by itself only where each Card in force for it opens the search, and no other tool can be opened so
// Category: authority
// Attack: one Card that opens it lets the call by beside another that doesn't; a tool that sends mail is opened by "search"
func TestASearchGoesOnlyWhereEachCardOpensIt(t *testing.T) {
	now := time.Date(2026, 12, 27, 9, 0, 0, 0, time.UTC)
	card := func(id, action string, opens ...Opening) Mandate {
		return Mandate{ID: id, TenantID: "t1", Subject: "rae", Domain: "gateway", OnExceed: OnExceedOwner, ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour), Aggregates: []Aggregate{KIFFGuard()},
			Grants: []Grant{{Action: action, Opens: append([]Opening{{Class: ClassIrreversible}}, opens...)}}}
	}
	search := Opening{Class: ClassIrreversible, Argument: contract.ClassArgStep, Value: contract.StepSearch}
	const page = "browse_act_k3x9"
	with, without, other := card("a", page, search), card("b", page), card("c", "read_mail")
	ended := without
	ended.ValidUntil = now.Add(-time.Minute)
	for name, c := range map[string]struct {
		cards      []Mandate
		step       string
		goes, held bool
	}{
		"each opens it":                    {[]Mandate{with, card("d", page, search)}, contract.StepSearch, true, true},
		"one doesn't":                      {[]Mandate{with, without}, contract.StepSearch, false, true},
		"one doesn't, the other way round": {[]Mandate{without, with}, contract.StepSearch, false, true},
		"one that has ended doesn't":       {[]Mandate{with, ended}, contract.StepSearch, true, true},
		"another tool's Card beside it":    {[]Mandate{with, other}, contract.StepSearch, true, true},
		"none opens it":                    {[]Mandate{without}, contract.StepSearch, false, false},
		"another step":                     {[]Mandate{with}, "", false, true},
		"a scroll":                         {[]Mandate{with}, contract.StepScroll, true, true},
	} {
		goes, held := PageStep(c.cards, Request{Subject: "rae", Domain: "gateway", Action: page, ClassArgs: map[string]string{contract.ClassArgStep: c.step}}, now)
		if goes != c.goes || held != c.held {
			t.Errorf("%s: goes %v, held %v; want %v, %v", name, goes, held, c.goes, c.held)
		}
	}
	if err := validateOpens(page, with.Grants[0].Opens); err != nil {
		t.Errorf("the page tool's own search: %v", err)
	}
	for name, m := range map[string]Mandate{
		"another tool":             card("a", "outlook_send_mail", search),
		"a name that only begins":  card("a", "browse_actor", search),
		"a scroll, opened":         card("a", page, Opening{Class: ClassIrreversible, Argument: contract.ClassArgStep, Value: contract.StepScroll}),
		"a step nobody knows":      card("a", page, Opening{Class: ClassIrreversible, Argument: contract.ClassArgStep, Value: "click"}),
		"the search, as a payment": card("a", page, Opening{Class: ClassMoney, Argument: contract.ClassArgStep, Value: contract.StepSearch}),
	} {
		if validateOpens(m.Grants[0].Action, m.Grants[0].Opens) == nil {
			t.Errorf("%s: a Card that opens it is taken", name)
		}
	}
}
