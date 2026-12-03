package handlers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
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
	perCall := func(max int64) []mandate.PerActionLimit {
		return []mandate.PerActionLimit{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Max: max}}
	}
	card := func(per []mandate.PerActionLimit, aggs ...mandate.Aggregate) mandate.Mandate {
		return mandate.Mandate{ID: "card-1", Domain: "billing", Environment: "prod",
			Grants: []mandate.Grant{{Action: "REFUND_PAYMENT", PerAction: per}}, Aggregates: aggs}
	}
	guard := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: mandate.GuardLimit,
		Window: mandate.WindowCalendarDay, Origin: mandate.OriginGuard}
	owner := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 20, Window: mandate.WindowCalendarDay}
	perInvoice := func(limit int64) mandate.Aggregate {
		return mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount, Per: "invoice"}, Limit: limit, Window: mandate.WindowCalendarDay}
	}
	eur := map[string]domain.ParameterSpec{"amount_cents": {Name: "amount_cents", Unit: "EUR", Scale: 2}}
	none := map[string]domain.ParameterSpec{}
	titles := map[string]string{"REFUND_PAYMENT": "refund"}

	for _, c := range []struct {
		name      string
		cur, next mandate.Mandate
		// was and now are the units the Card in force and the new Card declare.
		was, now map[string]domain.ParameterSpec
		lang     words.Lang
		want     []string
	}{
		{"a money total raised", card(nil, sum(30_000, mandate.WindowCalendarDay)), card(nil, sum(50_000, mandate.WindowCalendarDay)), eur, eur, words.EN,
			[]string{"Raises a limit: €300 in total a day → €500 in total a day"}},
		{"a money total removed", card(nil, sum(30_000, mandate.WindowCalendarDay)), card(nil), eur, eur, words.EN,
			[]string{"Removes a limit: €300 in total a day"}},
		{"a money total's period", card(nil, sum(30_000, mandate.WindowRollingWeek)), card(nil, sum(30_000, mandate.WindowCalendarDay)), eur, eur, words.EN,
			[]string{"Changes a limit's period: €300 in any 7 days → €300 in total a day"}},
		// The figure removed is the Card in force's: the new Card's tools no longer declare it.
		{"a money total removed with the tool that declared it", card(nil, sum(30_000, mandate.WindowCalendarDay)), card(nil), eur, none, words.EN,
			[]string{"Removes a limit: €300 in total a day"}},
		{"KIFF's ceiling removed", card(nil, owner, guard), card(nil, owner), eur, eur, words.EN,
			[]string{"Removes KIFF's safety ceiling: 10,000 calls a day"}},
		{"KIFF's ceiling made the owner's", card(nil, owner, guard), card(nil, owner, mandate.Aggregate{Quantity: guard.Quantity, Limit: guard.Limit, Window: guard.Window}), eur, eur, words.EN,
			[]string{"Makes KIFF's safety ceiling your own limit: 10,000 calls a day"}},
		{"a per-item total raised", card(nil, perInvoice(3)), card(nil, perInvoice(12)), eur, eur, words.EN,
			[]string{"Raises a limit: 3 calls a day for each invoice → 12 calls a day for each invoice"}},
		{"a per-call limit raised", card(perCall(15_000)), card(perCall(32_000)), eur, eur, words.EN,
			[]string{"Raises a limit on refund: up to €150 each → up to €320 each"}},
		{"a per-call limit removed", card(perCall(15_000)), card(nil), eur, eur, words.EN,
			[]string{"Removes a limit on refund: up to €150 each"}},
		{"a money total raised, in German", card(nil, sum(12_550, mandate.WindowCalendarDay)), card(nil, sum(30_075, mandate.WindowCalendarDay)), eur, eur, words.DE,
			[]string{"Erhöht ein Limit: 125,50 € insgesamt pro Tag → 300,75 € insgesamt pro Tag"}},
		{"a per-call limit raised, in French", card(perCall(1_250)), card(perCall(2_000)), eur, eur, words.FR,
			[]string{"Relève une limite sur refund : jusqu'à 12,50\u00a0€ par appel → jusqu'à 20\u00a0€ par appel"}},
	} {
		ws := mandate.Widens(&c.cur, c.next)
		if len(ws) == 0 {
			t.Fatalf("%s: no widening", c.name)
		}
		// Every figure either Card holds, as mandate writes it: none may show.
		var raw []string
		for _, m := range []mandate.Mandate{c.cur, c.next} {
			for _, a := range m.Aggregates {
				raw = append(raw, strconv.FormatInt(a.Limit, 10))
			}
			for _, g := range m.Grants {
				for _, p := range g.PerAction {
					raw = append(raw, strconv.FormatInt(p.Max, 10))
				}
			}
		}
		wd := wordsIn(string(c.lang))
		var got []string
		for _, w := range ws {
			format, args, ok := limitLine(cardWidening{Card: "card-1", Widening: w}, c.was, c.now, titles, wd)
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
			got = append(got, line)
			for _, bad := range append([]string{"sum(", "count", "amount_cents", "REFUND_PAYMENT", "no currency"}, raw...) {
				if bad == "3" || bad == "12" || bad == "20" {
					continue // a count's own figure reads as itself
				}
				if strings.Contains(line, bad) {
					t.Errorf("%s: %q holds %q", c.name, line, bad)
				}
			}
		}
		t.Logf("%s: %q", c.name, got)
		if c.want != nil && !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}

	// A line whose arguments aren't what its format says isn't said at all.
	for _, w := range []mandate.Widening{
		{Kind: "per_action", Format: "Raises the limit on %s for each %s from %d to %d", Args: []any{"sum(amount_cents)", "REFUND_PAYMENT", "15000", int64(32_000)}},
		{Kind: "per_action", Format: "Removes the limit of %d on %s for each %s", Args: []any{15_000, "sum(amount_cents)", "REFUND_PAYMENT"}},
		{Kind: "per_action", Format: "Removes the limit of %d on %s for each %s", Args: []any{int64(15_000), "sum(amount_cents)"}},
		{Kind: "aggregate", Format: "Raises the limit on %s %s from %d to %d"},
	} {
		if format, args, ok := limitLine(cardWidening{Widening: w}, eur, eur, titles, wordsIn("en")); ok {
			t.Errorf("%v is said as %q", w.Args, fmt.Sprintf(format, args...))
		}
	}
}

