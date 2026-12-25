package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/purchase"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: every figure, address and scope a Card holds is a line among those the apps draw in place of the Card's own
// Category: authority
// Attack: a Card moves up to €150 a time and €2,000 a day, sends only to one address, or delivers to one, and its person reads "Money: goes ahead" and signs
// Refused: each term the Card's own lines say is there, word for word, in the preview, in the draft and in the person's language, in the group where its calls go
func TestEachTermOfACardIsReadBeforeItsSigned(t *testing.T) {
	t.Parallel()
	tools := classedTools{"refund": {Class: "money", Known: true, HandsOutRead: true, Amount: "amount_cents", AmountUnit: "EUR"},
		"update_note": {Class: "write", Known: true, HandsOutRead: true}}
	r := newDraftRigOn(t, stubDomainSource{yaml: strings.Replace(linesYAML, "  - name: update_note\n", "  - name: update_note\n    parameters:\n      - name: to\n        type: string\n", 1)}, WithMandatesToolTitles(tools))
	pay := card("rae-refund", "rae")
	pay["on_exceed"], pay["hold_expiry"] = "owner", "2h"
	pay["grants"].([]map[string]any)[0]["opens"] = []map[string]any{{"class": "money"}}
	note := map[string]any{"id": "rae-note", "subject": "rae", "domain": "gateway", "on_exceed": "refuse",
		"grants":     []map[string]any{{"action": "update_note", "resources": map[string]any{"parameter": "to", "values": []string{"ana@example.com"}}}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 3, "window": "calendar_day"}}}
	body := map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{pay, note}}
	limits := func(v map[string]any) []string {
		var out []string
		for _, l := range v["category_lines"].([]any) {
			if l := l.(map[string]any); l["category"] == "limit" {
				out = append(out, l["group"].(string)+": "+l["words"].(string))
			}
		}
		return out
	}
	agent := agentKey("setup-agent", "")
	read := doIn(t, r.mux, agent, "en", http.MethodPost, "/v1/me/agent-drafts/preview", body)
	want := []string{"asks_first: refund: up to €150 each; more asks you first", "asks_first: refund: €2,000 in total a day, UTC, then it asks you",
		"asks_first: A call that asks you is refused if you don't answer within 2 hours", "goes_ahead: update note · only to: ana@example.com",
		"goes_ahead: update note: 3 calls a day, UTC, then calls are refused"}
	if got := limits(read); !slices.Equal(got, want) {
		t.Fatalf("the preview:\n%q\nwant\n%q", got, want)
	}
	const byCard = `{"rae-note":["update note · only to: ana@example.com","update note: 3 calls a day, UTC, then calls are refused"],` +
		`"rae-refund":["refund: up to €150 each; more asks you first","refund: €2,000 in total a day, UTC, then it asks you","A call that asks you is refused if you don't answer within 2 hours"]}`
	if by, _ := json.Marshal(read["terms"]); string(by) != byCard {
		t.Fatalf("the preview's terms by Card: %s", by)
	}
	code, d := r.submit(agent, body)
	if code != http.StatusCreated {
		t.Fatalf("%d %v", code, d)
	}
	path := "/v1/me/agent-drafts/" + d["id"].(string)
	for _, lang := range []string{"en", "de", "ja"} {
		v := doIn(t, r.mux, admin(), lang, http.MethodGet, path, nil)
		all := v["category_lines"].([]any)
		if last := all[len(all)-1].(map[string]any); last["category"] != "closed" {
			t.Errorf("%s: what KIFF says of everything else isn't last: %v", lang, last)
		}
		said := strings.Join(limits(v), "\n")
		if lang == "en" && !slices.Equal(limits(v), want) {
			t.Errorf("the draft: %q", said)
		}
		if lang == "en" {
			if by, _ := json.Marshal(v["terms"]); string(by) != byCard {
				t.Errorf("the draft's terms by Card: %s", by)
			}
		}
		for _, c := range v["cards"].([]any) {
			for _, l := range c.(map[string]any)["lines"].([]any) {
				if l := l.(string); strings.ContainsAny(l, "0123456789@") && !strings.Contains(said, l) {
					t.Errorf("%s: %q is on the Card and not among the lines", lang, l)
				}
			}
		}
	}
}

