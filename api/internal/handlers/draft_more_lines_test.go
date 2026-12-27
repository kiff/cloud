package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/purchase"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/contract"
)

// Invariant: all that a yes lets an agent do beyond before stands in the one list that every app draws, first, whatever the shape of
// the change; and nothing there says "by itself" where nothing goes so
// Category: authority, truth of what's said
// Attack: "don't ask me past 80 any more": the limit's Card ends, none is written, and the list says what goes and never that refunds
// now go by themselves
func TestAChangesListSaysAllThatItLetsTheAgentDo(t *testing.T) {
	read := func(app string) tooloutcome.ToolClass {
		return tooloutcome.ToolClass{Class: mandate.ClassRead, Known: true, HandsOutRead: true, AppName: app}
	}
	refund := tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true, AppName: "Stripe", Amount: "amount", AmountUnit: "EUR"}
	buy := tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true, AppName: "Shop"}
	pay := tooloutcome.ToolClass{Class: mandate.ClassIrreversible, Known: true, HandsOutRead: true, AppName: "People", Opens: []tooloutcome.ToolOpening{{Argument: contract.ClassArgAbout, Value: "pay bank"}}}
	classes := classedTools{"read_charge": read("Stripe"), "refund_charge": refund, "post_message": {Class: mandate.ClassWrite, Known: true, HandsOutRead: true, AppName: "Slack"}, "read_pay": pay, "browse_pay": buy}
	yaml := rulesYAML
	for _, tool := range []string{"read_pay", "browse_pay"} {
		yaml += "  - name: " + tool + "\n    allowed_states: [requested]\n    required_permissions: [tools.call]\n    risk: low\n    approval: never\n    executor: cloud.proxy\n"
	}
	rule := func(tool, each string, limits ...any) map[string]any {
		m := map[string]any{"tool": tool, "each_call": each}
		if len(limits) > 0 {
			m["limits"] = limits
		}
		return m
	}
	sum := func(most int, window, past string) map[string]any {
		return map[string]any{"of": "sum(amount)", "most": most, "window": window, "past": past, "currency": "EUR"}
	}
	count := func(most int, window, past string) map[string]any {
		return map[string]any{"of": "count", "most": most, "window": window, "past": past}
	}
	costs := func(most int, window string) map[string]any {
		return map[string]any{"of": "sum(total)", "most": most, "window": window, "past": "refused", "currency": "EUR"}
	}
	buys := func(limits ...any) map[string]any {
		m := rule("browse_pay", "asks", limits...)
		m["purchase"] = map[string]any{"currency": "EUR", "ways": []any{"card_on_page"}, "categories": []any{"stationery_stores_office_and_school_supply_stores"}}
		return m
	}
	each80, each50, day200 := sum(8000, "each", "asks"), sum(5000, "each", "refused"), sum(20000, "calendar_day", "refused")
	look := rule("read_charge", "runs")
	const alone = "Lets refund charge go by itself, where each over €80 asked you first: €200 in total a day"
	for _, c := range []struct {
		name          string
		before, after []any
		says          string // one line of what's more, or "" where nothing is
	}{
		{"a limit's Card ends and none is written", []any{look, rule("refund_charge", "runs", each80, day200)}, []any{look, rule("refund_charge", "runs", day200)}, alone},
		{"a limit for each goes up", []any{look, rule("refund_charge", "runs", each80, day200)}, []any{look, rule("refund_charge", "runs", sum(12000, "each", "asks"), day200)}, alone + ", up to €120 each"},
		{"a Card is written", []any{look, rule("refund_charge", "asks")}, []any{look, rule("refund_charge", "runs", day200)}, "Lets refund charge go by itself, where each call asked you first: €200 in total a day"},
		{"a look goes by itself", []any{rule("read_charge", "asks"), rule("post_message", "runs")}, []any{look, rule("post_message", "runs")}, "Lets read charge go by itself, where each call asked you first"},
		{"a look at somebody's pay is opened", []any{look, rule("read_pay", "asks")}, []any{look, rule("read_pay", "runs")}, "Reads other people's"},
		{"a figure goes up", []any{look, rule("refund_charge", "runs", day200)}, []any{look, rule("refund_charge", "runs", sum(50000, "calendar_day", "refused"))}, ""},
		{"a day turned into a week", []any{look, rule("refund_charge", "runs", day200)}, []any{look, rule("refund_charge", "runs", sum(20000, "rolling_7d", "refused"))}, ""},
		{"the only limit goes", []any{look, rule("post_message", "runs", count(3, "calendar_day", "asks"))}, []any{look, rule("post_message", "runs")}, "Lets post message go by itself, where past 3 calls a day it asked you first"},
		{"a tool more", []any{look}, []any{look, rule("post_message", "runs", count(3, "calendar_day", "asks"))}, "post message"},
		{"two limits go, and one of them opened nothing", []any{look, rule("refund_charge", "runs", each80, sum(90000, "each", "refused"), day200)}, []any{look, rule("refund_charge", "runs", day200)}, alone},
		{"one that refused goes", []any{look, rule("refund_charge", "runs", each50, day200)}, []any{look, rule("refund_charge", "runs", day200)}, ""},
		{"a purchase's limit goes", []any{look, buys(costs(3000, "each"), costs(5000, "calendar_day"))}, []any{look, buys(costs(3000, "each"))}, ""},
		{"a purchase's figure goes up", []any{look, buys(costs(3000, "each"))}, []any{look, buys(costs(6000, "each"))}, ""},
		{"a purchase's figure goes up, and its kinds of shop with it", []any{look, buys(costs(3000, "each"))}, []any{look, func() any {
			m := buys(costs(6000, "each"))
			m["purchase"].(map[string]any)["categories"] = []any{"stationery_stores_office_and_school_supply_stores", "book_stores"}
			return m
		}()}, "Lets browse pay buy in bookshops"},
		{"one tool's figure goes up, and another goes by itself", []any{rule("read_charge", "asks"), rule("refund_charge", "runs", day200)}, []any{look, rule("refund_charge", "runs", sum(50000, "calendar_day", "refused"))}, "Lets read charge go by itself, where each call asked you first"},
		{"nothing of it stands any more", []any{look, rule("refund_charge", "runs", each80, day200)}, []any{look}, "-"},
		{"less", []any{look, rule("refund_charge", "runs", day200)}, []any{look, rule("refund_charge", "runs", sum(10000, "calendar_day", "refused"))}, "-"},
		{"past a figure it asks, where all was refused", []any{look, rule("refund_charge", "runs", day200)}, []any{look, rule("refund_charge", "runs", each80, day200)}, "Holds work outside the Card for you instead of refusing it"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newDraftRigOn(t, gatewayDomainSource{stubDomainSource{yaml: yaml}}, WithMandatesToolTitles(classes), WithMandatesPurchaseCountry(func(context.Context, string) (purchase.Availability, error) {
				return purchase.Availability{Available: true, Country: "FR"}, nil
			}))
			body := func(rules []any) map[string]any {
				actions := []any{}
				for _, x := range rules {
					actions = append(actions, map[string]any{"tool": x.(map[string]any)["tool"], "action": x.(map[string]any)["tool"]})
				}
				b := map[string]any{"agent_id": "rae", "label": "Rae", "rules": rules, "actions": actions}
				if strings.Contains(mustJSON(t, rules), `"purchase"`) {
					b["deliver_to"] = map[string]any{"name": "Ana Roy", "line1": "14 Rue des Lilas", "postal_code": "69003", "city": "Lyon", "country": "FR"}
				}
				return b
			}
			preview := func(b map[string]any) map[string]any {
				var out map[string]any
				rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", b)
				if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil || rr.Code != http.StatusOK {
					t.Fatalf("preview: %d %s", rr.Code, rr.Body)
				}
				return out
			}
			before := body(c.before)
			before["openings_digest"], before["suggested"] = preview(before)["openings_digest"], []any{}
			if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts", before); rr.Code != http.StatusCreated {
				t.Fatalf("before: %d %s", rr.Code, rr.Body)
			}
			after := body(c.after)
			shown := preview(after)
			after["openings_digest"], after["suggested"] = shown["openings_digest"], []any{}
			rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts", after)
			var made map[string]any
			if err := json.Unmarshal(rr.Body.Bytes(), &made); err != nil || rr.Code != http.StatusCreated {
				t.Fatalf("the change: %d %s", rr.Code, rr.Body)
			}
			out := shown // a change that gives nothing more is on at once, with no yes to wait for
			if made["status"] == "draft" {
				rr = do(t, r.mux, admin(), http.MethodGet, "/v1/me/agent-drafts/"+jsonStr(made["id"]), nil)
				out = nil
				if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil || rr.Code != http.StatusOK {
					t.Fatalf("get: %d %s", rr.Code, rr.Body)
				}
			} else if c.says != "-" && c.name != "a day turned into a week" {
				t.Fatalf("it waits for no yes: %v", made["status"])
			}
			var more, other, list []string
			last := true
			for _, l := range jsonObjects(out["category_lines"]) {
				said := jsonStr(l["words"])
				list = append(list, jsonStr(l["group"])+" | "+jsonStr(l["category"])+" | "+said)
				switch l["category"] {
				case moreCategory:
					if more = append(more, said); !last {
						t.Errorf("%q stands after another line: %q", said, list)
					}
				case movedCategory, goneCategory:
					other = append(other, said)
					last = false
				default:
					last = false
				}
			}
			for _, w := range jsonObjects(out["widens"]) {
				said := jsonStr(w["words"])
				if !slices.Contains(more, said) && !saidAsAFigure(w, other) {
					t.Errorf("%q is in widens and nowhere in the list: %q", said, list)
				}
			}
			switch all := strings.Join(more, "\n"); {
			case c.says == "-" && (len(more) > 0 || out["widens"] != nil):
				t.Errorf("nothing is more: %q, %v", more, out["widens"])
			case c.says == "" && strings.Contains(all, "by itself"):
				t.Errorf("nothing goes by itself that asked: %q", more)
			case c.says != "" && c.says != "-" && !strings.Contains(all, c.says):
				t.Errorf("the list doesn't say %q: %q; widens %v", c.says, list, out["widens"])
			}
			var early []string
			for _, l := range jsonObjects(shown["category_lines"]) {
				early = append(early, jsonStr(l["group"])+" | "+jsonStr(l["category"])+" | "+jsonStr(l["words"]))
			}
			if !slices.Equal(early, list) {
				t.Errorf("the preview says another list: %q, and the draft %q", early, list)
			}
			t.Logf("more %q, other %q, widens %s", more, other, mustJSON(t, out["widens"]))
		})
	}
}

