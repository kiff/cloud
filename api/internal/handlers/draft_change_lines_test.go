package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: what a yes takes away stands on its card before the yes, a tool or a limit, whichever way KIFF groups the Cards; and
// what no line of the change is about is said to stay
// Category: authority
// Attack: a change that also drops the look a taf makes before it pays reads word for word as the one that keeps it, so its person
// signs the end of a check they never read of
// Refused: nothing; two changes that do different things never read the same
func TestAChangesCardSaysWhatGoesAndWhatStays(t *testing.T) {
	tool := func(class, app string) tooloutcome.ToolClass {
		return tooloutcome.ToolClass{Class: class, Known: true, HandsOutRead: true, AppName: app}
	}
	refund := tool(mandate.ClassMoney, "Stripe")
	refund.Amount, refund.AmountUnit = "amount", "EUR"
	yaml := rulesYAML + `  - name: list_files
    allowed_states: [requested]
    required_permissions: [tools.call]
    risk: low
    approval: never
    executor: cloud.proxy
  - name: read_sheet
    allowed_states: [requested]
    required_permissions: [tools.call]
    risk: low
    approval: never
    executor: cloud.proxy
  - name: read_diary
    allowed_states: [requested]
    required_permissions: [tools.call]
    risk: low
    approval: never
    executor: cloud.proxy
`
	classes := classedTools{
		"refund_charge": refund, "read_charge": tool(mandate.ClassRead, "Stripe"), "post_message": tool(mandate.ClassWrite, "Slack"),
		"list_files": tool(mandate.ClassRead, "Drive"), "read_sheet": tool(mandate.ClassRead, "Sheets"), "read_diary": tool(mandate.ClassRead, "Calendar"),
	}
	limit := func(of string, most int, window, past string) map[string]any {
		l := map[string]any{"of": of, "most": most, "window": window, "past": past}
		if of != "count" {
			l["currency"] = "EUR"
		}
		return l
	}
	rule := func(tool, each string, limits ...any) map[string]any {
		m := map[string]any{"tool": tool, "each_call": each}
		if len(limits) > 0 {
			m["limits"] = limits
		}
		return m
	}
	runs := func(tool string, limits ...any) map[string]any { return rule(tool, "runs", limits...) }
	weekly, daily := limit("count", 1, "rolling_7d", "asks"), limit("count", 5, "calendar_day", "asks")
	each80, day200 := limit("sum(amount)", 8000, "each", "asks"), limit("sum(amount)", 20000, "calendar_day", "refused")
	week900 := limit("sum(amount)", 90000, "rolling_7d", "refused")
	both := func(l map[string]any, with string) map[string]any {
		l = map[string]any{"of": l["of"], "most": l["most"], "window": l["window"], "past": l["past"], "with": []any{map[string]any{"tool": with}}}
		return l
	}
	four := []any{runs("read_charge"), runs("list_files"), runs("read_sheet"), runs("read_diary")}

	reads := map[string]string{}
	for _, c := range []struct {
		name          string
		before, after []any
		says          []string // what goes and what stays, each with its group
	}{
		{"a tool with a limit, the look kept", []any{runs("read_charge")}, []any{runs("read_charge"), runs("post_message", weekly)}, []string{"goes_ahead | Stripe: as before"}},
		{"a tool with a limit, the look dropped", []any{runs("read_charge")}, []any{runs("post_message", weekly)}, []string{"cant | No longer: read charge"}},
		{"a tool without, the look kept", []any{runs("read_charge")}, []any{runs("read_charge"), runs("post_message")}, nil},
		{"a tool without, the look dropped", []any{runs("read_charge")}, []any{runs("post_message")}, []string{"cant | No longer: read charge"}},
		{"only taken away", []any{runs("read_charge"), runs("post_message", weekly)}, []any{runs("read_charge")}, []string{"cant | No longer: post message", "goes_ahead | Stripe: as before"}},
		{"a figure for each goes", []any{runs("refund_charge", each80, day200)}, []any{runs("refund_charge", day200)}, []string{"goes_ahead | No longer: refund charge: up to €80 each; more asks you first"}},
		{"the day's goes and the week's stays", []any{runs("refund_charge", day200, week900)}, []any{runs("refund_charge", week900)}, []string{"goes_ahead | No longer: refund charge: €200 in total a day, UTC, then calls are refused"}},
		{"the only limit goes", []any{runs("post_message", weekly)}, []any{runs("post_message")}, []string{"goes_ahead | No longer: post message: 1 call in any 7 days, then it asks you"}},
		{"a figure changes", []any{runs("post_message", weekly)}, []any{runs("post_message", daily)}, []string{"goes_ahead | post message: 1 call in any 7 days, then it asks you → post message: 5 calls a day, UTC, then it asks you"}},
		{"a sum goes down, and one for each with it", []any{runs("refund_charge", limit("sum(amount)", 20400, "each", "refused"), day200)}, []any{runs("refund_charge", limit("sum(amount)", 204, "each", "refused"), limit("sum(amount)", 100, "calendar_day", "refused"))},
			[]string{"goes_ahead | refund charge: up to €204 each; more is refused → refund charge: up to €2.04 each; more is refused", "goes_ahead | refund charge: €200 in total a day, UTC, then calls are refused → refund charge: €1 in total a day, UTC, then calls are refused"}},
		{"one of two is counted no more", []any{runs("post_message", both(daily, "read_charge")), runs("read_charge")}, []any{runs("post_message", daily), runs("read_charge")}, []string{"goes_ahead | No longer: read charge: 5 calls a day, UTC, then it asks you"}},
		{"part of an app stays", []any{runs("read_charge"), runs("refund_charge", day200)}, []any{runs("read_charge"), runs("refund_charge", each80, day200)}, []string{"goes_ahead | read charge: as before"}},
		{"four apps stay", four, append(slices.Clone(four), runs("post_message", weekly)), []string{"goes_ahead | Everything else: as before"}},
		{"one that asks stays", []any{rule("post_message", "asks"), runs("read_charge")}, []any{rule("post_message", "asks"), runs("read_charge"), runs("list_files", weekly)}, []string{"goes_ahead | Stripe: as before", "asks_first | Slack: as before"}},
	} {
		r := newDraftRigOn(t, stubDomainSource{yaml: yaml}, WithMandatesToolTitles(classes))
		post := func(path string, rules []any) (int, map[string]any) {
			actions := []any{}
			for _, x := range rules {
				actions = append(actions, map[string]any{"tool": x.(map[string]any)["tool"], "action": x.(map[string]any)["tool"]})
			}
			body := map[string]any{"agent_id": "rae", "label": "Rae", "rules": rules, "actions": actions}
			if !strings.HasSuffix(path, "preview") {
				var shown map[string]any
				rr := doApproved(t, r.mux, admin(), http.MethodPost, path+"/preview", body)
				_ = json.Unmarshal(rr.Body.Bytes(), &shown)
				body["openings_digest"], body["suggested"] = shown["openings_digest"], []any{}
			}
			rr := doApproved(t, r.mux, admin(), http.MethodPost, path, body)
			var out map[string]any
			_ = json.Unmarshal(rr.Body.Bytes(), &out)
			return rr.Code, out
		}
		if code, out := post("/v1/me/agent-drafts", c.before); code != http.StatusCreated || out["status"] != "confirmed" {
			t.Fatalf("%s, before: %d %v", c.name, code, out)
		}
		code, out := post("/v1/me/agent-drafts/preview", c.after)
		if code != http.StatusOK {
			t.Fatalf("%s: %d %v", c.name, code, out)
		}
		var all, said []string
		for _, l := range jsonObjects(out["category_lines"]) {
			one := jsonStr(l["group"]) + " | " + jsonStr(l["words"])
			all = append(all, one)
			if l["category"] == goneCategory || l["category"] == keptCategory || l["category"] == movedCategory {
				said = append(said, one)
			}
		}
		if !slices.Equal(said, c.says) {
			t.Errorf("%s: says %q, want %q", c.name, said, c.says)
		}
		if other, ok := reads[strings.Join(all, "\n")]; ok {
			t.Errorf("%s reads as %s", c.name, other)
		}
		reads[strings.Join(all, "\n")] = c.name
	}
}

