package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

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
		{"a Card is written", []any{look, rule("refund_charge", "asks")}, []any{look, rule("refund_charge", "runs", day200)}, "Lets refund charge go by itself, where each call asked you first: €200 in total a day"},
		{"a look goes by itself", []any{rule("read_charge", "asks"), rule("post_message", "runs")}, []any{look, rule("post_message", "runs")}, "Lets read charge go by itself, where each call asked you first"},
		{"a look at somebody's pay is opened", []any{look, rule("read_pay", "asks")}, []any{look, rule("read_pay", "runs")}, "Reads other people's"},
		{"a figure goes up", []any{look, rule("refund_charge", "runs", day200)}, []any{look, rule("refund_charge", "runs", sum(50000, "calendar_day", "refused"))}, ""},
		{"a day turned into a week", []any{look, rule("refund_charge", "runs", day200)}, []any{look, rule("refund_charge", "runs", sum(20000, "rolling_7d", "refused"))}, ""},
		{"the only limit goes", []any{look, rule("post_message", "runs", count(3, "calendar_day", "asks"))}, []any{look, rule("post_message", "runs")}, ""},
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
				said, figure := jsonStr(w["words"]), w["kind"] == "aggregate" || w["kind"] == "per_action" || w["kind"] == "purchase"
				if !slices.Contains(more, said) && !(figure && len(other) > 0) {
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
