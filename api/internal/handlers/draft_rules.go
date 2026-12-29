package handlers

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/cardlines"
	"github.com/kiff/cloud/api/internal/cardrules"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/contract"
)

// rulesRefusal is why a draft's rules make no Cards, as it's answered.
type rulesRefusal struct {
	status int
	body   map[string]any
}

// message is the refusal in words, for an answer that is words alone.
func (f *rulesRefusal) message() string {
	m, _ := f.body["message"].(string)
	return m
}

func refuseRules(status int, code, message string) *rulesRefusal {
	return &rulesRefusal{status: status, body: map[string]any{"error": code, "message": message}}
}

// rulesKept is the rules a draft is made from, as it keeps them.
type rulesKept struct {
	raw       json.RawMessage
	digest    string
	actions   json.RawMessage
	suggested json.RawMessage // nil: not said
	// leftOut is what the agent is held to today and these rules say nothing of. It's answered to whoever sends them, and
	// kept nowhere.
	leftOut []cardrules.Left
	// asksAnyway are the tools that ask before every call though their rule says they run, answered as leftOut is.
	asksAnyway []cardrules.AsksAnyway
	// onNoCard are the figures that no Card holds, answered as leftOut is.
	onNoCard []cardrules.OnNoCard
	// from is a change's answer: the Cards it was read over. It's "" for whole rules.
	from   string
	starts *agentdrafts.Starts // when its taf works, where that was said
}

// saysWhatStays puts beside each action what of its rule stays (cardrules.Action.Stays).
func saysWhatStays(actions []cardrules.Action, rules []cardrules.Rule, stays []cardrules.Stay) {
	for i, a := range actions {
		if at := ruleOf(rules, a); at >= 0 {
			actions[i].Stays = &stays[at]
		}
	}
}

// ruleOf is which of rules a is for, or -1.
func ruleOf(rules []cardrules.Rule, a cardrules.Action) int {
	return slices.IndexFunc(rules, func(r cardrules.Rule) bool { return r.Tool == a.Tool && (r.On == "" || r.On == a.On) })
}

// staysOf is what of each of d's rules stays as its owner signed it, in the rules' order, as its actions keep it. nil where it was
// never said: a first draft, or one from before it was.
func staysOf(d agentdrafts.D) []cardrules.Stay {
	var rules []cardrules.Rule
	var actions []cardrules.Action
	if json.Unmarshal(d.Rules, &rules) != nil || json.Unmarshal(d.RuleActions, &actions) != nil {
		return nil
	}
	out := make([]cardrules.Stay, len(rules))
	said := false
	for i := range out {
		out[i].Limits = []int{}
		for _, a := range actions {
			if a.Stays != nil && ruleOf(rules, a) == i {
				out[i], said = *a.Stays, true
			}
		}
	}
	if !said {
		return nil
	}
	return out
}

// keptOf is what a stored draft keeps when it's made again: its rules, whose idea each was, and when its taf works.
func keptOf(d agentdrafts.D) rulesKept {
	return rulesKept{raw: d.Rules, digest: d.RulesDigest, actions: d.RuleActions, suggested: d.Suggested, starts: d.Starts}
}

type rulesKey struct{}

// withRules carries a draft's rules from the route that read them to the draft it makes.
func withRules(r *http.Request, kept rulesKept) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), rulesKey{}, kept))
}

func rulesFrom(r *http.Request) rulesKept {
	kept, _ := r.Context().Value(rulesKey{}).(rulesKept)
	return kept
}

type endingKey struct{}

// withEnding says which Cards the draft in hand ends, so that what it's shown to do is what's left once they're gone.
func withEnding(r *http.Request, ends []agentdrafts.Revised) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), endingKey{}, ends))
}

func ending(r *http.Request, id string) bool { return endingIn(r.Context(), id) }

func endingIn(ctx context.Context, id string) bool {
	ends, _ := ctx.Value(endingKey{}).([]agentdrafts.Revised)
	return slices.ContainsFunc(ends, func(e agentdrafts.Revised) bool { return e.ID == id })
}

// heldLimit is one figure of a tool, and whether it was the assistant's idea.
type heldLimit struct {
	cardrules.Limit
	Suggested bool `json:"suggested,omitempty"`
	// With are the other tools it counts together with this one, as the Card grants them.
	With []string `json:"with,omitempty"`
	// WaitSeconds is how long a question past it waits, where past it a call asks: its own Card's.
	WaitSeconds int64 `json:"wait_seconds,omitempty"`
}