// saidAsAFigure says whether one of lines, what a change moves or takes away, is about the very figure and tool of w: it has each of
// the figures that w names, and w's tool where it names one.
func saidAsAFigure(w map[string]any, lines []string) bool {
	_, said, ok := strings.Cut(jsonStr(w["words"]), ": ")
	var parts []string
	switch {
	case w["kind"] == "purchase":
		parts = []string{"browse pay: "} // it names the limit alone, and that tool alone buys here
	case ok:
		parts = strings.Split(said, " → ")
		if a := jsonStr(w["action"]); a != "" {
			parts = append(parts, strings.ReplaceAll(a, "_", " ")+": ")
		}
	default:
		return false
	}
	return slices.ContainsFunc(lines, func(l string) bool {
		return !slices.ContainsFunc(parts, func(p string) bool { return !strings.Contains(l, p) })
	})
}

// Invariant: what a change moves on one tool says nothing of another: an entry of widens is left out only where a line of its own tool
// says it
// Category: authority
// Attack: a refund's total goes up and has its line; the limit on the same change's messages goes up too, and no line is about them
func TestAFigureSpeaksForItsOwnToolAlone(t *testing.T) {
	r := newDraftRigOn(t, stubDomainSource{yaml: rulesYAML}, WithMandatesToolTitles(classedTools{
		"read_charge": {Class: mandate.ClassRead, Known: true, HandsOutRead: true}, "post_message": {Class: mandate.ClassWrite, Known: true, HandsOutRead: true}}))
	card := func(most int64) mandate.Mandate {
		return mandate.Mandate{ID: "one", TenantID: "t1", Subject: "rae", Domain: gatewayDomain, OnExceed: mandate.OnExceedOwner, Grants: []mandate.Grant{{Action: "post_message"}},
			Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: most, Window: mandate.WindowCalendarDay}}}
	}
	if err := r.store.Issue(context.Background(), card(5), "owner"); err != nil {
		t.Fatal(err)
	}
	other := card(9)
	other.Grants = []mandate.Grant{{Action: "read_charge"}}
	entry := func(words, tool string, in *mandate.Mandate) cardWidening {
		return cardWidening{Card: "one", Widening: mandate.Widening{Kind: "aggregate", Format: "Raises the limit on %s %s from %d to %d", Words: words, Total: &in.Aggregates[0]}, inForce: in}
	}
	own := card(5)
	d := agentdrafts.D{Revision: true, AgentID: "rae", Status: agentdrafts.Draft, ExpiresAt: r.now.Add(time.Hour)}
	v := map[string]any{"category_lines": []map[string]any{{"group": "goes_ahead", "category": "change", "words": "Post"}}}
	r.h.withWhatChanges(httptest.NewRequest(http.MethodGet, "/", nil), "t1", d, v, []mandate.Mandate{card(9)},
		[]cardWidening{entry("the message's own", "post_message", &own), entry("the look's", "read_charge", &other)}, 1, domainReads{}, nil, nil, cardTools{})
	said := mustJSON(t, v["category_lines"])
	if !strings.Contains(said, "5 calls a day") || strings.Contains(said, "the message's own") || !strings.Contains(said, `"category":"more","group":"goes_ahead","words":"the look's"`) {
		t.Errorf("a line of the message's stands for the look: %s", said)
	}
}

