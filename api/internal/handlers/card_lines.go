package handlers

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/purchase"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
	"github.com/kiff/cloud/contract"
)

// Card lines: the words the owner reads before
// confirming a draft, written here so every app shows KIFF's own and none
// builds them. Each is read from a Card as shown, after shapeCard has put
// its units and titles on it.

// shownCard is a shown Card's terms, for its lines. unproved are the
// account's tools whose write no review proves (unprovedTools, every tool
// when their classes can't be read): their irreversible openings read that
// the app doesn't say what they do.
func shownCard(shown map[string]any, unproved cardTools) cardwords.Card {
	c := cardwords.Card{OnExceed: jsonStr(shown["on_exceed"]), HoldFor: shownHold(shown), Zone: shownZone(shown)}
	for _, g := range jsonObjects(shown["grants"]) {
		gr := cardwords.Grant{Action: jsonStr(g["action"]), Title: jsonStr(g["title"])}
		gr.Amount = unproved.amounts[gr.Action]
		for _, p := range jsonObjects(g["per_action_max"]) {
			gr.PerAction = append(gr.PerAction, cardwords.PerAction{Quantity: jsonStr(p["quantity"]), Max: jsonInt(p["max"]), Unit: jsonStr(p["unit"]), Scale: int(jsonInt(p["scale"]))})
		}
		// KIFF's gate on the grant (withKindFloors put it there first): where
		// every call asks, the opening in the class it was decided in says so.
		asksIn, accessIn := everyCallAsksIn(g), accessAsksIn(g)
		gr.EveryCallAsks = asksIn != ""
		gr.Runs = jsonStr(g["gate"]) == gateLimits && jsonStr(g["gate_why"]) == "" && jsonStr(g["gate_else"]) == ""
		gr.HomeBeside = g[homeBesideKey] == true
		// An opening whose calls run within the Cards' figures, while the
		// grant's other calls ask (gate_within), says nothing of asking.
		within := map[int]bool{}
		for _, i := range jsonInts(g["gate_within"]) {
			within[i] = true
		}
		for j, o := range jsonObjects(g["opens"]) {
			class := jsonStr(o["class"])
			gr.Opens = append(gr.Opens, cardwords.Opening{Class: class, Argument: jsonStr(o["argument"]), Value: jsonStr(o["value"]),
				Unproved: isUnproved(unproved.unproved, gr.Action), EachAsks: asksIn != "" && class == asksIn && !within[j],
				AccessAsks: accessIn != "" && class == accessIn, Sites: unproved.sites[gr.Action]})
		}
		// The kind the Card signs, and the tool's class as withKindFloors
		// put it: a kind below it reads that the owner lowered it.
		gr.Kind, gr.Class = jsonStr(g["kind"]), jsonStr(g["tool_class"])
		gr.SaidAlone, gr.SaidStands = jsonStr(g["said_of"]) != "", g["said_stands"] == true
		if gr.Purchase = shownPurchase(g["purchase"]); gr.Purchase != nil {
			gr.Purchase.Zone = c.Zone
		}
		if r, ok := g["resources"].(map[string]any); ok {
			gr.Resources = &cardwords.Resources{Parameter: jsonStr(r["parameter"]), Values: jsonStrings(r["values"])}
		} else if only := unproved.only[gr.Action]; len(only) > 0 {
			// Its connection fixes who it goes to, and its approval says the same: the line does too.
			gr.Resources = &cardwords.Resources{Parameter: "to", Values: only}
		}
		c.Grants = append(c.Grants, gr)
	}
	for i, g := range c.Grants {
		if g.Purchase != nil && g.Purchase.Mode != mandate.PurchaseAskEachTime {
			pages := contract.ActBesidePay(g.Action)
			c.Grants[i].Purchase.FillsIn = pages != "" && slices.ContainsFunc(c.Grants, func(o cardwords.Grant) bool { return o.Action == pages })
		}
	}
	for _, a := range jsonObjects(shown["aggregates"]) {
		c.Aggregates = append(c.Aggregates, cardwords.Aggregate{Quantity: jsonStr(a["quantity"]), Limit: jsonInt(a["limit"]), Window: jsonStr(a["window"]), Unit: jsonStr(a["unit"]), Scale: int(jsonInt(a["scale"])), Per: jsonStr(a["per"]), Actions: jsonStrings(a["actions"]), Origin: jsonStr(a["origin"]),
			// Any extra room granted, expired or not, or any active: the
			// total's ceiling may be above its limit (fails safe).
			Room: hasItems(a["room_grants"]) || jsonInt(a["extra_room"]) > 0 || a[roomKeptKey] == true, Begins: shownBeginning(a[beginsKey])})
	}
	return c
}

