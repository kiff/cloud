package handlers

import (
	"fmt"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// Invariant: a Card change's limit lines say a limit as the Card's own lines do: money in its unit, counts as calls, tools by title.
// Category: words
// Attack: a change raising a €150 refund limit to €320 reads "from 15000 to 32000" on sum(amount_cents), so the owner signs a figure they can't read
// Refused: any limit line holding a raw quantity, a minor-unit figure or a tool id
func TestLimitLinesSayTheCardsOwnWords(t *testing.T) {
	sum := func(limit int64, w mandate.Window) mandate.Aggregate {
		return mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Limit: limit, Window: w}
	}
	card := func(aggs ...mandate.Aggregate) mandate.Mandate {
		return mandate.Mandate{ID: "card-1", Domain: "billing", Environment: "prod",
			Grants: []mandate.Grant{{Action: "REFUND_PAYMENT"}}, Aggregates: aggs}
	}
	guard := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: mandate.GuardLimit,
		Window: mandate.WindowCalendarDay, Origin: mandate.OriginGuard}
	owner := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 20, Window: mandate.WindowCalendarDay}
	units := map[string]domain.ParameterSpec{"amount_cents": {Name: "amount_cents", Unit: "EUR", Scale: 2}}
	titles := map[string]string{"REFUND_PAYMENT": "refund"}

	for _, c := range []struct {
		name      string
		cur, next mandate.Mandate
		lang      words.Lang
		want      string
	}{
		{"a money total raised", card(sum(30_000, mandate.WindowCalendarDay)), card(sum(50_000, mandate.WindowCalendarDay)), words.EN,
			"Raises a limit: €300 in total a day → €500 in total a day"},
		{"a money total removed", card(sum(30_000, mandate.WindowCalendarDay)), card(), words.EN,
			"Removes a limit: €300 in total a day"},
		{"a money total's period", card(sum(30_000, mandate.WindowRollingWeek)), card(sum(30_000, mandate.WindowCalendarDay)), words.EN,
			"Changes a limit's period: €300 in any 7 days → €300 in total a day"},
		{"KIFF's ceiling removed", card(owner, guard), card(owner), words.EN,
			"Removes KIFF's safety ceiling: 10,000 calls a day"},
		{"KIFF's ceiling made the owner's", card(owner, guard), card(owner, mandate.Aggregate{Quantity: guard.Quantity, Limit: guard.Limit, Window: guard.Window}), words.EN,
			"Makes KIFF's safety ceiling your own limit: 10,000 calls a day"},
		{"a money total raised, in German", card(sum(30_000, mandate.WindowCalendarDay)), card(sum(50_000, mandate.WindowCalendarDay)), words.DE,
			"Erhöht ein Limit: 300\u00a0€ insgesamt pro Tag → 500\u00a0€ insgesamt pro Tag"},
	} {
		ws := mandate.Widens(&c.cur, c.next)
		if len(ws) == 0 {
			t.Fatalf("%s: no widening", c.name)
		}
		wd := wordsIn(string(c.lang))
		for _, w := range ws {
			format, args, ok := limitLine(cardWidening{Card: "card-1", Widening: w}, units, titles, wd)
			if !ok {
				t.Fatalf("%s: %q isn't said as a limit line", c.name, w.Words)
			}
			line := fmt.Sprintf(format, args...)
			if c.lang != words.EN {
				s, ok := words.WideningIn(c.lang, format, args)
				if !ok {
					t.Fatalf("%s: no %s wording for %q", c.name, c.lang, format)
				}
				line = s
			}
			t.Logf("%s: %s", c.name, line)
			for _, raw := range []string{"sum(", "count", "amount_cents", "REFUND_PAYMENT", "30000", "50000", "10000"} {
				if strings.Contains(line, raw) {
					t.Errorf("%s: %q holds %q", c.name, line, raw)
				}
			}
			if c.want != "" && line != c.want && len(ws) == 1 {
				t.Errorf("%s: %q, want %q", c.name, line, c.want)
			}
		}
	}
}