// heldTool is what the agent's Cards hold of one tool once the draft is confirmed, those that stand included: read from the
// Cards by the code that decides a call, never from the rules, so a Card that says something else than was agreed shows here.
type heldTool struct {
	Action string `json:"action"`
	// EachCall is what a call does within every figure: runs, asks, some (KIFF asks about some of its calls) or refused.
	EachCall string      `json:"each_call"`
	Limits   []heldLimit `json:"limits"`
	// Suggested is that the tool was the assistant's idea, as said on its owner's session. Said of a rule, it's the one
	// thing here that isn't read from the Cards: no Card enforces it.
	Suggested bool `json:"suggested,omitempty"`
	// Purchase and DeliverTo are what its Card lets it buy, how that's paid and where it goes, on the tool that pays a checkout.
	Purchase  *cardrules.Purchase   `json:"purchase,omitempty"`
	DeliverTo *contract.CardAddress `json:"deliver_to,omitempty"`
	// WaitSeconds is how long its questions wait, where one of its Cards asks.
	WaitSeconds int64 `json:"wait_seconds,omitempty"`
	// Opens and Ceiling are what KIFF put on the Cards beyond the rules.
	Opens   []contract.CardOpening `json:"opens"`
	Ceiling bool                   `json:"ceiling"`
}

// heldByRules is what each of agentID's tools does, and is held to, with cards in force beside those that stand. Nil where
// KIFF can't say it of every one: whoever compares it with the rules then has nothing to take a yes on.
func (h *MandatesHandler) heldByRules(r *http.Request, tenantID, agentID string, cards []mandate.Mandate) []heldTool {
	beside, err := h.besideDraft(r, tenantID, cards)
	classes, read := h.toolClassesRead(r, tenantID)
	if err != nil || !read {
		return nil
	}
	stored := h.storedTools(r, tenantID)
	now := h.now()
	drafted := func(id string) bool {
		return slices.ContainsFunc(cards, func(c mandate.Mandate) bool { return c.ID == id })
	}
	all := slices.DeleteFunc(beside, func(m mandate.Mandate) bool {
		return !m.HeldBy(agentID) || !m.Active(now) && !drafted(m.ID)
	})
	lines, err := h.drawLines(r, tenantID, all)
	if err != nil {
		return nil
	}
	out := []heldTool{}
	gone, asking := goneFrom(classes, stored), map[string]bool{} // the tools with no app now, and those of them that ask each time
	at := func(action string) *heldTool {
		i := slices.IndexFunc(out, func(t heldTool) bool { return strings.EqualFold(t.Action, action) })
		if i < 0 {
			i, out = len(out), append(out, heldTool{Action: action, Limits: []heldLimit{}, Opens: []contract.CardOpening{}})
		}
		return &out[i]
	}
	for _, m := range all {
		if own, _ := platformCard(m, classes, stored); own {
			continue // signed on its own, and no rule's
		}
		holds, ok := cardrules.HeldBy(m)
		if !ok || !gatewayCard(m) {
			return nil
		}
		for _, g := range m.Grants {
			t := at(g.Action)
			asking[t.Action] = asking[t.Action] || holds[0].Shared == cardrules.Asks
			for _, held := range holds {
				if held.Limit == nil || !slices.ContainsFunc(held.Tools, func(a string) bool { return strings.EqualFold(a, g.Action) }) {
					continue
				}
				l := *held.Limit
				if tc := classes[g.Action]; tc.Amount != "" && strings.EqualFold(l.Of, "sum("+tc.Amount+")") {
					l.Currency = tc.AmountUnit
				}
				one := heldLimit{Limit: l, With: slices.DeleteFunc(slices.Clone(held.Tools), func(a string) bool { return strings.EqualFold(a, g.Action) })}
				if m.ComesHome() {
					one.WaitSeconds = int64(m.HoldFor() / time.Second)
				}
				t.Limits = append(t.Limits, one)
			}
			if b := holds[0].Buys; b != nil && g.Purchase != nil {
				p := b.Purchase
				t.Purchase = &p
				if b.DeliverTo != nil {
					to := cardAddress(*b.DeliverTo)
					t.DeliverTo = &to
				}
				for _, l := range b.Limits {
					t.Limits = append(t.Limits, heldLimit{Limit: l})
				}
			}
			if wait := int64(m.HoldFor() / time.Second); m.ComesHome() && (t.WaitSeconds == 0 || wait < t.WaitSeconds) {
				t.WaitSeconds = wait
			}
			for _, o := range g.Opens {
				if one := (contract.CardOpening{Class: o.Class, Argument: o.Argument, Value: o.Value, Within: o.Within}); !slices.Contains(t.Opens, one) {
					t.Opens = append(t.Opens, one)
				}
			}
			t.Ceiling = t.Ceiling || slices.ContainsFunc(m.Aggregates, mandate.Aggregate.Guard)
		}
	}
	unclear := func(action string) bool {
		tc, _ := toolClassOf(classes, action)
		return tc.Unknown && !slices.ContainsFunc(lines, func(l cardlines.Line) bool { return slices.Contains(l.Actions, strings.ToLower(action)) })
	}
	for i := range out {
		slices.SortFunc(out[i].Limits, func(a, b heldLimit) int { return cardrules.Order(a.Limit, b.Limit) })
		in := map[string]bool{}
		for _, l := range lines {
			// The tools KIFF can't class have one line together, which names none of them.
			if slices.Contains(l.Actions, strings.ToLower(out[i].Action)) || l.Category == "unclear" && unclear(out[i].Action) {
				in[l.Group] = true
			}
		}
		switch {
		case gone(out[i].Action): // no call of it can be made, so no line says what one would do: its Card does
			if out[i].EachCall = cardrules.Runs; asking[out[i].Action] {
				out[i].EachCall = cardrules.Asks
			}
		case len(in) == 0:
			return nil // no line speaks for it
		case len(in) > 1:
			out[i].EachCall = "some"
		case in[cardlines.GoesAhead]:
			out[i].EachCall = cardrules.Runs
		case in[cardlines.AsksFirst]:
			out[i].EachCall = cardrules.Asks
		default:
			out[i].EachCall = cardrules.PastRefused
		}
	}
	slices.SortFunc(out, func(a, b heldTool) int { return strings.Compare(a.Action, b.Action) })
	return out
}