// brokenDomains can't read any domain.
type brokenDomains struct{ domain.Source }

func (brokenDomains) LoadByDomain(context.Context, string, string) (domain.TenantDomain, error) {
	return domain.TenantDomain{}, errors.New("domains unreadable")
}

// Invariant: a limit line is said with its tools' units or not reworded at all; a Card whose domain is gone keeps mandate's line.
// Category: words
// Attack: the tools can't be read, so €300 reads as "30,000 (no currency)" behind the fingerprint; or a deleted domain makes every change to its Card fail
// Refused: a line worded without its tools' units
func TestLimitLinesNeedTheirTools(t *testing.T) {
	cur := mandate.Mandate{ID: "card-1", Domain: "billing", Environment: "prod", Grants: []mandate.Grant{{Action: "REFUND_PAYMENT"}},
		Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Limit: 30_000, Window: mandate.WindowCalendarDay}}}
	next := cur
	next.Aggregates = nil
	changes := func() []cardWidening {
		var out []cardWidening
		for _, w := range mandate.Widens(&cur, next) {
			out = append(out, cardWidening{Card: cur.ID, Widening: w, inForce: &cur, next: &next})
		}
		return out
	}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	gone := &MandatesHandler{domains: domain.NewMemorySource(), logger: slog.New(slog.DiscardHandler)}
	ws, err := gone.limitWords(r, "t1", changes())
	if err != nil || len(ws) != 1 || ws[0].Words != "Removes the limit of 30000 on sum(amount_cents) each day" {
		t.Fatalf("a deleted domain: %v %+v", err, ws)
	}
	broken := &MandatesHandler{domains: brokenDomains{}, logger: slog.New(slog.DiscardHandler)}
	if ws, err := broken.limitWords(r, "t1", changes()); err == nil {
		t.Fatalf("unreadable tools said the line: %+v", ws)
	}
}
