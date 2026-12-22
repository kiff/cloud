package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: a grant on a Card whose count of 0 holds every call of its action ("Each call asks you first") is served asks where the Card comes home, a read's and a change's too, and closed where it doesn't, as KIFF decides those calls: the count's breach holds each one for the owner or refuses it
// Category: authority
// Attack: a read the person agreed "asks you each time" is drafted on a Card that holds every call, KIFF holds each one, but the served gate says none, so an app or a check that reads the gate says the read runs unasked and refuses the right Card, or a Card that refuses every call reads as running within its limits
// Refused: each row, in each window a total resets over, is checked against mandate.Trial on the same Card and call; a hands-out read keeps its access gate where the Card comes home and loses it where the Card refuses; a count of 0 per an item the tool declares asks or refuses alike, a call naming one and one naming none, and where what it declares is unread is served unknown, never asks; a count of 0 over other actions, or per an item the tool doesn't declare, changes nothing
func TestACountOfZeroIsServedAsTheAskOrRefusalItIs(t *testing.T) {
	classes := map[string]tooloutcome.ToolClass{
		"read_charge":    {Class: "read", Known: true, HandsOutRead: true},
		"update_contact": {Class: "write", Known: true, HandsOutRead: true},
		"send_invoice":   {Class: "irreversible", Known: true, HandsOutRead: true},
		"delete_draft":   {Class: "delete", Known: true, HandsOutRead: true},
		"refund":         {Class: "money", Known: true, HandsOutRead: true, Amount: "amount_cents", AmountUnit: "EUR"},
		"share_link":     {Class: "irreversible", Known: true, HandsOut: true, HandsOutRead: true},
		"archive":        {Class: "delete", Known: true, HandsOutRead: true},
		"share_read":     {Class: "read", Known: true, HandsOut: true, HandsOutRead: true},
	}
	type row struct {
		action, opens string
		within        bool
		home, refused string // the gate where the Card comes home, and where it refuses
		homeWhy       string // gate_why where it comes home, with gate_else asks
	}
	rows := []row{
		{"read_charge", "", false, gateAsks, gateClosed, ""},
		{"update_contact", "", false, gateAsks, gateClosed, ""},
		{"send_invoice", "irreversible", false, gateAsks, gateClosed, ""},
		{"delete_draft", "delete", false, gateAsks, gateClosed, ""},
		{"refund", "money", true, gateAsks, gateClosed, ""},
		{"share_link", "irreversible", false, gateAsks, gateClosed, ""},
		// A class the Card doesn't open is closed either way: K4 refuses it
		// before anything is counted.
		{"archive", "", false, gateClosed, gateClosed, ""},
		// A read whose calls may hand out access, irreversible unopened: those
		// calls are closed (gate_why access) and the others ask where the Card
		// comes home; where it refuses, every call is refused alike.
		{"share_read", "", false, gateClosed, gateClosed, gateWhyAccess},
	}
	cap5 := []mandate.PerActionLimit{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Max: 500}}
	daySum := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Limit: 40800, Window: mandate.WindowCalendarDay}
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	windows := []mandate.Window{mandate.WindowCalendarDay, mandate.WindowRollingHour, mandate.WindowRollingDay, mandate.WindowRollingWeek, mandate.WindowLifetime}
	for _, window := range windows {
		zero := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 0, Window: window}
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
					t.Errorf("%s, a count of 0 %s, on a Card that %s past its limits: gate %s, want %s", r.action, window, onExceed, v.gate, want)
				}
				wantWhy, wantElse := "", ""
				if onExceed == mandate.OnExceedOwner && r.homeWhy != "" {
					wantWhy, wantElse = r.homeWhy, gateAsks
				}
				if v.why != wantWhy || v.otherwise != wantElse || len(v.within) > 0 {
					t.Errorf("%s (%s, %s): why %q else %q within %v, want why %q else %q and none within", r.action, window, onExceed, v.why, v.otherwise, v.within, wantWhy, wantElse)
				}
				// The same call, through KIFF's decide: held for the owner where
				// the gate asks, refused where it's closed.
				req := mandate.Request{Subject: "agent://a", Domain: gatewayDomain, Environment: "prod", Action: r.action,
					Parameters: map[string]int64{"amount_cents": 100}, K4: true, Class: tc.Class, AmountArg: tc.Amount}
				if tc.HandsOut || tc.Class == mandate.ClassMoney || tc.Class == mandate.ClassIrreversible {
					req.OwnerAsk, req.OwnerAskWhy = "each_call", "every call waits for approval"
					req.OwnerAskUnlessCounted = !tc.HandsOut
				}
				// A call that hands out access is irreversible at least (the
				// gateway's CallClassBy).
				if tc.HandsOut && mandate.ClassRank(req.Class) < mandate.ClassRank(mandate.ClassIrreversible) {
					req.Class = mandate.ClassIrreversible
				}
				d, err := mandate.Trial([]mandate.Mandate{m}, req, mandate.UsageFunc(func(string, mandate.Quantity, time.Time) (int64, error) { return 0, nil }), now)
				if err != nil {
					t.Fatal(err)
				}
				if d.Allowed() {
					t.Errorf("%s (%s, %s): KIFF runs it unasked (%s), the gate says %s", r.action, window, onExceed, d.Outcome, v.gate)
				}
				if want == gateClosed && d.Outcome != mandate.OutcomeCategoryClosed && onExceed == mandate.OnExceedOwner {
					t.Errorf("%s (%s, %s): KIFF decides %s, the gate says closed", r.action, window, onExceed, d.Outcome)
				}
			}
		}
	}
	zero := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 0, Window: mandate.WindowCalendarDay}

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

	// A count of 0 per an item the tool declares stops each of its calls: one
	// that names an item is past 0 for it, one that names none can't be
	// counted and is held. Asks where the Card comes home, closed where it
	// refuses, as KIFF decides both calls. Where what the tool declares
	// wasn't read, it stops every call or none: unknown, never asks.
	perInvoice := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount, Per: "Invoice"}, Limit: 0, Window: mandate.WindowLifetime}
	declaresInvoice := map[string]bool{"invoice": true, "note": true}
	for _, onExceed := range []string{mandate.OnExceedOwner, mandate.OnExceedRefuse} {
		for _, action := range []string{"read_charge", "update_contact"} {
			g := mandate.Grant{Action: action}
			m := mandate.Mandate{ID: "card-per", TenantID: "t1", Subject: "agent://a", Domain: gatewayDomain, Environment: "prod",
				Grants: []mandate.Grant{g}, Aggregates: []mandate.Aggregate{perInvoice}, OnExceed: onExceed,
				ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour)}
			want := gateAsks
			if onExceed == mandate.OnExceedRefuse {
				want = gateClosed
			}
			for name, c := range map[string]struct {
				declares map[string]bool
				want     string
			}{"declared": {declaresInvoice, want}, "unread": {nil, gateUnknown}} {
				tc := classes[action]
				tc.Declares = c.declares
				if v := gateOfBeside(m, g, tc, nil, now); v.gate != c.want || v.why != "" || v.otherwise != "" {
					t.Errorf("%s, 0 per invoice %s, on a Card that %s past its limits: %+v, want gate %s", action, name, onExceed, v, c.want)
				}
			}
			for _, sent := range []map[string]string{{"invoice": "in_42"}, nil} {
				req := mandate.Request{Subject: "agent://a", Domain: gatewayDomain, Environment: "prod", Action: action,
					K4: true, Class: classes[action].Class, Declares: declaresInvoice, Resources: sent}
				d, err := mandate.Trial([]mandate.Mandate{m}, req, mandate.UsageFunc(func(string, mandate.Quantity, time.Time) (int64, error) { return 0, nil }), now)
				if err != nil {
					t.Fatal(err)
				}
				if d.Allowed() || (want == gateAsks) != (d.Outcome == mandate.OutcomeOwnerRequired) {
					t.Errorf("%s, 0 per invoice, sent %v, on a Card that %s: KIFF decides %s, the gate says %s", action, sent, onExceed, d.Outcome, want)
				}
			}
		}
	}

	// Unread, beside a count of 0 for no item: that count already stops
	// every call, so the gate is what it says, never unknown.
	for _, onExceed := range []string{mandate.OnExceedOwner, mandate.OnExceedRefuse} {
		g := mandate.Grant{Action: "read_charge"}
		both := []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 0, Window: mandate.WindowCalendarDay}, perInvoice}
		m := mandate.Mandate{ID: "card-both", Grants: []mandate.Grant{g}, Aggregates: both, OnExceed: onExceed}
		want := gateAsks
		if onExceed == mandate.OnExceedRefuse {
			want = gateClosed
		}
		if v := gateOfBeside(m, g, classes["read_charge"], nil, now); v.gate != want {
			t.Errorf("0 a day and 0 per invoice, unread, on a Card that %s: gate %s, want %s", onExceed, v.gate, want)
		}
	}
	// Unread, a call that asks on a Card that comes home asks whether the
	// count stops it or not: a money call stays asks. On a refusing Card it
	// may be refused instead: unknown.
	for _, c := range []struct{ onExceed, want string }{{mandate.OnExceedOwner, gateAsks}, {mandate.OnExceedRefuse, gateUnknown}} {
		g := mandate.Grant{Action: "refund", Opens: []mandate.Opening{{Class: mandate.ClassMoney}}}
		m := mandate.Mandate{ID: "card-money", Grants: []mandate.Grant{g}, Aggregates: []mandate.Aggregate{perInvoice}, OnExceed: c.onExceed}
		if v := gateOfBeside(m, g, classes["refund"], nil, now); v.gate != c.want {
			t.Errorf("an asking refund, 0 per invoice unread, on a Card that %s: gate %s, want %s", c.onExceed, v.gate, c.want)
		}
	}

	// Unread, a hands-out read opened to hand out access on a Card that comes
	// home: its calls that hand out ask, but its others would run unasked if
	// the count doesn't stop them, so it's unknown, never asks with else none.
	{
		g := mandate.Grant{Action: "share_read", Opens: []mandate.Opening{{Class: mandate.ClassIrreversible}}}
		m := mandate.Mandate{ID: "card-share", Grants: []mandate.Grant{g}, Aggregates: []mandate.Aggregate{perInvoice}, OnExceed: mandate.OnExceedOwner}
		if v := gateOfBeside(m, g, classes["share_read"], nil, now); v.gate != gateUnknown || v.otherwise != "" {
			t.Errorf("share_read opened, 0 per invoice unread, comes home: %+v, want gate unknown", v)
		}
		// Declared without the invoice: the count, the Card's only one for
		// share_read, holds every call (Quantity.forCall), the access ones and
		// the rest alike, so it asks with nothing that runs otherwise.
		tc := classes["share_read"]
		tc.Declares = map[string]bool{"customer": true}
		if v := gateOfBeside(m, g, tc, nil, now); v.gate != gateAsks || v.otherwise != "" {
			t.Errorf("share_read opened, 0 per invoice undeclared: %+v, want asks, nothing otherwise", v)
		}
	}

	// Unread, a class the Card doesn't open stays closed: K4 refuses its
	// calls before anything is counted.
	for _, declares := range []map[string]bool{nil, declaresInvoice} {
		g := mandate.Grant{Action: "archive"}
		m := mandate.Mandate{ID: "card-per", Grants: []mandate.Grant{g}, Aggregates: []mandate.Aggregate{perInvoice}, OnExceed: mandate.OnExceedOwner}
		tc := classes["archive"]
		tc.Declares = declares
		if v := gateOfBeside(m, g, tc, nil, now); v.gate != gateClosed {
			t.Errorf("archive unopened, 0 per invoice, declares %v: gate %s, want closed", declares, v.gate)
		}
	}

	// A count of 0 over other actions leaves the gate as the class gives it.
	// One per an item the tool doesn't declare, on a Card counting its calls
	// alone, holds every call (Quantity.forCall), so the gate asks: the
	// total was accepted because the tool declared it, and a call that no
	// longer does is never let past it.
	for name, c := range map[string]struct {
		agg      mandate.Aggregate
		declares map[string]bool
		want     string
	}{
		"another action":          {mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount, Actions: []string{"send_invoice"}}, Limit: 0, Window: mandate.WindowCalendarDay}, nil, gateNone},
		"an item it doesn't name": {perInvoice, map[string]bool{"customer": true}, gateAsks},
		"an item, declaring none": {perInvoice, map[string]bool{}, gateAsks},
	} {
		g := mandate.Grant{Action: "read_charge"}
		m := mandate.Mandate{ID: "card-other", TenantID: "t1", Subject: "agent://a", Domain: gatewayDomain, Environment: "prod",
			Grants: []mandate.Grant{g}, Aggregates: []mandate.Aggregate{c.agg}, OnExceed: mandate.OnExceedOwner,
			ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour)}
		tc := classes["read_charge"]
		tc.Declares = c.declares
		if v := gateOfBeside(m, g, tc, nil, now); v.gate != c.want {
			t.Errorf("a count of 0 over %s: gate %s, want %s", name, v.gate, c.want)
		}
		req := mandate.Request{Subject: "agent://a", Domain: gatewayDomain, Environment: "prod", Action: "read_charge",
			K4: true, Class: tc.Class, Declares: c.declares, Resources: map[string]string{"invoice": "in_42"}}
		if d, err := mandate.Trial([]mandate.Mandate{m}, req, mandate.UsageFunc(func(string, mandate.Quantity, time.Time) (int64, error) { return 0, nil }), now); err != nil || d.Allowed() != (c.want == gateNone) {
			t.Errorf("a count of 0 over %s: KIFF decides %v (%v), the gate says %s", name, d.Outcome, err, c.want)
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
	for _, policy := range []string{"refuse", "anything else"} {
		card["on_exceed"] = policy
		if withKindFloors(card, classes); jsonObjects(card["grants"])[0]["gate"] != gateClosed {
			t.Errorf("served with on_exceed %q: %v, want gate closed, as policyView reads it", policy, jsonObjects(card["grants"])[0])
		}
	}
}