// everyCallAsksIn is the class a shown grant's calls are decided in when
// KIFF's gate asks the owner before every one of them (gate asks, with no
// gate_why access: not only the calls that may hand out access), else "". A
// money reason (signed_before_within, no_owner_figures) says why every call
// asks, so every call still does. The
// class is the one withGateWhen reads: the tool's, or the signed kind that
// replaces it (gateClassOf). A grant with no gate served (its tool's class
// unread) is "", so its line says no more than the Card does.
func everyCallAsksIn(g map[string]any) string {
	if jsonStr(g["gate"]) != gateAsks || jsonStr(g["gate_why"]) == gateWhyAccess {
		return ""
	}
	return shownGateClass(g)
}

// accessAsksIn is the class a shown grant's calls are decided in when
// KIFF's gate asks the owner before the calls that would give someone
// access (gate asks, gate_why access), else "": its opening says so, as one
// whose every call asks does (everyCallAsksIn).
func accessAsksIn(g map[string]any) string {
	if jsonStr(g["gate"]) != gateAsks || jsonStr(g["gate_why"]) != gateWhyAccess {
		return ""
	}
	return shownGateClass(g)
}

// homeBesideKey marks, for its lines alone, a grant of a Card that refuses
// past its limits whose calls another Card comes home for: one in force beside
// it (withKindFloorsBeside), or another of the same draft (withHomeBeside).
// It's taken off before anything is shown: a Card body can't carry it.
const homeBesideKey = "home_beside"

// withHomeBeside marks, on each of a draft's Cards that refuses past its
// limits, each grant whose calls another Card of the draft comes home for:
// issued together, they're read together on a call (withOwnerAsk), as the
// refused-and-held pair a money rule is written as. Each Card is decoded once
// (draftedCard), and only a Card read for the same reader counts
// (mandate.SameReader, as for Cards in force), with a grant that applies
// where mandate.AppliesBeside says so. A Card that doesn't decode pairs with
// none: its lines say what it says alone.
func withHomeBeside(cards []map[string]any) {
	ms := make([]mandate.Mandate, len(cards))
	ok := make([]bool, len(cards))
	for i, c := range cards {
		ms[i], ok[i] = draftedCard(c)
	}
	for i, c := range cards {
		if !ok[i] || ms[i].ComesHome() {
			continue
		}
		for k, g := range jsonObjects(c["grants"]) {
			if k >= len(ms[i].Grants) || !strings.EqualFold(ms[i].Grants[k].Action, jsonStr(g["action"])) {
				continue
			}
			mine := ms[i].Grants[k]
			for j, o := range ms {
				if j == i || !ok[j] || !o.ComesHome() || !mandate.SameReader(ms[i], o) {
					continue
				}
				for _, x := range o.Grants {
					if strings.EqualFold(x.Action, mine.Action) && mandate.AppliesBeside(x, mine) {
						g[homeBesideKey] = true
					}
				}
			}
		}
	}
}

// draftedCard is a drafted Card's terms as a Card (toMandate), with the
// policy it is shown with (on_exceed, as the draft would issue it), for
// reading it beside the draft's other Cards. false when it doesn't decode.
func draftedCard(c map[string]any) (mandate.Mandate, bool) {
	b, err := json.Marshal(c)
	if err != nil {
		return mandate.Mandate{}, false
	}
	var body mandateBody
	if json.Unmarshal(b, &body) != nil {
		return mandate.Mandate{}, false
	}
	m, err := toMandate(body, "")
	if err != nil {
		return mandate.Mandate{}, false
	}
	m.OnExceed = jsonStr(c["on_exceed"])
	return m, true
}

// dropHomeBeside takes homeBesideKey off a shown Card's grants.
func dropHomeBeside(card map[string]any) {
	for _, g := range jsonObjects(card["grants"]) {
		delete(g, homeBesideKey)
	}
}

