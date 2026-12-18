package handlers

import (
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: a grant on a Card whose count of 0 holds every call of its action ("Each call asks you first") is served asks where the Card comes home, a read's and a change's too, and closed where it doesn't, as KIFF decides those calls: the count's breach holds each one for the owner or refuses it
// Category: authority
// Attack: a read the person agreed "asks you each time" is drafted on a Card that holds every call, KIFF holds each one, but the served gate says none, so an app or a check that reads the gate says the read runs unasked and refuses the right Card, or a Card that refuses every call reads as running within its limits
// Refused: each row is checked against mandate.Trial on the same Card and call; a count of 0 over other actions, or one that isn't a calendar day's, changes nothing
func TestACountOfZeroIsServedAsTheAskOrRefusalItIs(t *testing.T) {
	classes := map[string]tooloutcome.ToolClass{
		"read_charge":    {Class: "read", Known: true, HandsOutRead: true},
		"update_contact": {Class: "write", Known: true, HandsOutRead: true},
		"send_invoice":   {Class: "irreversible", Known: true, HandsOutRead: true},
		"delete_draft":   {Class: "delete", Known: true, HandsOutRead: true},
		"refund":         {Class: "money", Known: true, HandsOutRead: true, Amount: "amount_cents"},
		"share_link":     {Class: "irreversible", Known: true, HandsOut: true, HandsOutRead: true},
		"archive":        {Class: "delete", Known: true, HandsOutRead: true},
	}
	type row struct {
		action, opens string
		within        bool
		home, refused string // the gate where the Card comes home, and where it refuses
	}
	rows := []row{
		{"read_charge", "", false, gateAsks, gateClosed},
		{"update_contact", "", false, gateAsks, gateClosed},
		{"send_invoice", "irreversible", false, gateAsks, gateClosed},
		{"delete_draft", "delete", false, gateAsks, gateClosed},
		{"refund", "money", true, gateAsks, gateClosed},
		{"share_link", "irreversible", false, gateAsks, gateClosed},
		// A class the Card doesn't open is closed either way: K4 refuses it
		// before anything is counted.
		{"archive", "", false, gateClosed, gateClosed},
	}
	cap5 := []mandate.PerActionLimit{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Max: 500}}
	zero := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 0, Window: mandate.WindowCalendarDay}
	daySum := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Limit: 40800, Window: mandate.WindowCalendarDay}
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	for _, onExceed := range []string{mandate.OnExceedOwner, mandate.OnExceedRefuse} {
		for _, r := range rows {
			g := mandate.Grant{Action: r.action}
			if r.opens != "" {
				g.Opens = []mandate.Opening{{Class: r.opens, Within: r.within}}
			}
			if r.within {
				g.PerAction = cap5
			}
			m := mandate.Mandate{ID: "card-zero", TenantID: "t1", Subject: "agent://a", Domain: gatewayDomain, Environment: "prod",
				Grants: []mandate.Grant{g}, Aggregates: []mandate.Aggregate{zero, daySum}, OnExceed: onExceed,
				ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour)}
			tc := classes[r.action]
			v := gateOfBeside(m, g, tc, nil, now)
			want := r.home
			if onExceed == mandate.OnExceedRefuse {
				want = r.refused
			}
			if v.gate != want {
				t.Errorf("%s on a Card that %s past its limits: gate %s, want %s", r.action, onExceed, v.gate, want)
			}
			if v.gate != gateAsks && (v.why != "" || v.otherwise != "") || len(v.within) > 0 {
				t.Errorf("%s (%s): why %q else %q within %v, want none: every call is held or refused alike", r.action, onExceed, v.why, v.otherwise, v.within)
			}
			// The same call, through KIFF's decide: held for the owner where
			// the gate asks, refused where it's closed.
			req := mandate.Request{Subject: "agent://a", Domain: gatewayDomain, Environment: "prod", Action: r.action,
				Parameters: map[string]int64{"amount_cents": 100}, K4: true, Class: tc.Class, AmountArg: tc.Amount}
			if tc.HandsOut || tc.Class == mandate.ClassMoney || tc.Class == mandate.ClassIrreversible {
				req.OwnerAsk, req.OwnerAskWhy = "each_call", "every call waits for approval"
				req.OwnerAskUnlessCounted = !tc.HandsOut
			}
			d, err := mandate.Trial([]mandate.Mandate{m}, req, mandate.UsageFunc(func(string, mandate.Quantity, time.Time) (int64, error) { return 0, nil }), now)
			if err != nil {
				t.Fatal(err)
			}
			if d.Allowed() {
				t.Errorf("%s (%s): KIFF runs it unasked (%s), the gate says %s", r.action, onExceed, d.Outcome, v.gate)
			}
			if want == gateClosed && d.Outcome != mandate.OutcomeCategoryClosed && onExceed == mandate.OnExceedOwner {
				t.Errorf("%s (%s): KIFF decides %s, the gate says closed", r.action, onExceed, d.Outcome)
			}
		}
	}

	// A refund opened to run within its figures in test mode alone, and
	// asked otherwise: without the count of 0, its test-mode opening runs
	// within them (gate_within); with it, every call asks, that opening's
	// too.
	g := mandate.Grant{Action: "refund", PerAction: cap5, Opens: []mandate.Opening{
		{Class: "money", Within: true, Argument: "livemode", Value: "false"}, {Class: "money"}}}
	for _, aggs := range [][]mandate.Aggregate{{daySum}, {zero, daySum}} {
		m := mandate.Mandate{ID: "card-within", Grants: []mandate.Grant{g}, Aggregates: aggs, OnExceed: mandate.OnExceedOwner}
		v := gateOfBeside(m, g, classes["refund"], nil, now)
		if counted := len(aggs) == 2; v.gate != gateAsks || counted == (len(v.within) > 0) {
			t.Errorf("refund within in test mode, count of 0 %v: gate %s within %v", counted, v.gate, v.within)
		}
	}

	// A count of 0 that doesn't hold the action, or isn't a calendar day's,
	// leaves the gate as the class gives it.
	for name, agg := range map[string]mandate.Aggregate{
		"another action": {Quantity: mandate.Quantity{Kind: mandate.KindCount, Actions: []string{"send_invoice"}}, Limit: 0, Window: mandate.WindowCalendarDay},
		"an hour's":      {Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 0, Window: mandate.WindowRollingHour},
	} {
		g := mandate.Grant{Action: "read_charge"}
		m := mandate.Mandate{ID: "card-other", Grants: []mandate.Grant{g}, Aggregates: []mandate.Aggregate{agg}, OnExceed: mandate.OnExceedOwner}
		if v := gateOfBeside(m, g, classes["read_charge"], nil, now); v.gate != gateNone {
			t.Errorf("a count of 0 over %s: gate %s, want none", name, v.gate)
		}
	}

	// Served: the drafted read's row reads asks, as its Card's lines say.
	card := map[string]any{"domain": "gateway", "on_exceed": "owner",
		"grants":     []any{map[string]any{"action": "read_charge"}},
		"aggregates": []any{map[string]any{"quantity": "count", "limit": float64(0), "window": "calendar_day"}}}
	withKindFloors(card, classes)
	if g := jsonObjects(card["grants"])[0]; g["gate"] != gateAsks {
		t.Errorf("served: %v, want gate asks", g)
	}
	// A draft that names no policy is a new Card's: it comes home.
	delete(card, "on_exceed")
	if withKindFloors(card, classes); jsonObjects(card["grants"])[0]["gate"] != gateAsks {
		t.Errorf("served with no on_exceed: %v, want gate asks", jsonObjects(card["grants"])[0])
	}
	card["on_exceed"] = "refuse"
	if withKindFloors(card, classes); jsonObjects(card["grants"])[0]["gate"] != gateClosed {
		t.Errorf("served on a Card that refuses: %v, want gate closed", jsonObjects(card["grants"])[0])
	}
}
