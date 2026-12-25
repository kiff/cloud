package handlers

import (
	"encoding/json"
	"reflect"
	"slices"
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
		"refund":               {Class: "money", Known: true, HandsOutRead: true, Amount: "amount_cents", AmountUnit: "EUR"},
		"search_charges":       {Class: "money", Known: true, HandsOutRead: true},
		"list_payment_intents": {Class: "money", Known: true, HandsOutRead: true},
		"retrieve_refund":      {Class: "money", Known: true, HandsOutRead: true, Amount: "amount_cents", AmountUnit: "EUR"},
		"refund_unstored":      {Class: "money", Known: true, HandsOutRead: true},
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
	// Case D, a Card whose only count is KIFF's own ceiling: it never
	// answers an irreversible call's ask, which the owner never counted, and
	// still bounds a delete.
	guarded := []gateRow{
		row("send_invoice", "irreversible", "", gateAsks),
		row("update_note", "irreversible", "", gateAsks),
		row("execute_order", "irreversible", "write", gateAsks),
		row("delete_draft", "delete", "", gateLimits),
	}
	guard := map[string]any{"quantity": "count", "limit": float64(mandate.GuardLimit), "window": "calendar_day", "origin": string(mandate.OriginGuard)}
	dayGuard := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: mandate.GuardLimit, Window: mandate.WindowCalendarDay, Origin: mandate.OriginGuard}
	sum := map[string]any{"quantity": "sum(amount_cents)", "limit": float64(40800), "window": "calendar_day"}
	// Case E, a refunds Card with €5 a refund and a daily sum: a refund
	// opened to run within the Card's bounds runs within them; one opened
	// before those words asks each time.
	cap5 := []any{map[string]any{"quantity": "sum(amount_cents)", "max": float64(500)}}
	cap5g := []mandate.PerActionLimit{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Max: 500}}
	within := []any{map[string]any{"class": "money", "within": true}}
	bounds := []gateRow{
		{map[string]any{"action": "refund", "opens": within, "per_action_max": cap5},
			mandate.Grant{Action: "refund", Opens: []mandate.Opening{{Class: "money", Within: true}}, PerAction: cap5g}, gateLimits},
		{map[string]any{"action": "retrieve_refund", "opens": money, "per_action_max": cap5},
			mandate.Grant{Action: "retrieve_refund", Opens: opens("money"), PerAction: cap5g}, gateAsks},
	}
	// Case F, a refunds Card with €5 a refund and only KIFF's own ceiling:
	// the owner set no total, so a refund opened within asks.
	capOnly := []gateRow{
		{map[string]any{"action": "refund", "opens": within, "per_action_max": cap5},
			mandate.Grant{Action: "refund", Opens: []mandate.Opening{{Class: "money", Within: true}}, PerAction: cap5g}, gateAsks},
	}
	// Case G, a refunds Card with a daily sum and no amount a refund: a
	// refund opened within asks.
	sumOnly := []gateRow{
		{map[string]any{"action": "refund", "opens": within},
			mandate.Grant{Action: "refund", Opens: []mandate.Opening{{Class: "money", Within: true}}}, gateLimits},
	}
	// Case H, a refunds Card with €5 a refund and a daily sum of a fee the
	// refund doesn't carry: the day isn't bounded, so a refund asks.
	feeDay := map[string]any{"quantity": "sum(fee_cents)", "limit": float64(40800), "window": "calendar_day"}
	feeDayAgg := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "fee_cents"}, Limit: 40800, Window: mandate.WindowCalendarDay}
	feeTotal := []gateRow{
		{map[string]any{"action": "refund", "opens": within, "per_action_max": cap5},
			mandate.Grant{Action: "refund", Opens: []mandate.Opening{{Class: "money", Within: true}}, PerAction: cap5g}, gateAsks},
	}
	// Case I, a refunds Card with a daily sum and €5 of a fee a refund: no
	// amount the refund carries is capped, so it asks.
	fee5 := []any{map[string]any{"quantity": "sum(fee_cents)", "max": float64(500)}}
	fee5g := []mandate.PerActionLimit{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "fee_cents"}, Max: 500}}
	feeCap := []gateRow{
		{map[string]any{"action": "refund", "opens": within, "per_action_max": fee5},
			mandate.Grant{Action: "refund", Opens: []mandate.Opening{{Class: "money", Within: true}}, PerAction: fee5g}, gateLimits},
	}
	// Case J, a refunds Card with €5 a refund and a daily sum, for a tool
	// whose amount argument isn't stored: no sum is known to be its amount,
	// so the gate says asks, and so does KIFF (the gateway sends no
	// kiff_amount_arg for it).
	unstored := []gateRow{
		{map[string]any{"action": "refund_unstored", "opens": within, "per_action_max": cap5},
			mandate.Grant{Action: "refund_unstored", Opens: []mandate.Opening{{Class: "money", Within: true}}, PerAction: cap5g}, gateAsks},
	}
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
		{"E", bounds, []any{sum}, []mandate.Aggregate{daySum}},
		{"D", guarded, []any{guard}, []mandate.Aggregate{dayGuard}},
		{"F", capOnly, []any{guard}, []mandate.Aggregate{dayGuard}},
		{"G", sumOnly, []any{sum}, []mandate.Aggregate{daySum}},
		{"H", feeTotal, []any{feeDay}, []mandate.Aggregate{feeDayAgg}},
		{"I", feeCap, []any{sum}, []mandate.Aggregate{daySum}},
		{"J", unstored, []any{sum}, []mandate.Aggregate{daySum}},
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
			m = mandate.AsSignedNow(m, currencyOf(classes)) // a drafted Card, as its owner would sign it
			req := mandate.Request{Subject: "agent://a", Domain: gatewayDomain, Environment: "prod", Action: r.g.Action,
				Parameters: map[string]int64{"amount_cents": 100, "fee_cents": 100}, K4: true, Class: tc.Class, ClassArgs: map[string]string{"livemode": "false"},
				AmountArg: tc.Amount, AmountUnit: tc.AmountUnit}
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
				req.OwnerAskUnlessCounted = req.Class == mandate.ClassMoney || (req.Class == mandate.ClassIrreversible && (tc.Known || tc.Unproved || byKind))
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