// Each limit a purchase had and has no more is said in its own words, one that changed by both its figures, and none that stayed.
func TestAPurchasesLimitThatGoesIsSaid(t *testing.T) {
	was := cardwords.Purchase{Mode: mandate.PurchaseAskEachTime, Currency: "EUR", PerPurchase: 3000, PerDay: 5000, PerWeek: 10000, PerMonth: 20000,
		PerDayCount: 3, PerHour: 2, Categories: []string{"book_stores"}, Shops: []string{"stationer.example", "paper.example"}}
	w := wordsIn("en")
	if got, moved, err := purchaseGone(&was, &was, w); err != nil || len(got)+len(moved) != 0 {
		t.Errorf("nothing goes: %q, %q, %v", got, moved, err)
	}
	more := was
	more.PerWeek, more.PerDay = 90000, 0
	if got, moved, err := purchaseGone(&was, &more, w); err != nil || len(got) != 1 || !strings.Contains(got[0], "€50") || len(moved) != 1 || !strings.Contains(moved[0], "€100") || !strings.Contains(moved[0], " → ") || !strings.Contains(moved[0], "€900") {
		t.Errorf("the day's goes and the week's changes: %q, %q, %v", got, moved, err)
	}
	other := was
	other.Shops = []string{"stationer.example", "ink.example"}
	if got, moved, err := purchaseGone(&was, &other, w); err != nil || len(got) != 0 || len(moved) != 1 || !strings.Contains(moved[0], "paper.example") || !strings.Contains(moved[0], "ink.example") {
		t.Errorf("one shop for another: %q, %q, %v", got, moved, err)
	}
	other.Shops = nil
	if got, moved, err := purchaseGone(&was, &other, w); err != nil || len(got) != 1 || !strings.Contains(got[0], "stationer.example") || len(moved) != 0 {
		t.Errorf("its shops go: %q, %q, %v", got, moved, err)
	}
	if got, moved, err := purchaseGone(&was, &cardwords.Purchase{}, w); err != nil || len(got) != 8 || len(moved) != 0 {
		t.Errorf("all eight go: %q, %q, %v", got, moved, err)
	}
}