// Invariant: a purchase's count that begins again is said with the Card's own terms, those that begin again and no others
// Category: money, truth of what's signed
// Attack: a Card's day is another place's, and the week that goes on is said to begin again; or a figure is said in cents
func TestWhatIsCountedAgainIsSaidInThePurchasesTerms(t *testing.T) {
	card := &mandate.Mandate{ID: "one", Grants: []mandate.Grant{{Action: "browse_pay", Purchase: &mandate.PurchaseRule{Mode: mandate.PurchaseAsksAbove, Currency: "EUR",
		AloneUpTo: 500, PerDay: 2000, PerWeek: 10000, PerMonth: 20000, PerDayCount: 3, PerHour: 1}}}}
	for format, want := range map[string]string{
		mandate.BuyingDayAgain: "Starts a limit's count again: up to €20 a day, 3 purchases a day",
		mandate.BuyingAgain:    "Starts a limit's count again: up to €20 a day, up to €100 in any 7 days, up to €200 in any 30 days, 3 purchases a day, 1 purchase in any hour",
	} {
		ws := []cardWidening{{Card: "one", Tool: "browse_pay", next: card, Widening: mandate.Widening{Kind: "purchase", Action: "browse_pay", Format: format, Args: []any{"browse pay"}}}}
		if err := moreThanShown(ws, wordsIn("en")); err != nil || ws[0].Words != want {
			t.Errorf("%q, %v, want %q", ws[0].Words, err, want)
		}
		if said := widenWords("de", ws)[0].Words; !strings.HasPrefix(said, "Lässt die Zählung eines Limits neu beginnen: ") {
			t.Errorf("in German: %q", said)
		}
	}
}