// Invariant: a drafted grant's gate says when it holds and why it asks, in KIFF's own words: gate_when is the scope words the Card's opening line ends with, served only for openings scoped to one argument's values; gate_why "access" with gate_else is served only where the grant asks because a call may hand out access, and its other calls run within limits or open
// Category: authority
// Attack: a row reads "asks you every time" for a money lookup opened only in test mode, so the person waits for asks that never come; or "asks you each time" for a tool where only the calls that give access ask, so the Card reads stricter than it is; or an app builds the condition from the argument's name
// Refused: list_refunds opened for livemode=false serves the Card's own words, a whole opening serves none, two arguments serve none; a hands-out tool's grant serves gate_why access with the gate its other calls get, and a grant that asks on every call serves no gate_why
func TestTheServedGateSaysWhenAndWhy(t *testing.T) {
	classes := map[string]tooloutcome.ToolClass{
		"list_refunds": {Class: "money", Known: true, HandsOutRead: true},
		"refund":       {Class: "money", Known: true, HandsOutRead: true},
		"send_mail":    {Class: "irreversible", Known: true, HandsOutRead: true},
		"share_link":   {Class: "irreversible", Known: true, HandsOut: true, HandsOutRead: true},
		"share_delete": {Class: "delete", Known: true, HandsOut: true, HandsOutRead: true},
		"void_invoice": {Class: "irreversible", HandsOut: true, HandsOutRead: true},
		"search":       {Class: "money", Known: true, HandsOutRead: true},
		"get_item":     {Class: "read", Known: true, HandsOut: true, HandsOutRead: true},
		"update_item":  {Class: "write", Known: true, HandsOut: true, HandsOutRead: true},
		"delete_note":  {Class: "delete", Known: true, HandsOutRead: true},
		"share_every":  {Class: "irreversible", Known: true, HandsOut: true, HandsOutEvery: true, HandsOutRead: true},
		"plain_read":   {Class: "read", Known: true, HandsOutRead: true},
		"read_before":  {Class: "read", Known: true},
	}
	open := func(class string, scope ...string) map[string]any {
		o := map[string]any{"class": class}
		if len(scope) == 2 {
			o["argument"], o["value"] = scope[0], scope[1]
		}
		return o
	}
	grant := func(action string, opens ...map[string]any) map[string]any {
		g := map[string]any{"action": action}
		if len(opens) > 0 {
			os := make([]any, len(opens))
			for i, o := range opens {
				os[i] = o
			}
			g["opens"] = os
		}
		return g
	}
	count := map[string]any{"quantity": "count", "limit": float64(20), "window": "calendar_day"}
	sum := map[string]any{"quantity": "sum(amount_cents)", "limit": float64(40800), "window": "calendar_day"}
	serve := func(aggs []any, lang string, grants ...map[string]any) []map[string]any {
		gs := make([]any, len(grants))
		for i, g := range grants {
			gs[i] = g
		}
		card := map[string]any{"domain": "gateway", "grants": gs, "aggregates": aggs}
		withKindFloors(card, classes)
		withGateWhen(card, wordsIn(lang))
		return jsonObjects(card["grants"])
	}

	gs := serve([]any{count}, "en",
		grant("list_refunds", open("money", "livemode", "false")),
		grant("refund", open("money")),
		grant("list_refunds", open("money", "currency", "eur"), open("money", "currency", "usd")),
		grant("list_refunds", open("money", "livemode", "false"), open("money", "currency", "eur")),
		grant("send_mail", open("irreversible", "to", "ben@partner.example")),
		grant("search"),
		grant("share_link", open("irreversible")),
		grant("void_invoice", open("irreversible")),
	)
	for i, want := range []any{"only when livemode is false", nil, "only when currency is one of: eur, usd", nil, "only to: ben@partner.example", nil, nil, nil} {
		if got := gs[i]["gate_when"]; got != want {
			t.Errorf("grant %d (%v): gate_when %v, want %v", i, gs[i]["opens"], got, want)
		}
	}
	// Why it asks: only where a call may hand out access turned limits or
	// open into asks; never on a grant that asks on every call anyway.
	for i, want := range []struct{ why, otherwise any }{
		{nil, nil}, {nil, nil}, {nil, nil}, {nil, nil}, {nil, nil}, {nil, nil},
		{gateWhyAccess, gateLimits},
		{nil, nil}, // unreviewed and hands out: asks on every call
	} {
		if gs[i]["gate_why"] != want.why || gs[i]["gate_else"] != want.otherwise {
			t.Errorf("grant %d (%s): gate_why %v gate_else %v, want %v %v", i, gs[i]["action"], gs[i]["gate_why"], gs[i]["gate_else"], want.why, want.otherwise)
		}
	}
	// On a Card with only a sum, the other calls of an opened delete run
	// with no limit that counts them.
	if g := serve([]any{sum}, "en", grant("share_delete", open("delete")))[0]; g["gate"] != gateAsks || g["gate_why"] != gateWhyAccess || g["gate_else"] != gateOpen {
		t.Errorf("hands-out delete on a sum-only Card: %v", g)
	}
	// A read whose calls may hand out access (OneDrive's item read with a
	// select naming downloadUrl): those calls are irreversible, closed where
	// the Card doesn't open that and asked where it does; the other reads are
	// always allowed. A read the gateway hasn't said that of is unknown, never
	// "always allowed"; a plain read is none.
	reads := serve([]any{count}, "en",
		grant("get_item"),
		grant("get_item", open("irreversible")),
		grant("plain_read"),
		grant("read_before"),
	)
	for i, want := range []struct{ gate, why, otherwise any }{
		{gateClosed, gateWhyAccess, gateNone},
		{gateAsks, gateWhyAccess, gateNone},
		{gateNone, nil, nil},
		{gateUnknown, nil, nil},
	} {
		if g := reads[i]; g["gate"] != want.gate || g["gate_why"] != want.why || g["gate_else"] != want.otherwise {
			t.Errorf("read %d (%s, opens %v): %v %v %v, want %v %v %v", i, g["action"], g["opens"], g["gate"], g["gate_why"], g["gate_else"], want.gate, want.why, want.otherwise)
		}
	}
	// Each access gate and each gate_else is what KIFF decides: the call
	// that hands out as the gateway sends it (irreversible at least, asked
	// each call, no count answering it), and the tool's other calls as any.
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	decide := func(action string, opens []any, aggs []mandate.Aggregate, class string, handsOut bool, classArgs ...map[string]string) mandate.Outcome {
		t.Helper()
		mg := mandate.Grant{Action: action}
		for _, o := range opens {
			om := o.(map[string]any)
			mg.Opens = append(mg.Opens, mandate.Opening{Class: jsonStr(om["class"]), Argument: jsonStr(om["argument"]), Value: jsonStr(om["value"])})
		}
		m := mandate.Mandate{ID: "card", TenantID: "t1", Subject: "agent://a", Domain: gatewayDomain, Environment: "prod",
			Grants: []mandate.Grant{mg}, Aggregates: aggs, OnExceed: mandate.OnExceedOwner, ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour)}
		req := mandate.Request{Subject: "agent://a", Domain: gatewayDomain, Environment: "prod", Action: action,
			Parameters: map[string]int64{"amount_cents": 100}, K4: true, Class: class}
		if len(classArgs) > 0 {
			req.ClassArgs = classArgs[0]
		}
		if handsOut {
			req.OwnerAsk, req.OwnerAskWhy = "each_call", "every call waits for approval"
		}
		d, err := mandate.Trial([]mandate.Mandate{m}, req, mandate.UsageFunc(func(string, mandate.Quantity, time.Time) (int64, error) { return 0, nil }), now)
		if err != nil {
			t.Fatal(err)
		}
		return d.Outcome
	}
	outcome := map[any]mandate.Outcome{gateClosed: mandate.OutcomeCategoryClosed, gateAsks: mandate.OutcomeOwnerRequired,
		gateLimits: mandate.OutcomeWithinLimit, gateOpen: mandate.OutcomeWithinLimit, gateNone: mandate.OutcomeWithinLimit}
	dayCount := []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 20, Window: mandate.WindowCalendarDay}}
	daySum := []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Limit: 40800, Window: mandate.WindowCalendarDay}}
	for _, c := range []struct {
		g    map[string]any
		aggs []mandate.Aggregate
	}{
		{reads[0], dayCount}, {reads[1], dayCount}, {gs[6], dayCount},
		{serve([]any{sum}, "en", grant("share_delete", open("delete")))[0], daySum},
	} {
		action, opens := jsonStr(c.g["action"]), jsonObjectsAny(c.g["opens"])
		toolClass := classes[action].Class
		accessClass := toolClass
		if mandate.ClassRank(accessClass) < mandate.ClassRank(mandate.ClassIrreversible) {
			accessClass = mandate.ClassIrreversible
		}
		if got := decide(action, opens, c.aggs, accessClass, true); got != outcome[c.g["gate"]] {
			t.Errorf("%s (opens %v): the call that hands out is %s, the gate says %v", action, opens, got, c.g["gate"])
		}
		if got := decide(action, opens, c.aggs, toolClass, false); got != outcome[c.g["gate_else"]] {
			t.Errorf("%s (opens %v): its other calls are %s, gate_else says %v", action, opens, got, c.g["gate_else"])
		}
	}
	// A tool whose every call hands out has no other calls: opened, the
	// access gate and gate_why with no gate_else; not opened, closed, the
	// same for every call, so nothing more.
	for _, c := range []struct {
		g         map[string]any
		gate, why any
	}{
		{grant("share_every", open("irreversible")), gateAsks, gateWhyAccess},
		{grant("share_every"), gateClosed, nil},
	} {
		g := serve([]any{count}, "en", c.g)[0]
		if g["gate"] != c.gate || g["gate_why"] != c.why || g["gate_else"] != nil || g["gate_limit"] != nil {
			t.Errorf("every call hands out (opens %v): gate %v why %v else %v limit %v", g["opens"], g["gate"], g["gate_why"], g["gate_else"], g["gate_limit"])
		}
		if got := decide("share_every", jsonObjectsAny(g["opens"]), dayCount, mandate.ClassIrreversible, true); got != outcome[g["gate"]] {
			t.Errorf("every call hands out (opens %v): KIFF says %s, the gate says %v", g["opens"], got, g["gate"])
		}
	}
	// An access gate's openings are read in irreversible, the class its
	// calls that hand out are decided in, not the tool's own: a read or a
	// write with only a scoped irreversible opening asks only there, and
	// KIFF refuses those calls everywhere else.
	scoped := serve(nil, "en",
		grant("get_item", open("irreversible", "folder", "shared")),
		grant("update_item", open("irreversible", "folder", "shared")),
	)
	for _, g := range scoped {
		action, opens := jsonStr(g["action"]), jsonObjectsAny(g["opens"])
		if g["gate"] != gateAsks || g["gate_why"] != gateWhyAccess || g["gate_when"] != "only when folder is shared" {
			t.Errorf("%s with a scoped irreversible opening: gate %v why %v when %v", action, g["gate"], g["gate_why"], g["gate_when"])
		}
		if got := decide(action, opens, nil, mandate.ClassIrreversible, true, map[string]string{"folder": "shared"}); got != mandate.OutcomeOwnerRequired {
			t.Errorf("%s in folder shared: KIFF says %s, the gate says asks", action, got)
		}
		if got := decide(action, opens, nil, mandate.ClassIrreversible, true, map[string]string{"folder": "private"}); got != mandate.OutcomeCategoryClosed {
			t.Errorf("%s in folder private: KIFF says %s, gate_when says closed otherwise", action, got)
		}
	}
	// A limits row whose only count is KIFF's safety ceiling says so
	// (gate_limit guard): the ceiling counts its calls but draws no line on
	// the Card. With an owner's count beside it, the row's limit is the
	// owner's and gate_limit is not served. An irreversible call is never
	// answered by the ceiling alone, so no irreversible row says it.
	guard := map[string]any{"quantity": "count", "limit": float64(10000), "window": "calendar_day", "origin": "guard"}
	for _, c := range []struct {
		name string
		aggs []any
		g    map[string]any
		want any
	}{
		{"delete, guard only", []any{guard}, grant("delete_note", open("delete")), gateLimitGuard},
		{"access else, guard only: its other irreversible calls ask too", []any{guard}, grant("share_link", open("irreversible")), nil},
		{"delete, owner count and guard", []any{count, guard}, grant("delete_note", open("delete")), nil},
		{"delete, owner count", []any{count}, grant("delete_note", open("delete")), nil},
		{"plain read, guard only", []any{guard}, grant("plain_read"), nil},
	} {
		g := serve(c.aggs, "en", c.g)[0]
		if g["gate_limit"] != c.want {
			t.Errorf("%s: gate %v gate_else %v gate_limit %v, want gate_limit %v", c.name, g["gate"], g["gate_else"], g["gate_limit"], c.want)
		}
		if c.want != nil && g["gate"] != gateLimits && g["gate_else"] != gateLimits {
			t.Errorf("%s: gate_limit on a row with no limits gate: %v", c.name, g)
		}
	}
	// The ceiling is a count KIFF enforces like any: a guard-only Card's
	// delete runs within it, as the limits gate says.
	guardAgg := []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 10000, Window: mandate.WindowCalendarDay, Origin: mandate.OriginGuard}}
	if got := decide("delete_note", []any{open("delete")}, guardAgg, mandate.ClassDelete, false); got != mandate.OutcomeWithinLimit {
		t.Errorf("guard-only Card, a delete that hands nothing out: KIFF says %s, the gate says limits", got)
	}
	// Served again, a Card that gains an owner's count drops gate_limit.
	again := serve([]any{guard}, "en", grant("delete_note", open("delete")))[0]
	regained := map[string]any{"domain": "gateway", "grants": []any{again}, "aggregates": []any{count, guard}}
	withKindFloors(regained, classes)
	if g := jsonObjects(regained["grants"])[0]; g["gate_limit"] != nil {
		t.Errorf("served again with an owner's count: gate_limit %v kept", g["gate_limit"])
	}
	// In the Card's language, the words its own opening line ends with.
	if g := serve([]any{count}, "de", grant("list_refunds", open("money", "livemode", "false")))[0]; g["gate_when"] != "nur wenn livemode false ist" {
		t.Errorf("de: gate_when %v", g["gate_when"])
	}
	// Served again, a grant keeps only what it now is: a draft redrafted to
	// a whole opening loses its gate_when.
	card := map[string]any{"domain": "gateway", "aggregates": []any{count}, "grants": []any{grant("list_refunds", open("money", "livemode", "false"))}}
	withKindFloors(card, classes)
	withGateWhen(card, wordsIn("en"))
	jsonObjects(card["grants"])[0]["opens"] = []any{open("money")}
	withKindFloors(card, classes)
	withGateWhen(card, wordsIn("en"))
	if g := jsonObjects(card["grants"])[0]; g["gate_when"] != nil {
		t.Errorf("redrafted to a whole opening: gate_when %v", g["gate_when"])
	}
}