// Where the Cards in force can't be read, a change isn't served as one that takes nothing away.
func TestAChangeThatCantBeSaidWholeIsntServed(t *testing.T) {
	r := newDraftRigOn(t, stubDomainSource{yaml: rulesYAML})
	h := r.h
	d := agentdrafts.D{Revision: true, AgentID: "rae", Status: agentdrafts.Draft, ExpiresAt: r.now.Add(time.Hour)}
	v := map[string]any{}
	h.withWhatChanges(httptest.NewRequest(http.MethodGet, "/", nil), "t1", d, v, nil, nil, 0, domainReads{}, nil, nil, cardTools{})
	if h.changeUnread(d, v) {
		t.Fatalf("a change that takes nothing away is held: %v", v)
	}
	v = map[string]any{"category_lines": []map[string]any{{"group": "goes_ahead", "category": "read", "words": "Read"}}}
	h.withWhatChanges(httptest.NewRequest(http.MethodGet, "/", nil), "t1", d, v, nil, nil, 1, domainReads{}, nil, nil, cardTools{}) // one of its Cards can't be read
	if !h.changeUnread(d, v) {
		t.Errorf("a change whose Cards can't be read is served: %v", v)
	}
}

// With picks whose lines can't be drawn, the card is drawn from its Cards and no line can say what goes: a change that takes
// something away isn't served then, and one that takes nothing away is.
func TestAChangeWithNoLinesIsServedOnlyWhereNothingGoes(t *testing.T) {
	r := newDraftRigOn(t, stubDomainSource{yaml: rulesYAML}, WithMandatesToolTitles(classedTools{
		"read_charge": {Class: mandate.ClassRead, Known: true, HandsOutRead: true}, "post_message": {Class: mandate.ClassWrite, Known: true, HandsOutRead: true}}))
	card := func(id string, tools ...string) mandate.Mandate {
		m := mandate.Mandate{ID: id, TenantID: "t1", Subject: "rae", Domain: gatewayDomain, OnExceed: mandate.OnExceedOwner,
			Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 5, Window: mandate.WindowCalendarDay}}}
		for _, a := range tools {
			m.Grants = append(m.Grants, mandate.Grant{Action: a})
		}
		return m
	}
	if err := r.store.Issue(context.Background(), card("one", "read_charge", "post_message"), "owner"); err != nil {
		t.Fatal(err)
	}
	d := agentdrafts.D{Revision: true, AgentID: "rae", Status: agentdrafts.Draft, ExpiresAt: r.now.Add(time.Hour)}
	for _, c := range []struct {
		name  string
		after mandate.Mandate
		held  bool
	}{{"the look goes", card("one", "post_message"), true}, {"nothing goes", card("one", "read_charge", "post_message"), false}} {
		v := map[string]any{}
		r.h.withWhatChanges(httptest.NewRequest(http.MethodGet, "/", nil), "t1", d, v, []mandate.Mandate{c.after}, nil, 1, domainReads{}, nil, nil, cardTools{})
		if r.h.changeUnread(d, v) != c.held || v["category_lines"] != nil {
			t.Errorf("%s: held %v, %v", c.name, !c.held, v)
		}
	}
}

