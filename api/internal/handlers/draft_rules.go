package handlers

import (
	"encoding/json"
	"net/http"
	"slices"

	"github.com/kiff/cloud/api/internal/cardrules"
	"github.com/kiff/cloud/api/internal/mandate"
)

// rulesRefusal is why a draft's rules make no Cards, as it's answered.
type rulesRefusal struct {
	status int
	body   any
}

func refuseRules(status int, code, message string) *rulesRefusal {
	return &rulesRefusal{status: status, body: map[string]string{"error": code, "message": message}}
}

// cardsFromRules writes the Cards body's rules ask for (cardrules.Write), and names the agent's Cards no rule needs now.
// The rules are the whole of what the agent may do. Only a Card whose terms change is written: one that stands keeps its
// signature and is never signed again. A preview and a submit of the same rules write the same Cards.
func (h *MandatesHandler) cardsFromRules(r *http.Request, tenantID, agentID string, body agentDraftBody) ([]json.RawMessage, []string, *rulesRefusal) {
	if len(body.Cards) > 0 || body.NoTools {
		return nil, nil, refuseRules(http.StatusBadRequest, "rules_alone", "a draft is made from rules, from cards, or with no_tools: one of them")
	}
	classes, read := h.toolClassesRead(r, tenantID)
	if !read {
		return nil, nil, refuseRules(http.StatusServiceUnavailable, "tools_unread", "KIFF couldn't read what these tools do; try again")
	}
	existing, err := h.store.List(r.Context(), tenantID)
	if err != nil {
		return nil, nil, refuseRules(http.StatusServiceUnavailable, "cards_unread", "the account's Cards could not be read; try again")
	}
	now := h.now()
	ever, inForce := map[string]bool{}, map[string]mandate.Mandate{}
	from := cardrules.From{Agent: agentID, Domain: gatewayDomain, Classes: classes, Taken: func(id string) bool { return ever[id] }}
	for _, m := range existing {
		ever[m.ID] = true
		if !slices.Contains(m.HolderList(), agentID) || !m.Active(now) {
			continue
		}
		held, ok := cardrules.HeldBy(m)
		if !ok || len(m.HolderList()) != 1 || !gatewayCard(m) {
			// Written over from rules, what this Card says would be lost.
			return nil, nil, refuseRules(http.StatusConflict, "card_not_a_rule", "the Card "+m.ID+" says something no rule does, or is shared, so these rules can't take its place")
		}
		inForce[m.ID] = m
		from.Before = append(from.Before, held)
	}
	written, problems := cardrules.Write(from, body.Rules)
	if len(problems) > 0 {
		return nil, nil, &rulesRefusal{status: http.StatusUnprocessableEntity, body: map[string]any{"error": "rules_not_held", "problems": problems,
			"message": "KIFF can't hold every rule as it was agreed; each is named with what KIFF can hold"}}
	}
	var cards []json.RawMessage
	for _, c := range written.Cards {
		if cur, ok := inForce[c.ID]; ok {
			c.Location = cur.Location
			next, err := draftMandate(c, tenantID)
			if err != nil {
				return nil, nil, refuseRules(http.StatusBadRequest, "card_unread", err.Error())
			}
			next.HoldExpiry = cur.HoldExpiry
			if sameTerms(withoutCeiling(h.signedNow(r, tenantID, next)), withoutCeiling(cur)) {
				continue
			}
		}
		b, _ := json.Marshal(c)
		cards = append(cards, b)
	}
	if len(cards) == 0 {
		why := "these rules are the ones already in force"
		if len(written.Ends) > 0 {
			why = "these rules only take something away; end that Card itself"
		}
		return nil, nil, refuseRules(http.StatusConflict, "nothing_to_sign", why)
	}
	return cards, written.Ends, nil
}

// withoutCeiling is m without KIFF's own ceiling, which KIFF adds and its owner never chose.
func withoutCeiling(m mandate.Mandate) mandate.Mandate {
	m.Aggregates = slices.DeleteFunc(slices.Clone(m.Aggregates), mandate.Aggregate.Guard)
	return m
}
