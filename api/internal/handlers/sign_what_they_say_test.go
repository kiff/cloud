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

// saidCard is a drafted Card on one tool, held for its owner past its limits, opening class ("" for none), with the
// totals given.
func saidCard(tool, class string, totals ...map[string]any) map[string]any {
	g := map[string]any{"action": tool}
	if class != "" {
		g["opens"] = []map[string]any{{"class": class}}
	}
	if totals == nil {
		totals = []map[string]any{}
	}
	return map[string]any{"id": "rae-" + strings.ReplaceAll(tool, "_", "-"), "subject": "rae", "domain": "gateway", "on_exceed": mandate.OnExceedOwner,
		"grants": []map[string]any{g}, "aggregates": totals}
}

// Invariant: a person signs what they say with no figure they never gave: a Card needs none where each of its calls is
// plain work or asks them first
// Category: authority
// Attack: a Card with no figure on a tool that can run without asking and isn't plain work: money KIFF isn't told of, a
// delete it left closed, a tool with no class, a write on a Card that would refuse past the ceiling, a closed tool beside an open one
// Refused: each as before; "ask me before every payment", "do this for each one" and "these 40, then stop" sign, the
// first two under KIFF's ceiling marked as KIFF's, and every payment asks
func TestAPersonSignsWhatTheySayWithNoFigureOfOurs(t *testing.T) {
	zero := map[string]any{"quantity": "count", "limit": 0, "window": "calendar_day"}
	forty := map[string]any{"quantity": "count", "limit": 40, "window": "lifetime"}
	money := tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true, Amount: "amount_cents", AmountUnit: "EUR"}
	write := tooloutcome.ToolClass{Class: "write", Known: true, HandsOutRead: true}
	of := func(change func(*tooloutcome.ToolClass)) tooloutcome.ToolClass { tc := write; change(&tc); return tc }
	refusing := func(c map[string]any) map[string]any { c["on_exceed"] = mandate.OnExceedRefuse; return c }
	unsaid := func(c map[string]any) map[string]any { delete(c, "on_exceed"); return c }
	both := saidCard("post_reply", "")
	both["grants"] = []map[string]any{{"action": "post_reply"}, {"action": "refund"}}
	const none, amount = errNoAggregate, "limit the amount of refund(amount_cents)"
	for name, row := range map[string]struct {
		card    map[string]any
		reply   tooloutcome.ToolClass
		refund  tooloutcome.ToolClass
		says    string // the refusal, or "" where it signs
		gate    string // what a call of its first grant gets
		ceiling bool   // KIFF's ceiling is on it
	}{
		"ask me before every payment, each call asks": {saidCard("refund", "money", zero), write, money, "", gateAsks, false},
		"ask me before every payment, no total":       {saidCard("refund", "money"), write, money, "", gateAsks, true},
		"do this for each one":                        {saidCard("post_reply", ""), write, money, "", gateNone, true},
		"a write nobody reviewed":                     {saidCard("post_reply", "irreversible"), of(func(tc *tooloutcome.ToolClass) { tc.Class, tc.Known, tc.Unproved = "irreversible", false, true }), money, "", gateAsks, true},
		"ask me before each delete":                   {saidCard("post_reply", "delete"), of(func(tc *tooloutcome.ToolClass) { tc.Class = "delete" }), money, "", gateAsks, true},
		"these 40, then stop":                         {refusing(saidCard("post_reply", "", forty)), write, money, "", gateNone, false},

		"every payment, not saying what happens past a limit": {unsaid(saidCard("refund", "money")), write, money, "", gateAsks, true},
		"each one, not saying what happens past a limit":      {unsaid(saidCard("post_reply", "")), write, money, "", gateNone, true},

		"an amount on a tool not classed money": {saidCard("refund", "", map[string]any{"quantity": "count", "limit": 5, "window": "calendar_day"}), write, write, amount, "", false},
		"an amount on a tool only some of whose calls ask": {saidCard("refund", "irreversible", map[string]any{"quantity": "count", "limit": 5, "window": "calendar_day"}), write,
			of(func(tc *tooloutcome.ToolClass) { tc.HandsOut = true }), amount, "", false},
		"an amount on a tool with no class":      {saidCard("refund", "money"), write, tooloutcome.ToolClass{}, amount, "", false},
		"a payment on a Card that refuses":       {refusing(saidCard("refund", "money")), write, money, none, "", false},
		"a delete on a Card that refuses":        {refusing(saidCard("post_reply", "delete")), of(func(tc *tooloutcome.ToolClass) { tc.Class = "delete" }), money, none, "", false},
		"a delete left closed":                   {saidCard("post_reply", ""), of(func(tc *tooloutcome.ToolClass) { tc.Class = "delete" }), money, none, "", false},
		"a tool with no class":                   {saidCard("post_reply", ""), tooloutcome.ToolClass{}, money, errToolsUnclassed, "", false},
		"a write on a Card that refuses":         {refusing(saidCard("post_reply", "")), write, money, none, "", false},
		"a write beside a payment left closed":   {both, write, money, none, "", false},
		"an unreviewed write opened as a delete": {saidCard("post_reply", "delete"), of(func(tc *tooloutcome.ToolClass) { tc.Class, tc.Unproved = "irreversible", true }), money, none, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			tools := classedTools{"post_reply": row.reply, "refund": row.refund}
			r := newDraftRigOn(t, stubDomainSource{yaml: replyYAML}, WithMandatesToolTitles(tools), WithGuardOnAccept(true))
			rr := do(t, r.mux, agentKey("setup-agent", ""), http.MethodPost, "/v1/me/agent-drafts", map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{row.card}})
			var out struct {
				ID, Error string
				Lines     []struct{ Group, Category string } `json:"category_lines"`
			}
			_ = json.Unmarshal(rr.Body.Bytes(), &out)
			if row.says != "" {
				if rr.Code != http.StatusBadRequest || !strings.Contains(out.Error, row.says) {
					t.Fatalf("%d %q, want refused with %q", rr.Code, out.Error, row.says)
				}
				return
			}
			if rr.Code != http.StatusCreated {
				t.Fatalf("%d %q, want it drafted", rr.Code, out.Error)
			}
			d, err := r.drafts.Get(t.Context(), "t1", out.ID)
			if err != nil {
				t.Fatal(err)
			}
			var cards []map[string]any
			if err := json.Unmarshal(d.Cards, &cards); err != nil {
				t.Fatal(err)
			}
			m, ok := shownMandate(cards[0])
			if !ok {
				t.Fatalf("stored: %s", d.Cards)
			}
			if got := slices.ContainsFunc(m.Aggregates, mandate.Aggregate.Guard); got != row.ceiling {
				t.Errorf("KIFF's ceiling on it: %v, want %v (%s)", got, row.ceiling, d.Cards)
			}
			tc, _ := toolClassOf(tools, m.Grants[0].Action)
			if v := gateOf(m, m.Grants[0], tc); v.gate != row.gate {
				t.Errorf("a call gets %s, want %s", v.gate, row.gate)
			}
			// What they read of it, in one line for its category, is what a call gets.
			group := map[string]string{gateAsks: "asks_first", gateNone: "goes_ahead"}[row.gate]
			if len(out.Lines) == 0 || out.Lines[0].Group != group {
				t.Errorf("they read %+v, want %s first", out.Lines, group)
			}
		})
	}
}

