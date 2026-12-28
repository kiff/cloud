package handlers

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/kiff/cloud/api/internal/cardrules"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/contract"
)

// A change says what changes, and KIFF keeps the rest: whoever writes down what an owner asked for never writes down what they
// didn't, so a figure nobody mentioned can't move with it. The rules a change is put into are read from the Cards in force, and what
// comes of it goes the way of any other draft of rules: the comparison, the lines and the yes are the same.

const (
	errRulesMoved = "rules_moved"
	errNoRules    = "no_rules_yet"
)

// cardsRead names the Cards that a change was read over, each at its revision: any that's signed, changed or ended since gives another.
func cardsRead(inForce map[string]mandate.Mandate) string {
	rows := make([][]any, 0, len(inForce))
	for id, m := range inForce {
		rows = append(rows, []any{id, m.Revision})
	}
	slices.SortFunc(rows, func(a, b []any) int { return strings.Compare(a[0].(string), b[0].(string)) })
	raw, _ := json.Marshal(rows)
	sum := sha256.Sum256(append([]byte("kiff.cards.read.v1\n"), raw...))
	return hex.EncodeToString(sum[:])
}

// changeOf is what c makes of the Cards in force, or why it can't be made as it was said. submits: it's the draft of a change that
// was read before, so it says over which Cards.
func changeOf(c cardrules.Change, from cardrules.From, inForce map[string]mandate.Mandate, actions []cardrules.Action, submits bool) (cardrules.Changed, *rulesRefusal) {
	if len(inForce) == 0 {
		return cardrules.Changed{}, refuseRules(http.StatusConflict, errNoRules, "this agent has no rules to change; send all of its rules")
	}
	switch {
	case submits && c.From == "":
		return cardrules.Changed{}, refuseRules(http.StatusBadRequest, "from_missing", "a change says over which rules it was read: change.from, as its preview answered it")
	case c.From != "" && c.From != cardsRead(inForce):
		return cardrules.Changed{}, refuseRules(http.StatusConflict, errRulesMoved, "this agent's rules changed since this was read; ask for its preview again with the same change")
	}
	changed, problems := cardrules.Apply(from, c, actions)
	if len(problems) > 0 {
		return changed, &rulesRefusal{status: http.StatusUnprocessableEntity, body: map[string]any{"error": "rules_not_held", "problems": problems,
			"message": "KIFF can't make this change as it was said; each thing is named with what's there, or with what KIFF can hold"}}
	}
	for i := range changed.Cards {
		if tool := carryGone(&changed.Cards[i], from, inForce[changed.Cards[i].ID]); tool != "" {
			return changed, refuseRules(http.StatusConflict, cardrules.NotConnected, "the app of "+tool+" isn't connected now, so KIFF can't sign it anew; connect it again first")
		}
	}
	return changed, nil
}

// carryGone puts back, to the letter, each grant of c whose app isn't connected now, from the Card in force. It answers one that
// isn't there, of which nothing new can be signed, or "".
func carryGone(c *contract.Card, from cardrules.From, cur mandate.Mandate) string {
	for i, g := range c.Grants {
		if !from.Gone(g.Action) {
			continue
		}
		at := slices.IndexFunc(cur.Grants, func(o mandate.Grant) bool { return strings.EqualFold(o.Action, g.Action) })
		if at < 0 {
			return g.Action
		}
		had := cur.Grants[at]
		c.Grants[i] = contract.CardGrant{Action: had.Action, Kind: had.Kind, KindFrom: had.KindFrom, SaidOf: had.SaidOf}
		for _, o := range had.Opens {
			c.Grants[i].Opens = append(c.Grants[i].Opens, contract.CardOpening{Class: o.Class, Argument: o.Argument, Value: o.Value, Within: o.Within})
		}
	}
	return ""
}

// goneFrom says whether a tool is none of the account's now: it has no class and isn't in its contract.
func goneFrom(classes map[string]tooloutcome.ToolClass, stored func(string) bool) func(string) bool {
	return func(action string) bool {
		_, known := toolClassOf(classes, action)
		return !known && !stored(action)
	}
}

// notConnected are the tools of held whose app isn't connected now, by KIFF's names for them.
func (h *MandatesHandler) notConnected(r *http.Request, tenantID string, held []heldTool) (out []string) {
	classes, read := h.toolClassesRead(r, tenantID)
	if !read {
		return nil
	}
	gone := goneFrom(classes, h.storedTools(r, tenantID))
	for _, t := range held {
		if gone(t.Action) {
			out = append(out, t.Action)
		}
	}
	return out
}

// withCarried is actions with one for each tool that m grants and that isn't the account's any more, where the Card in force under
// its id grants the very same: what its owner signed is written again beside a change, and nothing new is said of it.
func (h *MandatesHandler) withCarried(r *http.Request, tenantID string, m mandate.Mandate, actions []domain.ActionSpec) []domain.ActionSpec {
	declared := func(name string) bool {
		return slices.ContainsFunc(actions, func(a domain.ActionSpec) bool {
			return strings.EqualFold(strings.TrimSpace(a.Name), strings.TrimSpace(name))
		})
	}
	if !gatewayCard(m) || !slices.ContainsFunc(m.Grants, func(g mandate.Grant) bool { return !declared(g.Action) }) {
		return actions
	}
	held, err := h.accountCards(r.Context(), tenantID)
	at := slices.IndexFunc(held, func(o mandate.Mandate) bool {
		return o.ID == m.ID && o.Active(h.now()) && slices.Equal(o.HolderList(), m.HolderList())
	})
	if err != nil || at < 0 {
		return actions
	}
	cur := held[at]
	for _, g := range m.Grants {
		if !declared(g.Action) && slices.ContainsFunc(cur.Grants, func(o mandate.Grant) bool { return sameGrant(g, o) }) {
			actions = append(slices.Clone(actions), domain.ActionSpec{Name: g.Action})
		}
	}
	return actions
}

// sameGrant says whether a says what b does, to the letter.
func sameGrant(a, b mandate.Grant) bool {
	return reflect.DeepEqual(grantsView([]mandate.Grant{a})[0]["opens"], grantsView([]mandate.Grant{b})[0]["opens"]) && a.Action == b.Action && a.Kind == b.Kind && a.KindFrom == b.KindFrom && a.SaidOf == b.SaidOf &&
		len(a.PerAction)+len(b.PerAction)+len(a.EntityStates)+len(b.EntityStates)+len(a.NextSteps)+len(b.NextSteps) == 0 &&
		a.Resources == nil && b.Resources == nil && a.Purchase == nil && b.Purchase == nil
}