// Invariant: a draft's served gate for a count of 0 reads the policy the Card would be issued with: a revision that names none keeps the Card in force's, so a refusing Card's grant is served closed, never asks
// Category: authority
// Attack: an agent re-drafts a refusing Card without its policy, and the person is shown "asks you each time" for calls KIFF will refuse
// Refused: the draft view settles on_exceed before it serves each grant's gate
func TestADraftsCountOfZeroIsServedUnderThePolicyItWouldBeIssuedWith(t *testing.T) {
	tools := classedTools{"refund": {Class: "read", Known: true, HandsOutRead: true}}
	r := newDraftRig(t, WithMandatesToolTitles(tools))
	zeroDay := func(id, agent, policy string) map[string]any {
		c := card(id, agent)
		c["aggregates"] = []map[string]any{{"quantity": "count", "limit": 0, "window": "calendar_day"},
			{"quantity": "sum(amount_cents)", "limit": 200000, "window": "calendar_day"}}
		if policy != "" {
			c["on_exceed"] = policy
		}
		return c
	}
	gate := func(d map[string]any) any {
		t.Helper()
		cards, _ := d["cards"].([]any)
		if len(cards) != 1 {
			t.Fatalf("draft: %v", d)
		}
		c, _ := cards[0].(map[string]any)
		grants, _ := c["grants"].([]any)
		g, _ := grants[0].(map[string]any)
		return g["gate"]
	}
	// A new Card that names no policy comes home: each call asks.
	code, d := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "bo", "cards": []any{zeroDay("bo-refund", "bo", "")}})
	if code != http.StatusCreated || gate(d) != gateAsks {
		t.Fatalf("a new Card, no policy: %d gate %v", code, gate(d))
	}
	// Rae's Card in force refuses past its limits; a revision naming no
	// policy keeps it, so its grant is closed.
	if code, d := r.submit(admin(), map[string]any{"agent_id": "rae", "cards": []any{zeroDay("rae-refund", "rae", "refuse")}}); code != http.StatusCreated || d["status"] != "confirmed" {
		t.Fatalf("start rae: %d %v", code, d)
	}
	code, d = r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "cards": []any{zeroDay("rae-refund", "rae", "")}})
	if code != http.StatusCreated || gate(d) != gateClosed {
		t.Fatalf("a revision of a refusing Card, no policy: %d gate %v", code, gate(d))
	}
	code, d = r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "cards": []any{zeroDay("rae-refund", "rae", "owner")}})
	if code != http.StatusCreated || gate(d) != gateAsks {
		t.Fatalf("a revision that comes home: %d gate %v", code, gate(d))
	}
}

