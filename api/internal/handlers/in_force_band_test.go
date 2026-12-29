package handlers

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/cardlines"
	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: "Nothing asks you first" is said only where no call can ask its person or be handed to them
// Category: truth
// Attack: a taf that refunds by itself up to a figure and asks above it reads as one that never asks, since no line of its list asks
// Refused: a figure, a total or a named thing of theirs that asks past itself; a line that asks or hands over; a list with no line
func TestNothingAsksIsSaidOnlyWhereNothingDoes(t *testing.T) {
	line := func(group string) map[string]any { return map[string]any{"group": group} }
	runs := []map[string]any{line(cardlines.GoesAhead), line(cardlines.Cant)}
	card := func(exceed string, grant mandate.Grant, totals ...mandate.Aggregate) []mandate.Mandate {
		grant.Action = "send_mail"
		return []mandate.Mandate{{OnExceed: exceed, Grants: []mandate.Grant{grant}, Aggregates: totals}}
	}
	each := mandate.Grant{PerAction: []mandate.PerActionLimit{{}}}
	whole := func(ceiling bool) []cardTerm {
		return []cardTerm{{Said: cardwords.Said{Words: "…", Ceiling: ceiling}, asks: true}}
	}
	for name, c := range map[string]struct {
		lines []map[string]any
		terms []cardTerm
		cards []mandate.Mandate
		want  bool
	}{
		"all of it goes ahead":              {runs, nil, card(mandate.OnExceedOwner, mandate.Grant{}), true},
		"a line asks":                       {append(runs[:2:2], line(cardlines.AsksFirst)), nil, card(mandate.OnExceedOwner, mandate.Grant{}), false},
		"a line hands over":                 {append(runs[:2:2], line(cardlines.HandsToYou)), nil, card(mandate.OnExceedOwner, mandate.Grant{}), false},
		"a figure asks past itself":         {runs, nil, card(mandate.OnExceedOwner, each), false},
		"a figure refuses past itself":      {runs, nil, card(mandate.OnExceedRefuse, each), true},
		"a total asks past itself":          {runs, nil, card(mandate.OnExceedOwner, mandate.Grant{}, mandate.Aggregate{Limit: 20}), false},
		"a total refuses past itself":       {runs, nil, card(mandate.OnExceedRefuse, mandate.Grant{}, mandate.Aggregate{Limit: 20}), true},
		"only KIFF's own ceiling asks":      {runs, whole(true), card(mandate.OnExceedOwner, mandate.Grant{}, mandate.Aggregate{Limit: 10000, Origin: mandate.OriginGuard}), true},
		"anything but the named thing asks": {runs, nil, card(mandate.OnExceedOwner, mandate.Grant{Resources: &mandate.ResourceScope{}}), false},
		"no line at all":                    {nil, nil, nil, false},
		"a term of the whole Card asks":     {runs, whole(false), card(mandate.OnExceedOwner, mandate.Grant{}), false},
		"it buys":                           {runs, nil, card(mandate.OnExceedRefuse, mandate.Grant{Purchase: &mandate.PurchaseRule{}}), false},
	} {
		if got := asksNothing(c.lines, nil, c.terms, c.cards); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

// Invariant: "In its apps it only reads" is said only where KIFF holds each tool of every Card as a read
// Category: truth
// Attack: a taf that sends twenty mails a day by itself reads as one that sends nothing, since nothing of it asks; or one that opens
// pages does, though an address can act
// Refused: one tool that isn't a read, one KIFF doesn't know, and one whose line says more than a look, on any of its Cards
func TestOnlyReadsIsSaidOnlyWhereEveryToolDoes(t *testing.T) {
	classes := map[string]tooloutcome.ToolClass{
		"list_mail":   {Class: mandate.ClassRead, Known: true},
		"find_mail":   {Class: mandate.ClassRead, Known: true},
		"send_mail":   {Class: mandate.ClassWrite, Known: true},
		"browse_open": {Class: mandate.ClassWrite, Known: true},
		"share_look":  {Class: mandate.ClassRead, Known: true},
		"unknown":     {Class: mandate.ClassRead},
	}
	drawn := []cardlines.Line{
		{Group: cardlines.GoesAhead, Category: "read", Actions: []string{"list_mail", "browse_open", "share_look", "unknown", "elsewhere"}},
		{Group: cardlines.GoesAhead, Category: "search", Actions: []string{"find_mail"}},
		{Group: cardlines.GoesAhead, Category: "change", Actions: []string{"send_mail"}},
		{Group: cardlines.GoesAhead, Category: cardlines.DataOut, Actions: []string{"share_look"}},
	}
	for want, sets := range map[bool][][]string{
		true:  {{"list_mail"}, {"list_mail", "find_mail"}},
		false: {{}, {"list_mail", "send_mail"}, {"browse_open"}, {"share_look"}, {"unknown"}, {"elsewhere"}, {"list_mail", "elsewhere"}},
	} {
		for _, tools := range sets {
			var cards []mandate.Mandate
			for _, a := range tools {
				cards = append(cards, mandate.Mandate{Grants: []mandate.Grant{{Action: a}}})
			}
			if got := inAppsOnlyLooks(drawn, cards, classes); got != want {
				t.Errorf("%v: %v, want %v", tools, got, want)
			}
		}
	}
}

// Invariant: a limit's rest is said in the limit's own unit and window, and never where there's no one rest
// Category: truth
// Attack: "0 € left" on a limit of twenty mails; a rest on a limit that couldn't be read, or on KIFF's own ceiling as if somebody had set it
// Refused: a count is a number and money has its currency; one for each item, one unread, one with no currency and KIFF's own say none
func TestALimitsRestIsSaidAsWhatItCounts(t *testing.T) {
	limit := func(kind, window string, more map[string]any) map[string]any {
		l := map[string]any{"quantity_of": map[string]any{"kind": kind}, "window": window, "limit": int64(2000), "remaining": int64(1450), "status": "ok"}
		for k, v := range more {
			l[k] = v
		}
		return l
	}
	eur := map[string]any{"unit": "EUR", "scale": 2}
	for _, c := range []struct {
		l    map[string]any
		want any
	}{
		{limit("count", "calendar_day", nil), "1,450 of 2,000 left today"},
		{limit("sum", "calendar_day", eur), "€14.50 of €20 left today"},
		{limit("sum", "lifetime", eur), "€14.50 of €20 left"},
		{limit("sum", "calendar_day", nil), nil},
		{limit("count", "calendar_day", map[string]any{"limit": int64(0), "remaining": int64(0)}), nil},
		{limit("count", "a_window_of_tomorrow", nil), nil},
		{limit("count", "calendar_day", map[string]any{"status": "unavailable"}), nil},
		{limit("count", "calendar_day", map[string]any{"origin": "guard"}), nil},
		{map[string]any{"quantity_of": map[string]any{"kind": "count"}, "limit": int64(3), "window": "lifetime", "status": "per_item"}, nil},
	} {
		withLeftWords([]map[string]any{c.l}, wordsIn(langEN))
		if c.l[leftWordsKey] != c.want {
			t.Errorf("%v, want %v", c.l, c.want)
		}
	}
	// Each window that a total can have has its words.
	for _, w := range []mandate.Window{mandate.WindowCalendarDay, mandate.WindowRollingHour, mandate.WindowRollingDay, mandate.WindowRollingWeek, mandate.WindowLifetime} {
		if wordsIn(langEN).LeftOf("1", "2", string(w)) == "" {
			t.Errorf("no words for what's left over %s", w)
		}
	}
}

// Invariant: each limit says of what it is in its own Card's words for that very total, and one with no figure says none
// Category: truth
// Attack: two totals on a Card and KIFF's own ceiling between them: a line moves by one, and "refunds" stands over what's left of the mails
// Refused: a total's line is on that total alone, on that Card alone
func TestEachLimitSaysOfWhatItIs(t *testing.T) {
	w := wordsIn(langEN)
	card := cardwords.Card{OnExceed: mandate.OnExceedOwner, Together: true, Grants: []cardwords.Grant{{Action: "send_mail", Title: "Send a mail"}, {Action: "add_row", Title: "Add a row"}},
		Aggregates: []cardwords.Aggregate{
			{Quantity: "count", Limit: 20, Window: "calendar_day", Actions: []string{"send_mail"}},
			{Quantity: "count", Limit: mandate.GuardLimit, Window: "calendar_day", Origin: "guard"},
			{Quantity: "count", Limit: 0, Window: "calendar_day", Actions: []string{"send_mail"}},
			{Quantity: "count", Limit: 5, Window: "rolling_7d", Actions: []string{"add_row"}},
		}}
	said, err := cardwords.Say(card, nil, w)
	if err != nil {
		t.Fatal(err)
	}
	var terms []cardTerm
	for _, s := range said {
		terms = append(terms, cardTerm{Said: s, card: "c1"})
	}
	terms = append(terms, cardTerm{Said: cardwords.Said{Words: "Refunds: 3 a day", Total: 2}, card: "c2"})
	mine, other := []map[string]any{{}, {}, {}, {}}, []map[string]any{{}, {}, {}, {}}
	withOfWords(map[string][]map[string]any{"c1": mine, "c2": other}, terms)
	for i, want := range []string{"Send a mail", "", "", "Add a row"} {
		of := jsonStr(mine[i][ofWordsKey])
		if (want == "") != (of == "") || !strings.Contains(of, want) || (jsonStr(other[i][ofWordsKey]) == "Refunds: 3 a day") != (i == 1) {
			t.Errorf("limit %d is of %q, want %q; the other Card's has %v", i+1, of, want, other[i])
		}
	}
	withOfWords(map[string][]map[string]any{"c1": mine[:1]}, terms) // fewer limits than totals: none past the end
}

// Invariant: the two sentences are said of a Card as it's issued, with what KIFF adds to it
// Category: truth
// Attack: KIFF's own stop puts "KIFF asks you first" on an ordinary Card: the page of a taf that only reads says nothing at all, or
// says "Nothing asks you first." over that very line
// Refused: that it only reads is said whatever asks; that nothing asks says the stop's exception with it, and isn't said where a rule of theirs asks
func TestACardAsItsIssuedSaysWhatAsks(t *testing.T) {
	looks := []map[string]any{{"action": "read_charge"}}
	total := []map[string]any{{"quantity": "count", "limit": 20, "window": "calendar_day"}}
	for name, c := range map[string]struct {
		card        map[string]any
		none, reads any
		past        string // the line that goes ahead and says that past its figure it asks
	}{
		"it reads, with no figure":       {map[string]any{"grants": looks, "on_exceed": "owner", "aggregates": []map[string]any{}}, "Nothing asks you first, unless it runs far more than usual in a day.", true, ""},
		"it reads, up to 20 and no more": {map[string]any{"grants": looks, "on_exceed": "refuse", "aggregates": total}, "Nothing asks you first.", true, ""},
		"it reads, and past 20 it asks":  {map[string]any{"grants": looks, "on_exceed": "owner", "aggregates": total}, nil, true, "20 calls a day, UTC, then it asks you"},
		"it posts as well":               {map[string]any{"grants": append(looks[:1:1], map[string]any{"action": "post_message"}), "on_exceed": "owner", "aggregates": []map[string]any{}}, "Nothing asks you first, unless it runs far more than usual in a day.", nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			r := newDraftRigOn(t, stubDomainSource{yaml: rulesYAML}, WithMandatesToolTitles(classedTools{
				"read_charge":  tooloutcome.ToolClass{Class: mandate.ClassRead, Known: true, HandsOutRead: true},
				"post_message": tooloutcome.ToolClass{Class: mandate.ClassWrite, Known: true, HandsOutRead: true},
			}))
			c.card["id"], c.card["subject"], c.card["domain"] = "rae-card", "rae", "gateway"
			// As Coach sends it, with no yes on it: what KIFF adds comes with the draft, and its person reads it there.
			var d map[string]any
			if rr := do(t, r.mux, agentKey("setup-agent", ""), http.MethodPost, "/v1/me/agent-drafts", map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{c.card}}); rr.Code != http.StatusCreated || json.Unmarshal(rr.Body.Bytes(), &d) != nil {
				t.Fatalf("submit: %d %s", rr.Code, rr.Body.String())
			}
			if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+d["id"].(string)+"/confirm", map[string]any{"version": d["version"]}); rr.Code != http.StatusOK {
				t.Fatalf("the yes: %d %s", rr.Code, rr.Body.String())
			}
			var tab map[string]any
			_ = json.Unmarshal(do(t, r.mux, admin(), http.MethodGet, "/v1/me/agents/rae/card-lines", nil).Body.Bytes(), &tab)
			if tab[asksNoneKey] != c.none || (tab[onlyReadsKey] != nil) != (c.reads != nil) {
				t.Errorf("%v and %v, want %v and %v, over %v", tab[asksNoneKey], tab[onlyReadsKey], c.none, c.reads, tab["category_lines"])
			}
			var past []string
			for _, l := range jsonObjects(tab["category_lines"]) {
				if l["asks_past"] == true {
					past = append(past, l["words"].(string))
				}
			}
			if got := strings.Join(past, "; "); got != c.past {
				t.Errorf("what asks past its figure: %q, want %q, over %v", got, c.past, tab["category_lines"])
			}
		})
	}
}
