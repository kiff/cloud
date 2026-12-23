package handlers

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"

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
// they sign, and never shown to another agent, the assistant that set the Card up included.

const (
	errNothingDelivered = "no Card of this draft buys, so nothing of it is delivered anywhere; leave deliver_to out"
	savedAddress        = "the address you saved"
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
	// A line may name an address in force beside the one drafted.
	inForce, _ := h.store.List(r.Context(), tenantID)
	return withoutAddress(v, inForce...)
}

// withoutAddress is v, as it's answered, with every delivery address in it, and each line that holds one, said as savedAddress.
func withoutAddress(v map[string]any, also ...mandate.Mandate) map[string]any {
	b, err := json.Marshal(v)
	var out map[string]any
	if err != nil || json.Unmarshal(b, &out) != nil {
		return map[string]any{}
	}
	lines := map[string]bool{}
	line := func(a map[string]any) string {
		return cardwords.AddressLine(jsonStr(a["name"]), jsonStr(a["line1"]), jsonStr(a["line2"]), jsonStr(a["postal_code"]), jsonStr(a["city"]), jsonStr(a["region"]), jsonStr(a["country"]))
	}
	for _, m := range also {
		for _, g := range m.Grants {
			if g.Purchase == nil {
				continue
			}
			for _, a := range g.Purchase.Addresses() {
				lines[cardwords.AddressLine(a.Name, a.Line1, a.Line2, a.PostalCode, a.City, a.Region, a.Country)] = true
			}
		}
	}
	var hide func(x any) any
	hide = func(x any) any {
		switch x := x.(type) {
		case map[string]any:
			for k, e := range x {
				switch k {
				case "deliver_to":
					if a, ok := e.(map[string]any); ok {
						lines[line(a)] = true
						x[k] = map[string]any{"line1": savedAddress}
						continue
					}
				case "deliver_also":
					as := jsonObjects(e)
					for _, a := range as {
						lines[line(a)] = true
					}
					x[k] = slices.Repeat([]any{map[string]any{"line1": savedAddress}}, len(as))
					continue
				}
				x[k] = hide(e)
			}
		case []any:
			for i := range x {
				x[i] = hide(x[i])
			}
		}
		return x
	}
	hide(out)
	delete(lines, "")
	// The longest first, so none is left with a part of another beside it.
	all := slices.SortedFunc(maps.Keys(lines), func(a, b string) int { return len(b) - len(a) })
	var say func(x any) any
	say = func(x any) any {
		switch x := x.(type) {
		case string:
			for _, l := range all {
				x = strings.ReplaceAll(x, l, savedAddress)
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

// ofBuying is a line for each figure of what a Card buys that was the assistant's idea: the Card has them all on one line.
func (m markedRules) ofBuying(held cardrules.Held, card string, w *words.Words) []cardTerm {
	var out []cardTerm
	scale, _ := currency.Exponent(held.Buys.Currency)
	for _, l := range held.Buys.Limits {
		if !m.has(held.Tool, l) {
			continue
		}
		var said string
		switch money := cardwords.Money(l.Most, held.Buys.Currency, scale, w); {
		case l.Of == cardrules.Count && l.Window == string(mandate.WindowRollingHour):
			said = w.PurchasesAnHour(l.Most)
		case l.Of == cardrules.Count:
			said = w.PurchasesADay(l.Most)
		case l.Window == cardrules.Each:
			said = w.PerPurchase(money)
		default:
			said = w.PerDayBuys(money)
		}
		out = append(out, cardTerm{Said: cardwords.Said{Words: w.Suggested(said), Action: held.Tool, Figure: true}, card: card, suggested: true})
	}
	return out
}