// Invariant: a drafted Card's count of 0 per an item its tool's contract declares is served as the ask or refusal it is, KIFF reading what the tool declares from the gateway's contract
// Category: authority
// Attack: a Card counts 0 calls per charge on a tool that declares charge, so KIFF holds or refuses every call, but the served gate says none, run 21's shape over an item
// Refused: the draft view reads the tool's declared parameters beside its class; asks where the Card comes home, closed where it refuses
func TestADraftsCountOfZeroPerItemIsServedAsTheAskItIs(t *testing.T) {
	yaml := strings.Replace(refundCentsYAML, "        scale: 2\n", "        scale: 2\n      - name: charge\n        type: string\n", 1)
	yaml = strings.Replace(yaml, "permissions:\n", `  - name: lookup
    allowed_states: [requested]
    parameters:
      - name: query
        type: string
    required_permissions: [tools.lookup]
    risk: low
    approval: never
    executor: cloud.proxy
permissions:
`, 1)
	yaml = strings.Replace(yaml, "gateway_agent: [tools.refund]", "gateway_agent: [tools.refund, tools.lookup]", 1)
	tools := classedTools{"refund": {Class: "read", Known: true, HandsOutRead: true}, "lookup": {Class: "read", Known: true, HandsOutRead: true}}
	unreadable := false
	r := newDraftRigOn(t, contractsGoUnread{stubDomainSource{yaml: yaml}, &unreadable}, WithMandatesToolTitles(tools))
	ids := map[string]string{}
	for _, c := range []struct{ agent, policy, want string }{{"bo", "", gateAsks}, {"rae", "refuse", gateClosed}} {
		k := card(c.agent+"-refund", c.agent)
		k["grants"] = append(k["grants"].([]map[string]any), map[string]any{"action": "lookup"})
		k["aggregates"] = []map[string]any{{"quantity": "count", "per": "charge", "limit": 0, "window": "lifetime"}}
		if c.policy != "" {
			k["on_exceed"] = c.policy
		}
		code, d := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": c.agent, "cards": []any{k}})
		cards, _ := d["cards"].([]any)
		if code != http.StatusCreated || len(cards) != 1 {
			t.Fatalf("%s: %d %v", c.agent, code, d)
		}
		ids[c.agent], _ = d["id"].(string)
		grants := jsonObjects(jsonObjects(cards)[0]["grants"])
		if len(grants) != 2 || grants[0]["gate"] != c.want {
			t.Fatalf("%s, 0 per charge, on_exceed %q: %v, want refund's gate %s", c.agent, c.policy, grants, c.want)
		}
		// lookup declares no charge: the count counts none of its calls.
		if grants[1]["gate"] != gateNone {
			t.Errorf("%s, 0 per charge: lookup %v, want gate none", c.agent, grants[1])
		}
	}

	// The gateway's contract can't be read when the draft is shown again: KIFF
	// can't say whether the count stops the calls, so each tool is served
	// unknown, never none and never asks.
	unreadable = true
	for agent, id := range ids {
		rr := do(t, r.mux, admin(), http.MethodGet, "/v1/me/agent-drafts/"+id, nil)
		var d map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &d)
		cards, _ := d["cards"].([]any)
		if rr.Code != http.StatusOK || len(cards) != 1 {
			t.Fatalf("%s, read again: %d %s", agent, rr.Code, rr.Body)
		}
		for _, g := range jsonObjects(jsonObjects(cards)[0]["grants"]) {
			if g["gate"] != gateUnknown {
				t.Errorf("%s, the contract unread: %v, want gate unknown", agent, g)
			}
		}
	}
}