// Invariant: a tool's money is said once, with its figure and what happens past it, where its calls go
// Category: money
// Attack: "refund up to €20 a day by yourself, and above that ask me" reads "Money: goes ahead" with no figure, and the €20
// under "Asks you first"; "never more than €20 a day" reads under "Can't"; or the money line goes, and a tool with no figure goes unsaid
// Refused: each total stands with the calls it counts and says what's past it; the money line goes only where each of its
// tools says how much, by its name; and what the draft keeps still says that they go ahead
func TestMoneyIsSaidOnceWithItsFigure(t *testing.T) {
	t.Parallel()
	eur := tooloutcome.ToolClass{Class: "money", Known: true, HandsOutRead: true, Amount: "amount_cents", AmountUnit: "EUR"}
	of := func(action, past string, aggs ...map[string]any) map[string]any {
		return map[string]any{"id": "rae-" + action, "subject": "rae", "domain": "gateway", "on_exceed": past, "aggregates": aggs,
			"grants": []map[string]any{{"action": action, "opens": []map[string]any{{"class": "money", "within": true}}}}}
	}
	day := map[string]any{"quantity": "sum(amount_cents)", "limit": 2000, "window": "calendar_day"}
	const kind = "goes_ahead: Money: goes ahead"
	for name, c := range map[string]struct {
		cards   []any
		inForce bool // the refund's figure is on a Card in force, and not on the draft
		want    []string
		kind    bool
	}{
		"past it, it asks":                 {[]any{of("refund", "owner", day), of("payout", "owner", day)}, false, []string{"goes_ahead: refund: €20 in total a day, UTC, then it asks you", "goes_ahead: payout: €20 in total a day, UTC, then it asks you"}, false},
		"past it, it's refused":            {[]any{of("refund", "refuse", day), of("payout", "refuse", day)}, false, []string{"goes_ahead: refund: €20 in total a day, UTC, then calls are refused"}, false},
		"alone, its total names no tool":   {[]any{of("refund", "owner", day)}, false, []string{"goes_ahead: €20 in total a day, UTC, then it asks you"}, true},
		"one says its figure, one doesn't": {[]any{of("payout", "owner", day), of("refund", "owner", map[string]any{"quantity": "count", "limit": 5, "window": "calendar_day"})}, true, []string{"goes_ahead: payout: €20 in total a day, UTC, then it asks you", "goes_ahead: refund: 5 calls a day, UTC, then it asks you"}, true},
	} {
		t.Run(name, func(t *testing.T) {
			r := newDraftRigOn(t, stubDomainSource{yaml: payoutYAML}, WithMandatesToolTitles(classedTools{"refund": eur, "payout": eur}))
			if c.inForce {
				sum := mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}
				if err := r.store.Issue(t.Context(), mandate.Mandate{ID: "rae-old", TenantID: "t1", Subject: "rae", Domain: "gateway", DomainID: "gateway", OnExceed: mandate.OnExceedOwner,
					ValidFrom: r.now.Add(-time.Hour), ValidUntil: r.now.Add(24 * time.Hour), Grants: []mandate.Grant{{Action: "refund", Opens: []mandate.Opening{{Class: mandate.ClassMoney, Within: true, Total: "EUR"}}}},
					Aggregates: []mandate.Aggregate{{Quantity: sum, Limit: 2000, Window: mandate.WindowCalendarDay}}}, "alice"); err != nil {
					t.Fatal(err)
				}
			}
			code, d := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": c.cards})
			if code != http.StatusCreated {
				t.Fatalf("%d %v", code, d)
			}
			var said []string
			for _, l := range jsonObjects(d["category_lines"]) {
				said = append(said, l["group"].(string)+": "+l["words"].(string))
			}
			for _, want := range c.want {
				if !slices.Contains(said, want) {
					t.Errorf("they read %q, without %q", said, want)
				}
			}
			if slices.Contains(said, kind) != c.kind {
				t.Errorf("they read %q; that money goes ahead by its kind: want %v", said, c.kind)
			}
			kept, err := r.drafts.Get(t.Context(), "t1", d["id"].(string))
			if err != nil || !saidMoneyRuns(kept.Lines)("refund", "EUR") {
				t.Errorf("the draft doesn't keep that refunds go ahead: %s %v", kept.Lines, err)
			}
		})
	}
}

// Invariant: a draft says each Card's terms by its Card, in the words drawn, and says none for a Card KIFF drew no lines for
// Category: authority
// Attack: whoever takes the person's yes reads "all there" of a Card whose lines couldn't be written, or loses one of two Cards that say the same thing
// Refused: that Card isn't named, a Card with no term of its own has an empty list, two alike each keep theirs, and with nothing drawn there is no list at all
func TestTheTermsOfADraftAreSaidByCard(t *testing.T) {
	cards := []map[string]any{{"id": "a", "lines": []string{"Read", "3 calls a day"}}, {"id": "b", "lines": []string{"Add", "3 calls a day"}},
		{"id": "bare", "lines": []string{"Look"}}, {"id": "unworded"}}
	terms := []cardTerm{{Said: cardwords.Said{Words: "3 calls a day"}, card: "a", asks: true}, {Said: cardwords.Said{Words: "3 calls a day"}, card: "b", asks: true}}
	v := map[string]any{"category_lines": []map[string]any{{"category": "read"}}}
	withTermsByCard(v, cards, terms)
	if by, _ := json.Marshal(v["terms"]); string(by) != `{"a":["3 calls a day"],"b":["3 calls a day"],"bare":[]}` {
		t.Errorf("by Card: %s", by)
	}
	none := map[string]any{}
	if withTermsByCard(none, cards, terms); none["terms"] != nil {
		t.Errorf("nothing drawn: %v", none["terms"])
	}
}