// cardsFromRules writes the Cards body's rules ask for (cardrules.Write), and names the agent's Cards no rule needs now.
// The rules are the whole of what the agent may do. The request it answers carries them to the draft. Only a Card whose terms change is written: one that stands keeps its
// signature and is never signed again. A preview and a submit of the same rules write the same Cards.
func (h *MandatesHandler) cardsFromRules(r *http.Request, tenantID, agentID string, body agentDraftBody, submits bool) (*http.Request, []json.RawMessage, []string, *rulesRefusal) {
	if len(body.Cards) > 0 || body.NoTools || body.Change != nil && body.Rules != nil {
		return r, nil, nil, refuseRules(http.StatusBadRequest, "rules_alone", "a draft is made from rules, from a change to those in force, from cards, or with no_tools: one of them")
	}
	classes, read := h.toolClassesRead(r, tenantID)
	if !read {
		return r, nil, nil, refuseRules(http.StatusServiceUnavailable, "tools_unread", "KIFF couldn't read what these tools do; try again")
	}
	existing, err := h.accountCards(r.Context(), tenantID)
	if err != nil {
		return r, nil, nil, refuseRules(http.StatusServiceUnavailable, "cards_unread", "the account's Cards could not be read; try again")
	}
	stored := h.storedTools(r, tenantID)
	now := h.now()
	ever, inForce := map[string]bool{}, map[string]mandate.Mandate{}
	from := cardrules.From{Agent: agentID, Domain: gatewayDomain, Classes: classes, Kinds: map[string]cardrules.Kind{}, Taken: func(id string) bool { return ever[id] }}
	for _, m := range existing {
		ever[m.ID] = true
		// One its owner signed to start later is read too: no rule says when it starts, and passed over it would come into force
		// beside these.
		later := m.ValidFrom.After(now) && m.Active(m.ValidFrom)
		if !slices.Contains(m.HolderList(), agentID) || !later && !m.Active(now) {
			continue
		}
		own, known := platformCard(m, classes, stored)
		if !known {
			return r, nil, nil, refuseRules(http.StatusServiceUnavailable, "tools_unread", "KIFF couldn't read whose tools the Card "+m.ID+" is for; try again")
		}
		if own {
			continue
		}
		held, ok := cardrules.HeldBy(m)
		if later || !ok || len(m.HolderList()) != 1 || !gatewayCard(m) || held[0].RefusesPast && !onlyLooks(m, classes) || figureBinds(m, held, now) {
			// Written over from rules, what this Card says would be lost.
			return r, nil, nil, refuseRules(http.StatusConflict, "card_not_a_rule", "the Card "+m.ID+" says something no rule does, or is shared, so these rules can't take its place. This agent stays as it is; a new one drafted from the same rules can have them")
		}
		inForce[m.ID] = m
		from.Before = append(from.Before, held...)
		for _, g := range m.Grants {
			// A kind that may no longer be signed for its tool goes, as a call is held to the floor whatever its Card says.
			if k, had := from.Kinds[g.Action]; g.Kind != "" && kindBelowFloor(mandate.Mandate{Grants: []mandate.Grant{g}}, classes) == "" &&
				kindUnworded(mandate.Mandate{Grants: []mandate.Grant{g}}, classes) == "" && (!had || mandate.ClassRank(g.Kind) > mandate.ClassRank(k.Kind)) {
				from.Kinds[g.Action] = cardrules.Kind{Kind: g.Kind, From: g.KindFrom, SaidOf: g.SaidOf}
			}
		}
	}
	// A look by its app's own mark is one on any Card written now, unless its owner signed a kind for it (draftLooks).
	for name, tc := range classes {
		if _, had := from.Kinds[name]; !had && tc.LooksByMark() {
			from.Kinds[name] = cardrules.Kind{Kind: mandate.ClassRead, From: "app", SaidOf: tc.SaidOf}
		}
	}
	from.Pays = func(action string) bool { return payTool.MatchString(strings.ToLower(strings.TrimSpace(action))) }
	from.PaysAlone = func(currency string) bool { return !h.unpaidFor(tenantID)(currency) }
	id, err := auth.IdentityFrom(r.Context())
	theirs := err == nil && mayConfirm(id)
	if theirs {
		// Nor does the assistant say where a purchase goes: from its key, that's dropped too.
		if from.DeliverTo = body.DeliverTo; from.DeliverTo != nil {
			if why := mandate.AddressProblem(keptAddress(*from.DeliverTo)); why != "" {
				return r, nil, nil, refuseRules(http.StatusBadRequest, "deliver_to_unread", why)
			}
		}
	}
	// That its owner said where is the most it may say: what buys is then drafted with no address, for their own session to give.
	from.Redelivers = body.Delivers && from.DeliverTo == nil
	// Nor where its person is, which a new Card counts its day by: its taf's other Cards' first, so one taf has one day.
	zone := ""
	if theirs {
		var refusal *rulesRefusal
		if zone, refusal = h.newCardsZone(r, tenantID, body.TimeZone); refusal != nil {
			return r, nil, nil, refusal
		}
	}
	if ids := slices.Sorted(maps.Keys(inForce)); len(ids) > 0 {
		zone = inForce[ids[0]].Loc().String()
	}
	var written cardrules.Written
	var problems []cardrules.Problem
	var changed cardrules.Changed
	if body.Change != nil {
		from.Gone = goneFrom(classes, stored)
		var refusal *rulesRefusal
		if changed, refusal = changeOf(*body.Change, from, inForce, body.Actions, submits); refusal != nil {
			return r, nil, nil, refusal
		}
		written, body.Rules, body.Actions = changed.Written, changed.Rules, changed.Actions
		for i := range body.Actions {
			body.Actions[i].Stays = &changed.Stays[i]
		}
	} else {
		for i := range body.Actions {
			body.Actions[i].Stays = nil // KIFF's to say
		}
		written, problems = cardrules.Write(from, body.Rules, body.Actions)
		if len(problems) == 0 && len(inForce) > 0 {
			saysWhatStays(body.Actions, body.Rules, cardrules.Standing(from, body.Rules, body.Actions))
		}
	}
	if len(problems) > 0 {
		return r, nil, nil, &rulesRefusal{status: http.StatusUnprocessableEntity, body: map[string]any{"error": "rules_not_held", "problems": problems,
			"message": "KIFF can't hold every rule as it was agreed; each is named with what KIFF can hold"}}
	}
	digest, err := cardrules.Digest(body.Rules)
	if err != nil {
		return r, nil, nil, refuseRules(http.StatusBadRequest, "rules_unread", err.Error())
	}
	raw, _ := json.Marshal(body.Rules)
	actions, _ := json.Marshal(body.Actions)
	kept := rulesKept{raw: raw, digest: digest, actions: actions, asksAnyway: written.AsksAnyway, onNoCard: written.OnNoCard}
	if body.Change != nil {
		kept.from = cardsRead(inForce)
	} else {
		kept.leftOut = h.leftOut(r, tenantID, agentID, from.Before, inForce, body, classes)
	}
	// The assistant never says itself what was its idea: from its key, that's dropped, never kept as an answer.
	if body.Suggested != nil && theirs {
		if why := cmp.Or(marksRefusal(*body.Suggested, body.Rules), staysMarked(*body.Suggested, body.Actions)); why != "" {
			return r, nil, nil, refuseRules(http.StatusBadRequest, "suggested_unread", why)
		}
		if why := lookSuggested(*body.Suggested, body.Rules, body.Actions, classes); why != "" {
			return r, nil, nil, refuseRules(http.StatusUnprocessableEntity, errOpenedByAnother, why)
		}
		kept.suggested, _ = json.Marshal(*body.Suggested)
	}
	var cards []json.RawMessage
	for _, c := range written.Cards {
		if cur, ok := inForce[c.ID]; ok {
			stands, err := h.stands(r, tenantID, c, cur)
			if err != nil {
				return r, nil, nil, refuseRules(http.StatusBadRequest, "card_unread", err.Error())
			}
			if stands {
				continue
			}
			c.Location = cur.Loc().String() // said even where it was UTC unsaid, so no place said later moves its day
		} else {
			c.Location = zone
		}
		b, _ := json.Marshal(c)
		cards = append(cards, b)
	}
	switch buys, unsaid := buysIn(cards); {
	case kept.suggested != nil && unsaid:
		return r, nil, nil, refuseRules(http.StatusBadRequest, "deliver_to_missing", "these rules buy, so where it's delivered goes with suggested: deliver_to")
	case (from.DeliverTo != nil || from.Redelivers) && !buys:
		return r, nil, nil, refuseRules(http.StatusBadRequest, "deliver_to_unread", errNothingDelivered)
	}
	if len(cards) == 0 && len(written.Ends) == 0 {
		return r, nil, nil, refuseRules(http.StatusConflict, errNothingToSign, "these rules are the ones already in force")
	}
	return withRules(r, kept), cards, written.Ends, nil
}

