package handlers

import (
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
)

// The served gate says where a limits gate comes from: gate_from
// person_read on a tool no rule knows that the person signed as only
// reading, whose calls KIFF then runs inside the Card's count. The apps draw
// "you said it only reads" from it, never "asks you each time", and never
// work it out from kind and kind_from again. Each shape the Windows app drew
// from those fields is checked against what KIFF decides: the mark is there
// exactly when the person's read lets the call run within the count.
// Category: authority
// Attack: a row says the person's read lets a tool run while KIFF still asks each call, or says it asks while the read runs it
// Refused: gate_from person_read only on an unknown read-floor tool (never money, a read class, a known tool or a write floor), signed read by the person, whose limits gate KIFF decides within the count
func TestTheServedGateSaysWhenThePersonsReadIsWhyItRuns(t *testing.T) {
	classes := map[string]tooloutcome.ToolClass{
		// A vendor-read-only tool no rule knows: irreversible by "unknown is
		// closed", with a floor of read (gateway.Tool.PersonMaySayRead).
		personReadTool:  {Class: "irreversible", Unknown: true, Floor: "read", HandsOutRead: true},
		"unknown_money": {Class: "money", Unknown: true, Floor: "read", HandsOutRead: true},
		"plain_read":    {Class: "read", Unknown: true, Floor: "read", HandsOutRead: true},
		"known_vendor":  {Class: "irreversible", Known: true, Floor: "read", HandsOutRead: true},
		"write_floor":   {Class: "irreversible", Unknown: true, Floor: "write", HandsOutRead: true},
		"hands_unread":  {Class: "irreversible", Unknown: true, Floor: "read"},
		"hands_some":    {Class: "irreversible", Unknown: true, Floor: "read", HandsOut: true, HandsOutRead: true},
	}
	count := map[string]any{"quantity": "count", "limit": float64(20), "window": "calendar_day"}
	served := func(action, opens, kind, from string, aggs ...any) map[string]any {
		g := map[string]any{"action": action}
		if opens != "" {
			g["opens"] = []any{map[string]any{"class": opens}}
		}
		if kind != "" {
			g["kind"] = kind
		}
		if from != "" {
			g["kind_from"] = from
		}
		card := map[string]any{"domain": "gateway", "grants": []any{g}, "aggregates": aggs}
		withKindFloors(card, classes)
		return jsonObjects(card["grants"])[0]
	}

	for _, c := range []struct {
		name string
		g    map[string]any
		want any
	}{
		// The one shape the person's read changes.
		{"signed read by the person, opened and counted", served(personReadTool, "irreversible", "read", "person", count), gateFromPersonRead},
		// tafs-windows#508's shapes that aren't said to read.
		{"kind_from missing", served(personReadTool, "irreversible", "read", "", count), nil},
		{"kind_from someone else's", served(personReadTool, "irreversible", "read", "app", count), nil},
		{"money", served("unknown_money", "money", "read", "person", count), nil},
		{"a read class", served("plain_read", "read", "read", "person", count), nil},
		{"a tool KIFF knows", served("known_vendor", "irreversible", "read", "person", count), nil},
		{"a write floor", served("write_floor", "irreversible", "read", "person", count), nil},
		// Where KIFF still asks each call, the read changes nothing.
		{"no count", served(personReadTool, "irreversible", "read", "person"), nil},
		{"not opened for its class", served(personReadTool, "", "read", "person", count), nil},
		{"the gateway's word on handing out not read", served("hands_unread", "irreversible", "read", "person", count), nil},
		{"no kind signed", served(personReadTool, "irreversible", "", "", count), nil},
		// Its limits gate only in gate_else: the calls that may hand out
		// access still ask, so the row isn't said to run on the read.
		{"limits only in gate_else (some calls hand out access)", served("hands_some", "irreversible", "read", "person", count), nil},
		{"a write the person signed (refused at issue, never said to read)", served(personReadTool, "irreversible", "write", "person", count), nil},
	} {
		if got := c.g["gate_from"]; got != c.want {
			t.Errorf("%s: gate %v gate_from %v, want gate_from %v", c.name, c.g["gate"], got, c.want)
		}
	}

	// Checked against KIFF: the marked shape runs inside its count, and the
	// same tool unsigned, or with no count, asks each call.
	if g := served(personReadTool, "irreversible", "read", "person", count); g["gate"] != gateLimits {
		t.Errorf("the person's read, counted: gate %v, want limits", g["gate"])
	}
	if r := decided([]mandate.Mandate{personReadCard("c1", "read", "person", 20)}, unknownReadOnly); !r.OwnerAskUnlessCounted || r.OwnerAsk != "" {
		t.Errorf("KIFF on the person's read, counted: unless counted %v, ask %q; the mark says it runs within the count", r.OwnerAskUnlessCounted, r.OwnerAsk)
	}
	if g := served(personReadTool, "irreversible", "read", "person"); g["gate"] != gateAsks {
		t.Errorf("the person's read, no count: gate %v, want asks", g["gate"])
	}
	if r := decided([]mandate.Mandate{personReadCard("c2", "read", "person", 0)}, unknownReadOnly); r.OwnerAsk != words.OwnerAskEachCall {
		t.Errorf("KIFF on the person's read, no count: ask %q; no mark, since it asks each call", r.OwnerAsk)
	}

	if g := served("hands_some", "irreversible", "read", "person", count); g["gate"] != gateAsks || g["gate_why"] != gateWhyAccess || g["gate_else"] != gateLimits {
		t.Errorf("the person's read on a tool that may hand out access: gate %v why %v else %v, want asks access limits", g["gate"], g["gate_why"], g["gate_else"])
	}

	// Served again, a grant keeps only what it now is: a Card redrafted
	// without its count loses the mark.
	card := map[string]any{"domain": "gateway", "aggregates": []any{count},
		"grants": []any{map[string]any{"action": personReadTool, "kind": "read", "kind_from": "person", "opens": []any{map[string]any{"class": "irreversible"}}}}}
	withKindFloors(card, classes)
	delete(card, "aggregates")
	withKindFloors(card, classes)
	if g := jsonObjects(card["grants"])[0]; g["gate_from"] != nil {
		t.Errorf("redrafted without its count: gate_from %v kept", g["gate_from"])
	}
}

// A Card in force carries gate_from as a draft does, so a live Card's row
// says "you said it only reads" as the Card the person signed did.
// Refused: an in-force grant without the gate_from its draft served
func TestACardInForceCarriesThePersonsReadMark(t *testing.T) {
	found := false
	for _, k := range inForceGrantKeys {
		found = found || k == "gate_from"
	}
	if !found {
		t.Error("inForceGrantKeys leaves out gate_from: a live Card would draw the person's read as asking")
	}
}