// contractsGoUnread is a domain source whose contracts can't be read once
// *unreadable is set.
type contractsGoUnread struct {
	stubDomainSource
	unreadable *bool
}

func (s contractsGoUnread) LoadByDomain(ctx context.Context, tenantID, domainID string) (domain.TenantDomain, error) {
	if *s.unreadable {
		return domain.TenantDomain{}, errors.New("the contracts can't be read")
	}
	return s.stubDomainSource.LoadByDomain(ctx, tenantID, domainID)
}

// Invariant: a grant whose Card leaves its calls room is served as KIFF decides them when another Card in force beside it, read on the same calls, counts 0 of them: asks where that Card comes home, closed where it refuses
// Category: authority
// Attack: a read runs within its own Card's count, but a second Card covering it counts 0 calls, so KIFF holds or refuses every call while the first Card's row says it runs on its own
// Refused: each case is checked against mandate.Trial on both Cards, in either order; a Card beside that isn't in force, isn't read beside the Card or grants another action changes nothing
func TestACountOfZeroOnACardBesideIsServedAsTheDecisionReadsIt(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	read := tooloutcome.ToolClass{Class: "read", Known: true, HandsOutRead: true, Declares: map[string]bool{"invoice": true}}
	owns := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 5, Window: mandate.WindowCalendarDay}
	zero := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 0, Window: mandate.WindowRollingHour}
	card := func(id, subject, action string, agg mandate.Aggregate, onExceed string, until time.Time) mandate.Mandate {
		return mandate.Mandate{ID: id, TenantID: "t1", Subject: subject, Domain: gatewayDomain, Environment: "prod",
			Grants: []mandate.Grant{{Action: action}}, Aggregates: []mandate.Aggregate{agg}, OnExceed: onExceed,
			ValidFrom: now.Add(-time.Hour), ValidUntil: until}
	}
	m := card("card-own", "agent://a", "read_charge", owns, mandate.OnExceedOwner, now.Add(time.Hour))
	if v := gateOfBeside(m, m.Grants[0], read, nil, now); v.gate != gateNone {
		t.Fatalf("alone: gate %s, want none", v.gate)
	}
	for _, c := range []struct {
		name   string
		beside mandate.Mandate
		want   string
	}{
		{"a Card beside that comes home", card("card-zero", "agent://a", "read_charge", zero, mandate.OnExceedOwner, now.Add(time.Hour)), gateAsks},
		{"a Card beside that refuses", card("card-zero", "agent://a", "read_charge", zero, mandate.OnExceedRefuse, now.Add(time.Hour)), gateClosed},
		{"0 per an item the tool declares", card("card-zero", "agent://a", "read_charge",
			mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount, Per: "invoice"}, Limit: 0, Window: mandate.WindowLifetime}, mandate.OnExceedOwner, now.Add(time.Hour)), gateAsks},
		{"0 per an item it doesn't declare", card("card-zero", "agent://a", "read_charge",
			mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount, Per: "customer"}, Limit: 0, Window: mandate.WindowLifetime}, mandate.OnExceedOwner, now.Add(time.Hour)), gateAsks},
		{"a Card no longer in force", card("card-zero", "agent://a", "read_charge", zero, mandate.OnExceedRefuse, now.Add(-time.Minute)), gateNone},
		{"another agent's Card", card("card-zero", "agent://b", "read_charge", zero, mandate.OnExceedRefuse, now.Add(time.Hour)), gateNone},
		{"a Card of another action", card("card-zero", "agent://a", "update_contact", zero, mandate.OnExceedRefuse, now.Add(time.Hour)), gateNone},
	} {
		v := gateOfBeside(m, m.Grants[0], read, []mandate.Mandate{m, c.beside}, now)
		if v.gate != c.want || v.why != "" || v.otherwise != "" || len(v.within) > 0 {
			t.Errorf("%s: %+v, want gate %s", c.name, v, c.want)
		}
		for _, order := range [][]mandate.Mandate{{m, c.beside}, {c.beside, m}} {
			req := mandate.Request{Subject: "agent://a", Domain: gatewayDomain, Environment: "prod", Action: "read_charge",
				K4: true, Class: "read", Declares: read.Declares, Resources: map[string]string{"invoice": "in_42", "customer": "cu_7"}}
			d, err := mandate.Trial(order, req, mandate.UsageFunc(func(string, mandate.Quantity, time.Time) (int64, error) { return 0, nil }), now)
			if err != nil {
				t.Fatal(err)
			}
			if d.Allowed() != (c.want == gateNone) || (c.want == gateAsks) != (d.Outcome == mandate.OutcomeOwnerRequired) {
				t.Errorf("%s, Cards %s then %s: KIFF decides %s, the gate says %s", c.name, order[0].ID, order[1].ID, d.Outcome, c.want)
			}
		}
	}
	// A count of 0 per item on the Card beside, where what the tool declares
	// wasn't read: KIFF can't say whether it stops the calls.
	unread := read
	unread.Declares = nil
	perInvoice := card("card-zero", "agent://a", "read_charge",
		mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount, Per: "invoice"}, Limit: 0, Window: mandate.WindowLifetime}, mandate.OnExceedOwner, now.Add(time.Hour))
	if v := gateOfBeside(m, m.Grants[0], unread, []mandate.Mandate{m, perInvoice}, now); v.gate != gateUnknown {
		t.Errorf("0 per invoice beside, declares unread: gate %s, want unknown", v.gate)
	}
	// The calls already ask (a count of 0 for no item beside, coming home):
	// a count of 0 per invoice beside that comes home too leaves them asking,
	// whatever the tool declares; one that refuses shuts the calls naming an
	// invoice, so KIFF can't say which. Checked against the decision, for a
	// tool that declares an invoice and one that declares none.
	asking := card("card-ask", "agent://a", "read_charge", zero, mandate.OnExceedOwner, now.Add(time.Hour))
	for _, c := range []struct {
		name     string
		onExceed string
		want     string
		outcomes [2]mandate.Outcome
	}{
		{"comes home", mandate.OnExceedOwner, gateAsks, [2]mandate.Outcome{mandate.OutcomeOwnerRequired, mandate.OutcomeOwnerRequired}},
		// Declaring none, the refusing Card counts read_charge alone, so it
		// refuses the call as one naming no invoice, never lets it ask.
		{"refuses", mandate.OnExceedRefuse, gateUnknown, [2]mandate.Outcome{"", mandate.OutcomeResourceOutside}},
	} {
		per := card("card-zero", "agent://a", "read_charge",
			mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount, Per: "invoice"}, Limit: 0, Window: mandate.WindowLifetime}, c.onExceed, now.Add(time.Hour))
		cards := []mandate.Mandate{m, asking, per}
		if v := gateOfBeside(m, m.Grants[0], unread, cards, now); v.gate != c.want {
			t.Errorf("asking beside, 0 per invoice beside that %s, declares unread: gate %s, want %s", c.name, v.gate, c.want)
		}
		// The tool declaring an invoice, and naming one; then declaring none.
		for i, declares := range []map[string]bool{read.Declares, {}} {
			res := map[string]string{}
			if declares["invoice"] {
				res["invoice"] = "in_42"
			}
			req := mandate.Request{Subject: "agent://a", Domain: gatewayDomain, Environment: "prod", Action: "read_charge",
				K4: true, Class: "read", Declares: declares, Resources: res}
			d, err := mandate.Trial(cards, req, mandate.UsageFunc(func(string, mandate.Quantity, time.Time) (int64, error) { return 0, nil }), now)
			if err != nil {
				t.Fatal(err)
			}
			if want := c.outcomes[i]; want != "" && d.Outcome != want || want == "" && (d.Allowed() || d.Outcome == mandate.OutcomeOwnerRequired) {
				t.Errorf("asking beside, 0 per invoice beside that %s, declares %v: KIFF decides %s", c.name, declares, d.Outcome)
			}
		}
	}
	// An unopened class stays closed whatever the Card beside does.
	del := tooloutcome.ToolClass{Class: "delete", Known: true, HandsOutRead: true}
	md := card("card-own", "agent://a", "archive", owns, mandate.OnExceedOwner, now.Add(time.Hour))
	if v := gateOfBeside(md, md.Grants[0], del, []mandate.Mandate{card("card-zero", "agent://a", "archive", zero, mandate.OnExceedOwner, now.Add(time.Hour))}, now); v.gate != gateClosed {
		t.Errorf("an unopened delete beside a Card that comes home: gate %s, want closed", v.gate)
	}
}