const errNothingToSign = "nothing_to_sign"

// figureBinds says that a figure for one call, beside "each call asks", bounds calls after all: its owner gave the count of none
// room, which stays with the Card as it's written again, and calls go by themselves inside it, each up to that figure.
func figureBinds(m mandate.Mandate, held []cardrules.Held, now time.Time) bool {
	return slices.ContainsFunc(held, func(h cardrules.Held) bool { return h.Idle }) &&
		slices.ContainsFunc(m.Aggregates, func(a mandate.Aggregate) bool { return !a.Guard() && a.ActiveRoom(m, now) > 0 })
}

// onlyLooks says that every tool on m only looks, by KIFF's class and by any kind its owner signed.
func onlyLooks(m mandate.Mandate, classes map[string]tooloutcome.ToolClass) bool {
	return len(m.Grants) > 0 && !slices.ContainsFunc(m.Grants, func(g mandate.Grant) bool {
		tc, known := toolClassOf(classes, g.Action)
		return !known || tc.Unknown || tc.Class != mandate.ClassRead || g.Kind != "" && g.Kind != mandate.ClassRead
	})
}

// stands says whether c, written for the Card in force cur, says what cur does: nothing of it is signed again.
func (h *MandatesHandler) stands(r *http.Request, tenantID string, c contract.Card, cur mandate.Mandate) (bool, error) {
	c.Location = cur.Location
	next, err := draftMandate(c, tenantID)
	if err != nil {
		return false, err
	}
	if c.HoldExpiry == "" {
		next.HoldExpiry = cur.HoldExpiry // left out, it's kept
	}
	cur.HoldExpiry, next.HoldExpiry = cur.HoldFor(), next.HoldFor()
	return sameTerms(withoutCeiling(h.signedNow(r, tenantID, next)), withoutCeiling(cur)), nil
}

