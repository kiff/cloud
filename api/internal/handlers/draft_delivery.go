package handlers

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/cardrules"
	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/currency"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
	"github.com/kiff/cloud/contract"
)

// Where a purchase is delivered is its owner's own: said on their session and never by an agent's key, in full on the line
// they sign, and never shown to another agent, the assistant that set the Card up included. So are the name, the email and
// the phone their orders are in, and what their invoices say.

const (
	errNothingDelivered = "no Card of this draft buys, so nothing of it is delivered anywhere; leave deliver_to out"
	savedAddress        = "the address you saved"
	savedDetails        = "the details you saved"
)

// buysIn says whether one of cards buys, and whether where that's delivered isn't said.
func buysIn(cards []json.RawMessage) (buys, unsaid bool) {
	for _, raw := range cards {
		var c contract.Card
		_ = json.Unmarshal(raw, &c)
		for _, g := range c.Grants {
			buys = buys || g.Purchase != nil
			unsaid = unsaid || g.Purchase != nil && g.Purchase.DeliverTo == nil
		}
	}
	return buys, unsaid
}

// missingOf is what a draft of rules waits for its owner to say.
func missingOf(d agentdrafts.D) []string {
	var cards []json.RawMessage
	_ = json.Unmarshal(d.Cards, &cards)
	if _, unsaid := buysIn(cards); unsaid {
		return []string{"suggested", "deliver_to"}
	}
	return []string{"suggested"}
}

// deliveredTo is a draft's Cards with what they buy delivered to to, nil where nothing is said and nothing needs to be, or why not.
func deliveredTo(raw json.RawMessage, to *contract.CardAddress) (json.RawMessage, string) {
	var cards []json.RawMessage
	if err := json.Unmarshal(raw, &cards); err != nil {
		return nil, "the draft's Cards can't be read"
	}
	buys, unsaid := buysIn(cards)
	switch {
	case to == nil && unsaid:
		return nil, "this draft buys, so it needs deliver_to: where that's delivered"
	case to == nil:
		return nil, ""
	case !buys:
		return nil, errNothingDelivered
	}
	kept := keptAddress(*to)
	if why := mandate.AddressProblem(kept); why != "" {
		return nil, why
	}
	at := cardAddress(kept)
	for i := range cards {
		var c contract.Card
		if err := json.Unmarshal(cards[i], &c); err != nil {
			return nil, "the draft's Cards can't be read"
		}
		if !slices.ContainsFunc(c.Grants, func(g contract.CardGrant) bool { return g.Purchase != nil }) {
			continue
		}
		for j := range c.Grants {
			if c.Grants[j].Purchase != nil {
				c.Grants[j].Purchase.DeliverTo = &at
			}
		}
		cards[i], _ = json.Marshal(c)
	}
	out, _ := json.Marshal(cards)
	return out, ""
}

// asReadBy is v, a draft as it's answered, as whoever asks may read it: an agent's key never reads where a purchase goes, the
// key of the assistant that made the draft included, and nor does a voice call's session, whose answers a model may read. The
// person signs from their own session, where it's whole.
func (h *MandatesHandler) asReadBy(r *http.Request, tenantID string, v map[string]any) map[string]any {
	id, err := auth.IdentityFrom(r.Context())
	if err == nil && id.AgentID == "" && !id.IsVoice() {
		return v
	}
	// A line may name what's in force beside what's drafted. Unread, nothing says which of the lines do, so none is answered.
	inForce, err := h.accountCards(r.Context(), tenantID)
	if err != nil {
		return map[string]any{"id": v["id"], "agent_id": v["agent_id"], "status": v["status"], "version": v["version"]}
	}
	return withoutTheirs(v, inForce...)
}

