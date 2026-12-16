package handlers

import (
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
)

// A held money call's approval names what it moves as KIFF's own fields:
// moves {read, minor, currency, scale, text}, read from the call's amount in
// the unit its tool declares. Nothing in it comes from the taf's words, and
// a call that isn't money carries no moves at all.
func TestAHeldMoneyCallNamesWhatItMovesAsKIFFsOwnFields(t *testing.T) {
	held := func(class string, params map[string]int64, unit any) map[string]any {
		e := mandate.Exception{ID: "exc_1", Action: "refund", Breaches: []mandate.Breach{{Outcome: mandate.OutcomeLimitReached}}}
		e.Request.Class = class
		e.Request.Parameters = params
		// The taf's own words name another amount: never read.
		e.Request.TafReason = "Refund €999.00 to the customer"
		e.Request.TafAbout = "Order 42, $5"
		v := map[string]any{}
		if unit != nil {
			v["parameter_units"] = map[string]any{"amount": map[string]any{"unit": unit, "scale": float64(2)}}
		}
		return withHeldWords(v, e, "https://app.kiff.dev", wordsIn(langEN))
	}
	moves := func(t *testing.T, v map[string]any) map[string]any {
		t.Helper()
		m, ok := v["moves"].(map[string]any)
		if !ok {
			t.Fatalf("no moves on a held money call: %#v", v["moves"])
		}
		return m
	}

	t.Run("an amount in a currency is read", func(t *testing.T) {
		v := held(mandate.ClassMoney, map[string]int64{"amount": 2000}, "EUR")
		m := moves(t, v)
		if m["read"] != true || m["minor"] != int64(2000) || m["currency"] != "EUR" || m["scale"] != 2 {
			t.Fatalf("moves = %#v, want read 2000 EUR scale 2", m)
		}
		if m["text"] != v["amount_text"] || m["text"] == "" {
			t.Fatalf("moves.text = %#v, want KIFF's amount_text %#v", m["text"], v["amount_text"])
		}
	})

	t.Run("the currency is the ISO code, whatever case the tool declares", func(t *testing.T) {
		m := moves(t, held(mandate.ClassMoney, map[string]int64{"amount": 1250}, "usd"))
		if m["read"] != true || m["currency"] != "USD" {
			t.Fatalf("moves = %#v, want USD", m)
		}
	})

	t.Run("no amount: not read, and nothing else", func(t *testing.T) {
		// A full refund names only its charge.
		m := moves(t, held(mandate.ClassMoney, nil, nil))
		if m["read"] != false || len(m) != 1 {
			t.Fatalf("moves = %#v, want only read false", m)
		}
	})

	t.Run("an amount that isn't money is not read", func(t *testing.T) {
		for _, unit := range []any{"", "seats", "XXX", "EURO"} {
			m := moves(t, held(mandate.ClassMoney, map[string]int64{"amount": 4500}, unit))
			if m["read"] != false || len(m) != 1 {
				t.Errorf("unit %q: moves = %#v, want only read false", unit, m)
			}
		}
		// A bare number a breach sums has no unit.
		m := moves(t, held(mandate.ClassMoney, map[string]int64{"amount": 4500}, nil))
		if m["read"] != false {
			t.Errorf("a bare number: moves = %#v, want read false", m)
		}
	})

	t.Run("a call that isn't money carries no moves", func(t *testing.T) {
		for _, class := range []string{mandate.ClassIrreversible, ""} {
			if v := held(class, map[string]int64{"amount": 2000}, "EUR"); v["moves"] != nil {
				t.Errorf("class %q: moves = %#v, want none", class, v["moves"])
			}
		}
	})
}
