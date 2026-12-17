package words

import (
	"slices"
	"strings"
	"testing"
)

// Invariant: each language's domain lines are whole, with exactly the keys the code reads, and every slot a key takes
// Category: truth
// Attack: a language with a missing or misspelled key reads a domain half in English, or shows "{states}" to the person
// Refused: every language has every DomainKeys entry and no other, each slot its English line has, and the eight are all there
func TestDomainLinesAreWhole(t *testing.T) {
	en, ok := DomainLinesOf(EN)
	if !ok {
		t.Fatal("no English domain lines")
	}
	for _, l := range All {
		if _, ok := DomainLinesOf(l); !ok {
			t.Errorf("%s: domain lines not whole", l)
		}
	}
	for _, code := range DomainLanguages() {
		d, ok := DomainLinesOf(Lang(code))
		if !ok {
			t.Errorf("%s: not whole", code)
			continue
		}
		for k := range d {
			if !slices.Contains(DomainKeys, k) && !slices.Contains(DomainCustomKeys, k) {
				t.Errorf("%s: key %q the code never reads", code, k)
			}
		}
		for _, k := range DomainKeys {
			for _, slot := range []string{"{template}", "{lead}", "{states}", "{the}", "{param}", "{amount}", "{role}", "{actions}"} {
				if strings.Contains(en[k], slot) != strings.Contains(d[k], slot) {
					t.Errorf("%s %s: slot %s differs from English", code, k, slot)
				}
			}
		}
	}
}

// Invariant: the refunds domain is named in every language that has domain lines
// Category: truth
// Attack: a language reads the refunds domain with no names, so it can't be shown or signed there
// Refused: card-refund's names are there in each, with every state, action, parameter and role named
func TestTheRefundsDomainIsNamedInEveryDomainLanguage(t *testing.T) {
	for _, code := range DomainLanguages() {
		n, ok := DomainNamesOf(Lang(code), "card-refund")
		if !ok || n.Template == "" || n.Lead == "" || n.The == "" {
			t.Errorf("%s: card-refund unnamed: %+v", code, n)
			continue
		}
		for _, s := range []string{"", "PAID", "PARTIALLY_REFUNDED", "FULLY_REFUNDED"} {
			if n.States[s] == "" {
				t.Errorf("%s: state %q unnamed", code, s)
			}
		}
		for _, a := range []string{"REFUND_ORDER", "ISSUE_CREDIT"} {
			if n.Actions[a] == "" {
				t.Errorf("%s: action %q unnamed", code, a)
			}
		}
		if n.Params["amount_cents"] == "" || n.Roles["support"] == "" || n.Roles["admin"] == "" {
			t.Errorf("%s: a parameter or role unnamed", code)
		}
	}
}

// Invariant: every language that has domain lines words a custom domain too
// Category: truth
// Attack: a language without a custom domain's first lines can't activate a domain its own names cover, or reads one with a blank line
// Refused: each of DomainCustomKeys is set in every domain language
func TestEveryDomainLanguageHasTheCustomLines(t *testing.T) {
	for _, code := range DomainLanguages() {
		d, _ := DomainLinesOf(Lang(code))
		for _, k := range DomainCustomKeys {
			if strings.TrimSpace(d[k]) == "" {
				t.Errorf("%s: %s missing", code, k)
			}
		}
	}
}
