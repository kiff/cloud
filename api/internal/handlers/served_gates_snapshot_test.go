package handlers

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

var updateServedGates = flag.Bool("update-served-gates", false, "rewrite testdata/served_gates.json")

// Invariant: what KIFF serves on a Card in force (each grant's class, floor and gate, and the Card's lines) is the same whichever code reads the Card's terms
// Category: authority
// Attack: a rewrite of how the gate reads a Card serves a softer row for some shape of Card the gate cases don't reach
// Refused: a matrix of Cards (each class, each opening, each total and cap, owner's and KIFF's own) is served as pinned in testdata/served_gates.json, written before the rewrite
func TestTheServedGatesOfCardsInForceArePinned(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	classes := map[string]tooloutcome.ToolClass{
		"refund":       {Class: "money", Known: true, HandsOutRead: true, Amount: "amount_cents", AmountUnit: "EUR"},
		"lookup":       {Class: "money", Known: true, HandsOutRead: true},
		"send_invoice": {Class: "irreversible", Known: true, HandsOutRead: true},
		"void_invoice": {Class: "irreversible", HandsOutRead: true},
		"update_note":  {Class: "irreversible", Unproved: true, HandsOutRead: true},
		"read_mail":    {Class: "irreversible", Unknown: true, Floor: "read", HandsOutRead: true},
		"delete_draft": {Class: "delete", Known: true, HandsOutRead: true},
		"share_file":   {Class: "irreversible", Known: true, HandsOut: true, HandsOutRead: true},
		"share_every":  {Class: "irreversible", Known: true, HandsOut: true, HandsOutEvery: true, HandsOutRead: true},
		"stored":       {Class: "irreversible", Known: true},
		"list_orders":  {Class: "read", Known: true, HandsOutRead: true},
		"payout":       {Class: "money", Known: true, HandsOutRead: true, Amount: "amount_cents", AmountUnit: "EUR"},
	}
	sum := func(p string) mandate.Quantity { return mandate.Quantity{Kind: mandate.KindSum, Parameter: p} }
	count := mandate.Quantity{Kind: mandate.KindCount}
	perInvoice := mandate.Quantity{Kind: mandate.KindCount, Per: "invoice"}
	opens := func(class string, within bool) []mandate.Opening {
		return []mandate.Opening{{Class: class, Within: within}}
	}
	grants := func(cap mandate.Quantity) []mandate.Grant {
		return []mandate.Grant{
			{Action: "refund", Opens: opens("money", true), PerAction: []mandate.PerActionLimit{{Quantity: cap, Max: 500}}},
			{Action: "lookup", Opens: opens("money", false)},
			{Action: "send_invoice", Opens: opens("irreversible", false)},
			{Action: "void_invoice", Opens: opens("irreversible", false)},
			{Action: "void_invoice", Kind: "irreversible", Opens: opens("irreversible", false)},
			{Action: "update_note", Opens: opens("irreversible", false)},
			{Action: "read_mail", Kind: "read", KindFrom: "person", Opens: opens("irreversible", false)},
			{Action: "delete_draft", Opens: opens("delete", false)},
			{Action: "share_file", Opens: opens("irreversible", false)},
			{Action: "share_every", Opens: opens("irreversible", false)},
			{Action: "stored", Opens: opens("irreversible", false)},
			{Action: "list_orders"},
			{Action: "refund", Opens: []mandate.Opening{{Class: "money", Argument: "livemode", Value: "false", Within: true}}},
			// One value opened within, another not: its EUR calls run within
			// the figures and its USD calls ask (gate_within).
			{Action: "payout", Opens: []mandate.Opening{{Class: "money", Argument: "currency", Value: "EUR", Within: true}, {Class: "money", Argument: "currency", Value: "USD"}},
				PerAction: []mandate.PerActionLimit{{Quantity: cap, Max: 500}}},
		}
	}
	shapes := map[string]struct {
		cap  mandate.Quantity
		aggs []mandate.Aggregate
	}{
		"day count":         {sum("amount_cents"), []mandate.Aggregate{{Quantity: count, Limit: 20, Window: mandate.WindowCalendarDay}}},
		"day sum":           {sum("amount_cents"), []mandate.Aggregate{{Quantity: sum("amount_cents"), Limit: 5000, Window: mandate.WindowCalendarDay}}},
		"fee sum":           {sum("amount_cents"), []mandate.Aggregate{{Quantity: sum("fee_cents"), Limit: 5000, Window: mandate.WindowCalendarDay}}},
		"fee cap":           {sum("fee_cents"), []mandate.Aggregate{{Quantity: sum("amount_cents"), Limit: 5000, Window: mandate.WindowCalendarDay}}},
		"guard only":        {sum("amount_cents"), []mandate.Aggregate{{Quantity: count, Limit: mandate.GuardLimit, Window: mandate.WindowCalendarDay, Origin: mandate.OriginGuard}}},
		"guard and owner":   {sum("amount_cents"), []mandate.Aggregate{{Quantity: count, Limit: mandate.GuardLimit, Window: mandate.WindowCalendarDay, Origin: mandate.OriginGuard}, {Quantity: count, Limit: 5, Window: mandate.WindowCalendarDay}}},
		"count of 0":        {sum("amount_cents"), []mandate.Aggregate{{Quantity: count, Limit: 0, Window: mandate.WindowCalendarDay}}},
		"per invoice":       {sum("amount_cents"), []mandate.Aggregate{{Quantity: perInvoice, Limit: 1, Window: mandate.WindowLifetime}}},
		"sum of 0":          {sum("amount_cents"), []mandate.Aggregate{{Quantity: sum("amount_cents"), Limit: 0, Window: mandate.WindowCalendarDay}}},
		"no total":          {sum("amount_cents"), nil},
		"count and day sum": {sum("amount_cents"), []mandate.Aggregate{{Quantity: count, Limit: 10, Window: mandate.WindowCalendarDay}, {Quantity: sum("amount_cents"), Limit: 5000, Window: mandate.WindowCalendarDay}}},
	}
	got := map[string][]map[string]any{}
	for name, sh := range shapes {
		m := mandate.Mandate{ID: "card-" + name, TenantID: "t1", Subject: "agent://a", Domain: gatewayDomain, Environment: "prod",
			Grants: grants(sh.cap), Aggregates: sh.aggs, OnExceed: mandate.OnExceedOwner, ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour)}
		v := mandateView(m, now)
		withInForceLines(v, &m, toolsOf(classes, true), classes, wordsIn("en"), nil, time.Time{})
		b, _ := json.Marshal(v)
		var shown map[string]any
		_ = json.Unmarshal(b, &shown)
		var rows []map[string]any
		for _, g := range jsonObjects(shown["grants"]) {
			row := map[string]any{}
			for _, k := range append([]string{"action"}, inForceGrantKeys...) {
				if x, ok := g[k]; ok {
					row[k] = x
				}
			}
			rows = append(rows, row)
		}
		rows = append(rows, map[string]any{"lines": shown["lines"]})
		got[name] = rows
	}
	path := filepath.Join("testdata", "served_gates.json")
	b, _ := json.MarshalIndent(got, "", " ")
	if *updateServedGates {
		if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var w, g map[string]any
	_ = json.Unmarshal(want, &w)
	_ = json.Unmarshal(b, &g)
	for name := range w {
		wb, _ := json.Marshal(w[name])
		gb, _ := json.Marshal(g[name])
		if string(wb) != string(gb) {
			t.Errorf("%s:\n got %s\nwant %s", name, gb, wb)
		}
	}
	if len(w) != len(g) {
		t.Errorf("%d Cards served, %d pinned", len(g), len(w))
	}
}
