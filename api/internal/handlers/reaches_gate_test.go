package handlers

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: a Card's line says of a send what its calls do: that it asks where nothing binds who gets it, whatever its Card counts, and that it goes ahead, to whom, where its connection fixes that
// Category: disclosure
// Attack: "goes ahead" is drawn of a send that waits for its person each Monday; "only to" is drawn of one that can reach anybody
// Refused: the gate reads the same fact as each call's decision; with no word of it yet the line is what it was
func TestACardsLineSaysWhetherASendAsks(t *testing.T) {
	t.Parallel()
	const irreversible, me = "irreversible", "me@shop.example"
	send := func(who *tooloutcome.Reaches) tooloutcome.ToolClass {
		return tooloutcome.ToolClass{Class: irreversible, Known: true, HandsOutRead: true, Reaches: who}
	}
	count := []map[string]any{{"quantity": "count", "limit": 1, "window": "rolling_7d"}}
	for name, c := range map[string]struct {
		tool  tooloutcome.ToolClass
		home  string
		group string
		only  bool
	}{
		"it can reach anybody":             {send(&tooloutcome.Reaches{Anyone: true}), "owner", "asks_first", false},
		"the same, on a Card that refuses": {send(&tooloutcome.Reaches{Anyone: true}), "refuse", "cant", false},
		"its connection fixes who":         {send(&tooloutcome.Reaches{Only: []string{me}}), "owner", "goes_ahead", true},
		"none is held for that":            {send(&tooloutcome.Reaches{}), "owner", "goes_ahead", false},
		"the gateway hasn't said":          {send(nil), "owner", "goes_ahead", false},
	} {
		r := newDraftRigOn(t, stubDomainSource{yaml: linesYAML}, WithMandatesToolTitles(classedTools{"update_note": c.tool}))
		grant := map[string]any{"action": "update_note", "opens": []map[string]any{{"class": irreversible}}}
		code, out := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{map[string]any{"id": "rae-mail", "subject": "rae", "domain": "gateway",
			"grants": []map[string]any{grant}, "aggregates": count, "on_exceed": c.home}}})
		if code != http.StatusCreated {
			t.Fatalf("%s: %d %v", name, code, out)
		}
		if groups, _ := groupsOf(t, out); groups["change"] != c.group {
			t.Errorf("%s: %v, want %s", name, groups, c.group)
		}
		if said := strings.Contains(mustJSON(t, out["cards"]), wordsIn(langEN).OnlyTo(me)); said != c.only {
			t.Errorf("%s: says who alone gets it: %v, want %v", name, said, c.only)
		}
	}
}

// Every Card read for the call has to list who, in the tool's one address argument.
func TestACardThatListsWhoIsntOneThatAsks(t *testing.T) {
	card := func(id, parameter string, who ...string) mandate.Mandate {
		g := mandate.Grant{Action: "answer", Opens: []mandate.Opening{{Class: mandate.ClassIrreversible}}}
		if parameter != "" {
			g.Resources = &mandate.ResourceScope{Parameter: parameter, Values: who}
		}
		return mandate.Mandate{ID: id, TenantID: "t1", Subject: "rae", Domain: gatewayDomain, OnExceed: mandate.OnExceedOwner, Grants: []mandate.Grant{g},
			Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 5, Window: mandate.WindowCalendarDay}}}
	}
	tc := tooloutcome.ToolClass{Class: mandate.ClassIrreversible, Known: true, HandsOutRead: true, Reaches: &tooloutcome.Reaches{Anyone: true, By: "to"}}
	listed := card("a", "to", "ana@shop.example")
	change := card("a", "")
	change.Grants[0].Kind, change.Grants[0].KindFrom = mandate.ClassWrite, "person"
	for name, c := range map[string]struct {
		cards []mandate.Mandate
		want  string
	}{
		"it lists who":                    {[]mandate.Mandate{listed}, gateLimits},
		"its person called it a change":   {[]mandate.Mandate{change}, gateAsks},
		"it lists something else":         {[]mandate.Mandate{card("a", "subject", "Hello")}, gateAsks},
		"a Card beside it lists nobody":   {[]mandate.Mandate{listed, card("b", "")}, gateAsks},
		"a Card beside it lists the same": {[]mandate.Mandate{listed, card("b", "to", "ana@shop.example")}, gateLimits},
	} {
		if v := gateOfBeside(c.cards[0], c.cards[0].Grants[0], tc, c.cards, time.Date(2026, 12, 27, 9, 0, 0, 0, time.UTC)); v.gate != c.want {
			t.Errorf("%s: %s, want %s", name, v.gate, c.want)
		}
	}
}
