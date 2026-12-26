package handlers

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: a Card with no total is signed only where each of its tools moves money and is capped on the amount it
// moves, as KIFF has the tool, never as the Card claims
// Category: authority
// Attack: a Card that opens money on a plain write, or caps a field that isn't the money the tool moves, or a tool with
// no amount known or no class yet, with no total, hoping the cap reads as a bound
// Refused: 400 in each; 503 where the tools can't be read; the same Card on the money's own amount is taken
func TestACardWithNoTotalIsCappedOnTheMoneyItsToolMoves(t *testing.T) {
	money := tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true, Amount: "amount_cents", AmountUnit: "EUR"}
	with := func(change func(*tooloutcome.ToolClass)) GatewayToolTitles {
		tc := money
		change(&tc)
		return classedTools{"refund": tc}
	}
	for name, row := range map[string]struct {
		tools GatewayToolTitles
		code  int
		says  string
	}{
		"the money's own amount": {with(func(*tooloutcome.ToolClass) {}), http.StatusCreated, ""},
		"a plain write":          {with(func(tc *tooloutcome.ToolClass) { tc.Class = "write" }), http.StatusBadRequest, errNoAggregate},
		"another field":          {with(func(tc *tooloutcome.ToolClass) { tc.Amount = "total_cents" }), http.StatusBadRequest, errNoAggregate},
		"no amount known":        {with(func(tc *tooloutcome.ToolClass) { tc.Amount = "" }), http.StatusBadRequest, errNoAggregate},
		"no class yet":           {classedTools{}, http.StatusBadRequest, errToolsUnclassed},
		"unread":                 {unreadableClasses{}, http.StatusServiceUnavailable, "try again"},
	} {
		r := newDraftRig(t, WithMandatesToolTitles(row.tools))
		c := card("rae-stop", "rae")
		c["aggregates"] = []map[string]any{}
		c["on_exceed"] = mandate.OnExceedRefuse
		for _, g := range c["grants"].([]map[string]any) {
			g["opens"] = []map[string]any{{"class": "money"}}
		}
		code, out := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{c}})
		got, _ := out["error"].(string)
		if code != row.code || !strings.Contains(got, row.says) {
			t.Errorf("%s: %d %q, want %d %q", name, code, got, row.code, row.says)
		}
		// The same Card, not saying what happens past its limit, would be stored as one that asks: never a stop.
		delete(c, "on_exceed")
		if code, out := newDraftRig(t, WithMandatesToolTitles(row.tools)).submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{c}}); code != http.StatusBadRequest {
			t.Errorf("%s, with no on_exceed: %d %v, want refused", name, code, out)
		}
	}
}

// Invariant: a Card with no total says its cap and what a call under it gets: asked where a Card beside it asks,
// refused alone, and nothing about asking where a signed total beside it lets the call run
// Category: honesty
// Attack: "up to €5 each; more is refused" read alone, so the person believes €4 runs
// Refused: the opening's line under it says each call asks, or is refused, and the gate served says the same, on a Card
// in force and on a draft of the pair
func TestAStopsLinesSayWhatACallUnderItGets(t *testing.T) {
	now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	en := wordsIn("en")
	classes, card := homeBesideWorld(now)
	capped := func(max int64) mandate.Grant {
		g := refundGrant()
		g.Opens[0].Within = true
		g.PerAction = []mandate.PerActionLimit{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Max: max}}
		return g
	}
	open := refundGrant()
	open.Opens[0].Within = true
	never := card("stop", mandate.OnExceedRefuse, capped(500))
	ask := card("ask", mandate.OnExceedOwner, open, mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 0, Window: mandate.WindowCalendarDay})
	day := card("day", mandate.OnExceedOwner, open, mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Limit: 50000, Window: mandate.WindowCalendarDay})
	asks, refused := en.OpensMoney+" · "+en.EachCallAsks, en.OpensMoney+" · "+en.EachCallRefused
	for name, row := range map[string]struct {
		beside []mandate.Mandate
		line   string
		gate   string
	}{
		"alone":                   {[]mandate.Mandate{never}, refused, gateClosed},
		"beside a Card that asks": {[]mandate.Mandate{never, ask}, asks, gateAsks},
		"beside a day's total":    {[]mandate.Mandate{never, day}, en.OpensMoney, gateLimits},
	} {
		v := mandateView(never, now)
		withInForceLines(v, &never, cardTools{amounts: map[string]string{"refund": "amount_cents"}}, classes, en, row.beside, now)
		b, _ := json.Marshal(v["lines"])
		var got []string
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(got, row.line) || len(got) == 0 || !strings.HasSuffix(got[0], en.MoreRefused) {
			t.Errorf("%s: %q, want the cap with %q, then %q", name, got, en.MoreRefused, row.line)
		}
		if g := v["grants"].([]map[string]any)[0]; g["gate"] != row.gate {
			t.Errorf("%s: gate %v, want %s", name, g["gate"], row.gate)
		}
	}

	// Drafted together, the stop reads its partner of the same draft; drafted alone, none.
	drafted := func(ms ...mandate.Mandate) map[string]any {
		cards := make([]map[string]any, len(ms))
		for i, m := range ms {
			b, _ := json.Marshal(mandateView(m, now))
			if err := json.Unmarshal(b, &cards[i]); err != nil {
				t.Fatal(err)
			}
			withKindFloors(cards[i], classes)
		}
		withLines(cards, cardTools{amounts: map[string]string{"refund": "amount_cents"}}, false, en)
		return cards[0]
	}
	for name, row := range map[string]struct {
		card       map[string]any
		line, gate string
	}{
		"drafted alone":                 {drafted(never), refused, gateClosed},
		"drafted with a Card that asks": {drafted(never, ask), asks, gateAsks},
	} {
		if g := jsonObjects(row.card["grants"])[0]; g["gate"] != row.gate || !slices.Contains(jsonStrings(row.card["lines"]), row.line) {
			t.Errorf("%s: gate %v, lines %v, want %s and %q", name, g["gate"], row.card["lines"], row.gate, row.line)
		}
	}
}