// jsonObjectsAny is a JSON list as []any, nil when it isn't one.
func jsonObjectsAny(v any) []any {
	xs, _ := v.([]any)
	return xs
}

// A Card in force carries each grant's tool class and gate, as a draft's
// does (withInForceLines): Coach reads a live Card's money lookups from
// tool_class, and the apps draw a live Card's "may do" row from gate, never
// working them out again. A tool with no class stored carries neither.
// Refused: an in-force grant without its tool_class and gate
func TestACardInForceCarriesItsGrantsClassesAndGates(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	classes := map[string]tooloutcome.ToolClass{
		"list_payments": {Class: "money", Known: true, HandsOutRead: true},
		"refund":        {Class: "money", Known: true, HandsOutRead: true},
	}
	m := mandate.Mandate{ID: "mdt-r", TenantID: "t1", Subject: "agent://a", Domain: gatewayDomain, Environment: "prod",
		Grants: []mandate.Grant{
			{Action: "list_payments", Opens: []mandate.Opening{{Class: "money"}}},
			{Action: "refund", Opens: []mandate.Opening{{Class: "money", Argument: "livemode", Value: "false"}}},
			{Action: "unclassed"},
		},
		Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 20, Window: mandate.WindowCalendarDay}},
		OnExceed:   mandate.OnExceedOwner, ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour)}
	v := mandateView(m, now)
	withInForceLines(v, nil, cardTools{}, classes, wordsIn("en"), nil, time.Time{})
	gs := v["grants"].([]map[string]any)
	for i, want := range []struct{ class, gate, when any }{
		{"money", gateAsks, nil},
		{"money", gateAsks, "only when livemode is false"},
		{nil, nil, nil},
	} {
		if gs[i]["tool_class"] != want.class || gs[i]["gate"] != want.gate || gs[i]["gate_when"] != want.when {
			t.Errorf("grant %d (%s): tool_class %v gate %v gate_when %v, want %v %v %v", i, gs[i]["action"], gs[i]["tool_class"], gs[i]["gate"], gs[i]["gate_when"], want.class, want.gate, want.when)
		}
	}
	if _, ok := v["lines"]; !ok {
		t.Error("the Card in force lost its lines")
	}
}