// Invariant: a line marked as the assistant's idea stands where its tool's calls go, whatever KIFF knows of the tool
// Category: truth, and the yes
// Attack: the tools of a connection that waits for its yes aren't in KIFF yet, or each call of one hands out access, and a taf
// that asks before each click, or before it pays past a figure, reads "Can't: Coach's suggestion: Fill in and click on a page"
// Refused: what asks says that it asks; only what's refused stands under "Can't"
func TestAMarkedToolThatAsksIsNeverUnderCant(t *testing.T) {
	t.Parallel()
	yaml := strings.Replace(browserPayYAML, "  - name: browse_pay_vqdf\n", "  - name: browse_act_vqdf\n    allowed_states: [requested]\n    required_permissions: [tools.call]\n    risk: low\n    approval: never\n    executor: cloud.proxy\n  - name: browse_pay_vqdf\n", 1)
	pay := tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true}
	act := tooloutcome.ToolClass{Class: mandate.ClassIrreversible, Known: true, HandsOutRead: true}
	every := tooloutcome.ToolClass{Class: mandate.ClassIrreversible, Known: true, HandsOut: true, HandsOutEvery: true, HandsOutRead: true}
	unknown := tooloutcome.ToolClass{Class: mandate.ClassIrreversible, Unknown: true, HandsOutRead: true}
	money := func(most int, window string) map[string]any {
		return map[string]any{"of": "sum(total)", "most": most, "currency": "EUR", "window": window, "past": "asks"}
	}
	for name, classes := range map[string]classedTools{
		"known": {"browse_act_vqdf": act, "browse_pay_vqdf": pay}, "of no kind KIFF knows": {"browse_act_vqdf": unknown, "browse_pay_vqdf": pay}, "each call hands out": {"browse_act_vqdf": every, "browse_pay_vqdf": pay},
	} {
		r := newDraftRigOn(t, gatewayDomainSource{stubDomainSource{yaml: yaml}}, WithMandatesToolTitles(classes),
			WithMandatesPurchaseCountry(func(context.Context, string) (purchase.Availability, error) {
				return purchase.Availability{Available: true, Country: "FR"}, nil
			}),
			WithMandatesCardPays(func(_, currency string) bool { return currency == "EUR" }))
		send := func(id auth.Identity, path string, body map[string]any) map[string]any {
			t.Helper()
			rr := do(t, r.mux, id, http.MethodPost, path, body)
			var d map[string]any
			if err := json.Unmarshal(rr.Body.Bytes(), &d); err != nil || rr.Code/100 != 2 {
				t.Fatalf("%s: %s: %d %s", name, path, rr.Code, rr.Body)
			}
			return d
		}
		d := send(agentKey("setup-agent", ""), "/v1/me/agent-drafts", map[string]any{"agent_id": "shop", "label": "Shop",
			"actions": []any{map[string]any{"tool": "act", "action": "browse_act_vqdf"}, map[string]any{"tool": "buy", "action": "browse_pay_vqdf"}},
			"rules": []any{map[string]any{"tool": "act", "each_call": "asks"},
				map[string]any{"tool": "buy", "each_call": "runs", "limits": []any{money(3000, "each"), money(20000, "rolling_7d")},
					"purchase": map[string]any{"currency": "EUR", "ways": []any{"card_on_page"}, "categories": []any{"stationery_stores_office_and_school_supply_stores"}}}}})
		d = send(admin(), "/v1/me/agent-drafts/"+fmtAny(d["id"])+"/complete", map[string]any{"version": d["version"],
			"suggested":  []any{map[string]any{"tool": "act"}, map[string]any{"tool": "buy", "limit": 1}},
			"deliver_to": map[string]any{"line1": "14 Rue des Lilas", "postal_code": "69003", "city": "Lyon", "country": "FR"}})
		marked := 0
		for _, l := range jsonObjects(d["category_lines"]) {
			if l["category"] == "limit" {
				t.Logf("%s: %s: %s", name, l["group"], l["words"])
			}
			if l["suggested"] == true {
				marked++
				if l["group"] == "cant" {
					t.Errorf("%s: %q stands under what it can't do", name, l["words"])
				}
			}
		}
		if marked != 2 {
			t.Errorf("%s: %d marked lines, want the tool's and the week's: %v", name, marked, d["category_lines"])
		}
	}
}