// Invariant: that a purchase may cost more than the shop showed is said as money, once, on the list and in widens
// Category: authority, truth of what's said
// Attack: €5 more than shown reads "up to 500 more than shown"
func TestMoreThanShownIsSaidAsMoney(t *testing.T) {
	rule := func(more int64) *mandate.Mandate {
		p := &mandate.PurchaseRule{Mode: mandate.PurchaseAskEachTime, Currency: "EUR", PerPurchase: 3000, Ways: []string{mandate.WayCardOnPage}}
		if more > 0 {
			p.PriceRule = &mandate.PurchasePriceRule{UpTo: more, For: []string{"shipping"}}
		}
		return &mandate.Mandate{ID: "one", TenantID: "t1", Subject: "rae", Domain: gatewayDomain, OnExceed: mandate.OnExceedOwner, Grants: []mandate.Grant{{Action: "browse_pay", Purchase: p}}}
	}
	ws := []cardWidening{{Card: "one", Tool: "browse_pay", next: rule(500), Widening: mandate.Widening{Kind: "purchase", Action: "browse_pay", Format: moreThanShownFormat, Args: []any{"browse pay", int64(500)}}}}
	if err := moreThanShown(ws, wordsIn("en")); err != nil || !strings.HasPrefix(ws[0].Words, "browse pay: ") || !strings.Contains(ws[0].Words, "€5 more than shown") || strings.Contains(ws[0].Words, "500") {
		t.Errorf("%q, %v", ws[0].Words, err)
	}
	if found := slices.ContainsFunc(mandate.Widens(rule(0), *rule(500)), func(w mandate.Widening) bool { return w.Format == moreThanShownFormat }); !found {
		t.Error("mandate says it in other words now, and nothing here would know it")
	}
	// On the list it stands by itself where nothing else says it, and once where the figure only moved.
	for was, once := range map[int64]string{0: `"category":"more"`, 300: `"category":"changed"`} {
		r := newDraftRigOn(t, stubDomainSource{yaml: rulesYAML}, WithMandatesToolTitles(classedTools{"browse_pay": {Class: mandate.ClassMoney, Known: true, HandsOutRead: true}}))
		if err := r.store.Issue(context.Background(), *rule(was), "owner"); err != nil {
			t.Fatal(err)
		}
		d := agentdrafts.D{Revision: true, AgentID: "rae", Status: agentdrafts.Draft, ExpiresAt: r.now.Add(time.Hour)}
		v := map[string]any{"category_lines": []map[string]any{{"group": "asks_first", "category": "money", "words": "Buys"}}}
		r.h.withWhatChanges(httptest.NewRequest(http.MethodGet, "/", nil), "t1", d, v, []mandate.Mandate{*rule(500)}, ws, 1, domainReads{}, nil, nil, cardTools{})
		said := mustJSON(t, v["category_lines"])
		if r.h.changeUnread(d, v) || strings.Count(said, "€5 more than shown") != 1 || !strings.Contains(said, once) || strings.Contains(said, "500") {
			t.Errorf("from %d: %s", was, said)
		}
	}
}