// Invariant: a money opening's within survives the Card body, the Card KIFF issues from it and the Card it serves
// back, and a Card rebuilt from one in force keeps it
// Category: authority
// Attack: within dropped on the way in, so a re-signed Card still asks, or kept on the way out of a Card whose owner
// never signed it
// Refused: within is read from the body, kept on the Card, served, and carried into a rebuilt body; a body without it
// stays without it
func TestAMoneyOpeningsWithinIsKept(t *testing.T) {
	for _, within := range []bool{true, false} {
		b := mandateBody{ID: "card-w", Subject: "agent://a", Domain: gatewayDomain, Grants: []mandateGrantBody{{Action: "refund",
			Opens: []mandateOpeningBody{{Class: mandate.ClassMoney, Within: within}}}}}
		m, err := toMandate(b, "t1")
		if err != nil {
			t.Fatal(err)
		}
		if got := m.Grants[0].Opens[0].Within; got != within {
			t.Errorf("issued within %v, want %v", got, within)
		}
		raw, err := json.Marshal(mandateView(m, time.Now()))
		if err != nil {
			t.Fatal(err)
		}
		var view map[string]any
		if err := json.Unmarshal(raw, &view); err != nil {
			t.Fatal(err)
		}
		served := jsonObjects(jsonObjects(view["grants"])[0]["opens"])
		if got := served[0]["within"] == true; got != within {
			t.Errorf("served within %v, want %v", served[0]["within"], within)
		}
		if got := openingsBody(m.Grants[0].Opens)[0].Within; got != within {
			t.Errorf("rebuilt within %v, want %v", got, within)
		}
	}
}