// Invariant: past KIFF's ceiling a plain write asks its person, and says the limit is KIFF's
// Category: honesty
// Attack: the 10,001st write of a day refused and lost, or held as past a limit the person never set
// Refused: held, on KIFF's own total
func TestAWritePastKIFFsCeilingAsks(t *testing.T) {
	r := newDraftRig(t)
	m := mandate.Mandate{ID: "c", TenantID: "t1", Subject: "agent://a", Domain: gatewayDomain, OnExceed: mandate.OnExceedOwner,
		ValidFrom: r.now.Add(-1), ValidUntil: r.now.Add(1e12), Grants: []mandate.Grant{{Action: "add_lead"}}, Aggregates: []mandate.Aggregate{mandate.KIFFGuard()}}
	req := mandate.Request{Subject: "agent://a", Domain: gatewayDomain, Action: "add_lead", K4: true, Class: "write"}
	at := func(n int64) mandate.Decision {
		d, err := mandate.Trial([]mandate.Mandate{m}, req, mandate.UsageFunc(func(string, mandate.Quantity, time.Time) (int64, error) { return n, nil }), r.now)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	if d := at(mandate.GuardLimit - 1); !d.Allowed() {
		t.Errorf("the last write within it: %s (%s)", d.Outcome, d.Reason)
	}
	d := at(mandate.GuardLimit)
	if d.Outcome != mandate.OutcomeOwnerRequired || len(d.Breaches) != 1 || d.Breaches[0].Origin != mandate.OriginGuard {
		t.Errorf("past it: %s %+v, want held on KIFF's own total", d.Outcome, d.Breaches)
	}
}