// failsOnce is a domain source whose nth read fails, and no other.
type failsOnce struct {
	stubDomainSource
	nth *int
}

func (s failsOnce) Load(ctx context.Context, tenantID string) (domain.TenantDomain, error) {
	if *s.nth--; *s.nth == 0 {
		return domain.TenantDomain{}, errors.New("no database")
	}
	return s.stubDomainSource.Load(ctx, tenantID)
}

func (s failsOnce) LoadByDomain(ctx context.Context, tenantID, domainID string) (domain.TenantDomain, error) {
	if *s.nth--; *s.nth == 0 {
		return domain.TenantDomain{}, errors.New("no database")
	}
	return s.stubDomainSource.LoadByDomain(ctx, tenantID, domainID)
}

// cardsFailOnce is a store of Cards whose nth read fails, and no other, counted with the domains'.
type cardsFailOnce struct {
	*mandate.MemoryStore
	nth *int
}

func (s cardsFailOnce) List(ctx context.Context, tenantID string) ([]mandate.Mandate, error) {
	if *s.nth--; *s.nth == 0 {
		return nil, errors.New("no database")
	}
	return s.MemoryStore.List(ctx, tenantID)
}

// Invariant: a change that lets a tool go by itself is served with that line, or it isn't served
// Category: authority
// Attack: one read fails as the draft is drawn, whichever it is, and the change comes with what goes and no word of what it gives
func TestAChangeIsServedWithAllItGivesOrNotAtAll(t *testing.T) {
	never, n := -1, 0
	nth := &n
	*nth = never
	r := newDraftRigOn(t, failsOnce{stubDomainSource{yaml: rulesYAML}, nth}, WithMandatesToolTitles(classedTools{
		"refund_charge": {Class: mandate.ClassMoney, Known: true, HandsOutRead: true, AppName: "Stripe", Amount: "amount", AmountUnit: "EUR"}}))
	draft := func(limits ...any) map[string]any {
		b := map[string]any{"agent_id": "rae", "label": "Rae", "actions": []any{map[string]any{"tool": "refund_charge", "action": "refund_charge"}},
			"rules": []any{map[string]any{"tool": "refund_charge", "each_call": "runs", "limits": limits}}}
		out := doIn(t, r.mux, admin(), "en", http.MethodPost, "/v1/me/agent-drafts/preview", b)
		b["openings_digest"], b["suggested"] = out["openings_digest"], []any{}
		return b
	}
	limit := func(most int, window, past string) map[string]any {
		return map[string]any{"of": "sum(amount)", "most": most, "window": window, "past": past, "currency": "EUR"}
	}
	day := limit(20000, "calendar_day", "refused")
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts", draft(limit(8000, "each", "asks"), day)); rr.Code != http.StatusCreated {
		t.Fatalf("before: %d %s", rr.Code, rr.Body)
	}
	rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts", draft(day))
	var made map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &made); err != nil || made["status"] != "draft" {
		t.Fatalf("the change: %d %s", rr.Code, rr.Body)
	}
	r.h.store = cardsFailOnce{r.store, nth}
	served, held := 0, 0
	for at := 1; at <= 40; at++ {
		*nth = at
		rr := do(t, r.mux, admin(), http.MethodGet, "/v1/me/agent-drafts/"+jsonStr(made["id"]), nil)
		failed := *nth <= 0
		var out map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		switch lines := mustJSON(t, out["category_lines"]); {
		case rr.Code != http.StatusOK:
			held++
		case !strings.Contains(lines, "Lets refund charge go by itself"):
			t.Errorf("read %d failed, and it's served without the line: %s", at, lines)
		default:
			served++
		}
		if !failed {
			break // fewer reads than that
		}
	}
	if served == 0 || held == 0 {
		t.Errorf("served %d times and held %d: no read failed that matters, or none went well", served, held)
	}
	t.Logf("served %d, held %d", served, held)
}