// Invariant: a Card in force's money gate is read with the Cards beside it, as the decision reads a call, and a money grant
// that asks only because it was signed before within says so (gate_why signed_before_within), changing no gate
// Category: authority
// Attack: the gate says "asks" for a call KIFF runs within its figures (a cap and a total on two Cards), or a re-sign is
// offered for a Card that would still ask
// Refused: limits across two Cards; asks with signed_before_within only where signing again with within would bound it
func TestAMoneyGateIsReadBesideTheOtherCardsAndSaysWhenItWasSignedBeforeWithin(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	money := tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, Amount: "amount_cents", AmountUnit: "EUR", HandsOutRead: true}
	cap500 := []mandate.PerActionLimit{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Max: 500}}
	daySum := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Limit: 5000, Window: mandate.WindowCalendarDay}
	card := func(id string, within, caps bool, aggs ...mandate.Aggregate) mandate.Mandate {
		g := mandate.Grant{Action: "refund", Opens: []mandate.Opening{{Class: mandate.ClassMoney, Within: within}}}
		if caps {
			g.PerAction = cap500
		}
		return mandate.Mandate{ID: id, TenantID: "t1", Subject: "agent://a", Domain: "gateway", OnExceed: mandate.OnExceedOwner,
			ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour), Grants: []mandate.Grant{g}, Aggregates: aggs}
	}
	gate := func(m mandate.Mandate, beside ...mandate.Mandate) gateView {
		return gateOfBeside(m, m.Grants[0], money, beside, now)
	}
	if v := gate(card("c", true, true, daySum)); v.gate != gateLimits || v.why != "" {
		t.Errorf("one bounded Card: %+v", v)
	}
	if v := gate(card("c", false, true, daySum)); v.gate != gateAsks || v.why != gateWhySignedBeforeWithin || v.limit != "" {
		t.Errorf("signed before within, both figures set: %+v, never no_owner_figures", v)
	}
	if v := gate(card("c", false, true)); v.gate != gateAsks || v.why != gateWhyNoOwnerFigures || v.limit != gateLimitTotal {
		t.Errorf("no total: re-signing wouldn't bound it, the owner's total would: %+v", v)
	}
	capOnly, totalCard := card("c", true, true), card("d", true, false, daySum)
	if v := gate(capOnly); v.gate != gateAsks {
		t.Errorf("the cap alone, read alone: %+v", v)
	}
	if v := gate(capOnly, capOnly, totalCard); v.gate != gateLimits || v.why != "" {
		t.Errorf("the cap and the total on two Cards: %+v", v)
	}
	if v := gate(card("c", false, true), card("d", false, false, daySum)); v.gate != gateAsks || v.why != gateWhySignedBeforeWithin {
		t.Errorf("a pair signed before within: %+v", v)
	}
}

