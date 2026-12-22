package cardwords

import (
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// mostCard is a Card that opens money for a refund capped at perCall a call
// and counts calls calls a day, with the aggregates given after it.
func mostCard(perCall int64, aggs ...Aggregate) Card {
	return Card{OnExceed: string(mandate.OnExceedOwner), Grants: []Grant{{Action: "refund", Title: "Refund",
		PerAction: []PerAction{{Quantity: "sum(amount_cents)", Max: perCall, Unit: "EUR", Scale: 2}},
		Opens:     []Opening{{Class: mandate.ClassMoney}}, Amount: "amount_cents"}}, Aggregates: aggs}
}

// Invariant: a Card whose money is bounded by a count of its calls and a cap on each money call says the most money
// that lets it move in the count's window, in money, on the line after the count, in the reader's language
// Category: authority
// Attack: "up to €5 each, 10 a day" signed as a bound the owner never sees in money, or a maximum said for KIFF's own
// ceiling, a count per item, a count of 0, caps in two currencies, or a cap on a number that isn't the amount
// Refused: the line is drawn after an owner's count of all calls only, as the count's limit times the largest per-call
// sum on the tool's amount argument among the money grants, and never otherwise (a cap on a side number, or a tool
// whose amount argument isn't stored, says none)
func TestACountsMoneyMaximumIsSaid(t *testing.T) {
	day := Aggregate{Quantity: "count", Limit: 10, Window: "calendar_day"}
	got, err := Lines(mostCard(500, day), nil, en)
	if err != nil {
		t.Fatal(err)
	}
	want := "so at most " + Money(5000, "EUR", 2, en) + " in total a day"
	i := slices.Index(got, "10 calls a day, then it asks you")
	if i < 0 || i+1 >= len(got) || got[i+1] != want {
		t.Errorf("en: %q, want %q after the count", got, want)
	}

	for l, prefix := range map[words.Lang]string{"ja": "つまり上限：", "ar": "أي بحدّ أقصى "} {
		w := words.Of(l)
		got, err := Lines(mostCard(500, day), nil, w)
		if err != nil {
			t.Fatal(err)
		}
		want := prefix + Money(5000, "EUR", 2, w) + " " + w.WindowAmount["calendar_day"]
		if !slices.Contains(got, want) {
			t.Errorf("%s: %q, want %q", l, got, want)
		}
	}

	// The largest cap among the money grants sets it.
	two := mostCard(500, day)
	two.Grants = append(two.Grants, Grant{Action: "payout", PerAction: []PerAction{{Quantity: "sum(amount_cents)", Max: 800, Unit: "EUR", Scale: 2}},
		Opens: []Opening{{Class: mandate.ClassMoney}}, Amount: "amount_cents"})
	if got, _ := Lines(two, nil, en); !slices.Contains(got, "so at most "+Money(8000, "EUR", 2, en)+" in total a day") {
		t.Errorf("two money grants: %q", got)
	}

	none := map[string]Card{
		"KIFF's own ceiling": mostCard(500, Aggregate{Quantity: "count", Limit: 10, Window: "calendar_day", Origin: string(mandate.OriginGuard)}),
		"a count per item":   mostCard(500, Aggregate{Quantity: "count", Limit: 10, Window: "calendar_day", Per: "invoice"}),
		"a count of 0":       mostCard(500, Aggregate{Quantity: "count", Limit: 0, Window: "calendar_day"}),
		"a sum total":        mostCard(500, Aggregate{Quantity: "sum(amount_cents)", Limit: 5000, Window: "calendar_day", Unit: "EUR", Scale: 2}),
		"no money cap":       mostCard(0, day),
		"a grant opening no money": func() Card {
			c := mostCard(500, day)
			c.Grants[0].Opens = []Opening{{Class: mandate.ClassDelete}}
			return c
		}(),
		"a cap on a side number": func() Card {
			c := mostCard(500, day)
			c.Grants[0].PerAction[0].Quantity = "sum(fee_cents)"
			return c
		}(),
		"a tool with no amount argument stored": func() Card { c := mostCard(500, day); c.Grants[0].Amount = ""; return c }(),
		"caps in two currencies": func() Card {
			c := mostCard(500, day)
			c.Grants = append(c.Grants, Grant{Action: "payout", PerAction: []PerAction{{Quantity: "sum(amount_cents)", Max: 800, Unit: "USD", Scale: 2}},
				Opens: []Opening{{Class: mandate.ClassMoney}}, Amount: "amount_cents"})
			return c
		}(),
	}
	// KIFF's own ceiling is never drawn as a count (Lines says it in words
	// with no figure), and moneyMost never says a maximum for it either.
	if _, _, _, ok := moneyMost(mostCard(500), none["KIFF's own ceiling"].Aggregates[0]); ok {
		t.Error("a maximum for KIFF's own ceiling")
	}
	for name, c := range none {
		got, err := Lines(c, nil, en)
		if err != nil {
			t.Fatal(name, err)
		}
		for _, line := range got {
			if strings.HasPrefix(line, "so at most") {
				t.Errorf("%s: %q", name, got)
			}
		}
	}
}

// Invariant: every language KIFF writes a Card's lines in says the money maximum in its own words
// Category: authority
// Attack: a language that writes the Card in its words but falls back to English, or to nothing, for the maximum
// Refused: each of the eight and each language with Card lines has its own AtMost that carries the total
func TestTheMoneyMaximumIsWordedInEveryCardLanguage(t *testing.T) {
	langs := []words.Lang{words.DE, words.FR, words.ES, words.IT, words.PT, words.NL, words.PL}
	for tag, lines := range words.EmailMore {
		if _, ok := lines["ThenAsks"]; ok {
			langs = append(langs, words.Lang(tag))
		}
	}
	if len(langs) != 7+35 {
		t.Errorf("%d languages with Card lines besides English, want 42", len(langs))
	}
	english := en.AtMost("TOTAL")
	for _, l := range langs {
		got := words.Of(l).AtMost("TOTAL")
		if !strings.Contains(got, "TOTAL") || got == english || strings.TrimSpace(strings.ReplaceAll(got, "TOTAL", "")) == "" {
			t.Errorf("%s: %q", l, got)
		}
	}
}

// Invariant: on a grant that opens money, a per-call cap reads as a cap on the money only when it's on the call's
// amount; a cap on any other number names what it caps and never says more asks first
// Category: authority
// Attack: "Refund: up to €5 each; more asks you first" drawn for a cap on a fee, while the refund's amount is uncapped
// and KIFF asks on every call, so the owner signs a money figure that bounds nothing
// Refused: the side cap reads "fee_cents up to €5 each", with no "more asks first", and so does any cap when the tool's
// amount argument isn't known
func TestACapOnASideNumberNamesWhatItCaps(t *testing.T) {
	for name, c := range map[string]struct {
		amount, quantity, want string
	}{
		"the amount":           {"amount_cents", "sum(amount_cents)", "Refund: up to " + Money(500, "EUR", 2, en) + " each; more asks you first"},
		"a fee":                {"amount_cents", "sum(fee_cents)", "Refund: fee_cents up to " + Money(500, "EUR", 2, en) + " each"},
		"no amount argument":   {"", "sum(amount_cents)", "Refund: amount_cents up to " + Money(500, "EUR", 2, en) + " each"},
		"the amount, any case": {"Amount_Cents", "sum(amount_cents)", "Refund: up to " + Money(500, "EUR", 2, en) + " each; more asks you first"},
	} {
		card := mostCard(500)
		card.Grants[0].Amount = c.amount
		card.Grants[0].PerAction[0].Quantity = c.quantity
		got, err := Lines(card, nil, en)
		if err != nil || len(got) == 0 || got[0] != c.want {
			t.Errorf("%s: %q %v, want %q first", name, got, err, c.want)
		}
	}
	// Both: the side cap goes before "more asks first".
	both := mostCard(500)
	both.Grants[0].PerAction = append(both.Grants[0].PerAction, PerAction{Quantity: "sum(fee_cents)", Max: 100, Unit: "EUR", Scale: 2})
	wantBoth := "Refund: up to " + Money(500, "EUR", 2, en) + " each, fee_cents up to " + Money(100, "EUR", 2, en) + " each; more asks you first"
	if got, _ := Lines(both, nil, en); len(got) == 0 || got[0] != wantBoth {
		t.Errorf("both caps: %q, want %q", got, wantBoth)
	}
	// A grant that opens no money keeps its cap as before.
	plain := mostCard(500)
	plain.Grants[0].Opens = nil
	plain.Grants[0].PerAction[0].Quantity = "sum(fee_cents)"
	if got, _ := Lines(plain, nil, en); len(got) == 0 || got[0] != "Refund: up to "+Money(500, "EUR", 2, en)+" each; more asks you first" {
		t.Errorf("no money opening: %q", got)
	}
}

// Invariant: on a Card that opens money, a total reads as a money total only when it sums the money grants' amount; a
// total on any other number names what it totals
// Category: authority
// Attack: "€50 in total a day, then it asks you" drawn for a total on a fee, while the refunds' amount has no total
// Refused: it reads "fee_cents €50 in total a day, then it asks you", and so does any sum when no money grant's amount
// argument is known; a Card that opens no money keeps its total as before
func TestATotalOnASideNumberNamesWhatItTotals(t *testing.T) {
	total := func(param string) Aggregate {
		return Aggregate{Quantity: "sum(" + param + ")", Limit: 5000, Window: "calendar_day", Unit: "EUR", Scale: 2}
	}
	plain := Money(5000, "EUR", 2, en) + " in total a day, then it asks you"
	for name, c := range map[string]struct {
		card Card
		want string
	}{
		"the amount": {mostCard(500, total("amount_cents")), plain},
		"a fee":      {mostCard(500, total("fee_cents")), "fee_cents " + plain},
		"no amount argument": {func() Card { c := mostCard(500, total("amount_cents")); c.Grants[0].Amount = ""; return c }(),
			"amount_cents " + plain},
		"no money opened": {func() Card { c := mostCard(500, total("fee_cents")); c.Grants[0].Opens = nil; return c }(), plain},
	} {
		got, err := Lines(c.card, nil, en)
		if err != nil || !slices.Contains(got, c.want) {
			t.Errorf("%s: %q %v, want %q", name, got, err, c.want)
		}
	}
}
