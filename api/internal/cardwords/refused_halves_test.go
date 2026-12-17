package cardwords

import (
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/words"
)

// A Card that refuses past its limits says what happens past each figure, as
// one that asks does: a bare limit would leave the owner to guess. In every
// language, each grant line with a cap ends with MoreRefused and each total
// with ThenRefused; a count of 0 for some actions stays EachCallRefused alone,
// and a Card that refuses every call stays its names and one line.
func TestNoFigureLineLacksItsPastHalf(t *testing.T) {
	langs := []words.Lang{words.EN, words.DE, words.FR, words.ES, words.IT, words.PT, words.NL, words.PL, "pt-BR"}
	for tag := range words.EmailMore {
		if words.EmailGroupComplete(words.Lang(tag), "cardlines") {
			langs = append(langs, words.Lang(tag))
		}
	}
	if len(langs) < 44 {
		t.Fatalf("%d languages with Card lines, want 44", len(langs))
	}
	c := Card{OnExceed: "refuse",
		Grants: []Grant{
			{Action: "create_refund", Title: "Refund a payment", PerAction: []PerAction{{Quantity: "sum(amount)", Max: 4000, Unit: "EUR", Scale: 2}}},
			{Action: "send_note", Title: "Send a note", PerAction: []PerAction{{Quantity: "count", Max: 3}}},
			{Action: "get_order", Title: "Look up an order"},
		},
		Aggregates: []Aggregate{
			{Quantity: "sum(amount)", Limit: 30000, Window: "calendar_day", Unit: "EUR", Scale: 2},
			{Quantity: "count", Limit: 20, Window: "calendar_day"},
			{Quantity: "count", Limit: 3, Window: "calendar_day", Actions: []string{"create_refund"}},
			{Quantity: "count", Limit: 0, Window: "calendar_day", Actions: []string{"get_order"}},
		},
	}
	for _, l := range langs {
		w := words.Of(l)
		got, err := Lines(c, nil, w)
		if err != nil {
			t.Fatalf("%s: %v", l, err)
		}
		if len(got) != 7 {
			t.Fatalf("%s: %d lines %q, want 7", l, len(got), got)
		}
		for i, half := range []string{w.MoreRefused, w.MoreRefused, "", w.ThenRefused, w.ThenRefused, w.ThenRefused, w.EachCallRefused} {
			if half != "" && !strings.HasSuffix(got[i], half) {
				t.Errorf("%s: %q doesn't end with %q", l, got[i], half)
			}
		}
		if got[2] != "Look up an order" {
			t.Errorf("%s: a grant with no cap reads %q", l, got[2])
		}
		last := c.Aggregates[3]
		if want := labelled(actionNames(c, last.Actions, nil, w), w.EachCallRefused, w); !slices.Contains(got, want) {
			t.Errorf("%s: no %q in %q", l, want, got)
		}
		for _, line := range got {
			if strings.Contains(line, w.MoreAsksFirst) || strings.Contains(line, w.ThenAsks) {
				t.Errorf("%s: a refusing Card asks: %q", l, line)
			}
		}
	}
	// Refusing every call, the Card names its grants and says so once.
	every := Card{OnExceed: "refuse", Grants: c.Grants[:1], Aggregates: []Aggregate{{Quantity: "count", Limit: 0, Window: "calendar_day"}}}
	if got, _ := Lines(every, nil, words.Of(words.EN)); !slices.Equal(got, []string{"Refund a payment", "Each call is refused"}) {
		t.Errorf("refused every call: %q", got)
	}
}