// allStand says whether d, with cards, changes nothing of what's in force: said once its address is, since a draft that
// waited for one was drafted without knowing that it's the one signed already.
func (h *MandatesHandler) allStand(r *http.Request, tenantID string, d agentdrafts.D, cards json.RawMessage) (bool, error) {
	var drafted []contract.Card
	if !d.Revision || len(d.Retires) > 0 || json.Unmarshal(cards, &drafted) != nil {
		return false, nil
	}
	existing, err := h.store.List(r.Context(), tenantID)
	if err != nil {
		return false, err
	}
	for _, c := range drafted {
		i := slices.IndexFunc(existing, func(m mandate.Mandate) bool { return m.ID == c.ID && m.Active(h.now()) })
		if i < 0 {
			return false, nil
		}
		if stands, err := h.stands(r, tenantID, c, existing[i]); err != nil || !stands {
			return false, err
		}
	}
	return true, nil
}

// leftOut is each figure in force that the rules sent leave out (cardrules.LeftOut), then each tool that goes ahead by itself
// today and would ask about every call by them, then each that has no rule now.
func (h *MandatesHandler) leftOut(r *http.Request, tenantID, agentID string, before []cardrules.Held, inForce map[string]mandate.Mandate, body agentDraftBody, classes map[string]tooloutcome.ToolClass) []cardrules.Left {
	out := cardrules.LeftOut(before, body.Rules, body.Actions)
	for i, l := range out {
		// A Card names no currency for a tool's own amount, and a rule that puts the figure back has to.
		if tc := classes[l.Action]; l.Limit != nil && tc.Amount != "" && strings.EqualFold(l.Limit.Of, "sum("+tc.Amount+")") {
			out[i].Limit.Currency = tc.AmountUnit
		}
	}
	asks := func(action string) bool {
		return slices.ContainsFunc(body.Actions, func(a cardrules.Action) bool {
			return strings.EqualFold(a.Action, action) && slices.ContainsFunc(body.Rules, func(x cardrules.Rule) bool {
				return x.Tool == a.Tool && (x.On == "" || x.On == a.On) && x.EachCall == cardrules.Asks
			})
		})
	}
	if len(inForce) > 0 {
		for _, t := range h.heldByRules(r, tenantID, agentID, nil) {
			if (t.EachCall == cardrules.Runs || t.EachCall == "some") && asks(t.Action) {
				out = append(out, cardrules.Left{Action: t.Action, EachCall: t.EachCall})
			}
		}
	}
	var gone []string
	for _, m := range inForce {
		for _, g := range m.Grants {
			if !slices.Contains(gone, g.Action) && !slices.ContainsFunc(body.Actions, func(a cardrules.Action) bool { return strings.EqualFold(a.Action, g.Action) }) {
				gone = append(gone, g.Action)
			}
		}
	}
	slices.Sort(gone)
	for _, a := range gone {
		out = append(out, cardrules.Left{Action: a})
	}
	return out
}