// Invariant: a Card in force's served gate and gate_within are read beside the account's other Cards on the served path itself (mandateView, then withInForceLines), with the Card's own identity, as the decision reads a call
// Category: authority
// Attack: the served path decodes the Card with no tenant, holder or id, so no Card beside it is ever read: a cap on one Card and the day's total on another serve "asks" for calls KIFF runs within both, and gate_within is never served
// Refused: nothing; the served row says what KIFF decides
func TestACardInForceIsServedBesideTheOtherCards(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	classes := map[string]tooloutcome.ToolClass{"payout": {Class: mandate.ClassMoney, Known: true, Amount: "amount_cents", AmountUnit: "EUR", HandsOutRead: true}}
	cap500 := []mandate.PerActionLimit{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Max: 500}}
	daySum := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Limit: 5000, Window: mandate.WindowCalendarDay}
	card := func(id string, g mandate.Grant, aggs ...mandate.Aggregate) mandate.Mandate {
		return mandate.Mandate{ID: id, TenantID: "t1", Subject: "agent://a", Domain: "gateway", OnExceed: mandate.OnExceedOwner,
			ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour), Grants: []mandate.Grant{g}, Aggregates: aggs}
	}
	served := func(m mandate.Mandate, ms []mandate.Mandate) map[string]any {
		v := mandateView(m, now)
		withInForceLines(v, &m, cardTools{}, classes, wordsIn("en"), ms, now)
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var out map[string]any
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatal(err)
		}
		return jsonObjects(out["grants"])[0]
	}
	within := mandate.Opening{Class: mandate.ClassMoney, Within: true}
	// The cap on c, the day's total on d: KIFF runs each call within both.
	c := card("c", mandate.Grant{Action: "payout", Opens: []mandate.Opening{within}, PerAction: cap500})
	d := card("d", mandate.Grant{Action: "payout", Opens: []mandate.Opening{within}}, daySum)
	if g := served(c, []mandate.Mandate{c, d}); g["gate"] != gateLimits {
		t.Errorf("the cap's Card beside the total's: served gate %v, want limits", g["gate"])
	}
	if g := served(c, []mandate.Mandate{c}); g["gate"] == gateLimits {
		t.Errorf("the cap's Card alone: served gate %v, never limits with no total", g["gate"])
	}
	// One grant, EUR within and USD not, beside a Card opening EUR without within: no opening runs within.
	eur := func(w bool) mandate.Opening {
		return mandate.Opening{Class: mandate.ClassMoney, Argument: "currency", Value: "EUR", Within: w}
	}
	split := card("split", mandate.Grant{Action: "payout", PerAction: cap500,
		Opens: []mandate.Opening{eur(true), {Class: mandate.ClassMoney, Argument: "currency", Value: "USD"}}}, daySum)
	if g := served(split, []mandate.Mandate{split}); !reflect.DeepEqual(g["gate_within"], []any{float64(0)}) {
		t.Errorf("the split Card alone: gate_within %v, want [0]", g["gate_within"])
	}
	other := card("other", mandate.Grant{Action: "payout", Opens: []mandate.Opening{eur(false)}, PerAction: cap500}, daySum)
	if g := served(split, []mandate.Mandate{split, other}); g["gate_within"] != nil {
		t.Errorf("the split Card beside one opening EUR without within: gate_within %v, want none", g["gate_within"])
	}
	// Another tenant's or another holder's Card is never read beside it.
	stranger := d
	stranger.TenantID = "t2"
	if g := served(c, []mandate.Mandate{c, stranger}); g["gate"] == gateLimits {
		t.Errorf("beside another tenant's total: served gate %v", g["gate"])
	}
}

