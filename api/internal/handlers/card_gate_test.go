package handlers

import (
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// gateRow is one drafted grant, the gate KIFF serves for it, and the
// mandate.Grant it is, so the served gate can be checked against what KIFF
// decides for the same call.
type gateRow struct {
	grant map[string]any
	g     mandate.Grant
	want  string
}

// Invariant: the gate KIFF serves on a drafted grant is what KIFF does with that call on the Card: closed where it refuses, asks where it holds each call for the owner, limits where a count of all the Card's calls answers it, open where a delete runs with nothing counting it, and "unknown" (never limits or open) where the gateway hasn't said whether a call hands out access
// Category: authority
// Attack: an app shows "asks you every time" for a money lookup KIFF refuses, "closed" for a delete KIFF runs, "within the Card's limits" for an unreviewed irreversible call that asks, or a hands-out tool stored before the column as running within limits, so the person signs a Card that does other than it says
// Refused: each gate is checked against mandate.Trial on the same Card and call; a hands-out tool asks; an unwritten class_hands_out reads unknown
func TestTheServedGateIsWhatKIFFDecides(t *testing.T) {
	money := []any{map[string]any{"class": "money"}}
	classes := map[string]tooloutcome.ToolClass{
		"refund":               {Class: "money", Known: true, HandsOutRead: true},
		"search_charges":       {Class: "money", Known: true, HandsOutRead: true},
		"list_payment_intents": {Class: "money", Known: true, HandsOutRead: true},
		"retrieve_refund":      {Class: "money", Known: true, HandsOutRead: true},
		"list_refunds":         {Class: "money", Known: true, HandsOutRead: true},
		"send_invoice":         {Class: "irreversible", Known: true, HandsOutRead: true},
		"void_invoice":         {Class: "irreversible", HandsOutRead: true},
		"delete_draft":         {Class: "delete", Known: true, HandsOutRead: true},
		"archive_customer":     {Class: "delete", Known: true, HandsOutRead: true},
		"share_link":           {Class: "irreversible", Known: true, HandsOut: true, HandsOutRead: true},
		"stored_before":        {Class: "irreversible", Known: true},
		"delete_before":        {Class: "delete", Known: true},
		"update_note":          {Class: "irreversible", Unproved: true, HandsOutRead: true},
		"execute_order":        {Class: "irreversible", Unknown: true, HandsOutRead: true},
		"list_orders":          {Class: "read", Known: true, HandsOutRead: true},
		"update_contact":       {Class: "write", Known: true, HandsOutRead: true},
	}
	opens := func(class string) []mandate.Opening { return []mandate.Opening{{Class: class}} }
	row := func(action, class, kind, want string) gateRow {
		g := map[string]any{"action": action}
		mg := mandate.Grant{Action: action, Kind: kind}
		if class != "" {
			g["opens"] = []any{map[string]any{"class": class}}
			mg.Opens = opens(class)
		}
		if kind != "" {
			g["kind"] = kind
		}
		return gateRow{g, mg, want}
	}

	// Case A, the Refunds desk Card, with a daily sum and no count.
	desk := []gateRow{
		{map[string]any{"action": "refund", "opens": money}, mandate.Grant{Action: "refund", Opens: opens("money")}, gateAsks},
		row("search_charges", "", "", gateClosed),
		row("list_payment_intents", "", "", gateClosed),
		row("retrieve_refund", "", "", gateClosed),
		{map[string]any{"action": "list_refunds", "opens": []any{map[string]any{"class": "money", "argument": "livemode", "value": "false"}}},
			mandate.Grant{Action: "list_refunds", Opens: []mandate.Opening{{Class: "money", Argument: "livemode", Value: "false"}}}, gateAsks},
		row("list_orders", "", "", gateNone),
	}
	// Case B, an invoice Card that runs 20 calls a day on its own.
	invoices := []gateRow{
		row("send_invoice", "irreversible", "", gateLimits),
		row("void_invoice", "irreversible", "", gateAsks),
		row("delete_draft", "delete", "", gateLimits),
		row("archive_customer", "", "", gateClosed),
		row("share_link", "irreversible", "", gateAsks),
		row("stored_before", "irreversible", "", gateUnknown),
		row("delete_before", "delete", "", gateUnknown),
		row("update_note", "irreversible", "", gateLimits),
		row("execute_order", "irreversible", "", gateAsks),
		row("execute_order", "irreversible", "write", gateLimits),
		row("void_invoice", "irreversible", "irreversible", gateAsks),
		row("update_contact", "", "", gateNone),
	}
	// Case C, a Card whose only total is a sum: an opened delete runs with
	// nothing counting it, and a reviewed send asks.
	sums := []gateRow{
		row("delete_draft", "delete", "", gateOpen),
		row("send_invoice", "irreversible", "", gateAsks),
	}
	sum := map[string]any{"quantity": "sum", "parameter": "amount_cents", "limit": float64(40800), "window": "calendar_day"}
	count := map[string]any{"quantity": "count", "limit": float64(20), "window": "calendar_day"}
	daySum := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Limit: 40800, Window: mandate.WindowCalendarDay}
	dayCount := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 20, Window: mandate.WindowCalendarDay}

	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name string
		rows []gateRow
		json []any
		aggs []mandate.Aggregate
	}{
		{"A", desk, []any{sum}, []mandate.Aggregate{daySum}},
		{"B", invoices, []any{count}, []mandate.Aggregate{dayCount}},
		{"C", sums, []any{sum}, []mandate.Aggregate{daySum}},
	} {
		grants := make([]any, 0, len(c.rows))
		for _, r := range c.rows {
			grants = append(grants, r.grant)
		}
		card := map[string]any{"domain": "gateway", "grants": grants, "aggregates": c.json}
		withKindFloors(card, classes)
		for i, g := range jsonObjects(card["grants"]) {
			r := c.rows[i]
			if g["gate"] != r.want {
				t.Errorf("%s %s (kind %q): gate %v, want %s", c.name, r.g.Action, r.g.Kind, g["gate"], r.want)
			}
			tc := classes[r.g.Action]
			if tc.HandsOut || !tc.HandsOutRead || r.want == gateNone {
				continue
			}
			// The same call, as classInto shapes it, through KIFF's decide.
			m := mandate.Mandate{ID: "card-" + c.name, TenantID: "t1", Subject: "agent://a", Domain: gatewayDomain, Environment: "prod",
				Grants: []mandate.Grant{r.g}, Aggregates: c.aggs, OnExceed: mandate.OnExceedOwner,
				ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour)}
			req := mandate.Request{Subject: "agent://a", Domain: gatewayDomain, Environment: "prod", Action: r.g.Action,
				Parameters: map[string]int64{"amount_cents": 100}, K4: true, Class: tc.Class, ClassArgs: map[string]string{"livemode": "false"}}
			byKind := false
			if r.g.Kind != "" {
				if tc.Unknown && mandate.ClassRank(r.g.Kind) < mandate.ClassRank(tc.Class) {
					byKind = true
				} else if r.g.Kind != tc.Class {
					req.Class, byKind = r.g.Kind, true
				}
			}
			if req.Class == mandate.ClassMoney || req.Class == mandate.ClassIrreversible {
				req.OwnerAsk, req.OwnerAskWhy = "each_call", "every call waits for approval"
				req.OwnerAskUnlessCounted = req.Class == mandate.ClassIrreversible && (tc.Known || tc.Unproved || byKind)
			}
			d, err := mandate.Trial([]mandate.Mandate{m}, req, mandate.UsageFunc(func(string, mandate.Quantity, time.Time) (int64, error) { return 0, nil }), now)
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]mandate.Outcome{gateClosed: mandate.OutcomeCategoryClosed, gateAsks: mandate.OutcomeOwnerRequired,
				gateLimits: mandate.OutcomeWithinLimit, gateOpen: mandate.OutcomeWithinLimit}[r.want]
			if d.Outcome != want {
				t.Errorf("%s %s (kind %q): KIFF decides %s, the gate says %s", c.name, r.g.Action, r.g.Kind, d.Outcome, r.want)
			}
		}
	}

	// A tool with no class stored has no gate: the apps draw "not known".
	card := map[string]any{"domain": "gateway", "grants": []any{map[string]any{"action": "unconnected", "opens": money}}}
	if withKindFloors(card, classes); jsonObjects(card["grants"])[0]["gate"] != nil {
		t.Errorf("no class stored: %v", jsonObjects(card["grants"])[0])
	}
	// Two stored tools a grant meets in any case: hands out if either may,
	// and read only if both are.
	two := map[string]tooloutcome.ToolClass{
		"Send": {Class: "irreversible", Known: true, HandsOutRead: true},
		"send": {Class: "irreversible", Known: true, HandsOut: true, HandsOutRead: true},
		"SEND": {Class: "irreversible", Known: true},
	}
	for name, want := range map[string]string{"Send": gateAsks, "SEND": gateAsks} {
		cls := map[string]tooloutcome.ToolClass{"Send": two["Send"], name: two[name]}
		if name == "SEND" {
			cls = map[string]tooloutcome.ToolClass{"Send": two["Send"], "SEND": two["SEND"]}
			want = gateUnknown
		} else {
			cls["send"] = two["send"]
		}
		card := map[string]any{"domain": "gateway", "aggregates": []any{count},
			"grants": []any{map[string]any{"action": "send", "opens": []any{map[string]any{"class": "irreversible"}}}}}
		if withKindFloors(card, cls); jsonObjects(card["grants"])[0]["gate"] != want {
			t.Errorf("with %s: gate %v, want %s", name, jsonObjects(card["grants"])[0]["gate"], want)
		}
	}
}
