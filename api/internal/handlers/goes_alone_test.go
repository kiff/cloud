package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// goesAlone is a rig on classes, and what a change of tool from one way of having it to another shows: its list, by category.
func goesAlone(t *testing.T, classes classedTools, tool string, from, to map[string]any) (lines map[string][]string, waits bool) {
	t.Helper()
	yaml := rulesYAML
	for name := range classes {
		if !strings.Contains(yaml, "name: "+name+"\n") {
			yaml += "  - name: " + name + "\n    allowed_states: [requested]\n    required_permissions: [tools.call]\n    risk: low\n    approval: never\n    executor: cloud.proxy\n"
		}
	}
	r := newDraftRigOn(t, stubDomainSource{yaml: yaml}, WithMandatesToolTitles(classes))
	preview := func(way map[string]any) (map[string]any, map[string]any) {
		rule := map[string]any{"tool": tool}
		maps.Copy(rule, way)
		b := map[string]any{"agent_id": "rae", "label": "Rae", "rules": []any{rule}, "actions": []any{map[string]any{"tool": tool, "action": tool}}}
		rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", b)
		var out map[string]any
		if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil || rr.Code != http.StatusOK && out["error"] != "nothing_to_sign" {
			t.Fatalf("%s: preview %d %s", tool, rr.Code, rr.Body)
		}
		b["openings_digest"], b["suggested"] = out["openings_digest"], []any{}
		return b, out
	}
	b, _ := preview(from)
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts", b); rr.Code != http.StatusCreated {
		t.Fatalf("%s: %d %s", tool, rr.Code, rr.Body)
	}
	b, out := preview(to) // with no lines where KIFF would write the same Cards
	lines = map[string][]string{}
	for _, l := range jsonObjects(out["category_lines"]) {
		lines[jsonStr(l["category"])] = append(lines[jsonStr(l["category"])], jsonStr(l["words"]))
	}
	rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts", b)
	var made map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &made)
	return lines, made["status"] == "draft" && made["confirm_key"] == "critical"
}

// Invariant: a change says that a tool goes by itself of the calls that asked on today's Cards and won't, and of no others: each of them,
// some of them, or those past a limit
// Category: authority, truth of what's said
// Attack: a look that goes ahead gets a limit, and the first line above the yes says that it asked until now, since one rule of its app
// holds a few of its calls; or a limit past which it asked is raised, and nothing says that nobody is asked any more
// Refused: each way to have a tool, against each other way, there and back, for each kind of tool; what's said waits for a yes
func TestGoesByItselfIsSaidOfTheCallsThatAsked(t *testing.T) {
	classes := classedTools{
		"read_mail":    {Class: mandate.ClassRead, Known: true, HandsOutRead: true},
		"list_mail":    {Class: mandate.ClassRead, Known: true, HandsOut: true, HandsOutRead: true}, // a few of its calls let somebody in, by a rule of its whole app
		"post_message": {Class: mandate.ClassWrite, Known: true, HandsOutRead: true},
		"send_mail":    {Class: mandate.ClassIrreversible, Known: true, HandsOutRead: true},
		"some_mail":    {Class: mandate.ClassIrreversible, Known: true, HandsOutRead: true, Sheds: true}, // a call of it that reaches nobody is a plain change
		"new_tool":     {Class: mandate.ClassIrreversible, Unknown: true, HandsOutRead: true},
	}
	type way struct {
		most int // 0: none
		asks bool
	}
	ways := map[string]way{"no figure": {}, "20, then asks": {20, true}, "20, then refused": {20, false}, "50, then asks": {50, true}, "50, then refused": {50, false}, "each call asks": {-1, true}}
	body := func(w way) map[string]any {
		switch {
		case w.most < 0:
			return map[string]any{"each_call": "asks"}
		case w.most == 0:
			return map[string]any{"each_call": "runs"}
		}
		return map[string]any{"each_call": "runs", "limits": []any{map[string]any{"of": "count", "most": w.most, "window": "calendar_day", "past": map[bool]string{true: "asks", false: "refused"}[w.asks]}}}
	}
	for tool := range classes {
		// With no figure each call of a send asks, by the count of none that KIFF writes for it, and none of a look or a harmless change.
		// One that nobody knows asks at each call, whatever is said.
		each := func(w way) bool {
			return w.most < 0 || w.most == 0 && (tool == "send_mail" || tool == "some_mail") || tool == "new_tool"
		}
		name := strings.ReplaceAll(tool, "_", " ")
		for from, was := range ways {
			for to, is := range ways {
				if from == to {
					continue
				}
				want := ""
				switch {
				case each(is):
				case each(was):
					want = "Lets " + name + " go by itself, where each call asked you first"
				case was.most > 0 && was.asks && (is.most == 0 || is.most > was.most):
					want = fmt.Sprintf("Lets %s go by itself, where past %d calls a day it asked you first", name, was.most)
				}
				if want != "" && is.most > 0 {
					want += fmt.Sprintf(": %d calls a day", is.most)
				}
				lines, waits := goesAlone(t, classes, tool, body(was), body(is))
				var said []string
				for _, l := range lines[moreCategory] {
					if strings.Contains(l, "by itself") {
						said = append(said, l)
					}
				}
				if strings.Join(said, "\n") != want {
					t.Errorf("%s, from %q to %q:\n said %q\n want %q", tool, from, to, said, want)
				}
				if want != "" && !waits {
					t.Errorf("%s, from %q to %q: on with no yes", tool, from, to)
				}
			}
		}
	}
}