// Invariant: a money grant's gate_within is read with the Cards beside it, as the decision reads each opening's calls: an opening that runs within on its own Card but asks under a second Card covering the same calls is never served as within
// Category: authority
// Attack: a limit split across two Cards (EUR within on one, EUR without within on the other) serves the EUR opening as within, so its line drops "Each call asks you first" while every EUR call asks
// Refused: nothing; the served field says what KIFF decides, beside every Card that covers the call
func TestAMoneyOpeningsWithinIsReadBesideTheOtherCards(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	money := tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, Amount: "amount_cents", AmountUnit: "EUR", HandsOutRead: true}
	cap500 := []mandate.PerActionLimit{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Max: 500}}
	daySum := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Limit: 5000, Window: mandate.WindowCalendarDay}
	card := func(id string, opens ...mandate.Opening) mandate.Mandate {
		return mandate.Mandate{ID: id, TenantID: "t1", Subject: "agent://a", Domain: "gateway", OnExceed: mandate.OnExceedOwner,
			ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour),
			Grants: []mandate.Grant{{Action: "payout", Opens: opens, PerAction: cap500}}, Aggregates: []mandate.Aggregate{daySum}}
	}
	eur := func(within bool) mandate.Opening {
		return mandate.Opening{Class: mandate.ClassMoney, Argument: "currency", Value: "EUR", Within: within}
	}
	usd := mandate.Opening{Class: mandate.ClassMoney, Argument: "currency", Value: "USD"}
	split := card("split", eur(true), usd)
	for _, c := range []struct {
		why    string
		beside []mandate.Mandate
		want   []int
	}{
		{"alone", nil, []int{0}},
		{"beside a Card opening EUR within", []mandate.Mandate{card("b", eur(true))}, []int{0}},
		{"beside a Card opening EUR without within", []mandate.Mandate{card("b", eur(false))}, nil},
		{"beside a Card opening every call without within", []mandate.Mandate{card("b", mandate.Opening{Class: mandate.ClassMoney})}, nil},
	} {
		v := gateOfBeside(split, split.Grants[0], money, c.beside, now)
		if v.gate != gateAsks || !slices.Equal(v.within, c.want) {
			t.Errorf("%s: gate %q, within %v, want asks with %v", c.why, v.gate, v.within, c.want)
		}
	}
}

