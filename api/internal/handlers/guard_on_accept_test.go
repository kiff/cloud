package handlers

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
)

// Invariant: with the switch on, KIFF's ceiling is in a drafted Card's bytes exactly where KIFF's rules put it, a draft's own guard never stays, and a signed guard is never taken away
// Category: authority
// Attack: a model-written draft puts KIFF's ceiling beside the owner's totals, or leaves it off a lookups Card; a revision drops a guard the owner signed
// Refused: each case below; a Card that needs none and carries none keeps its bytes
func TestKIFFsCeilingIsInTheDraftWhereItsRulesPutIt(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	classOf := func(a string) string { return map[string]string{"get_balance": "money", "list_orders": "read"}[a] }
	guard := `{"quantity":"count","limit":10000,"window":"calendar_day","origin":"guard"}`
	owner := `{"quantity":"count","limit":5,"window":"calendar_day"}`
	card := func(id, onExceed, grants, aggs string) (json.RawMessage, mandate.Mandate) {
		raw := `{"id":"` + id + `","subject":"agent://a","domain":"gateway","on_exceed":"` + onExceed + `","grants":` + grants
		if aggs != "" {
			raw += `,"aggregates":[` + aggs + `]`
		}
		raw += `}`
		m := mandate.Mandate{ID: id, Subject: "agent://a", Domain: "gateway", OnExceed: onExceed, ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour)}
		var g []mandate.Grant
		var parsed struct {
			Grants []struct {
				Action string `json:"action"`
				Opens  []struct {
					Class string `json:"class"`
				} `json:"opens"`
			} `json:"grants"`
		}
		_ = json.Unmarshal([]byte(raw), &parsed)
		for _, x := range parsed.Grants {
			gr := mandate.Grant{Action: x.Action}
			for _, o := range x.Opens {
				gr.Opens = append(gr.Opens, mandate.Opening{Class: o.Class})
			}
			g = append(g, gr)
		}
		m.Grants = g
		switch aggs {
		case guard:
			m.Aggregates = []mandate.Aggregate{mandate.KIFFGuard()}
		case owner:
			m.Aggregates = []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 5, Window: mandate.WindowCalendarDay}}
		case owner + "," + guard:
			m.Aggregates = []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 5, Window: mandate.WindowCalendarDay}, mandate.KIFFGuard()}
		}
		return json.RawMessage(raw), m
	}
	lookups := `[{"action":"get_balance","opens":[{"class":"money"}]}]`
	reads := `[{"action":"list_orders"}]`
	for name, c := range map[string]struct {
		grants, onExceed, aggs string
		inForce                []mandate.Mandate
		wantGuard, same        bool
	}{
		"lookups get it":                    {lookups, "owner", "", nil, true, false},
		"lookups keep a guard they drafted": {lookups, "owner", guard, nil, true, true},
		"reads get it":                      {reads, "refuse", "", nil, true, false},
		"a guard beside the owner's goes":   {reads, "refuse", owner + "," + guard, nil, false, false},
		"the owner's count alone is kept":   {reads, "refuse", owner, nil, false, true},
		"a revision keeps a signed guard": {`[{"action":"update_order"}]`, "owner", "",
			[]mandate.Mandate{{ID: "c1", Subject: "agent://a", Domain: "gateway", Aggregates: []mandate.Aggregate{mandate.KIFFGuard()}, ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour)}}, true, false},
		"nothing needed, nothing drafted": {`[{"action":"update_order"}]`, "owner", "", nil, false, true},
	} {
		raw, m := card("c1", c.onExceed, c.grants, c.aggs)
		out, changed := guardsOnAccept([]json.RawMessage{raw}, []mandate.Mandate{m}, c.inForce, classOf, now)
		got := string(out[0])
		if has := strings.Contains(got, `"origin":"guard"`); has != c.wantGuard {
			t.Errorf("%s: guard %v in %s", name, has, got)
		}
		if strings.Count(got, `"origin":"guard"`) > 1 {
			t.Errorf("%s: two guards: %s", name, got)
		}
		if c.same && changed {
			t.Errorf("%s: changed bytes that needed no change: %s", name, got)
		}
	}
}

// Invariant: a Card issued directly is stored as signed; with the switch on, one that lacks KIFF's ceiling where KIFF's rules put it, or carries it where they don't, is refused, never rewritten
// Category: authority
// Attack: KIFF writes its ceiling into a Card after the person signed it, so the stored Card differs from the signed one; or a signed body keeps a ceiling beside the owner's own totals
// Refused: guardMismatch names the mismatch for each case, and is empty where the body agrees with KIFF's rules
func TestADirectlyIssuedCardMustAgreeWithKIFFsCeiling(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	classOf := func(a string) string { return map[string]string{"get_balance": "money", "list_orders": "read"}[a] }
	lookups := mandate.Mandate{ID: "c", OnExceed: mandate.OnExceedOwner, Grants: []mandate.Grant{{Action: "get_balance", Opens: []mandate.Opening{{Class: mandate.ClassMoney}}}}}
	owner := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 5, Window: mandate.WindowCalendarDay}
	withGuard := func(m mandate.Mandate, aggs ...mandate.Aggregate) mandate.Mandate {
		m.Aggregates = aggs
		return m
	}
	for name, c := range map[string]struct {
		m       mandate.Mandate
		refused bool
	}{
		"lookups without KIFF's ceiling":   {lookups, true},
		"lookups with it":                  {withGuard(lookups, mandate.KIFFGuard()), false},
		"the owner's count beside a guard": {withGuard(lookups, owner, mandate.KIFFGuard()), true},
		"the owner's count alone":          {withGuard(lookups, owner), false},
		"a write Card with a guard":        {mandate.Mandate{ID: "w", OnExceed: mandate.OnExceedOwner, Grants: []mandate.Grant{{Action: "update_order"}}, Aggregates: []mandate.Aggregate{mandate.KIFFGuard()}}, true},
	} {
		if got := guardMismatch(c.m, nil, classOf, now) != ""; got != c.refused {
			t.Errorf("%s: refused %v, want %v", name, got, c.refused)
		}
	}
	// A revision of a Card in force that holds a signed guard may keep it.
	signed := mandate.Mandate{ID: "w", Aggregates: []mandate.Aggregate{mandate.KIFFGuard()}, ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour)}
	rev := mandate.Mandate{ID: "w", OnExceed: mandate.OnExceedOwner, Grants: []mandate.Grant{{Action: "update_order"}}, Aggregates: []mandate.Aggregate{mandate.KIFFGuard()}}
	if why := guardMismatch(rev, []mandate.Mandate{signed}, classOf, now); why != "" {
		t.Errorf("a revision keeping its signed guard was refused: %s", why)
	}
}