// Invariant: a change of a taf that somebody has says what it does to their calls, both ways
// Category: money, authority, truth of what's said
// Attack: "never look more than two times a day" on an Outlook look that goes ahead, whose app has a rule that holds a few of its calls: it
// read as a tool that asked until now. And "don't ask me past €20 any more, and never refund more than €50": nothing said that refunds
// go by themselves up to €50, nor that a call that shares is refused and no longer asked about
func TestTheChangesThatTwoPeopleMadeAreSaidAsTheyAre(t *testing.T) {
	classes := classedTools{
		"refund_charge": {Class: mandate.ClassMoney, Known: true, HandsOut: true, HandsOutRead: true, Amount: "amount", AmountUnit: "EUR", AppName: "Stripe"},
		"list_mail":     {Class: mandate.ClassRead, Known: true, HandsOut: true, HandsOutRead: true, AppName: "Outlook"},
	}
	runs := func(of string, most int, past string) map[string]any {
		l := map[string]any{"of": of, "most": most, "window": "calendar_day", "past": past}
		if of != "count" {
			l["currency"] = "EUR"
		}
		return map[string]any{"each_call": "runs", "limits": []any{l}}
	}
	free, twice := map[string]any{"each_call": "runs"}, runs("count", 2, "refused")
	asks, most := runs("sum(amount)", 2000, "asks"), runs("sum(amount)", 5000, "refused")
	const shares = "Share something, or invite someone or let them in, with Stripe: asks you first"
	for name, c := range map[string]struct {
		tool       string
		from, to   map[string]any
		more, gone string
	}{
		"two looks a day":            {"list_mail", free, twice, "", ""},
		"and as many as it likes":    {"list_mail", twice, free, "", "No longer: list mail: 2 calls a day, UTC, then calls are refused"},
		"€50 a day, and no question": {"refund_charge", asks, most, "Lets refund charge go by itself, where past €20 in total a day it asked you first: €50 in total a day", "No longer: " + shares},
		"and back":                   {"refund_charge", most, asks, "Holds work outside the Card for you instead of refusing it", ""},
		"€50 a day, then it asks":    {"refund_charge", asks, runs("sum(amount)", 5000, "asks"), "Lets refund charge go by itself, where past €20 in total a day it asked you first: €50 in total a day", ""},
		"€20 a day, then refused":    {"refund_charge", asks, runs("sum(amount)", 2000, "refused"), "", "No longer: " + shares},
		"€10 a day, then refused":    {"refund_charge", asks, runs("sum(amount)", 1000, "refused"), "", "No longer: " + shares},
	} {
		lines, _ := goesAlone(t, classes, c.tool, c.from, c.to)
		if more, gone := strings.Join(lines[moreCategory], "\n"), strings.Join(lines[goneCategory], "\n"); more != c.more || gone != c.gone {
			t.Errorf("%s:\n more %q\n want %q\n gone %q\n want %q", name, more, c.more, gone, c.gone)
		}
	}
}

// Where what a tool does isn't kept, or can't be read, a change that puts a figure on it says that it goes by itself, and nothing of what
// asked: KIFF can't tell.
func TestGoesByItselfStaysSaidWhereNobodyCanTell(t *testing.T) {
	guard, twenty := mandate.KIFFGuard(), mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 20, Window: mandate.WindowCalendarDay}
	card := func(a mandate.Aggregate, opens []mandate.Opening) mandate.Mandate {
		return mandate.Mandate{ID: "a", TenantID: "t1", Subject: "rae", Domain: gatewayDomain, Grants: []mandate.Grant{{Action: "read_mail", Opens: opens}}, Aggregates: []mandate.Aggregate{a}, OnExceed: mandate.OnExceedOwner}
	}
	look := tooloutcome.ToolClass{Class: mandate.ClassRead, Known: true, HandsOutRead: true}
	for name, c := range map[string]struct {
		opts  []MandatesOption
		opens []mandate.Opening
		said  string
	}{
		"a look":                     {[]MandatesOption{WithMandatesToolTitles(classedTools{"read_mail": look})}, nil, ""},
		"no class is kept of it":     {[]MandatesOption{WithMandatesToolTitles(classedTools{"other": look})}, nil, "Lets read mail go by itself: 20 calls a day"},
		"some calls hand out access": {[]MandatesOption{WithMandatesToolTitles(classedTools{"read_mail": {Class: mandate.ClassRead, Known: true, HandsOut: true, HandsOutRead: true}})}, nil, ""},
		"those that reach somebody asked, on a Card with no count of none": {[]MandatesOption{WithMandatesToolTitles(classedTools{"read_mail": {Class: mandate.ClassIrreversible, Known: true, HandsOutRead: true, Sheds: true}})},
			[]mandate.Opening{{Class: mandate.ClassIrreversible}}, "Lets read mail go by itself, where some of its calls asked you first: 20 calls a day"},
		"nobody can be asked": {nil, nil, "Lets read mail go by itself: 20 calls a day"},
	} {
		r := newDraftRig(t, c.opts...)
		if err := r.store.Issue(context.Background(), card(guard, c.opens), "ana"); err != nil {
			t.Fatal(err)
		}
		ws, err := r.h.widensInForce(httptest.NewRequest(http.MethodGet, "/", nil), "t1", []mandate.Mandate{card(twenty, c.opens)})
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, w := range ws {
			if w.Kind == mandate.GoesAlone {
				got += w.Words
			}
		}
		if got != c.said {
			t.Errorf("%s: said %q, want %q: %+v", name, got, c.said, ws)
		}
	}
}