// roomKeptKey marks, for its lines alone, a revision's total that issuing
// it gives the revised Card's extra room (withRoomKept). It's taken off
// before the terms are shown (dropRoomKept): a Card body can't carry it.
const roomKeptKey = "room_kept"

// withRoomKept marks each of a revision's shown totals that issuing m over
// cur gives extra room (mandate.WithRoomKept), so its lines say what the
// issued Card lets through. m's totals are the body's, in its order; if the
// shown ones can't be matched one to one, each is marked when cur has any
// room at all (failing safe).
func withRoomKept(shown map[string]any, m, cur mandate.Mandate) {
	aggs := jsonObjects(shown["aggregates"])
	kept := mandate.WithRoomKept(m, cur.Aggregates).Aggregates
	if len(aggs) == len(kept) {
		for i, a := range kept {
			if len(a.ExtraRoom) > 0 {
				aggs[i][roomKeptKey] = true
			}
		}
		return
	}
	for _, a := range cur.Aggregates {
		if len(a.ExtraRoom) > 0 {
			for _, s := range aggs {
				s[roomKeptKey] = true
			}
			return
		}
	}
}

// dropRoomKept takes withRoomKept's marks off shown terms once their lines
// are written.
func dropRoomKept(shown map[string]any) {
	for _, a := range jsonObjects(shown["aggregates"]) {
		delete(a, roomKeptKey)
	}
}

// hasItems reports whether v is a list with anything in it, as the Go value
// a view holds (any slice) or as JSON read back ([]any).
func hasItems(v any) bool {
	r := reflect.ValueOf(v)
	return r.IsValid() && (r.Kind() == reflect.Slice || r.Kind() == reflect.Array) && r.Len() > 0
}

// shownPurchase is a grant's purchase rule as shown (a Card body's or
// mandateView's, the same keys), for its line; nil when it has none.
func shownPurchase(v any) *cardwords.Purchase {
	p, ok := v.(map[string]any)
	if !ok {
		b, err := json.Marshal(v)
		if err != nil || json.Unmarshal(b, &p) != nil || p == nil {
			return nil
		}
	}
	out := &cardwords.Purchase{Mode: jsonStr(p["mode"]), Currency: jsonStr(p["currency"]), PerPurchase: jsonInt(p["per_purchase"]),
		PerDay: jsonInt(p["per_day"]), PerHour: jsonInt(p["purchases_per_hour"]), PerDayCount: jsonInt(p["purchases_per_day"]),
		PerWeek: jsonInt(p["per_week"]), PerMonth: jsonInt(p["per_month"]), AloneUpTo: jsonInt(p["alone_up_to"])}
	if had, ok := p[beginsKey].(*purchase.Spent); ok { // KIFF's own (putBought): nothing that came with a body is one
		out.Bought = &cardwords.Bought{Day: had.Day, Week: had.Week, Month: had.Month, InHour: int64(had.InHour), InDay: int64(had.InDay)}
	}
	out.Categories = jsonStrings(p["categories"])
	out.Ways = jsonStrings(p["ways"])
	out.Shops = jsonStrings(p["shops"])
	if r, ok := p["price_rule"].(map[string]any); ok {
		out.PriceUpTo, out.PriceFor = jsonInt(r["up_to"]), jsonStrings(r["for"])
	}
	line := func(a map[string]any) string {
		return cardwords.AddressLine(jsonStr(a["name"]), jsonStr(a["line1"]), jsonStr(a["line2"]), jsonStr(a["postal_code"]),
			jsonStr(a["city"]), jsonStr(a["region"]), jsonStr(a["country"]))
	}
	if a, ok := p["deliver_to"].(map[string]any); ok {
		lines := []string{line(a)}
		if more, ok := p["deliver_also"].([]any); ok {
			for _, m := range more {
				if a, ok := m.(map[string]any); ok {
					lines = append(lines, line(a))
				}
			}
		}
		out.DeliverTo = cardwords.AddressesLine(lines)
	}
	if b, ok := p["buyer"].(map[string]any); ok {
		out.Buyer = cardwords.BuyerLine(jsonStr(b["name"]), jsonStr(b["email"]), jsonStr(b["phone"]))
	}
	if v, ok := p["invoice"].(map[string]any); ok {
		a, _ := v["address"].(map[string]any)
		out.Invoice = cardwords.InvoiceLine(jsonStr(v["name"]), line(a), jsonStr(v["vat_number"]))
	}
	return out
}