// Invariant: a money grant that asks because the owner set no figure that bounds it says so (gate_why no_owner_figures)
// and names the missing figure (gate_limit cap, total or both), from the same read the gate runs, beside the account's
// other Cards; a lookup with no amount, or a grant a Card covering it doesn't open, gets no such reason
func TestAMoneyGateNamesTheOwnersMissingFigure(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	money := tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, Amount: "amount_cents", AmountUnit: "EUR", HandsOutRead: true}
	cap500 := []mandate.PerActionLimit{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Max: 500}}
	total := func(actions ...string) mandate.Aggregate {
		return mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents", Actions: actions}, Limit: 5000, Window: mandate.WindowCalendarDay}
	}
	card := func(id string, opens, caps bool, aggs ...mandate.Aggregate) mandate.Mandate {
		g := mandate.Grant{Action: "refund"}
		if opens {
			g.Opens = []mandate.Opening{{Class: mandate.ClassMoney, Within: true}}
		}
		if caps {
			g.PerAction = cap500
		}
		return mandate.Mandate{ID: id, TenantID: "t1", Subject: "agent://a", Domain: "gateway", OnExceed: mandate.OnExceedOwner,
			ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour), Grants: []mandate.Grant{g, {Action: "lookup"}}, Aggregates: aggs}
	}
	gate := func(tc tooloutcome.ToolClass, m mandate.Mandate, beside ...mandate.Mandate) gateView {
		return gateOfBeside(m, m.Grants[0], tc, beside, now)
	}
	for _, c := range []struct {
		why    string
		m      mandate.Mandate
		beside []mandate.Mandate
		limit  string
	}{
		{"a count, no cap", card("c", true, false, mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 3, Window: mandate.WindowRollingHour}), nil, gateLimitPerCall},
		{"no total", card("c", true, true), nil, gateLimitTotal},
		{"neither", card("c", true, false), nil, gateLimitBoth},
		{"a total for another action only", card("c", true, true, total("lookup")), nil, gateLimitTotal},
	} {
		v := gate(money, c.m, c.beside...)
		if v.gate != gateAsks || v.why != gateWhyNoOwnerFigures || v.limit != c.limit {
			t.Errorf("%s: %+v, want asks, no_owner_figures, %s", c.why, v, c.limit)
		}
	}
	// A total in the amount is enough, on this Card or one beside it, once signed as enough: one signed before asks, and says
	// that's why.
	for why, c := range map[string][]mandate.Mandate{
		"on this Card":    {card("c", true, false, total())},
		"on another Card": {card("c", true, false), card("d", true, false, total())},
	} {
		if v := gate(money, c[0], c[1:]...); v.gate != gateAsks || v.why != gateWhySignedBeforeWithin {
			t.Errorf("a total alone %s, signed before: %+v, want asks, signed_before_within", why, v)
		}
		for i := range c {
			c[i] = mandate.AsSignedNow(c[i], currencyOf(map[string]tooloutcome.ToolClass{"refund": money}))
		}
		if v := gate(money, c[0], c[1:]...); v.gate != gateLimits || v.why != "" {
			t.Errorf("a total alone %s, signed now: %+v, want limits", why, v)
		}
		// The connection names no currency for the amount: each asks, and no figure is missing, since none would bound it.
		unnamed := money
		unnamed.AmountUnit = ""
		if v := gate(unnamed, c[0], c[1:]...); v.gate != gateAsks || v.why != "" || v.limit != "" {
			t.Errorf("a total alone %s, no currency known: %+v, want asks", why, v)
		}
	}
	// Nor does a limit on each payment beside the total: 50 of a currency nobody read isn't the 50 they signed.
	unnamed := money
	unnamed.AmountUnit = ""
	if v := gate(unnamed, card("c", true, true, total("refund"))); v.gate != gateAsks || v.why != "" || v.limit != "" || v.within != nil {
		t.Errorf("both limits, no currency known: %+v, want asks", v)
	}
	if v := gate(money, card("c", true, true, total("refund"))); v.gate != gateLimits || v.why != "" || v.limit != "" {
		t.Errorf("a total for this action: %+v", v)
	}
	lookup := money
	lookup.Amount = ""
	if v := gate(lookup, card("c", true, false)); v.why != "" || v.limit != "" {
		t.Errorf("a lookup has no amount to bound: %+v", v)
	}
	if v := gate(money, card("c", true, true), card("d", false, false, total())); v.why != "" || v.limit != "" {
		t.Errorf("a Card covering it that doesn't open money: %+v", v)
	}
}

// Invariant: a money reason for asking (signed_before_within, no_owner_figures) still says every call asks, as the line
// the person reads does; only gate_why access means some calls ask and the others don't
func TestAMoneyReasonStillSaysEveryCallAsks(t *testing.T) {
	for why, want := range map[string]string{"": mandate.ClassMoney, gateWhySignedBeforeWithin: mandate.ClassMoney, gateWhyNoOwnerFigures: mandate.ClassMoney, gateWhyAccess: ""} {
		g := map[string]any{"gate": gateAsks, "tool_class": mandate.ClassMoney}
		if why != "" {
			g["gate_why"] = why
		}
		if got := everyCallAsksIn(g); got != want {
			t.Errorf("gate_why %q: %q, want %q", why, got, want)
		}
	}
}