// Invariant: a limit over several tools says of each of them that it goes by itself past it now, and how far only where that's one answer
// Category: authority, truth of what's said
// Attack: three calls a day for two tools together, then it asks; nine are signed, and the line names one of the two
func TestALimitOverSeveralToolsNamesEachThatGoes(t *testing.T) {
	look := tooloutcome.ToolClass{Class: mandate.ClassRead, Known: true, HandsOutRead: true}
	nobodyKnows := tooloutcome.ToolClass{Class: mandate.ClassIrreversible, Unknown: true, HandsOutRead: true}
	grants := []mandate.Grant{{Action: "read_mail"}, {Action: "read_page", Opens: []mandate.Opening{{Class: mandate.ClassIrreversible}}}}
	card := func(id string, most int64, gs ...mandate.Grant) mandate.Mandate {
		return mandate.Mandate{ID: id, TenantID: "t1", Subject: "rae", Domain: gatewayDomain, Grants: gs, OnExceed: mandate.OnExceedOwner,
			Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: most, Window: mandate.WindowCalendarDay}}}
	}
	for name, c := range map[string]struct {
		beside *mandate.Mandate
		other  tooloutcome.ToolClass
		want   string
	}{
		"one limit binds both":       {nil, look, "Lets read mail, read page go by itself, where past 3 calls a day it asked you first: 9 calls a day"},
		"one goes on asking":         {nil, nobodyKnows, "Lets read mail go by itself, where past 3 calls a day it asked you first: 9 calls a day"},
		"one has a limit of its own": {new(card("b", 6, grants[1])), look, "Lets read mail, read page go by itself, where past 3 calls a day it asked you first"},
	} {
		r := newDraftRig(t, WithMandatesToolTitles(classedTools{"read_mail": look, "read_page": c.other}))
		cards := []mandate.Mandate{card("a", 3, grants...)}
		if c.beside != nil {
			cards = append(cards, *c.beside)
		}
		for _, m := range cards {
			if err := r.store.Issue(context.Background(), m, "ana"); err != nil {
				t.Fatal(err)
			}
		}
		ws, err := r.h.widensInForce(httptest.NewRequest(http.MethodGet, "/", nil), "t1", []mandate.Mandate{card("a", 9, grants...)})
		if err != nil || len(ws) != 1 || ws[0].Words != c.want {
			t.Errorf("%s: %v %+v, want %q", name, err, ws, c.want)
		}
	}

	// One whose each call asked, and that goes now, is said as that alone: it never went up to the figure that's raised. And one that KIFF
	// keeps no class of is never said to have asked past it.
	for name, before := range map[string][]mandate.Mandate{
		"each call of one asked": {card("a", 3, grants...), card("b", 0, grants[1])},
		"one that nobody knows":  {card("a", 3, grants...)},
	} {
		classes := classedTools{"read_mail": look}
		if len(before) > 1 {
			classes["read_page"] = look
		}
		r := newDraftRig(t, WithMandatesToolTitles(classes))
		for _, m := range before {
			if err := r.store.Issue(context.Background(), m, "ana"); err != nil {
				t.Fatal(err)
			}
		}
		ws, err := r.h.widensInForce(httptest.NewRequest(http.MethodGet, "/", nil), "t1", []mandate.Mandate{card("a", 9, grants...)})
		var said []string
		for _, w := range ws {
			said = append(said, w.Words)
		}
		if want := "Lets read mail go by itself, where past 3 calls a day it asked you first: 9 calls a day"; err != nil || !slices.Contains(said, want) {
			t.Errorf("%s: %v %q, want %q", name, err, said, want)
		}
	}
}