func jsonStrings(v any) []string {
	var out []string
	switch xs := v.(type) {
	case []any:
		for _, x := range xs {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
	case []string:
		out = append(out, xs...)
	}
	return out
}

// withLines puts "lines" on each shown Card, and on the terms it revises
// ("current"): two grants that read alike, on one Card or two of the cards
// the owner reads together, each add their action, and so do the terms a Card
// has now, which the owner reads beside them. The
// lines are in w's language. Cards read together, or a Card of several tools
// that an owner's rules made (rules), say of each total which tools it counts
// (cardwords.Card.Together). It answers the Cards' terms among them, for the
// lines by kind, which hold none (withTerms).
func withLines(cards []map[string]any, unproved cardTools, rules bool, w *words.Words) []cardTerm {
	var terms []cardTerm
	var all []cardwords.Grant
	for _, c := range cards {
		all = append(all, shownCard(c, unproved).Grants...)
	}
	alike := cardwords.Alike(all)
	withHomeBeside(cards)
	defer func() {
		for _, c := range cards {
			dropHomeBeside(c)
		}
	}()
	for _, c := range cards {
		// A window without words was refused at submit (draftCards); a Card
		// that has one anyway shows no lines rather than a guessed one.
		card := shownCard(c, unproved)
		together := len(cards) > 1 || rules && len(card.Grants) > 1
		card.Together = together
		if said, err := cardwords.Say(card, alike, w); err == nil {
			lines := make([]string, len(said))
			for i, l := range said {
				lines[i] = l.Words
				if !l.ByKind {
					terms = append(terms, cardTerm{Said: l, card: jsonStr(c["id"]), asks: card.OnExceed == mandate.OnExceedOwner})
				}
			}
			c["lines"] = lines
		}
		withGateWhen(c, w)
		withWhoSees(c, w)
		closeStop(c)
		if cur, ok := c["current"].(map[string]any); ok {
			withLinesRead(cur, unproved, together, all, w)
		}
	}
	return terms
}

// withInForceLines puts "lines" on a Card in force (mandateView), read as
// its JSON reads, the way a draft's Card is: the view holds typed values, and
// the words read the shape the owner's apps receive. classes are the tools'
// classes, so a kind the owner lowered reads so, as it did on the draft they
// signed; with none (unread), no line says a kind was lowered, since KIFF
// can't tell. Only "lines" and "kinds_said" are put on v, and on each of its
// grants what withKindFloors and withGateWhen show for it (inForceGrantKeys),
// so Coach and the apps read a Card in force's tool classes and gates as they
// read a draft's, never working them out again.
func withInForceLines(v map[string]any, self *mandate.Mandate, unproved cardTools, classes map[string]tooloutcome.ToolClass, w *words.Words, beside []mandate.Mandate, now time.Time) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	var shown map[string]any
	if json.Unmarshal(b, &shown) != nil {
		return
	}
	askingWhereUnpaid(shown, unproved.unpaid)
	withKindFloorsBeside(shown, self, classes, beside, now)
	withOwnLines(shown, unproved, w)
	dropHomeBeside(shown)
	asLooks([]map[string]any{shown})
	if lines, ok := shown["lines"]; ok {
		v["lines"] = lines
	}
	// A Card that lowers a kind is reissued with its digest, as it was issued.
	if said, ok := shown["kinds_said"]; ok {
		v["kinds_said"] = said
	}
	gs, _ := v["grants"].([]map[string]any)
	withShownGrants(gs, jsonObjects(shown["grants"]))
}

// askingWhereUnpaid words a Card in force that buys by itself, on an account KIFF doesn't pay such a purchase for any more, as
// what it does now: every purchase asks. The figures that bound only what it decides alone say nothing then, and what its owner
// signed stands as it is in the Card's own terms.
func askingWhereUnpaid(shown map[string]any, unpaid func(currency string) bool) {
	for _, g := range jsonObjects(shown["grants"]) {
		p, ok := g["purchase"].(map[string]any)
		if !ok || unpaid == nil || !unpaid(jsonStr(p["currency"])) {
			continue
		}
		if jsonStr(p["mode"]) == mandate.PurchaseAsksAbove {
			for _, k := range []string{"alone_up_to", "per_day", "per_week", "per_month", "per_hour", "per_day_count"} {
				delete(p, k)
			}
		}
		p["mode"] = mandate.PurchaseAskEachTime
	}
}