// Invariant: a Card in force beside the served one whose count of 0 holds the calls in some of their states, but not every call, never leaves the gate none: the calls in its states ask or are refused and the others run, so the gate is unknown, or asks where the calls ask either way
// Category: authority
// Attack: a second Card scoped to invoices in state open counts 0 of them, so KIFF holds or refuses every call on an open invoice while the served row says the read runs on its own
// Refused: each case is checked against mandate.Trial on both Cards, for a call in the Card's state and one outside it; a Card whose states include all of the grant's reads as covering, one with no state in common and a count of 0 over another action change nothing
func TestACountOfZeroOnACardBesideForSomeStatesIsNeverServedNone(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	read := tooloutcome.ToolClass{Class: "read", Known: true, HandsOutRead: true, Declares: map[string]bool{"invoice": true}}
	owns := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 5, Window: mandate.WindowCalendarDay}
	zero := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 0, Window: mandate.WindowRollingHour}
	card := func(id string, grants []mandate.Grant, agg mandate.Aggregate, onExceed string) mandate.Mandate {
		return mandate.Mandate{ID: id, TenantID: "t1", Subject: "agent://a", Domain: gatewayDomain, Environment: "prod",
			Grants: grants, Aggregates: []mandate.Aggregate{agg}, OnExceed: onExceed,
			ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour)}
	}
	states := func(s ...string) []mandate.Grant { return []mandate.Grant{{Action: "read_charge", EntityStates: s}} }
	decide := func(cards []mandate.Mandate, state string) mandate.Decision {
		t.Helper()
		req := mandate.Request{Subject: "agent://a", Domain: gatewayDomain, Environment: "prod", Action: "read_charge",
			K4: true, Class: "read", Declares: read.Declares, Resources: map[string]string{"invoice": "in_42"}, EntityState: state}
		d, err := mandate.Trial(cards, req, mandate.UsageFunc(func(string, mandate.Quantity, time.Time) (int64, error) { return 0, nil }), now)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	for _, c := range []struct {
		name    string
		own     []mandate.Grant // the served Card's grant
		beside  mandate.Mandate
		want    string
		held    string // a state whose calls the Card beside holds or refuses ("" none)
		runs    string // a state whose calls run
		refuses bool
	}{
		{"0 for state open beside a grant of every state, coming home", states(), card("card-zero", states("open"), zero, mandate.OnExceedOwner), gateUnknown, "open", "paid", false},
		{"0 for state open beside a grant of every state, refusing", states(), card("card-zero", states("open"), zero, mandate.OnExceedRefuse), gateUnknown, "open", "paid", true},
		{"0 for state open beside a grant of open and paid", states("open", "paid"), card("card-zero", states("OPEN"), zero, mandate.OnExceedOwner), gateUnknown, "open", "paid", false},
		{"0 per an invoice it declares, for state open", states(), card("card-zero", states("open"),
			mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount, Per: "invoice"}, Limit: 0, Window: mandate.WindowLifetime}, mandate.OnExceedRefuse), gateUnknown, "open", "paid", true},
		// Every state of the served grant is one the Card beside reads: it covers the calls.
		{"0 for open, paid and void beside a grant of open and paid", states("open", "paid"), card("card-zero", states("open", "paid", "void"), zero, mandate.OnExceedOwner), gateAsks, "open", "", false},
		// No state in common, and a count of 0 over another action: nothing held.
		{"0 for state void beside a grant of open", states("open"), card("card-zero", states("void"), zero, mandate.OnExceedRefuse), gateNone, "", "open", false},
		{"0 over another action only", states(), card("card-zero", []mandate.Grant{{Action: "read_charge"}, {Action: "update_contact"}},
			mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount, Actions: []string{"update_contact"}}, Limit: 0, Window: mandate.WindowRollingHour}, mandate.OnExceedRefuse), gateNone, "", "open", false},
		{"0 over another action only, for state open", states(), card("card-zero", []mandate.Grant{{Action: "read_charge", EntityStates: []string{"open"}}, {Action: "update_contact"}},
			mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount, Actions: []string{"update_contact"}}, Limit: 0, Window: mandate.WindowRollingHour}, mandate.OnExceedRefuse), gateNone, "", "open", false},
	} {
		m := card("card-own", c.own, owns, mandate.OnExceedOwner)
		if v := gateOfBeside(m, m.Grants[0], read, []mandate.Mandate{m, c.beside}, now); v.gate != c.want || v.why != "" || v.otherwise != "" || len(v.within) > 0 {
			t.Errorf("%s: %+v, want gate %s", c.name, v, c.want)
		}
		for _, order := range [][]mandate.Mandate{{m, c.beside}, {c.beside, m}} {
			if c.held != "" {
				d := decide(order, c.held)
				if d.Allowed() || c.refuses == (d.Outcome == mandate.OutcomeOwnerRequired) {
					t.Errorf("%s, Cards %s then %s, state %s: KIFF decides %s", c.name, order[0].ID, order[1].ID, c.held, d.Outcome)
				}
			}
			if c.runs != "" {
				if d := decide(order, c.runs); !d.Allowed() {
					t.Errorf("%s, Cards %s then %s, state %s: KIFF decides %s, want it runs", c.name, order[0].ID, order[1].ID, c.runs, d.Outcome)
				}
			}
		}
	}
	// The calls already ask (a count of 0 for every state beside, coming
	// home): one for state open beside that comes home too leaves them
	// asking; one that refuses shuts the open ones, so KIFF can't say which.
	m := card("card-own", states(), owns, mandate.OnExceedOwner)
	asking := card("card-ask", states(), zero, mandate.OnExceedOwner)
	for _, c := range []struct {
		onExceed, want string
	}{{mandate.OnExceedOwner, gateAsks}, {mandate.OnExceedRefuse, gateUnknown}} {
		open := card("card-zero", states("open"), zero, c.onExceed)
		if v := gateOfBeside(m, m.Grants[0], read, []mandate.Mandate{m, asking, open}, now); v.gate != c.want {
			t.Errorf("asking beside, 0 for state open beside that %s: gate %s, want %s", c.onExceed, v.gate, c.want)
		}
		cards := []mandate.Mandate{m, asking, open}
		if d := decide(cards, "paid"); d.Outcome != mandate.OutcomeOwnerRequired {
			t.Errorf("asking beside, state paid: KIFF decides %s, want owner_required", d.Outcome)
		}
		if d := decide(cards, "open"); d.Allowed() || (c.onExceed == mandate.OnExceedOwner) != (d.Outcome == mandate.OutcomeOwnerRequired) {
			t.Errorf("asking beside, 0 for open that %s, state open: KIFF decides %s", c.onExceed, d.Outcome)
		}
	}
}