// withoutTheirs is v, as it's answered, with what its owner saved of themselves left out: each delivery address, who orders
// are in the name of, and what invoices say, and each line that holds one, said as savedAddress or savedDetails.
func withoutTheirs(v map[string]any, also ...mandate.Mandate) map[string]any {
	b, err := json.Marshal(v)
	var out map[string]any
	if err != nil || json.Unmarshal(b, &out) != nil {
		return map[string]any{}
	}
	said := map[string]string{} // a line as it's drawn, and what's said in its place
	read := func(rule any) {
		p := shownPurchase(rule)
		if p == nil {
			return
		}
		for _, l := range strings.Split(p.DeliverTo, cardwords.AddressesLine([]string{"", ""})) {
			said[l] = savedAddress
		}
		said[p.Buyer], said[p.Invoice] = savedDetails, savedDetails
	}
	for _, m := range also {
		for _, g := range m.Grants {
			if g.Purchase != nil {
				read(purchaseBody(g.Purchase))
			}
		}
	}
	var hide func(x any)
	hide = func(x any) {
		switch x := x.(type) {
		case map[string]any:
			read(x)
			for k, e := range x {
				one, _ := e.(map[string]any)
				switch {
				case k == "deliver_to" && one != nil:
					x[k] = map[string]any{"line1": savedAddress}
				case k == "deliver_also":
					x[k] = slices.Repeat([]any{map[string]any{"line1": savedAddress}}, len(jsonObjects(e)))
				case (k == "buyer" || k == "invoice") && one != nil:
					x[k] = map[string]any{"name": savedDetails}
				default:
					hide(e)
				}
			}
		case []any:
			for i := range x {
				hide(x[i])
			}
		}
	}
	hide(out)
	delete(said, "")
	// The longest first, so none is left with a part of another beside it.
	all := slices.SortedFunc(maps.Keys(said), func(a, b string) int { return len(b) - len(a) })
	var say func(x any) any
	say = func(x any) any {
		switch x := x.(type) {
		case string:
			for _, l := range all {
				x = strings.ReplaceAll(x, l, said[l])
			}
			return x
		case map[string]any:
			for k := range x {
				x[k] = say(x[k])
			}
		case []any:
			for i := range x {
				x[i] = say(x[i])
			}
		}
		return x
	}
	say(out)
	return out
}

// ofBuying is a line for each marked figure and kind of shop of what a Card buys: the Card has them all on one line.
func (m markedRules) ofBuying(held cardrules.Held, card string, zone *time.Location, w *words.Words) []cardTerm {
	var out []cardTerm
	scale, _ := currency.Exponent(held.Buys.Currency)
	in := held.Buys.InTotal()
	for i, l := range held.Buys.Limits {
		mark := m.of(l, held.Tool)
		if mark == (figureMark{}) {
			continue
		}
		var said string
		switch money := cardwords.Money(l.Most, held.Buys.Currency, scale, w); {
		case in == &held.Buys.Limits[i] && w.BuysInTotal(l.Window, money) != "":
			said = w.BuysInTotal(l.Window, money) // as the Card's own first line
		case l.Of == cardrules.Count && l.Window == string(mandate.WindowRollingHour):
			said = w.PurchasesAnHour(l.Most)
		case l.Of == cardrules.Count:
			said = w.PurchasesADay(l.Most) + cardwords.DayIn(l.Window, zone, w)
		case l.Window == cardrules.Each && l.Past == cardrules.PastAsks:
			said = w.BuysAloneUpTo(money)
		case l.Window == cardrules.Each:
			said = w.PerPurchase(money)
		case l.Window == string(mandate.WindowRollingWeek):
			said = w.PerWeekBuys(money)
		case l.Window == cardrules.Month:
			said = w.PerMonthBuys(money)
		default:
			said = w.PerDayBuys(money) + cardwords.DayIn(l.Window, zone, w)
		}
		out = append(out, cardTerm{Said: cardwords.Said{Words: mark.said(said, w), Action: held.Tool, Figure: true}, card: card, suggested: mark.suggested})
	}
	if m.kinds[strings.ToLower(held.Tool)] {
		// A kind with no words has refused the Card's own line already.
		if kinds, err := cardwords.ShopKinds(held.Buys.Categories, w); err == nil && kinds != "" {
			out = append(out, cardTerm{Said: cardwords.Said{Words: w.Suggested(kinds), Action: held.Tool}, card: card, suggested: true})
		}
	}
	// Each kind of shop its owner named, beside their words for it, in the order of the Card's own line.
	for _, kind := range held.Buys.Categories {
		if typed := m.named[strings.ToLower(held.Tool)][kind]; typed != "" {
			out = append(out, cardTerm{Said: cardwords.Said{Words: w.SaidInWords(typed, w.ShopKinds[kind]), Action: held.Tool}, card: card})
		}
	}
	return out
}