// withShownGrants puts each shown grant's display fields (inForceGrantKeys)
// on the in-force grant of the same action: the one at its index when the
// actions agree, else the first shown grant of that action not yet used. A
// grant with no shown grant of its action gets none, so no grant ever shows
// another tool's gate or class.
func withShownGrants(gs, shown []map[string]any) {
	used := make([]bool, len(shown))
	for i, g := range gs {
		a := jsonStr(g["action"])
		j := -1
		if i < len(shown) && !used[i] && jsonStr(shown[i]["action"]) == a {
			j = i
		} else {
			for k, sg := range shown {
				if !used[k] && jsonStr(sg["action"]) == a {
					j = k
					break
				}
			}
		}
		if j < 0 {
			continue
		}
		used[j] = true
		for _, k := range inForceGrantKeys {
			if x, ok := shown[j][k]; ok {
				g[k] = x
			}
		}
	}
}

// inForceGrantKeys are the fields withKindFloors and withGateWhen show on a
// grant, put on a Card in force's grants by withInForceLines: display only,
// none of them part of what was signed.
var inForceGrantKeys = []string{"tool_class", "kind_floor", "kind_choices", "kind_known", "kind_unknown", "app",
	"gate", "gate_why", "gate_else", "gate_when", "gate_limit", "gate_from", "gate_within", "may_say_alone", "said_stands"}

// withOwnLines puts "lines" on one Card's terms, read on their own.
func withOwnLines(shown map[string]any, unproved cardTools, w *words.Words) {
	withLinesRead(shown, unproved, false, nil, w)
}

// withLinesRead is withOwnLines, for a Card read together with others or not (cardwords.Card.Together): the Card a draft
// revises reads as the draft's does, its tools told apart among the draft's too (beside), so what's the same on both reads the
// same.
func withLinesRead(shown map[string]any, unproved cardTools, together bool, beside []cardwords.Grant, w *words.Words) {
	c := shownCard(shown, unproved)
	c.Together = together
	if lines, err := cardwords.Lines(c, cardwords.Alike(slices.Concat(c.Grants, beside)), w); err == nil {
		shown["lines"] = lines
	}
	withGateWhen(shown, w)
	withWhoSees(shown, w)
	closeStop(shown)
}

// withWhoSees puts the question itself, in its reader's language, on each grant whose owner may give their whole word on the tool
// (may_say_alone), so every app asks it in the same words.
func withWhoSees(shown map[string]any, w *words.Words) {
	for _, g := range jsonObjects(shown["grants"]) {
		if g["may_say_alone"] != nil {
			action := jsonStr(g["action"])
			g["may_say_alone"] = w.WhoSees(cardwords.Name(action, jsonStr(g["title"])))
		}
	}
}

// closeStop serves a shown stop on money (mandate.StopsOnly) as closed on each
// grant whose every call it refuses: KIFF asks on them, and no Card read beside
// it comes home for the ask (homeBesideKey). Its lines already say so ("Each call
// is refused"), and they're written first, from the ask. The gate then says what
// the call gets, so an app never draws "asks you" above a call no one is asked
// about.
func closeStop(shown map[string]any) {
	m, ok := shownMandate(shown)
	if !ok || !m.StopsOnly() {
		return
	}
	for _, g := range jsonObjects(shown["grants"]) {
		if jsonStr(g["gate"]) != gateAsks || g[homeBesideKey] == true {
			continue
		}
		g["gate"] = gateClosed
		for _, k := range []string{"gate_why", "gate_else", "gate_limit", "gate_within"} {
			delete(g, k)
		}
	}
}