// Invariant: where two Cards in force beside the served one each count 0 of its calls, one coming home and one refusing, the gate is closed in either order, as the decision refuses in either order; and where the served Card's own count of 0 comes home beside one that refuses
// Category: authority
// Attack: a Card beside that comes home listed before one that refuses leaves the served row saying the calls ask the owner, while every call is refused
// Refused: every order of the Cards is served closed and checked against mandate.Trial on all of them, with the served Card's own count of 0 coming home too
func TestTwoCardsBesideWithACountOfZeroAreServedClosedIfEitherRefuses(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	read := tooloutcome.ToolClass{Class: "read", Known: true, HandsOutRead: true, Declares: map[string]bool{"invoice": true}}
	owns := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 5, Window: mandate.WindowCalendarDay}
	zero := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 0, Window: mandate.WindowRollingHour}
	card := func(id string, agg mandate.Aggregate, onExceed string) mandate.Mandate {
		return mandate.Mandate{ID: id, TenantID: "t1", Subject: "agent://a", Domain: gatewayDomain, Environment: "prod",
			Grants: []mandate.Grant{{Action: "read_charge"}}, Aggregates: []mandate.Aggregate{agg}, OnExceed: onExceed,
			ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour)}
	}
	m := card("card-own", owns, mandate.OnExceedOwner)
	home := card("card-home", zero, mandate.OnExceedOwner)
	refuse := card("card-refuse", zero, mandate.OnExceedRefuse)
	cases := [][]mandate.Mandate{{m, home, refuse}, {m, refuse, home}, {home, refuse, m}, {refuse, home, m}}
	// The served Card's own count of 0 comes home; the one beside refuses.
	ownZero := card("card-own-zero", zero, mandate.OnExceedOwner)
	cases = append(cases, []mandate.Mandate{ownZero, refuse, home}, []mandate.Mandate{refuse, ownZero, home})
	for i, beside := range cases {
		m := m
		if i >= 4 {
			m = ownZero
		}
		if v := gateOfBeside(m, m.Grants[0], read, beside, now); v.gate != gateClosed {
			t.Errorf("Cards %s, %s, %s: gate %s, want closed", beside[0].ID, beside[1].ID, beside[2].ID, v.gate)
		}
		req := mandate.Request{Subject: "agent://a", Domain: gatewayDomain, Environment: "prod", Action: "read_charge",
			K4: true, Class: "read", Declares: read.Declares, Resources: map[string]string{"invoice": "in_42"}}
		d, err := mandate.Trial(beside, req, mandate.UsageFunc(func(string, mandate.Quantity, time.Time) (int64, error) { return 0, nil }), now)
		if err != nil {
			t.Fatal(err)
		}
		if d.Allowed() || d.Outcome == mandate.OutcomeOwnerRequired {
			t.Errorf("Cards %s, %s, %s: KIFF decides %s, want refused", beside[0].ID, beside[1].ID, beside[2].ID, d.Outcome)
		}
	}
}