// Invariant: one change reads the same, line by line, whatever order its Cards, their grants and the tools that stay come in
// Category: authority
// Attack: the same change drawn twice shows its figures in two orders, so what a person read isn't what they see again; and a test of
// it fails one run in four
func TestOneChangeReadsTheSameWhateverOrderItsCardsComeIn(t *testing.T) {
	sum := func(n int64, w mandate.Window) mandate.Aggregate {
		return mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount"}, Limit: n, Window: w}
	}
	card := func(id, past string, each int64, aggs []mandate.Aggregate, tools ...string) mandate.Mandate {
		m := mandate.Mandate{ID: id, OnExceed: past, Aggregates: aggs}
		for _, x := range tools {
			g := mandate.Grant{Action: x}
			if each > 0 {
				g.PerAction = []mandate.PerActionLimit{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount"}, Max: each}}
			}
			m.Grants = append(m.Grants, g)
		}
		return m
	}
	day, week := mandate.WindowCalendarDay, mandate.WindowRollingWeek
	before := []mandate.Mandate{card("a", mandate.OnExceedOwner, 20400, nil, "refund", "charge"), card("b", mandate.OnExceedRefuse, 0, []mandate.Aggregate{sum(40800, day)}, "refund", "charge"),
		card("c", mandate.OnExceedOwner, 0, []mandate.Aggregate{sum(90000, week)}, "charge"),
		// Two of one tool alone, a total on the first Card and a cap on the next: only what they say can order them.
		card("d", mandate.OnExceedRefuse, 0, []mandate.Aggregate{sum(70000, week)}, "payout"), card("e", mandate.OnExceedOwner, 5000, nil, "payout")}
	after := []mandate.Mandate{card("a", mandate.OnExceedOwner, 10000, nil, "refund"), card("b", mandate.OnExceedRefuse, 0, []mandate.Aggregate{sum(20000, day)}, "refund", "charge"),
		card("d", mandate.OnExceedRefuse, 0, []mandate.Aggregate{sum(60000, week)}, "payout"), card("e", mandate.OnExceedOwner, 4000, nil, "payout")}
	turned := func(cards []mandate.Mandate) []mandate.Mandate {
		out := slices.Clone(cards)
		slices.Reverse(out)
		for i := range out {
			out[i].Grants = slices.Clone(out[i].Grants)
			slices.Reverse(out[i].Grants)
		}
		return out
	}
	read := func(before, after []mandate.Mandate) (out []string) {
		figure := func(cards []mandate.Mandate, f cardFigure) string {
			return fmt.Sprintln(cards[f.card].ID, f.tools, f.of, f.window, f.past, f.grant < 0)
		}
		gone, moved := goneFigures(cardFigures(before), cardFigures(after), grantsOf(after))
		for _, f := range gone {
			out = append(out, "gone "+figure(before, f))
		}
		for _, m := range moved {
			out = append(out, "moved "+figure(before, m.was)+figure(after, m.is))
		}
		return out
	}
	want := read(before, after)
	if len(want) < 4 {
		t.Fatalf("the change says too little to have an order: %q", want)
	}
	for name, got := range map[string][]string{"the Cards before": read(turned(before), after), "the Cards after": read(before, turned(after)), "both": read(turned(before), turned(after))} {
		if !slices.Equal(got, want) {
			t.Errorf("%s in reverse:\n%q\nwant\n%q", name, got, want)
		}
	}
}