// cardTitle is "Refunds assistant's Card": the name its agent is read by
// (readAs), never its agent id, in w's language. It holds what a name may, and
// the signs of a figure, as a step's title does (words.Titled): who sets one up
// often names it by what it gives ("20% off for 3 months"), and "20 off" over
// what its owner signs says another thing.
func cardTitle(label, job string, w *words.Words) string {
	title := w.TafCard
	if name := words.Titled(label, maxAgentName); name != "" {
		title = w.CardOf(name)
	}
	if job != "" {
		// Every app draws this above the lines. The quote is a double mark in every language: an apostrophe may stand in a job.
		title += ": “" + job + "”"
	}
	return title
}

func jsonStr(v any) string {
	s, _ := v.(string)
	return s
}

// jsonInts is a list of whole numbers as served (gate_within): in memory,
// or decoded from JSON.
func jsonInts(v any) []int {
	switch v := v.(type) {
	case []int:
		return v
	case []any:
		out := make([]int, 0, len(v))
		for _, x := range v {
			out = append(out, int(jsonInt(x)))
		}
		return out
	}
	return nil
}

// jsonInt is a JSON number as an int64, 0 when it isn't one.
func jsonInt(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return i
		}
	}
	return 0
}

// wordCard words a Card: cardwords.Lines, a variable only so a test can make
// a Card KIFF's validation lets through unwordable, and see the draft refused.
var wordCard = cardwords.Lines

// unworded is why a Card as submitted can't be worded in one of KIFF's
// languages ("KIFF has no words in de for …"), or "" when every language
// words it. Each language is tried, not only the draft's: the owner may read
// the Card in another.
func unworded(card json.RawMessage) string {
	var shown map[string]any
	// A lock fails closed: a Card it can't read is one no owner could read either.
	if err := json.Unmarshal(card, &shown); err != nil || shown == nil {
		return "KIFF can't read this Card to word it, so no owner could read it before signing"
	}
	// Each opening is tried both ways, its tool's write proved and not:
	// whichever the account's tools give when it's shown, the owner reads it.
	every := map[string]bool{}
	for _, g := range jsonObjects(shown["grants"]) {
		every[jsonStr(g["action"])] = true
	}
	for _, unproved := range []cardTools{{}, {unproved: every}} {
		c := shownCard(shown, unproved)
		for _, l := range words.All {
			if _, err := wordCard(c, cardwords.Alike(c.Grants), words.Of(l)); err != nil {
				return "KIFF can't word this Card in " + string(l) + ", so no owner could read it before signing: " + err.Error()
			}
		}
	}
	return ""
}

// holdKeptKey marks, for its lines alone, the wait a revision keeps from the
// Card in force when it leaves hold_expiry out (mandate.HoldExpiryKeep), in
// seconds. It is taken off before the terms are shown: a Card body can't
// carry it.
const holdKeptKey = "hold_kept_seconds"

// zoneKeptKey marks, for its lines alone, where the day of a Card that names no location will be counted: the Card in
// force's, which leaving it out keeps, else the account's (tenant.TimeZoneFor), as issuing it writes (issue). It is
// taken off with holdKeptKey.
const zoneKeptKey = "location_kept"

// shownZone is where a shown Card's day begins and ends: its own location, else zoneKeptKey's, else UTC, as a Card with
// none counts it (mandate.Mandate.Loc).
func shownZone(shown map[string]any) *time.Location {
	for _, name := range []string{jsonStr(shown["location"]), jsonStr(shown[zoneKeptKey])} {
		if name = strings.TrimSpace(name); name == "" {
			continue
		}
		if loc, err := time.LoadLocation(name); err == nil {
			return loc
		}
		return time.UTC
	}
	return time.UTC
}

// shownHold is how long a shown Card's held calls wait for the owner: a
// Card in force serves it as hold_expiry_seconds (mandateView), a draft's
// Card as its hold_expiry ("1h"), and a revision that leaves it out keeps
// the Card in force's (holdKeptKey). Zero, KIFF's default, when it has none
// or one that doesn't read.
func shownHold(shown map[string]any) time.Duration {
	if s := jsonInt(shown["hold_expiry_seconds"]); s > 0 {
		return time.Duration(s) * time.Second
	}
	if d, err := time.ParseDuration(strings.TrimSpace(jsonStr(shown["hold_expiry"]))); err == nil && d > 0 {
		return d
	}
	if s := jsonInt(shown[holdKeptKey]); s > 0 {
		return time.Duration(s) * time.Second
	}
	return 0
}