// storedTools says whether an action is one of the account's tools as its contract has them now. Every one is where that can't
// be read, so nothing is taken for gone.
func (h *MandatesHandler) storedTools(r *http.Request, tenantID string) func(action string) bool {
	actions, _, err := h.actionsFor(r, tenantID, gatewayDomain)
	return func(action string) bool {
		return err != nil || slices.ContainsFunc(actions, func(a domain.ActionSpec) bool { return strings.EqualFold(a.Name, action) })
	}
}

// platformCard says whether m is a Card of the platform's own tools alone, by the server they run on and never by a name:
// one it drafts for itself and its owner signs on its own, as a door's or a phone line's. No rule is read from it or takes its
// place, and it stands. known is false where KIFF can't say whose one of its tools is, or where it has both.
//
// stored says that a tool is one of the account's: with no class for the moment, it can't be placed.
func platformCard(m mandate.Mandate, classes map[string]tooloutcome.ToolClass, stored func(action string) bool) (own, known bool) {
	n := 0
	for _, g := range m.Grants {
		tc, ok := toolClassOf(classes, g.Action)
		if !ok && stored(g.Action) {
			return false, false
		}
		if !ok {
			continue // no tool of the account's now, so nothing it holds can be called
		}
		if tc.Platform == nil {
			return false, false
		}
		if *tc.Platform {
			n++
		}
	}
	return n > 0 && n == len(m.Grants), n == 0 || n == len(m.Grants)
}

// withoutCeiling is m without KIFF's own ceiling, which KIFF adds and its owner never chose.
func withoutCeiling(m mandate.Mandate) mandate.Mandate {
	m.Aggregates = slices.DeleteFunc(slices.Clone(m.Aggregates), mandate.Aggregate.Guard)
	return m
}
