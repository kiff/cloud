package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/agents"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/cardrules"
	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
	"github.com/kiff/cloud/contract"
)

// Agent drafts: a draft of a new agent and its Cards,
// which grants nothing until an owner confirms it. Confirming issues the
// Cards; the agent's key is minted only when the holder of the draft's
// claim secret collects it, once, so it goes straight to the runtime
// that will use it and KIFF never stores it in plain text.
//
// Anyone on the account can submit a draft, an agent's or runtime's key
// included: a draft is only a request. A person who may issue Cards and
// mint keys confirms it by submitting it (from a phone, the call is
// signed); anyone else's draft waits for such a person.

// WithMandatesAgentDrafts enables agent drafts: their store, and the key
// store a claim mints into.
func WithMandatesAgentDrafts(drafts agentdrafts.Store, keys auth.APIKeyStore) MandatesOption {
	return func(h *MandatesHandler) { h.drafts, h.draftKeys = drafts, keys }
}

// WithMandatesApproved has fn hear of each draft a yes put in force, once it's stored: tafs cloud is owed its word
// (agentdrafts.TellApproved). fn never waits.
func WithMandatesApproved(fn func()) MandatesOption {
	return func(h *MandatesHandler) { h.approved = fn }
}

// WithMandatesClaimSeal gives the handler tafs cloud's public key
// (KIFF_TAFS_CLOUD_CLAIM_KEY): Coach's first draft from a view-only session
// is answered with its claim secret sealed to it, which only tafs cloud can
// open. Nil: that answer carries no claim at all.
func WithMandatesClaimSeal(k *agentdrafts.ClaimSealKey) MandatesOption {
	return func(h *MandatesHandler) { h.claimSeal = k }
}

// WithMandatesPermitTargets gives the handler the account's permit targets,
// whose amount argument a draft's Card must limit (kiff/tafs#138). Nil: only
// units and gateway tools' amounts are known.
func WithMandatesPermitTargets(t permit.Targets) MandatesOption {
	return func(h *MandatesHandler) { h.permitTargets = t }
}

// amountOf says which of a domain's action parameters is an amount, from
// what KIFF knows explicitly: a unit, a permit target's amount argument,
// or a gateway tool's amount argument: the gateway's contract declares, for
// each connected tool, only its amount argument as an integer (and its
// resource argument as a string), so in gatewayDomain an integer parameter
// is the amount (gateway/internal/gateway/contract.go). A target that
// can't be read counts as none: the other two still apply.
func (h *MandatesHandler) amountOf(r *http.Request, tenantID, domainName string) func(string, domain.ParameterSpec) bool {
	targets := map[string]string{}
	return func(action string, p domain.ParameterSpec) bool {
		if p.Unit != "" || (domainName == gatewayDomain && p.Type == "int") {
			return true
		}
		if h.permitTargets == nil {
			return false
		}
		arg, seen := targets[action]
		if !seen {
			if t, ok, err := h.permitTargets.Get(r.Context(), tenantID, domainName, action); err == nil && ok {
				arg = t.AmountArg
			}
			targets[action] = arg
		}
		return arg != "" && strings.EqualFold(arg, p.Name)
	}
}

func (h *MandatesHandler) registerAgentDrafts(mux *http.ServeMux) {
	if h.drafts == nil {
		return
	}
	mux.HandleFunc("POST /v1/me/agent-drafts", h.sayingWhy(h.createDraft))
	mux.HandleFunc("POST /v1/me/agent-drafts/restore", h.sayingWhy(h.restoreDraft))
	mux.HandleFunc("POST /v1/me/agent-drafts/preview", h.sayingWhy(h.previewDraft))
	mux.HandleFunc("POST /v1/me/agent-drafts/{id}/redraft", h.sayingWhy(h.redraftDraft))
	mux.HandleFunc("POST /v1/me/agent-drafts/{id}/complete", h.completeDraft)
	mux.HandleFunc("GET /v1/me/agent-drafts", h.waitingDrafts)
	mux.HandleFunc("GET /v1/me/agent-drafts/{id}", h.getDraft)
	mux.HandleFunc("GET /v1/me/agent-drafts/{id}/approval", h.draftApproval)
	mux.HandleFunc("POST /v1/me/agent-drafts/{id}/confirm", h.confirmDraftRoute)
	mux.HandleFunc("DELETE /v1/me/agent-drafts/{id}", h.discardDraft)
	mux.HandleFunc("GET /v1/me/coach-given", h.coachGivenRoute)
	mux.HandleFunc("POST /v1/me/coach-given/cards", h.coachCardsRoute)
}

// RegisterAgentDraftClaim mounts the claim, outside the session and key
// middleware: it authenticates the draft's own claim secret and reaches
// nothing else.
func (h *MandatesHandler) RegisterAgentDraftClaim(mux *http.ServeMux) {
	if h == nil || h.drafts == nil || h.draftKeys == nil {
		return
	}
	mux.HandleFunc("POST /v1/agent-drafts/{id}/claim", h.claimDraft)
}

// maxDraftCards bounds a draft: a taf has one Card per tool.
const maxDraftCards = 20

type agentDraftBody struct {
	AgentID string `json:"agent_id"`
	Label   string `json:"label"`
	// Job is what the taf is for, in one line, quoted to its person and signed with the rest (agentdrafts.CheckJob).
	Job   string            `json:"job,omitempty"`
	Cards []json.RawMessage `json:"cards"`
	// Rules are what the owner agreed, one for each tool, in place of Cards:
	// KIFF writes the Cards from them (draft_rules.go).
	Rules []cardrules.Rule `json:"rules,omitempty"`
	// Change is what the owner asked to change of the rules in force, in place of Rules: KIFF keeps every other rule from its own
	// copy (draft_change.go).
	Change *cardrules.Change `json:"change,omitempty"`
	// Actions are which of the account's tools each rule is for, beside the
	// rules since nobody agreed to those names.
	Actions []cardrules.Action `json:"actions,omitempty"`
	// Suggested is what of the rules was the assistant's idea, an empty list
	// where nothing was: taken from one who may confirm alone (draft_marks.go).
	Suggested *[]ruleMark `json:"suggested,omitempty"`
	// DeliverTo is where what these rules buy is delivered, said on its owner's own session with suggested.
	DeliverTo *contract.CardAddress `json:"deliver_to,omitempty"`
	// Delivers is that its owner said where, and never where: an agent's key may send it, and the draft waits for the address.
	Delivers bool `json:"delivers,omitempty"`
	// TimeZone is where its person is ("Europe/Paris"), for the day its new Cards count by, said on their own session too.
	TimeZone string `json:"time_zone,omitempty"`
	// NoTools asks for an agent that holds no Card (kiff/agents#91): the
	// setup agent, which acts through planque and drafts, never through an
	// account's tools. Confirming it mints its key and issues nothing. A
	// draft without it needs a Card, so an empty one is never a mistake.
	NoTools bool `json:"no_tools,omitempty"`
	// ContractDigest is the gateway contract the draft's Cards were worded
	// over, as its preview answered it: given, the draft is taken only while
	// that contract is in force, so what the owner read is what is checked
	// (draft_preview_contract.go).
	ContractDigest string `json:"contract_digest,omitempty"`
	// WaitsForStart makes the new taf wait for its person's Start: nothing it
	// calls is sent until they tap (starts.go). Part of the version they sign.
	WaitsForStart bool `json:"waits_for_start,omitempty"`
	// OpeningsDigest is the openings KIFF filled into the Cards' grants, as
	// its preview answered it (openingsDigest). A submit that confirms
	// carries it whenever KIFF fills anything, and a submit carrying one is
	// taken only while KIFF fills exactly those: otherwise read_again.
	OpeningsDigest string `json:"openings_digest,omitempty"`
	// Connections are the sign-ins this draft's one approval also connects, as planque names them
	// (draft_connects.go). Part of the version the person signs.
	Connections []agentdrafts.Connect `json:"connections,omitempty"`
	// HandsTo are the account's agents this one hands its work to when it's done, by id (draft_hands_to.go). Part of the
	// version the person signs.
	HandsTo []agentdrafts.HandsTo `json:"hands_to,omitempty"`
	// Lines were the lines Coach wrote for the owner. KIFF now draws them
	// itself, so what's sent here is never read or shown; the field is
	// accepted until tafs stops sending it, in the same batch.
	Lines json.RawMessage `json:"lines,omitempty"`
}

// retiring is what a draft ends as it's confirmed: every Card of its agent it
// doesn't name (rest, a restore), or these ids alone (a rule taken away).
type retiring struct {
	rest bool
	ids  []string
}

func (t retiring) takes(id string) bool { return t.rest || slices.Contains(t.ids, id) }

// retiringOf is what a stored draft ends.
func retiringOf(d agentdrafts.D) retiring {
	if d.RetireRest {
		return retiring{rest: true}
	}
	var t retiring
	for _, rv := range d.Retires {
		t.ids = append(t.ids, rv.ID)
	}
	return t
}

// draftPlan is what a draft would issue: its Cards, and for an agent that
// already holds Cards (a revision, kiff/tafs#107) which of them it revises.
type draftPlan struct {
	cards    []mandate.Mandate
	revision bool
	revises  []agentdrafts.Revised
	retires  []agentdrafts.Revised // by id
}

// storedDraft is what a stored draft would issue (draftCards), its Cards as its
// owner read them (asRead). Every door that signs one takes it from here:
// confirming it and trying it.
func (h *MandatesHandler) storedDraft(r *http.Request, tenantID string, d agentdrafts.D) (draftPlan, int, string) {
	r = withRules(r, keptOf(d))
	var raw []json.RawMessage
	_ = json.Unmarshal(d.Cards, &raw)
	// A draft is stored with no Cards when it asked for no tools, or only takes some away.
	plan, status, msg := h.draftCards(r, tenantID, d.AgentID, raw, len(raw) == 0, retiringOf(d))
	for i := range plan.cards {
		plan.cards[i] = asRead(d, plan.cards[i])
		// A draft made before a new Card said its wait was read as "10 minutes".
		if plan.newUnsaid(i) {
			plan.cards[i].HoldExpiry = mandate.UnsaidHoldExpiry
		}
	}
	return plan, status, msg
}

// asRead is m, a Card of the stored draft d, with each payment that its owner
// read asks asking: its tool named no currency yet, or a total wasn't enough
// when they read it. Tool by tool, since a line that says one goes ahead says
// nothing of another; and in the currency they read it in, since 200 of
// another isn't the 200 they signed.
func asRead(d agentdrafts.D, m mandate.Mandate) mandate.Mandate {
	return mandate.WithTotalsOf(m, saidMoneyRuns(d.Lines))
}

// draftCards decodes and checks a draft's Cards as issuing would: each is
// held by the draft's agent alone. A Card with a new id is a new Card. A
// Card with an id the agent already holds, alone and in force, revises it
// (kiff/tafs#107): re-issued under the same id, it keeps its usage and
// statement, and the change is a revision. Any other existing id is
// refused. A draft for an agent with no tools (noTools) has no Cards, and
// its agent must be new. With retireRest, the agent's other Cards, held
// alone and in force, are retired on confirmation: a restore of the Cards
// a version ran under brings back exactly those (kiff/tafs#107). A Card
// named in retire.ids is retired the same way: a rule its owner took away,
// and a draft that only takes some away has no Cards of its own.
func (h *MandatesHandler) draftCards(r *http.Request, tenantID, agentID string, raw []json.RawMessage, noTools bool, retire retiring) (draftPlan, int, string) {
	switch {
	case noTools && len(raw) > 0:
		return draftPlan{}, http.StatusBadRequest, "a draft with no_tools has no Cards"
	case !noTools && len(raw) == 0 && len(retire.ids) == 0, len(raw) > maxDraftCards:
		return draftPlan{}, http.StatusBadRequest, "a draft has between 1 and 20 Cards, or none with no_tools"
	}
	existing, err := h.accountCards(r.Context(), tenantID)
	if err != nil {
		return draftPlan{}, http.StatusInternalServerError, "list Cards failed"
	}
	taken := map[string]bool{}
	held := map[string]mandate.Mandate{}
	for _, m := range existing {
		taken[m.ID] = true
		if slices.Contains(m.HolderList(), agentID) {
			held[m.ID] = m
		}
	}
	var plan draftPlan
	// An agent whose only Cards came of drafts taken back whole never had its key: it's still a new one, and its draft makes it.
	if len(held) > 0 {
		undone, err := h.drafts.Undone(r.Context(), tenantID, agentID)
		if err != nil {
			return draftPlan{}, http.StatusInternalServerError, "read the agent's drafts failed"
		}
		for id := range held {
			plan.revision = plan.revision || !undone[id]
		}
	}
	if noTools && plan.revision && len(retire.ids) == 0 {
		return draftPlan{}, http.StatusConflict, "this agent already holds Cards; a draft with no_tools starts a new agent"
	}
	now := h.now()
	seen := map[string]bool{}
	for i, c := range raw {
		var body mandateBody
		dec := json.NewDecoder(bytes.NewReader(c))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&body); err != nil {
			return draftPlan{}, http.StatusBadRequest, "card " + strconv.Itoa(i) + ": " + err.Error()
		}
		m, status, msg := h.prepareCard(r, tenantID, body)
		if status == http.StatusBadRequest && strings.Contains(msg, errNoAggregate) && h.toolsUnclassed(r, tenantID, body) {
			msg = errToolsUnclassed
		}
		if status == 0 && setupReadsReserved(m.ID) {
			status, msg = http.StatusForbidden, errSetupReadsReserved
		}
		if status == 0 {
			status, msg = h.draftKindRefusal(r, tenantID, m, kindSigned(held, now))
		}
		if status != 0 {
			return draftPlan{}, status, "card " + strconv.Itoa(i) + ": " + msg
		}
		// The owner signs each total's words: a window KIFF
		// has no words for is refused here, never shown with a guess.
		for _, a := range m.Aggregates {
			if !cardwords.KnownWindow(string(a.Window)) {
				return draftPlan{}, http.StatusBadRequest, "card " + strconv.Itoa(i) + ": a total's window must be calendar_day, rolling_1h, rolling_24h, rolling_7d or lifetime, not " + strconv.Quote(string(a.Window))
			}
		}
		// The owner signs a purchase rule's words too: a mode, currency,
		// category or price reason KIFF has no words for is refused here,
		// never shown raw or with a guess.
		for _, g := range body.Grants {
			// A browser's pay buys only under its grant's purchase rule: a
			// drafted pay without one would be a Card that never buys, signed
			// as if it did. Refused at the draft, where Coach redrafts it. A
			// pay the Card in force under this id already grants with no rule
			// (one issued directly) is carried, never refused: its revision,
			// restore or "Allow this from now on" keeps its own path.
			if p := g.Purchase; p == nil && payTool.MatchString(strings.ToLower(strings.TrimSpace(g.Action))) && !payCarried(held[m.ID], g.Action, now) {
				return draftPlan{}, http.StatusBadRequest, "card " + strconv.Itoa(i) + ": " + g.Action + " pays a checkout, so its grant carries a purchase rule " +
					"(purchase {mode, currency, categories, and the limits the owner gave}) and opens money; without one KIFF buys nothing under it"
			}
			if p := g.Purchase; p != nil {
				shown := cardwords.Purchase{Mode: p.Mode, Currency: p.Currency, PerPurchase: p.PerPurchase, PerDay: p.PerDay,
					PerHour: int64(p.PerHour), PerDayCount: int64(p.PerDayCount), PerWeek: p.PerWeek, PerMonth: p.PerMonth, AloneUpTo: p.AloneUpTo,
					Categories: p.Categories, Ways: p.Ways, Shops: p.Shops}
				if r := p.PriceRule; r != nil {
					shown.PriceUpTo, shown.PriceFor = r.UpTo, r.For
				}
				if a := p.DeliverTo; a != nil {
					lines := []string{cardwords.AddressLine(a.Name, a.Line1, a.Line2, a.PostalCode, a.City, a.Region, a.Country)}
					for _, a := range p.DeliverAlso {
						lines = append(lines, cardwords.AddressLine(a.Name, a.Line1, a.Line2, a.PostalCode, a.City, a.Region, a.Country))
					}
					shown.DeliverTo = cardwords.AddressesLine(lines)
				}
				if b := p.Buyer; b != nil {
					shown.Buyer = cardwords.BuyerLine(b.Name, b.Email, b.Phone)
				}
				if v := p.Invoice; v != nil {
					a := v.Address
					shown.Invoice = cardwords.InvoiceLine(v.Name, cardwords.AddressLine(a.Name, a.Line1, a.Line2, a.PostalCode, a.City, a.Region, a.Country), v.VATNumber)
				}
				if _, err := cardwords.PurchaseLine(shown, words.Of(words.EN)); err != nil {
					return draftPlan{}, http.StatusBadRequest, "card " + strconv.Itoa(i) + ": " + g.Action + "'s purchase rule names " + err.Error()
				}
			}
		}
		// The owner signs the Card's lines, and every app draws them: a Card
		// KIFF can't word in each of its languages (an opening of a class with
		// no words, a scope with no values) is refused here, naming what, never
		// stored to be shown with no lines and signed unread.
		if why := unworded(c); why != "" {
			return draftPlan{}, http.StatusBadRequest, "card " + strconv.Itoa(i) + ": " + why
		}
		if m.Subject != agentID || len(m.HolderList()) != 1 {
			return draftPlan{}, http.StatusBadRequest, "card " + strconv.Itoa(i) + ": a draft's Cards are held by its agent alone"
		}
		// A tool that moves an amount is limited on that amount, never by its
		// calls alone (kiff/tafs#138), wherever a call of it can run without
		// asking. Where KIFF asks before every one ("ask me before every
		// payment"), nothing runs that a limit would stop.
		// Written from rules, each limit is a Card of its own: those are looked
		// at together, once they're all read (uncappedTogether).
		if m.Domain != "" && rulesFrom(r).digest == "" {
			open, err := h.uncapped(r, tenantID, asStored(m, existing))
			if err != nil {
				return draftPlan{}, http.StatusServiceUnavailable, "card " + strconv.Itoa(i) + ": the domain's action contracts could not be read"
			}
			if len(open) > 0 {
				return draftPlan{}, http.StatusBadRequest, "card " + strconv.Itoa(i) + ": " + errUncapped(open)
			}
		}
		if seen[m.ID] {
			return draftPlan{}, http.StatusBadRequest, "card " + strconv.Itoa(i) + ": the draft names this Card twice"
		}
		seen[m.ID] = true
		if taken[m.ID] {
			cur, ours := held[m.ID]
			if !ours || len(cur.HolderList()) != 1 || !cur.Active(now) {
				return draftPlan{}, http.StatusConflict, "card " + strconv.Itoa(i) + ": " + errNotInForce
			}
			revs, err := h.store.Revisions(r.Context(), tenantID, m.ID)
			if err != nil {
				return draftPlan{}, http.StatusInternalServerError, "read the Card's revisions failed"
			}
			plan.revises = append(plan.revises, agentdrafts.Revised{ID: m.ID, Revision: latestRevision(revs)})
		}
		plan.cards = append(plan.cards, m)
	}
	if rulesFrom(r).digest != "" {
		after := slices.Clone(plan.cards)
		for i, m := range after {
			after[i] = asStored(m, existing)
		}
		for _, id := range slices.Sorted(maps.Keys(held)) {
			if m := held[id]; !seen[id] && m.Active(now) && !retire.takes(id) {
				after = append(after, m)
			}
		}
		open, err := h.uncappedTogether(r, tenantID, after)
		if err != nil {
			return draftPlan{}, http.StatusServiceUnavailable, "the domain's action contracts could not be read"
		}
		if len(open) > 0 {
			return draftPlan{}, http.StatusBadRequest, errUncapped(open)
		}
	}
	// One Card that buys per agent, counted as the agent would hold them after
	// this draft: the draft's Cards that buy, plus its Cards in force that buy
	// and that the draft neither revises (names) nor retires (retireRest).
	// Two would split the owner's room and rules in two: a draft changes the
	// Card that buys under its own id, never adds a second.
	var buying []string
	for _, m := range plan.cards {
		if buys(m) {
			buying = append(buying, m.ID)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(held)) {
		cur := held[id]
		if seen[id] || !cur.Active(now) || !buys(cur) || (retire.takes(id) && len(cur.HolderList()) == 1) {
			continue
		}
		buying = append(buying, id)
	}
	if len(buying) > 1 {
		return draftPlan{}, http.StatusConflict, "this agent would hold " + strconv.Itoa(len(buying)) + " Cards that buy (" + strings.Join(buying, ", ") +
			"): one Card buys for an agent, so change the one in force under its own id, never add a second"
	}
	for _, id := range retire.ids {
		if m, ours := held[id]; !ours || seen[id] || len(m.HolderList()) != 1 || !m.Active(now) {
			return draftPlan{}, http.StatusConflict, "the Card " + id + " isn't this agent's alone and in force, so this draft can't end it"
		}
	}
	if retire.rest || len(retire.ids) > 0 {
		for _, id := range slices.Sorted(maps.Keys(held)) {
			if m := held[id]; !retire.takes(id) || seen[id] || len(m.HolderList()) != 1 || !m.Active(now) {
				continue
			}
			revs, err := h.store.Revisions(r.Context(), tenantID, id)
			if err != nil {
				return draftPlan{}, http.StatusInternalServerError, "read the Card's revisions failed"
			}
			plan.retires = append(plan.retires, agentdrafts.Revised{ID: id, Revision: latestRevision(revs)})
		}
	}
	return plan, 0, ""
}

// errUncapped refuses tools whose amount nothing limits.
func errUncapped(open []string) string {
	return "limit the amount of " + strings.Join(open, ", ") +
		" with per_action_max or an aggregate on sum(<amount>); a call count alone lets each call move any amount"
}

// uncapped names each tool of m, read alone, some call of which runs with its
// amount limited by nothing.
func (h *MandatesHandler) uncapped(r *http.Request, tenantID string, m mandate.Mandate) ([]string, error) {
	actions, _, err := h.actionsFor(r, tenantID, m.Domain)
	if err != nil {
		return nil, err
	}
	return mandate.UncappedAmounts(h.withoutAsked(r, tenantID, m), actions, h.amountOf(r, tenantID, m.Domain)), nil
}

// uncappedTogether is uncapped for all of one agent's Cards, as KIFF decides a
// call against every one of them: an amount one Card leaves open is limited
// where another that covers the tool limits it, or asks before every call.
func (h *MandatesHandler) uncappedTogether(r *http.Request, tenantID string, cards []mandate.Mandate) ([]string, error) {
	opens := make([][]string, len(cards))
	for i, m := range cards {
		var err error
		if opens[i], err = h.uncapped(r, tenantID, m); err != nil {
			return nil, err
		}
	}
	var out []string
	for i := range cards {
		for _, open := range opens[i] {
			limited := false
			for j, o := range cards {
				limited = limited || !slices.Contains(opens[j], open) && slices.ContainsFunc(o.Grants, func(g mandate.Grant) bool { return strings.HasPrefix(open, g.Action+"(") })
			}
			if !limited && !slices.Contains(out, open) {
				out = append(out, open)
			}
		}
	}
	return out, nil
}

// withoutAsked is m with only the grants some call of which can run without
// asking: those KIFF's gate on the Card alone (gateOf) doesn't say ask, on a
// Card that comes home. A tool with no class stored is never one that asks. A
// money opening that runs within the Card's figures (gate_within) needs no
// look: it runs only on a Card that caps the amount.
func (h *MandatesHandler) withoutAsked(r *http.Request, tenantID string, m mandate.Mandate) mandate.Mandate {
	if !m.ComesHome() || !gatewayCard(m) {
		return m
	}
	classes, _ := h.toolClassesRead(r, tenantID)
	m.Grants = slices.DeleteFunc(slices.Clone(m.Grants), func(g mandate.Grant) bool {
		tc, ok := toolClassOf(classes, g.Action)
		if !ok || tc.Class == "" {
			return false
		}
		v := gateOf(m, g, tc)
		return v.gate == gateAsks && (v.otherwise == "" || v.otherwise == gateAsks)
	})
	return m
}

// buys says a Card has a purchase rule on one of its grants.
func buys(m mandate.Mandate) bool {
	return slices.ContainsFunc(m.Grants, func(g mandate.Grant) bool { return g.Purchase != nil })
}

// latestRevision is the number of a Card's latest revision, 0 with none.
func latestRevision(revs []mandate.Revision) int64 {
	if len(revs) == 0 {
		return 0
	}
	return revs[len(revs)-1].Number
}

// mayConfirm is who can confirm a draft: a person or account key that may
// issue Cards and mint keys.
func mayConfirm(id auth.Identity) bool {
	return can(id, membership.CapCardsManage) && can(id, membership.CapKeysManage)
}

func (h *MandatesHandler) createDraft(w http.ResponseWriter, r *http.Request) {
	id, tenantID, ok := h.identity(w, r)
	if !ok {
		return
	}
	var body agentDraftBody
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the body must be {agent_id, label, cards}: " + err.Error()})
		return
	}
	agentID, err := agents.NormalizeID(body.AgentID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "agent_id: " + err.Error()})
		return
	}
	label := strings.TrimSpace(body.Label)
	if len([]rune(label)) > 100 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "label is at most 100 characters"})
		return
	}
	// A phone's submit is an approval by its body (auth.PhoneApprovalByBodyRules): it counts only with an approval
	// (the approval key's signature, or the passkey's assertion). One draft is made on the device key's signature
	// alone: Setup's no_tools draft while Setup has never held a key, so Coach can exist before its Cards and the
	// fingerprint comes with its first Card. A taf's draft, Cards or none, and Setup's once it has held a key (a
	// revoked one included), need the approval.
	// A view-only session approves nothing (the desktop client contract, §2.6), so of every draft it may submit only
	// the one that grants nothing: Setup's no_tools draft while Setup has never held a key, so Coach can talk on a
	// computer that can't approve (work#594). It's answered with no claim secret (submitDraft): the device never holds
	// what mints Coach's key. Any other draft, Cards or none, is refused as view-only, whatever key signed it.
	if id.ViewOnly() {
		first, status, msg := h.setupsFirstKey(r.Context(), tenantID, agentID, body.NoTools)
		if status != 0 {
			writeJSON(w, status, map[string]string{"error": msg})
			return
		}
		if _, signed := auth.SignedWithFrom(r.Context()); !first || !signed {
			writeJSON(w, http.StatusForbidden, auth.ViewOnlyRefusal())
			return
		}
	}
	if _, signed := auth.SignedWithFrom(r.Context()); signed && !criticallySigned(r) {
		first, status, msg := h.setupsFirstKey(r.Context(), tenantID, agentID, body.NoTools)
		if status != 0 {
			writeJSON(w, status, map[string]string{"error": msg})
			return
		}
		if !first {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "critical_key_required",
				"message": "this draft gives a taf a key or authority: sign it with the phone's approval key, behind its fingerprint"})
			return
		}
	}
	var retire retiring
	r = withAccountRead(r)
	if body.Rules != nil || body.Change != nil {
		var refusal *rulesRefusal
		if r, body.Cards, retire.ids, refusal = h.cardsFromRules(r, tenantID, agentID, body, true); refusal != nil {
			writeJSON(w, refusal.status, refusal.body)
			return
		}
	}
	if err := agentdrafts.CheckJob(body.Job); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	r = withJob(r, body.Job)
	if body.ContractDigest != "" && body.ContractDigest != h.contractDigest(r, tenantID) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "contract_changed",
			"message": "the account's tools changed since these Cards were worded; read them again"})
		return
	}
	// The person who may confirm it has, by submitting it: then the openings
	// KIFF fills are the ones they read, or nothing is taken.
	r = withOpeningsWant(r, openingsWant{digest: body.OpeningsDigest, required: mayConfirm(id)})
	if body.WaitsForStart {
		r = r.WithContext(context.WithValue(r.Context(), waitsKey{}, true))
	}
	r = withConnects(r, body.Connections)
	r, status, msg := h.withHandsTo(r, tenantID, agentID, body.HandsTo)
	if status != 0 {
		writeJSON(w, status, map[string]string{"error": msg})
		return
	}
	h.submitDraft(w, r, id, tenantID, agentID, label, body.Cards, body.NoTools, mayConfirm(id), retire)
}

// previewDraft serves POST /v1/me/agent-drafts/preview:
// the body a submit would take, checked as a submit checks it, answered as
// the submitted draft would read (its card_title, and each Card with its
// units, titles and lines), and stored nowhere. tafs cloud shows the phone
// KIFF's own words for the draft the phone then signs and submits, so no
// app or service keeps a copy of how a Card reads. It confirms nothing and
// mints no claim secret.
//
// With contract (the gateway domain's YAML) and titles, the draft is read
// against that contract and those tool titles in place of the stored ones:
// the gateway's batch preview sends the contract a batch would apply, so a
// first start words Cards over tools the same signature connects
// (draft_preview_contract.go).
func (h *MandatesHandler) previewDraft(w http.ResponseWriter, r *http.Request) {
	r = withAccountRead(r)
	id, tenantID, ok := h.identity(w, r)
	if !ok {
		return
	}
	var in struct {
		agentDraftBody
		Contract string                  `json:"contract,omitempty"`
		Titles   map[string]string       `json:"titles,omitempty"`
		Classes  map[string]overlayClass `json:"classes,omitempty"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the body must be {agent_id, label, cards}, with contract and titles for a batch's preview: " + err.Error()})
		return
	}
	body := in.agentDraftBody
	if in.Contract != "" {
		o, status, msg := overlayFor(id, in.Contract, in.Titles, in.Classes)
		if status != 0 {
			writeJSON(w, status, map[string]string{"error": msg})
			return
		}
		r = withOverlay(r, o)
	} else if len(in.Titles) > 0 || len(in.Classes) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "titles and classes go with contract"})
		return
	}
	// As the submit has them: two tools of one name are told apart by the account each connection says.
	r = withConnects(r, body.Connections)
	var retire retiring
	if body.Rules != nil || body.Change != nil {
		agentID, err := agents.NormalizeID(body.AgentID)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "agent_id: " + err.Error()})
			return
		}
		var refusal *rulesRefusal
		if r, body.Cards, retire.ids, refusal = h.cardsFromRules(r, tenantID, agentID, body, false); refusal != nil {
			writeJSON(w, refusal.status, refusal.body)
			return
		}
	}
	v, status, msg := h.previewView(r, tenantID, body, retire)
	if status != 0 {
		writeJSON(w, status, map[string]string{"error": msg})
		return
	}
	writeJSON(w, http.StatusOK, h.asReadBy(r, tenantID, v))
}

// previewView is what a preview of body answers, or why it can't: the body a submit would take, checked as a submit
// checks it, worded in r's language, with the digests a sheet that draws it signs back. A submit carrying those
// digests is checked against this same view (createDraft).
func (h *MandatesHandler) previewView(r *http.Request, tenantID string, body agentDraftBody, retire retiring) (map[string]any, int, string) {
	agentID, err := agents.NormalizeID(body.AgentID)
	if err != nil {
		return nil, http.StatusBadRequest, "agent_id: " + err.Error()
	}
	label := strings.TrimSpace(body.Label)
	if len([]rune(label)) > 100 {
		return nil, http.StatusBadRequest, "label is at most 100 characters"
	}
	label, status, msg := h.readAs(r.Context(), tenantID, agentID, label)
	if status != 0 {
		return nil, status, msg
	}
	if err := agentdrafts.CheckJob(body.Job); err != nil {
		return nil, http.StatusBadRequest, err.Error()
	}
	filled, status, msg := h.fillOpenings(r, tenantID, body.Cards, "")
	if status != 0 {
		return nil, status, msg
	}
	sent := body.Cards
	body.Cards = filled
	// As a signed submit is checked (newDraft): KIFF's ceiling is added where
	// its rules put it before the Cards are read, and one it would remove or
	// reshape is refused, so the words an app checks are the Cards stored. A
	// ceiling KIFF adds is named in the digest the owner signs, as an opening
	// it fills is, and never drawn.
	ceiled, ch, status, msg := h.ceilingFirst(r, tenantID, body.Cards, true)
	if status != 0 {
		return nil, status, msg
	}
	body.Cards = ceiled
	guarded := ch.added
	plan, status, msg := h.draftCards(r, tenantID, agentID, body.Cards, body.NoTools, retire)
	if status != 0 {
		return nil, status, msg
	}
	// The ceiling's shape without its mark is refused before anything is worded.
	if status, msg := h.unmarkedCeilingRefusal(r, tenantID, plan.cards); status != 0 {
		return nil, status, msg
	}
	waited := plan.unsaidWaits()
	openings := openingsDigest(sent, filled, guarded, waited...)
	raw := plan.withWaits(body.Cards, waited)
	if raw == nil {
		raw = []json.RawMessage{}
	}
	cards, _ := json.Marshal(raw)
	r = withEnding(r, plan.retires)
	// The lines the owner will read, by category, as KIFF draws them for the
	// Cards stored: what the preview shows is what the draft carries.
	var names []agentdrafts.ToolName
	drawn, err := h.drawLines(r.WithContext(context.WithValue(r.Context(), namesKey{}, &names)), tenantID, plan.cards)
	if unsaid(err) {
		return nil, http.StatusUnprocessableEntity, err.Error()
	}
	if status, msg := connectsRefusal(body.Connections, plan, len(drawn) > 0); status != 0 {
		return nil, status, msg
	}
	r, status, msg = h.withHandsTo(r, tenantID, agentID, body.HandsTo)
	if status == 0 {
		status, msg = handsToUnread(body.HandsTo, plan, len(drawn) > 0)
	}
	if status != 0 {
		return nil, status, msg
	}
	d := agentdrafts.D{TenantID: tenantID, AgentID: agentID, Label: label, Job: body.Job, Cards: cards, Connects: body.Connections, HandsTo: handsToFrom(r),
		Revision: plan.revision, Revises: plan.revises, Retires: plan.retires}
	if len(drawn) > 0 {
		d.Lines, _ = json.Marshal(drawn)
		d.ToolNames = names
	}
	ruled := rulesFrom(r)
	d.Rules, d.RulesDigest, d.RuleActions, d.Suggested = ruled.raw, ruled.digest, ruled.actions, ruled.suggested
	full := h.draftViewFor(r, tenantID, d, nil, h.toolTitles(r, tenantID))
	if d.Status, d.ExpiresAt = agentdrafts.Draft, h.now().Add(time.Minute); h.changeUnread(d, full) {
		return nil, http.StatusServiceUnavailable, errCardsInForce
	}
	v := map[string]any{"agent_id": agentID, "label": label, "card_title": full["card_title"], "cards": full["cards"], "openings_digest": openings}
	if d := h.contractDigest(r, tenantID); d != "" {
		v["contract_digest"] = d
	}
	for _, k := range []string{"job", "no_tools", "revision", "retires", "category_lines", saysInSightKey, "terms", "rules", "rules_digest", "actions", "stays", "suggested", "missing", "left_out", "asks_anyway", "on_no_card", "holds", "not_connected", "hands_to"} {
		if x, ok := full[k]; ok {
			v[k] = x
		}
	}
	if ruled.from != "" {
		v["from"] = ruled.from
		if x, ok := full["widens"]; ok {
			v["widens"] = x
		}
	}
	return v, 0, ""
}

// submitDraft checks raw as issuing would, stores the draft, and confirms
// it when confirm is set. A draft that only waits (restore, redraft) is
// never confirmed by submitting it, whoever submits it: the owner confirms
// it where they see its terms, with the phone's signature. retireRest
// retires the agent's Cards raw doesn't name (draftCards).
func (h *MandatesHandler) submitDraft(w http.ResponseWriter, r *http.Request, id auth.Identity, tenantID, agentID, label string, raw []json.RawMessage, noTools, confirm bool, retire retiring) {
	r = withRewriteMark(withAccountRead(r))
	d, secret, status, msg := h.newDraft(r, id, tenantID, agentID, label, raw, noTools, retire, "")
	if status != 0 {
		if msg == errConnectsNewTaf {
			writeJSON(w, status, map[string]string{"error": errConnectsNewTaf,
				"message": "connections go on a new taf's draft: a change to a taf at work may be tried first, and a trial connects nothing, so its new app is approved on its own"})
			return
		}
		if msg == errReadAgain {
			writeJSON(w, status, map[string]string{"error": errReadAgain,
				"message": "what KIFF adds to these Cards (their openings, their safety ceiling) changed since they were read, or wasn't read; read them again"})
			return
		}
		out := map[string]string{"error": msg}
		if strings.HasSuffix(msg, errNotInForce) {
			out["reason"] = "card_not_in_force"
		}
		writeJSON(w, status, out)
		return
	}
	drafted := r
	r = withoutAccountRead(r)
	// Submitted by one who may confirm, a draft is confirmed at once, unless
	// it widens a Card in force and the approval key didn't sign the submit:
	// then it waits, as a draft does, for the owner to confirm it with the
	// fingerprint where they see its terms (the widening rule).
	// A draft KIFF rewrote (its ceiling) is never confirmed at once: no one has
	// read it as it now stands.
	if rewroteDraft(r) {
		confirm = false
	}
	// One that connects an app is confirmed on its own, by a signature over the version that names it.
	if len(connectsFrom(r)) > 0 {
		confirm = false
	}
	// Nor one that doesn't say yet what was the assistant's idea.
	if d.Unmarked() {
		confirm = false
	}
	if confirm && !criticallySigned(r) {
		ws, _, status, msg := h.draftWidens(r, tenantID, d.ID, false, "")
		if status != 0 {
			writeJSON(w, status, draftError(msg))
			return
		}
		confirm = len(ws) == 0
	}
	if confirm {
		var status int
		var msg string
		if d, status, msg = h.confirmDraft(r, id, d.ID, d.Version, nil, nil); status != 0 {
			writeJSON(w, status, draftError(msg))
			return
		}
	}
	if confirm {
		r = withAccountRead(r) // what's in force changed
	} else {
		r = drafted
	}
	v := h.draftViewFor(r, tenantID, d, nil, h.toolTitles(r, tenantID))
	// Shown once, to whoever submitted it; never to a view-only session, which approves nothing and so never holds
	// what mints a key.
	switch {
	case d.Revision || secret == "":
	case !id.ViewOnly():
		v["claim_secret"] = secret
	case h.claimSeal != nil && agentID == auth.SetupAgentID && noTools:
		// A view-only session never holds the secret. Coach's first draft carries it sealed to tafs cloud, bound
		// to this account, this draft, Setup and the draft's expiry. Any other draft a view-only session reaches
		// here (a restore, a redraft) gets neither.
		sealed, err := h.claimSeal.Seal(tenantID, d.ID, agentID, secret, d.ExpiresAt)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "sealed claim unavailable"})
			return
		}
		v["sealed_claim"] = sealed
	}
	writeJSON(w, http.StatusCreated, h.asReadBy(r, tenantID, v))
}

// newDraft checks and saves a draft of raw's Cards for agentID, and
// returns it with its claim secret, or why it can't be made. It confirms
// nothing. fromHold is the held call it's made for, or "".
func (h *MandatesHandler) newDraft(r *http.Request, id auth.Identity, tenantID, agentID, label string, raw []json.RawMessage, noTools bool, retire retiring, fromHold string) (agentdrafts.D, string, int, string) {
	label, status, msg := h.readAs(r.Context(), tenantID, agentID, label)
	if status != 0 {
		return agentdrafts.D{}, "", status, msg
	}
	filled, status, msg := h.fillOpenings(r, tenantID, raw, fromHold)
	if status != 0 {
		return agentdrafts.D{}, "", status, msg
	}
	sent := raw
	raw = filled
	_, signed := auth.SignedWithFrom(r.Context())
	// KIFF's ceiling goes into the Cards before they're read, worded and
	// versioned: a Card it bounds by its ceiling alone has no total of its
	// own. A signed draft is never made wider: a ceiling KIFF would remove
	// or reshape is refused. One KIFF only adds is taken when the digest
	// the owner signed names it (below).
	ceiled, ch, status, msg := h.ceilingFirst(r, tenantID, raw, signed)
	if status != 0 {
		return agentdrafts.D{}, "", status, msg
	}
	raw = ceiled
	guarded := ch.added
	if ch.changed() && !signed {
		// Rewritten, it waits for its owner to confirm it as KIFF now words it.
		draftRewrote(r)
	}
	plan, status, msg := h.draftCards(r, tenantID, agentID, raw, noTools, retire)
	if status != 0 {
		return agentdrafts.D{}, "", status, msg
	}
	if status, msg := h.unmarkedCeilingRefusal(r, tenantID, plan.cards); status != 0 {
		return agentdrafts.D{}, "", status, msg
	}
	// Checked once, after both fills: the openings and the ceilings KIFF
	// added are the ones the submit read.
	waited := plan.unsaidWaits()
	if fromHold != "" || !openingsRead(r, openingsDigest(sent, filled, guarded, waited...), signed) {
		// An offer from a held call is that call's terms, compared key by key.
		// And a wait that isn't in what the person read is never written on
		// what they signed: it means what it always did (UnsaidHoldExpiry).
		waited = nil
	}
	if !openingsRead(r, openingsDigest(sent, filled, guarded, waited...), signed && len(guarded) > 0) {
		return agentdrafts.D{}, "", http.StatusConflict, errReadAgain
	}
	raw = plan.withWaits(raw, waited)
	r = withEnding(r, plan.retires)
	var names []agentdrafts.ToolName
	lines, status, msg := h.draftLines(r.WithContext(context.WithValue(r.Context(), namesKey{}, &names)), tenantID, plan.cards)
	if status != 0 {
		return agentdrafts.D{}, "", status, msg
	}
	if raw == nil {
		raw = []json.RawMessage{}
	}
	cards, _ := json.Marshal(raw)
	now := h.now()
	secret, hash := agentdrafts.NewClaimSecret()
	// Setup's key acts under every Card Setup holds, so a draft for Setup once it has a live key mints nothing:
	// no claim secret is made, and the stored hash matches no secret.
	if agentID == auth.SetupAgentID {
		has, err := h.setupKeyLive(r.Context(), tenantID)
		if err != nil {
			return agentdrafts.D{}, "", http.StatusServiceUnavailable, "Setup's keys could not be read; try again"
		}
		if has {
			secret, hash = "", ""
		}
	}
	waits, _ := r.Context().Value(waitsKey{}).(bool)
	if waits && (plan.revision || agentID == auth.SetupAgentID) {
		return agentdrafts.D{}, "", http.StatusConflict, errAlreadyWorks
	}
	ruled := rulesFrom(r)
	retiring := make([]string, len(plan.retires))
	for i, rv := range plan.retires {
		retiring[i] = rv.ID
	}
	d := agentdrafts.D{ID: "drf_" + ulid.MustNew(ulid.Timestamp(now), ulid.DefaultEntropy()).String(), TenantID: tenantID,
		AgentID: agentID, Label: label, Cards: cards, Lines: lines, Version: agentdrafts.VersionWithLines(agentID, label, cards, lines, retiring...), Status: agentdrafts.Draft,
		CreatedBy: issuerOf(id), ByAgent: agentOfKey(id), CreatedAt: now, ExpiresAt: now.Add(agentdrafts.DefaultTTL), ClaimHash: hash,
		Revision: plan.revision, Revises: plan.revises, Retires: plan.retires, RetireRest: retire.rest, FromHold: fromHold}
	if len(lines) > 0 && len(names) > 0 {
		d.ToolNames, d.Version = names, agentdrafts.VersionNaming(d.Version, names)
	}
	if job, _ := r.Context().Value(jobKey{}).(string); job != "" {
		d.Job, d.Version = job, agentdrafts.VersionForJob(d.Version, job)
	}
	if waits {
		d.WaitsForStart, d.Version = true, agentdrafts.VersionWaiting(d.Version)
	}
	if hs := handsToFrom(r); len(hs) > 0 {
		if status, msg := handsToUnread(hs, plan, len(lines) > 0); status != 0 {
			return agentdrafts.D{}, "", status, msg
		}
		d.HandsTo, d.Version = hs, agentdrafts.VersionHandingTo(d.Version, hs)
	}
	if ruled.digest != "" {
		d.Rules, d.RulesDigest, d.RuleActions = ruled.raw, ruled.digest, ruled.actions
		d.Version = agentdrafts.VersionRuled(d.Version, ruled.digest, ruled.actions)
	}
	if ruled.suggested != nil || ruled.starts != nil {
		d = d.Marked(ruled.suggested, nil, ruled.starts)
	}
	if cs := connectsFrom(r); len(cs) > 0 {
		if status, msg := connectsRefusal(cs, plan, len(lines) > 0); status != 0 {
			return agentdrafts.D{}, "", status, msg
		}
		d.Connect(cs)
	}
	if ruled.suggested != nil {
		if refusal := h.marksUnheld(r, tenantID, d); refusal != nil {
			return agentdrafts.D{}, "", refusal.status, refusal.message()
		}
	}
	if err := h.drafts.Create(r.Context(), d); err != nil {
		return agentdrafts.D{}, "", http.StatusInternalServerError, "save draft failed"
	}
	return d, secret, 0, ""
}

// waitsKey carries a submit's waits_for_start from createDraft to newDraft.
type waitsKey struct{}

// jobKey carries what a draft says its taf is for from the route that read it to newDraft.
type jobKey struct{}

func withJob(r *http.Request, job string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), jobKey{}, job))
}

func draftView(d agentdrafts.D, titles map[string]string, classes map[string]tooloutcome.ToolClass, w *words.Words, now time.Time) map[string]any {
	var cards []json.RawMessage
	_ = json.Unmarshal(d.Cards, &cards)
	v := map[string]any{"id": d.ID, "agent_id": d.AgentID, "label": d.Label, "status": d.Status, "version": d.Version,
		"cards": cards, "created_by": d.CreatedBy, "created_at": d.CreatedAt, "expires_at": d.ExpiresAt, "review_url": "/agent-drafts/" + d.ID,
		"card_title": cardTitle(d.Label, d.Job, w)}
	if d.Job != "" {
		v["job"] = d.Job // what the taf is for, as its version holds it: the assistant's words, quoted
	}
	if len(cards) == 0 && len(d.Retires) == 0 {
		v["no_tools"] = true // an agent that holds no Card (kiff/agents#91)
	}
	if d.Revision {
		v["revision"] = true // it revises an agent's Cards; no key comes out of it (kiff/tafs#107)
	}
	if d.FromHold != "" {
		v["from_hold"] = d.FromHold // made for a held call ("Allow this from now on")
	}
	if lines := categoryLinesView(d, titles, classes, w, now); lines != nil {
		v["category_lines"] = lines // what its owner reads, by category, KIFF's (cardlines), each connection first
	}
	if len(d.Retires) > 0 {
		retires := make([]map[string]any, len(d.Retires))
		for i, rv := range d.Retires {
			retires[i] = map[string]any{"id": rv.ID, "revision": rv.Revision}
		}
		v["retires"] = retires // revoked on confirmation (kiff/tafs#107)
	}
	if len(d.Connects) > 0 {
		v["connections"] = d.Connects // what its one approval also connects, as signed
	}
	if len(d.HandsTo) > 0 {
		v["hands_to"] = handsToView(d.HandsTo) // who gets its work, as signed
	}
	if d.Starts != nil {
		v["starts"] = startsView(*d.Starts) // when its taf works, as signed
	}
	if d.WaitsForStart {
		v["waits_for_start"] = true // nothing it calls is sent until its person starts it (starts.go)
	}
	if d.ConfirmedAt != nil {
		v["confirmed_by"], v["confirmed_at"], v["card_ids"] = d.ConfirmedBy, *d.ConfirmedAt, d.CardIDs
	}
	if d.WithdrawnAt != nil {
		v["withdrawn_by"], v["withdrawn_at"] = d.WithdrawnBy, *d.WithdrawnAt
	}
	if d.ClaimedAt != nil {
		v["claimed_at"], v["key_id"] = *d.ClaimedAt, d.KeyID
	}
	if d.Reason != "" {
		v["reason"] = d.Reason
	}
	return v
}

// draftViewFor is draftView with each Card's amounts in their units:
// the unit and scale a Card's own view gives, from its domain, so
// a phone approving the draft can say €100.00, not 10000. Best effort, as
// for a Card: one whose domain can't be read keeps bare numbers.
// domains caches each domain's actions across drafts (nil: one
// draft, its own cache), so a list reads each domain once. titles are the
// account's tool titles (toolTitles), which each grant gets as a Card's do.
func (h *MandatesHandler) draftViewFor(r *http.Request, tenantID string, d agentdrafts.D, domains domainReads, titles map[string]string) map[string]any {
	v, _ := h.draftViewPicked(r, tenantID, d, domains, titles, nil)
	return v
}

// draftViewPicked is draftViewFor with the person's picks (draft_kinds.go)
// written into its Cards as shown, so their "You said…" lines and each
// Card's kinds_said are the ones a confirm with them is held to; or why the
// picks can't be shown: one names a tool the draft doesn't grant.
func (h *MandatesHandler) draftViewPicked(r *http.Request, tenantID string, d agentdrafts.D, domains domainReads, titles map[string]string, picks *kindPicks) (map[string]any, string) {
	r = inChatsLanguage(withEnding(r, d.Retires), d.Reader)
	titles = titlesNamed(titles, d.ToolNames)
	classes, classesRead := h.toolClassesRead(r, tenantID)
	classes = withSites(classes, d.Connects)
	v := draftView(d, titles, classes, wordsIn(replyLanguage(r)), h.now())
	// The tools whose write no review proves: an opening on one reads that
	// its app doesn't say what it does.
	unproved := toolsOf(classes, classesRead)
	if t := trialSummary(d, h.now()); t != nil {
		v["trial"] = t // its latest trial (kiff/tafs#173)
	}
	if d.Reader.Lang != "" {
		v["chat_lang_kept"] = true // its chat's language was said, and isn't taken again (completeDraft)
	}
	cards, _ := v["cards"].([]json.RawMessage)
	if domains == nil {
		domains = domainReads{}
	}
	// With the id of its domain, as a Card in force has: without it none is read beside another, and a payment that both bound
	// together reads as one that asks. One that can't be read so is left out, and nothing is said of what they hold.
	var drafted []mandate.Mandate
	for _, raw := range cards {
		if one, ok := h.asDrafted(r, tenantID, []json.RawMessage{raw}, domains); ok {
			drafted = append(drafted, asRead(d, h.signedNow(r, tenantID, one[0])))
		}
	}
	if d.RulesDigest != "" {
		v["rules"], v["rules_digest"], v["actions"] = d.Rules, d.RulesDigest, d.RuleActions
		if stays := staysOf(d); stays != nil {
			v["stays"] = stays
		}
		if d.Unmarked() {
			v["missing"] = missingOf(d)
		} else {
			v["suggested"] = d.Suggested
		}
		// What its Cards hold, until they're answered; after that the agent's own Cards say it.
		if waits := d.Status == "" || d.Status == agentdrafts.Draft || d.Status == agentdrafts.Trying; waits && len(drafted) == len(cards) {
			if held := h.heldByRules(r, tenantID, d.AgentID, drafted); held != nil {
				markHeld(held, marksOf(d))
				v["holds"] = held
				if gone := h.notConnected(r, tenantID, held); len(gone) > 0 {
					v["not_connected"] = gone // each stays as it was signed, and whoever draws the card says which
				}
				if left := rulesFrom(r).leftOut; len(left) > 0 {
					v["left_out"] = left
				}
				if asks := rulesFrom(r).asksAnyway; len(asks) > 0 {
					v["asks_anyway"] = asks
				}
				if off := rulesFrom(r).onNoCard; len(off) > 0 {
					v["on_no_card"] = off
				}
			}
		}
	}
	// What it lets the agent do beyond the Cards in force. A preview's list says it too, and has no key to name.
	var ws []cardWidening
	waits := d.Status == agentdrafts.Draft || d.Status == agentdrafts.Trying
	if waits || d.Status == "" && d.Revision {
		var err error
		if ws, err = h.widensInForce(r, tenantID, drafted); err != nil && d.Revision {
			v[changeUnsaidKey] = true
		}
		placeWidenings(ws, d.Lines)
		// Which key confirming it takes (kiff/tafs#494): a tap inside an
		// approval window when it widens no Card in force, else the
		// fingerprint, with each way it widens in words.
		switch {
		case !waits:
			if rulesFrom(r).from != "" && len(ws) > 0 {
				v["widens"] = ws // whoever asks for a change says it with the lines of its card, before there's one
			}
		case err != nil || len(drafted) != len(cards):
			v["confirm_key"] = "critical" // unread: never offered as a tap
		case len(ws) > 0:
			v["confirm_key"], v["widens"] = "critical", ws
		case len(d.Connects) > 0:
			v["confirm_key"] = "critical" // it connects an app: the fingerprint, never a tap
		default:
			v["confirm_key"] = "window"
		}
	}
	// A revision draft's Cards say which Card each revises and how it
	// reads now, so the owner sees now → after before confirming, and
	// each Card it retires reads as it is now (kiff/tafs#107).
	current := map[string]mandate.Mandate{}
	if d.Revision && (len(d.Revises) > 0 || len(d.Retires) > 0) {
		if ms, err := h.accountCards(r.Context(), tenantID); err == nil {
			for _, m := range ms {
				if d.RevisesCard(m.ID) || d.RetiresCard(m.ID) {
					current[m.ID] = m
				}
			}
		}
	}
	if retires, ok := v["retires"].([]map[string]any); ok {
		for _, rt := range retires {
			cur, ok := current[rt["id"].(string)]
			if !ok {
				continue
			}
			var now map[string]any
			b, _ := json.Marshal(mandateView(cur, h.now()))
			if json.Unmarshal(b, &now) == nil {
				draftCurrentKeys(now)
				var body mandateBody
				_ = json.Unmarshal(b, &body)
				h.shapeCard(r, tenantID, body, now, domains, titles)
				withKindFloorsBeside(now, &cur, classes, nil, h.now())
				withOwnLines(now, unproved, wordsIn(replyLanguage(r)))
				asLooks([]map[string]any{now})
				rt["current"] = now
			}
		}
	}
	if len(cards) == 0 {
		h.withWhatChanges(r, tenantID, d, v, drafted, ws, len(cards), domains, titles, classes, unproved)
		withHeadings(v, wordsIn(replyLanguage(r)))
		if picks != nil {
			return v, picks.missing(nil)
		}
		return v, ""
	}
	picked := map[string]bool{}
	out := make([]any, 0, len(cards))
	zone := "" // the account's, read once, where a Card needs it
	together := h.readTogether(r, tenantID, d, cards, picks, domains)
	for i, raw := range cards {
		var body mandateBody
		var shown map[string]any
		if json.Unmarshal(raw, &body) != nil || json.Unmarshal(raw, &shown) != nil {
			out = append(out, raw)
			continue
		}
		h.shapeCard(r, tenantID, body, shown, domains, titles)
		if why := picks.applyToJSON(shown, picked, classes); why != "" {
			return v, why
		}
		// What happens past a limit, as the Card would be issued: the draft's
		// own policy, else, on a revision, the Card in force's (omitting it
		// keeps it), else the owner's, as for any new Card.
		policy := strings.TrimSpace(body.OnExceed)
		shown["on_exceed"] = mandate.OnExceedOwner
		if policy != "" {
			shown["on_exceed"] = policyView(policy)
		}
		if cur, ok := current[strings.TrimSpace(body.ID)]; ok { // as toMandate reads it
			if policy == "" {
				shown["on_exceed"] = policyView(cur.OnExceed)
			}
			// Its wait for the owner likewise: omitting hold_expiry keeps the
			// Card's (HoldExpiryKeep), so its lines say the wait it keeps
			// (holdKeptKey, for its lines alone).
			if strings.TrimSpace(body.HoldExpiry) == "" {
				shown[holdKeptKey] = int64(cur.HoldFor() / time.Second)
			}
			shown[zoneKeptKey] = cur.Loc().String()
			var now map[string]any
			b, _ := json.Marshal(mandateView(cur, h.now()))
			if json.Unmarshal(b, &now) == nil {
				draftCurrentKeys(now)
				h.shapeCard(r, tenantID, body, now, domains, titles)
				shown["revises"], shown["current"] = cur.ID, now
			}
			// Re-issued exactly as it is (kiff/tafs#138): the app can say so instead of
			// a now and after. Only when every term is the same.
			if m, err := draftMandate(body, tenantID); err == nil {
				if sameTerms(mandate.AsIssuedOver(asRead(d, h.signedNow(r, tenantID, m)), &cur), cur) {
					shown["unchanged"] = true
				}
				// Issuing it keeps the Card's extra room (keepRoom): its
				// lines read the totals as issued.
				withRoomKept(shown, m, cur)
			} else {
				withRoomKept(shown, mandate.Mandate{}, cur)
			}
		}
		if _, ok := shown[zoneKeptKey]; !ok && strings.TrimSpace(body.Location) == "" {
			if zone == "" {
				zone = h.tenantZone(r.Context(), tenantID).String()
			}
			shown[zoneKeptKey] = zone
		}
		// Each grant's class, floor and gate, read once the Card's policy is
		// settled above: a count of 0 asks or refuses by it (gateOfBeside).
		var self *mandate.Mandate
		if together != nil {
			self = &together[i]
		}
		withKindFloorsBeside(shown, self, classes, together, h.now())
		out = append(out, shown)
	}
	// The lines the owner reads before confirming, KIFF's own.
	var shownCards []map[string]any
	for _, c := range out {
		if m, ok := c.(map[string]any); ok {
			shownCards = append(shownCards, m)
		}
	}
	h.withBeginnings(r, tenantID, d, v, shownCards, drafted, len(cards))
	terms := withLines(shownCards, unproved, d.RulesDigest != "", wordsIn(replyLanguage(r)))
	terms = markTerms(terms, shownCards, drafted, d, wordsIn(replyLanguage(r)))
	for _, c := range shownCards {
		dropRoomKept(c)
		dropBeginnings(c)
		delete(c, holdKeptKey)
		delete(c, zoneKeptKey)
	}
	v["cards"] = out
	drawn := d.Lines
	if picks != nil {
		drawn = h.pickedLines(r, tenantID, d, v, picks)
	}
	withTerms(v, drawn, terms, classes)
	if v["category_lines"] != nil && !d.Revision {
		v[saysInSightKey] = true
	}
	withDoes(shownCards, keptLines(drawn))
	withTools(v, keptLines(drawn), grantedOf(shownCards, d.Connects), titles, classes, wordsIn(replyLanguage(r)))
	withTermsByCard(v, shownCards, terms)
	h.withWhatChanges(r, tenantID, d, v, drafted, ws, len(cards), domains, titles, classes, unproved)
	asLooks(shownCards)
	withHeadings(v, wordsIn(replyLanguage(r)))
	if picks != nil {
		return v, picks.missing(picked)
	}
	return v, ""
}

// pickedLines draws v's lines by category again, from d's Cards with the
// person's picks in them, as a confirm issues them: the lines stored with the
// draft say what its Cards do without the picks. With none that can be drawn,
// v says none, never the stored ones. It answers the lines drawn.
func (h *MandatesHandler) pickedLines(r *http.Request, tenantID string, d agentdrafts.D, v map[string]any, picks *kindPicks) json.RawMessage {
	delete(v, "category_lines")
	plan, status, _ := h.storedDraft(r, tenantID, d)
	classes, _ := h.toolClassesRead(r, tenantID)
	if status != 0 || picks.applyTo(plan.cards, classes) != "" {
		return nil
	}
	drawn, err := h.drawLines(namedAs(r, d.ToolNames), tenantID, plan.cards)
	if err != nil || len(drawn) == 0 {
		return nil
	}
	b, _ := json.Marshal(drawn)
	d.Lines = b
	titles := titlesNamed(h.toolTitles(r, tenantID), d.ToolNames) // as the stored draft's
	if lines := categoryLinesView(d, titles, classes, wordsIn(replyLanguage(r)), h.now()); lines != nil {
		v["category_lines"] = lines
	}
	return b
}

// sameTerms reports whether m, a draft's Card as it would be issued
// (mandate.AsIssuedOver), has exactly the terms of cur, the Card in force
// (kiff/tafs#138): its holders, domain and environment, every grant (caps,
// resources, states, next steps), every total (quantity and the item it
// counts each of apart, limit, window, measure), what happens past them, how long a hold waits, when it starts
// and ends, and the time zone its daily totals reset in. A term it doesn't
// compare, or one written differently, reads as a change: the owner then
// sees now and after, never "unchanged" over a change. Subject and DomainID
// aren't compared on their own: the holders start with the subject, and the
// domain is compared by name, which a revision can't move to another.
func sameTerms(m, cur mandate.Mandate) bool {
	type total struct {
		Quantity, Window, Measure string
		Limit                     int64
	}
	totals := func(as []mandate.Aggregate) []total {
		out := make([]total, len(as))
		for i, a := range as {
			// Key, not String: one per order, ever, and one in all aren't the same total.
			out[i] = total{a.Quantity.Key(), string(a.Window), string(a.EffectiveMeasure()), a.Limit}
		}
		return out
	}
	grants := func(gs []mandate.Grant) string {
		v := grantsView(gs)
		for _, g := range v {
			if s, _ := g["entity_states"].([]string); len(s) == 0 {
				delete(g, "entity_states")
			}
		}
		b, _ := json.Marshal(v)
		return string(b)
	}
	return slices.Equal(m.HolderList(), cur.HolderList()) &&
		strings.EqualFold(m.Domain, cur.Domain) && strings.EqualFold(m.Environment, cur.Environment) &&
		policyView(m.OnExceed) == policyView(cur.OnExceed) &&
		hold0(m.HoldExpiry) == hold0(cur.HoldExpiry) &&
		m.ValidUntil.Equal(cur.ValidUntil) && m.ValidFrom.Equal(cur.ValidFrom) &&
		m.Location == cur.Location && m.RevokedAt == nil && cur.RevokedAt == nil &&
		slices.Equal(totals(m.Aggregates), totals(cur.Aggregates)) &&
		grants(m.Grants) == grants(cur.Grants) &&
		slices.EqualFunc(m.Grants, cur.Grants, func(a, b mandate.Grant) bool { return slices.Equal(a.Opens, b.Opens) })
}

// hold0 is a Card's hold expiry, its default when unset.
func hold0(d time.Duration) time.Duration {
	if d == 0 {
		return mandate.UnsaidHoldExpiry
	}
	return d
}

// domainReads are the domains a view has read, by the name a Card gives.
type domainReads map[string]domainRead

type domainRead struct {
	actions []domain.ActionSpec
	id      string
	err     error
}

// readDomain is the domain named name, read once however many Cards name it.
func (h *MandatesHandler) readDomain(r *http.Request, tenantID, name string, domains domainReads) domainRead {
	d, seen := domains[name]
	if !seen {
		d.actions, d.id, d.err = h.actionsFor(r, tenantID, name)
		domains[name] = d
	}
	return d
}

// shapeCard puts each amount's unit and each tool's title on a Card as
// shown, read from the domain the Card body names.
func (h *MandatesHandler) shapeCard(r *http.Request, tenantID string, body mandateBody, shown map[string]any, domains domainReads, titles map[string]string) {
	m, err := toMandate(body, tenantID)
	sel := ""
	if err == nil {
		sel = cardDomain(m)
	}
	withQuantityOf(jsonObjects(shown["aggregates"]))
	for _, g := range jsonObjects(shown["grants"]) {
		withQuantityOf(jsonObjects(g["per_action_max"]))
	}
	if sel == "" {
		withNames(jsonObjects(shown["grants"]), titles)
		return
	}
	units := cardUnits(h.readDomain(r, tenantID, sel, domains).actions, m)
	withUnits(jsonObjects(shown["aggregates"]), units, wordsIn(replyLanguage(r)))
	for _, g := range jsonObjects(shown["grants"]) {
		withUnits(jsonObjects(g["per_action_max"]), units, wordsIn(replyLanguage(r)))
	}
	withNames(jsonObjects(shown["grants"]), titles)
}

// withNames puts on each grant of a draft's Card what its tool is called: its title, or where it has none, or the titles
// can't be read, its action in words, as the Card's own lines say it. An app that lists a draft's tools from its grants then
// has no raw name to show. A Card in force has a title only where its tool has one (withTitles): a step of a run goes
// unnamed without it.
func withNames(grants []map[string]any, titles map[string]string) {
	for _, g := range grants {
		if a := jsonStr(g["action"]); a != "" {
			g["title"] = cardwords.Name(a, titles[a])
		}
	}
}

// jsonObjects is a decoded JSON array's objects, which share their maps
// with the array; anything else in it is left out.
func jsonObjects(v any) []map[string]any {
	arr, _ := v.([]any)
	out := make([]map[string]any, 0, len(arr))
	for _, e := range arr {
		if o, ok := e.(map[string]any); ok {
			out = append(out, o)
		}
	}
	return out
}

func (h *MandatesHandler) getDraft(w http.ResponseWriter, r *http.Request) {
	id, tenantID, ok := h.identity(w, r)
	if !ok {
		return
	}
	r = withAccountRead(r)
	d, err := h.drafts.Get(r.Context(), tenantID, r.PathValue("id"))
	// An agent's key reads only its own agent's drafts: tafs cloud
	// finishes a version switch from the draft's status without the
	// owner's session (kiff/tafs#107).
	if err == nil && id.APIKey && id.AgentID != "" && d.AgentID != id.AgentID {
		err = agentdrafts.ErrNotFound
	}
	// A voice call's session reads only its own taf's agent's drafts.
	if err == nil && id.IsVoice() && d.AgentID != id.SessionAgent {
		err = agentdrafts.ErrNotFound
	}
	if err != nil {
		writeDraftError(w, err)
		return
	}
	r = inChatsLanguage(r, d.Reader)
	// kind=<action>:<kind>, once for each: the view with the person's picks,
	// whose lines and kinds_said a confirm with them is held to.
	picks, why := pickedKindsQuery(r)
	if why != "" {
		writeJSON(w, http.StatusBadRequest, draftError(why))
		return
	}
	v, why := h.draftViewPicked(r, tenantID, d, nil, h.toolTitles(r, tenantID), picks)
	if why != "" {
		writeJSON(w, http.StatusBadRequest, draftError(why))
		return
	}
	if h.connectsUnread(d, v) {
		writeJSON(w, http.StatusConflict, draftError(errConnectsUnworded))
		return
	}
	if h.refuseUnreadChange(w, d, v) {
		return
	}
	v = h.asReadBy(r, tenantID, v)
	// coach=1: from an app that draws the line of Coach's own tools beside the job (draft_coach.go).
	if r.URL.Query().Get("coach") == "1" {
		if c := h.coachView(r, tenantID, d); c != nil {
			v["coach"] = c
		}
	}
	writeJSON(w, http.StatusOK, v)
}

// waitingDrafts serves GET /v1/me/agent-drafts: the account's drafts
// waiting for confirmation, newest first. Only someone who may
// confirm them sees the list, so an editor isn't shown drafts they can't
// act on.
func (h *MandatesHandler) waitingDrafts(w http.ResponseWriter, r *http.Request) {
	id, tenantID, ok := h.identity(w, r)
	if !ok {
		return
	}
	r = withAccountRead(r)
	if !mayConfirm(id) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "listing drafts waiting for confirmation needs the rights to confirm them: issue Cards and give keys"})
		return
	}
	ds, err := h.drafts.Waiting(r.Context(), tenantID, h.now())
	if err != nil {
		h.logger.ErrorContext(r.Context(), "agent drafts: list waiting failed", slog.String("tenant", tenantID), slog.String("err", err.Error()))
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "list drafts failed"})
		return
	}
	out := make([]map[string]any, 0, len(ds))
	domains := domainReads{} // one read per domain for the whole list
	titles := h.toolTitles(r, tenantID)
	for _, d := range ds {
		// A voice call's session lists only its own taf's agent's drafts.
		if id.IsVoice() && d.AgentID != id.SessionAgent {
			continue
		}
		v := h.draftViewFor(r, tenantID, d, domains, titles)
		if h.refuseUnreadChange(w, d, v) { // left out, the list would say that nothing waits
			return
		}
		if h.connectsUnread(d, v) { // nobody could read what they'd approve: read alone, it says so
			h.logger.WarnContext(r.Context(), "agent drafts: one that connects an app has no words", slog.String("tenant", tenantID), slog.String("draft", d.ID))
			continue
		}
		out = append(out, h.asReadBy(inChatsLanguage(r, d.Reader), tenantID, v))
	}
	writeJSON(w, http.StatusOK, map[string]any{"drafts": out})
}

// asTrial is the confirm body's "as" that starts a trial (kiff/tafs#173).
const asTrial = "trial"

func (h *MandatesHandler) confirmDraftRoute(w http.ResponseWriter, r *http.Request) {
	id, tenantID, ok := h.identity(w, r)
	if !ok {
		return
	}
	var body struct {
		Version string `json:"version"`
		// As "trial" confirms it as a trial (kiff/tafs#173): its Cards are
		// issued as trial Cards, and the live ones stay as they are.
		As string `json:"as"`
		// Hold is the held install this confirm also answers: one
		// fingerprint for the version's Card and the call that installs it.
		Hold *draftHold `json:"hold"`
		// Kinds are the person's picks in this one approval, by action, and
		// KindsSaid the digest of the lines they read for them, by Card
		// (draft_kinds.go).
		Kinds     map[string]string `json:"kinds"`
		KindsSaid map[string]string `json:"kinds_said"`
		// Alone are the tools they gave their whole word on beside the kind write: only they see what it does, and it isn't billed.
		Alone []string `json:"alone"`
		// Coach is the digest of Coach's own tools as this person was shown
		// them with the job: the same yes gives them (draft_coach.go). Absent,
		// the yes is to the job alone.
		Coach string `json:"coach"`
		// AfterWith: this confirm counts only after the other request of its
		// signature was taken (confirm_after.go). The person signs it here, so
		// whoever sends the two can't take it out.
		AfterWith bool `json:"after_with"`
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<10))
	if err == nil {
		err = json.Unmarshal(raw, &body)
	}
	if err != nil || body.Version == "" || (body.As != "" && body.As != asTrial) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the body must be {\"version\"}, the version you were shown, and optionally \"as\": \"trial\" or \"hold\": {\"id\", \"accounting_version\"}"})
		return
	}
	if body.Hold != nil && (body.As == asTrial || body.Hold.ID == "") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "a hold is answered only with a plain confirm, by its id and accounting_version: a trial installs nothing"})
		return
	}
	if body.Coach != "" && body.As == asTrial {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "a trial gives Coach no tools: they come with the job's own yes"})
		return
	}
	if body.AfterWith {
		if body.As == asTrial || body.Hold != nil {
			writeJSON(w, http.StatusBadRequest, draftError("after_with goes with a plain confirm: a trial, or the answer to a held call, is signed on its own"))
			return
		}
		if status, refusal := h.otherFirst(r); status != 0 {
			writeJSON(w, status, refusal)
			return
		}
	}
	picks, why := pickedKinds(body.Kinds, body.KindsSaid, body.Alone)
	if why == "" && picks != nil && body.As == asTrial {
		why = "kinds are picked only in a plain confirm: a trial issues its Cards as drafted"
	}
	if why != "" {
		writeJSON(w, http.StatusBadRequest, draftError(why))
		return
	}
	// A draft that widens a Card in force is confirmed only with the approval
	// key, behind the fingerprint (the widening rule): never with a tap inside
	// an approval window (kiff/tafs#494), the device key alone, or a session
	// or key with no device. A tap also confirms only a draft for the taf
	// whose step opened the window (window_scope).
	if !criticallySigned(r) {
		ws, out, status, msg := h.draftWidens(r, tenantID, r.PathValue("id"), windowSigned(r), windowAgent(r))
		if status != 0 {
			writeJSON(w, status, draftError(msg))
			return
		}
		if out {
			windowScope(w, windowAgent(r))
			return
		}
		if len(ws) > 0 {
			criticalKeyRequired(w, ws)
			return
		}
	}
	coach, status, refusal := h.coachSigned(r, tenantID, r.PathValue("id"), body.Coach)
	if status != 0 {
		writeJSON(w, status, refusal)
		return
	}
	if status, msg := h.signConnects(r, id, r.PathValue("id"), body.Version, body.As, raw, picks); status != 0 {
		writeJSON(w, status, msg)
		return
	}
	confirm := func(r *http.Request, id auth.Identity, draftID, version string) (agentdrafts.D, int, string) {
		return h.confirmDraft(r, id, draftID, version, picks, coach)
	}
	if body.As == asTrial {
		confirm = h.startTrial
	}
	// A computer's ask for the held install is taken before the first thing this
	// yes does, its Card: a cancel that landed first confirms nothing.
	taken := false
	if body.Hold != nil {
		var stop bool
		if taken, stop = h.takeApproveOnceAsk(w, r, id, tenantID, body.Hold.ID, holdProof(r, id, raw), h.now()); stop {
			return
		}
	}
	d, status, msg := confirm(r, id, r.PathValue("id"), body.Version)
	if status != 0 {
		h.releaseApproveOnceAsk(r, id, tenantID, taken, h.now())
		writeJSON(w, status, draftError(msg))
		return
	}
	// The Cards as issued: with the person's picks, if any.
	after := withAccountRead(withoutAccountRead(r)) // what's in force changed
	v, _ := h.draftViewPicked(after, tenantID, d, nil, h.toolTitles(after, tenantID), picks)
	// The draft is confirmed whatever comes of the hold: the app answers a
	// hold this didn't take the usual way.
	if body.Hold != nil {
		hold := h.answerDraftHold(w, r, id, *body.Hold, raw)
		if hold["status"] != holdApproved {
			h.releaseApproveOnceAsk(r, id, tenantID, taken, h.now())
		}
		v["hold"] = hold
	}
	writeJSON(w, http.StatusOK, v)
}

// confirmDraft activates exactly the version shown: once, however many
// confirmations race (the store's compare-and-set), issuing its Cards.
// The draft is confirming, which nothing can claim or discard, until every
// Card is issued; and the confirmation runs to its end even if the caller
// goes away. A Card that fails to issue rolls the draft back: its Cards
// are revoked before it is failed, and if that can't finish now the draft
// stays unclaimable until a retry or the sweep does. No key exists until
// the claim, so nothing can act on the Cards before then.
//
// picks, when not nil, are the person's kinds (draft_kinds.go): written into
// the Cards issued, checked as a person's own signed Card is, and a lowering
// confirmed only with the approval key.
//
// coach is what the same yes gives Coach (coachSigned): kept on the draft as
// it was shown, and connected after the job's Cards are in force.
func (h *MandatesHandler) confirmDraft(r *http.Request, id auth.Identity, draftID, version string, picks *kindPicks, coach []contract.CoachGiven) (agentdrafts.D, int, string) {
	if !mayConfirm(id) {
		return agentdrafts.D{}, http.StatusForbidden, "confirming a draft needs a person or key that may issue Cards and mint keys"
	}
	tenantID := id.Tenant
	cur, err := h.drafts.Get(r.Context(), tenantID, draftID)
	// A version being tried is installed by confirming it (kiff/tafs#173).
	if err == nil && cur.Status != agentdrafts.Draft && cur.Status != agentdrafts.Trying {
		err = agentdrafts.ErrState
	}
	if err != nil {
		return agentdrafts.D{}, draftStatus(err), draftMessage(err)
	}
	if cur.Unmarked() {
		return agentdrafts.D{}, http.StatusConflict, errUnmarked
	}
	// What it's held against before anything is issued is one reading of the account, begun here: never what was read before the
	// yes, and never what's read once its Cards are issued. The Cards it revises are held again under their locks.
	look := withAccountRead(withoutAccountRead(r))
	plan, status, msg := h.storedDraft(look, tenantID, cur)
	if status != 0 {
		return agentdrafts.D{}, status, "the draft could not be confirmed: " + msg
	}
	if noticeChanged(keptLines(cur.Lines)) {
		return agentdrafts.D{}, http.StatusConflict, noticeChangedMsg
	}
	// The Cards it revises and retires must be as the owner was shown them.
	if plan.revision != cur.Revision || !slices.Equal(plan.revises, cur.Revises) || !slices.Equal(plan.retires, cur.Retires) {
		return agentdrafts.D{}, http.StatusConflict, cardRevisedMsg
	}
	if status, msg := h.handsToStands(r.Context(), cur); status != 0 {
		return agentdrafts.D{}, status, msg
	}
	cards := plan.cards
	classes, _ := h.toolClassesRead(look, tenantID)
	if msg := picks.applyTo(cards, classes); msg != "" {
		return agentdrafts.D{}, http.StatusBadRequest, msg
	}
	lowers, status, msg := h.pickedRefusal(look, tenantID, cards, picks)
	if status != 0 {
		return agentdrafts.D{}, status, msg
	}
	if lowers && !criticallySigned(r) {
		return agentdrafts.D{}, http.StatusForbidden, errKindCriticalKey
	}
	ids := make([]string, len(cards))
	for i, m := range cards {
		ids[i] = m.ID
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), agentdrafts.ConfirmTimeout)
	defer cancel()
	if cur.WaitsForStart && cur.Version == version && h.now().Before(cur.ExpiresAt) {
		// First, before anything it issues. Another version, or an expired
		// draft, is refused just below and makes nothing wait.
		if status, msg := h.waitFor(ctx, tenantID, cur.AgentID); status != 0 {
			return agentdrafts.D{}, status, msg
		}
	}
	var given json.RawMessage
	if len(coach) > 0 {
		if given, err = json.Marshal(coach); err != nil {
			return agentdrafts.D{}, http.StatusInternalServerError, "the confirmation could not be recorded"
		}
	}
	d, err := h.drafts.Confirm(ctx, tenantID, draftID, version, id.Subject, string(id.MemberRole), ids, given, h.now())
	if err != nil {
		return agentdrafts.D{}, draftStatus(err), draftMessage(err)
	}
	// All of its Cards, or none (kiff/tafs#107), and only over the revisions
	// the owner was shown, checked under the Cards' locks.
	expect := make(map[string]int64, len(cur.Revises)+len(cur.Retires))
	for _, rv := range cur.Revises {
		expect[rv.ID] = rv.Revision
	}
	retire := make([]string, len(cur.Retires))
	for i, rv := range cur.Retires {
		expect[rv.ID], retire[i] = rv.Revision, rv.ID
	}
	// Installing a version being tried ends its trial: its trial Cards are
	// revoked with the live ones issued (kiff/tafs#173).
	var trialCards []string
	if d.Trial != nil && d.Trial.EndedBy == agentdrafts.EndedInstall {
		trialCards = d.Trial.CardIDs
		if len(cards) > 0 {
			retire = append(retire, trialCards...)
		}
	}
	// Confirmed, its Cards answer the currency asks they cover, in the same
	// transaction; a draft not yet confirmed closes nothing.
	issue := h.store.IssueAll
	if covers := h.unitCovers(look, tenantID, cards); len(covers) > 0 {
		issue = func(ctx context.Context, ms []mandate.Mandate, by string, expect map[string]int64, retire []string, at time.Time) error {
			return h.store.IssueAllCovering(ctx, ms, by, expect, retire, at, covers)
		}
	}
	for i := range cards {
		cards[i].FromHold = cur.FromHold // the revision says where it came from
		cards[i].DraftID = cur.ID        // and the Card which draft issued it
	}
	if len(cards) == 0 && len(retire) > 0 {
		issue = func(ctx context.Context, _ []mandate.Mandate, _ string, expect map[string]int64, retire []string, at time.Time) error {
			return h.store.EndAll(ctx, tenantID, retire, expect, at)
		}
	}
	if err := issue(ctx, cards, issuerOf(id), expect, retire, h.now()); err != nil {
		if errors.Is(err, mandate.ErrCardRevised) {
			if _, status, msg := h.rollBackDraft(r, d, "a Card it revises changed since it was made"); status != http.StatusInternalServerError || !strings.Contains(msg, "nothing it would grant") {
				return agentdrafts.D{}, status, msg
			}
			return agentdrafts.D{}, http.StatusConflict, cardRevisedMsg
		}
		h.logger.ErrorContext(ctx, "agent draft: issue failed", slog.String("tenant", tenantID), slog.String("err", err.Error()))
		return h.rollBackDraft(r, d, "its Cards could not be issued")
	}
	h.startsAlone(ctx, r, tenantID, cards)
	if len(cards) == 0 && len(trialCards) > 0 {
		// Nothing issued to retire them with.
		if err := h.revokeTrialCards(ctx, d); err != nil {
			h.logger.ErrorContext(ctx, "agent draft: revoke trial Cards failed", slog.String("tenant", tenantID), slog.String("err", err.Error()))
			return h.rollBackDraft(r, d, "its trial's Cards could not be revoked")
		}
	}
	// A new agent is read by the name its draft was submitted with; one that has a name keeps it. A restore's label says
	// which version comes back, and names no agent.
	name := d.Label
	if d.RetireRest {
		name = ""
	}
	h.ensureNamedHolder(r.WithContext(ctx), tenantID, d.AgentID, name, issuerOf(id))
	done, err := h.drafts.Finish(ctx, tenantID, d.ID)
	if err != nil {
		h.logger.ErrorContext(ctx, "agent draft: finish failed", slog.String("tenant", tenantID), slog.String("err", err.Error()))
		return h.rollBackDraft(r, d, "the confirmation could not be recorded")
	}
	if h.approved != nil {
		h.approved()
	}
	return done, 0, ""
}

// rollBackDraft fails a confirmation partway: the draft can't be claimed
// from here on, and its Cards are revoked before it is marked failed. It
// says nothing was left in force only when that is so.
func (h *MandatesHandler) rollBackDraft(r *http.Request, d agentdrafts.D, reason string) (agentdrafts.D, int, string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), agentdrafts.ConfirmTimeout)
	defer cancel()
	failed, err := h.drafts.Fail(ctx, d.TenantID, d.ID, reason)
	if err != nil {
		h.logger.ErrorContext(ctx, "agent draft: fail failed", slog.String("tenant", d.TenantID), slog.String("draft", d.ID), slog.String("err", err.Error()))
		return agentdrafts.D{}, http.StatusInternalServerError, "the draft could not be confirmed (" + reason + "), and how it stands could not be recorded; check the draft before claiming it"
	}
	if err := agentdrafts.Undo(ctx, h.drafts, h.store, failed, h.now()); err != nil {
		h.logger.ErrorContext(ctx, "agent draft: roll back failed", slog.String("tenant", d.TenantID), slog.String("draft", d.ID), slog.String("err", err.Error()))
		return agentdrafts.D{}, http.StatusInternalServerError, "the draft could not be confirmed (" + reason + "). It can't be claimed, and the Cards it issued are still being revoked"
	}
	return agentdrafts.D{}, http.StatusInternalServerError, "the draft could not be confirmed, and nothing it would grant was left in force: " + reason
}

// agentOfKey is the agent whose own key id is, or "" for a person and any other key.
func agentOfKey(id auth.Identity) string {
	if !id.APIKey {
		return ""
	}
	return id.AgentID
}

func (h *MandatesHandler) discardDraft(w http.ResponseWriter, r *http.Request) {
	id, tenantID, ok := h.identity(w, r)
	if !ok {
		return
	}
	// An agent takes back its own, while nobody has said yes to it, and nothing else: it asked, and asks no more.
	if agent := agentOfKey(id); agent != "" {
		if err := h.drafts.TakeBack(r.Context(), tenantID, r.PathValue("id"), agent, id.ActorID(), h.now()); err != nil {
			writeDraftError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if !isMandateManagement(id) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "discarding a draft is a management action"})
		return
	}
	was, err := h.drafts.Discard(r.Context(), tenantID, r.PathValue("id"), id.ActorID(), h.now())
	if err != nil {
		writeDraftError(w, err)
		return
	}
	if was.Status == agentdrafts.Draft {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	// Confirmed but never claimed: its Cards go with it.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), agentdrafts.ConfirmTimeout)
	defer cancel()
	if err := agentdrafts.Undo(ctx, h.drafts, h.store, was, h.now()); err != nil {
		h.logger.ErrorContext(ctx, "agent draft: discard failed", slog.String("tenant", tenantID), slog.String("draft", was.ID), slog.String("err", err.Error()))
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the draft is discarded and can't be claimed, but some of its Cards are not revoked yet; try again"})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SweepAgentDrafts finishes what interrupted confirmations and discards
// left (agentdrafts.Sweep), every interval until ctx ends.
func SweepAgentDrafts(ctx context.Context, drafts agentdrafts.Store, cards agentdrafts.Cards, every time.Duration, logger *slog.Logger) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if n, err := agentdrafts.Sweep(ctx, drafts, cards, time.Now()); err != nil {
			logger.Warn("agent drafts: sweep failed", slog.Int("settled", n), slog.String("err", err.Error()))
		} else if n > 0 {
			logger.Info("agent drafts: settled interrupted drafts", slog.Int("settled", n))
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// claimDraft mints the agent's key for whoever holds the claim secret,
// once, after confirmation and before the draft expires. The person who
// confirmed it must still be allowed to mint keys.
func (h *MandatesHandler) claimDraft(w http.ResponseWriter, r *http.Request) {
	secret, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || !strings.HasPrefix(strings.TrimSpace(secret), "kiff_claim_") {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "the draft's claim secret is required"})
		return
	}
	now := h.now()
	d, err := h.drafts.Claim(r.Context(), r.PathValue("id"), agentdrafts.HashClaim(strings.TrimSpace(secret)), now)
	if err != nil {
		writeDraftError(w, err)
		return
	}
	undo := func(status int, msg string) {
		_ = h.drafts.Unclaim(r.Context(), d.TenantID, d.ID)
		writeJSON(w, status, map[string]string{"error": msg})
	}
	// Setup holds one key: a claim for Setup once it has a live key mints none, whichever path its secret came by.
	// Nor does a claim for a Setup draft made before Setup's last key, revoked or not: the device key alone makes
	// Setup's drafts until its first key, so a draft older than a key may have had no approval, and a revoke must
	// not let it mint a new key. The store's InsertOnlyKey holds both checks and the insert as one step below, so
	// two claims at once mint one key.
	setupClaimed := func() {
		undo(http.StatusConflict, "Setup already has a key, and it acts under this draft's Cards: nothing to claim")
	}
	// A person who confirmed must still hold a role that gives keys. A key
	// that confirmed is checked by its own revocation: a revoked key could
	// not have confirmed, and the minted key is bound to the agent alone.
	if h.holds != nil && h.holds.Memberships != nil && d.ConfirmedRole != "" {
		if m, err := h.holds.Memberships.Live(r.Context(), d.TenantID, d.ConfirmedBy); err == nil && !membership.Can(m.Role, membership.CapKeysManage) {
			undo(http.StatusForbidden, "the person who confirmed this draft can no longer give keys; ask an admin to confirm it again")
			return
		} else if err != nil && !errors.Is(err, membership.ErrNotFound) && !errors.Is(err, membership.ErrNotMember) {
			undo(http.StatusServiceUnavailable, "who confirmed this draft could not be checked; try again")
			return
		} else if err != nil {
			undo(http.StatusForbidden, "the person who confirmed this draft is no longer on the account")
			return
		}
	}
	gen, err := auth.NewAPIKey(d.TenantID, now)
	if err != nil {
		undo(http.StatusInternalServerError, "mint key failed")
		return
	}
	// A taf's key calls its tools through the gateway. The account's Setup
	// (Coach) gets an agent-bound key without that role: it reaches the
	// routes any runtime key does, such as submitting a draft for the owner
	// to confirm. It carries setup_reader instead, so it can read a
	// read-only tool on a Card of its own (kiff/tafs#138), and act on the
	// account's own control server as Coach (kiff/tafs#206).
	roles := []string{auth.RoleGatewayAgent}
	if setupDraft(d) {
		roles = []string{auth.RoleSetupReader}
	}
	rec := auth.APIKeyRecord{ID: ulid.MustNew(ulid.Timestamp(now), ulid.DefaultEntropy()).String(), Tenant: d.TenantID,
		Subject: d.ConfirmedBy, Label: strings.TrimSpace("draft " + d.Label), Roles: roles,
		AgentID: d.AgentID, KeyHash: gen.Hash, CreatedAt: now}
	insert := h.draftKeys.Insert
	if setupDraft(d) {
		ks, ok := h.draftKeys.(auth.AgentKeyStore)
		if !ok {
			undo(http.StatusServiceUnavailable, "Setup's keys could not be read; try again")
			return
		}
		insert = func(ctx context.Context, rec auth.APIKeyRecord) error { return ks.InsertOnlyKey(ctx, rec, d.CreatedAt) }
	}
	if err := insert(r.Context(), rec); errors.Is(err, auth.ErrAgentHasKey) {
		setupClaimed()
		return
	} else if errors.Is(err, auth.ErrAgentKeySince) {
		undo(http.StatusConflict, "Setup was given a key after this draft was made, so it mints none: make a new draft")
		return
	} else if err != nil {
		undo(http.StatusInternalServerError, "mint key failed")
		return
	}
	_ = h.drafts.SetKey(r.Context(), d.TenantID, d.ID, rec.ID)
	writeJSON(w, http.StatusOK, map[string]any{"agent_id": d.AgentID, "key_id": rec.ID, "plaintext": gen.Plaintext,
		"card_ids": d.CardIDs, "roles": rec.Roles})
}

// setupKeyLive says whether the account's Setup (SetupAgentID) holds a key that isn't revoked.
func (h *MandatesHandler) setupKeyLive(ctx context.Context, tenantID string) (bool, error) {
	ks, ok := h.draftKeys.(auth.AgentKeyStore)
	if !ok {
		return false, errors.New("the key store does not answer for one agent's keys")
	}
	live, _, err := ks.AgentKeys(ctx, tenantID, auth.SetupAgentID)
	return live, err
}

// setupsFirstKey says whether a draft is the one a phone's device key may submit with no approval: Setup's no_tools
// draft while Setup has never held a key. A status other than 0 is an answer to give instead: the keys could not
// be read, and nothing is made.
func (h *MandatesHandler) setupsFirstKey(ctx context.Context, tenantID, agentID string, noTools bool) (bool, int, string) {
	if !noTools || agentID != auth.SetupAgentID {
		return false, 0, ""
	}
	ks, ok := h.draftKeys.(auth.AgentKeyStore)
	if !ok {
		return false, http.StatusServiceUnavailable, "Setup's keys could not be read; try again"
	}
	_, ever, err := ks.AgentKeys(ctx, tenantID, auth.SetupAgentID)
	if err != nil {
		return false, http.StatusServiceUnavailable, "Setup's keys could not be read; try again"
	}
	return !ever, 0, ""
}

// setupDraft says d is Setup's (Coach's): its agent is SetupAgentID, the id every app gives Setup in its drafts. A
// draft with no Cards is not enough: a taf with no app is drafted with none too, and its key must stay a taf's
// (gateway_agent), billed and refused on no plan like any taf's, never Coach's setup_reader, which reads other
// agents' Cards and acts on the account's own control server.
func setupDraft(d agentdrafts.D) bool {
	return d.AgentID == auth.SetupAgentID
}

// cardRevisedMsg is a confirmation refused because a Card the draft revises
// changed since it was made (mandate.ErrCardRevised).
const cardRevisedMsg = "the agent's Cards changed since this draft was made; draft it again"

// draftError is a refused confirmation's body. One refused because a Card
// changed also says reason card_revised, so a client needn't match the text.
// draftWidens is how a draft's Cards widen the Cards in force. Confirmed in
// an approval window (window), it also says whether the draft is for a taf
// other than agent, the one whose step opened that window (outsideWindow).
func (h *MandatesHandler) draftWidens(r *http.Request, tenantID, draftID string, window bool, agent string) ([]cardWidening, bool, int, string) {
	d, err := h.drafts.Get(r.Context(), tenantID, draftID)
	if err != nil {
		return nil, false, draftStatus(err), draftMessage(err)
	}
	if window && (agent == "" || d.AgentID != agent) {
		return nil, true, 0, ""
	}
	plan, status, msg := h.storedDraft(r, tenantID, d)
	if status != 0 {
		return nil, false, status, "the draft could not be confirmed: " + msg
	}
	if window {
		out, err := h.outsideWindow(r.Context(), tenantID, agent, plan.cards)
		if err != nil {
			return nil, false, http.StatusServiceUnavailable, "the Cards in force couldn't be read; try again"
		}
		if out {
			return nil, true, 0, ""
		}
	}
	ws, err := h.widensInForce(inChatsLanguage(withEnding(r, d.Retires), d.Reader), tenantID, plan.cards)
	if err != nil {
		return nil, false, http.StatusServiceUnavailable, "the Cards in force couldn't be read; try again"
	}
	return ws, false, 0, ""
}

func draftError(msg string) map[string]string {
	if msg == cardRevisedMsg {
		return map[string]string{"error": msg, "reason": "card_revised"}
	}
	return map[string]string{"error": msg}
}

func draftStatus(err error) int {
	switch {
	case errors.Is(err, agentdrafts.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, agentdrafts.ErrExpired):
		return http.StatusGone
	case errors.Is(err, agentdrafts.ErrState), errors.Is(err, agentdrafts.ErrVersion):
		return http.StatusConflict
	}
	return http.StatusInternalServerError
}

func draftMessage(err error) string {
	switch {
	case errors.Is(err, agentdrafts.ErrNotFound):
		return "no such draft"
	case errors.Is(err, agentdrafts.ErrExpired):
		return "the draft expired; submit it again"
	case errors.Is(err, agentdrafts.ErrVersion):
		return "the draft changed since you saw it; review it again"
	case errors.Is(err, agentdrafts.ErrState):
		return "the draft is being confirmed, or was already confirmed, claimed or discarded"
	}
	return "draft failed"
}

func writeDraftError(w http.ResponseWriter, err error) {
	writeJSON(w, draftStatus(err), map[string]string{"error": draftMessage(err)})
}

// errNotInForce: a draft changes a Card only where that's its agent's own, and in force.
const errNotInForce = "a Card with this id exists, and it isn't this agent's alone and in force"

// restoreDraftBody is POST /v1/me/agent-drafts/restore: the agent's Cards
// as they were at the given revisions (kiff/tafs#107, going back to an
// earlier version).
type restoreDraftBody struct {
	AgentID   string `json:"agent_id"`
	Label     string `json:"label"`
	Revisions []struct {
		ID       string `json:"id"`
		Revision int64  `json:"revision"`
	} `json:"revisions"`
}

// restoreDraft submits a revision draft that brings back the agent's
// Cards' terms as they were at the given revisions, read from KIFF's own
// history (kiff/tafs#107). It only waits: the owner confirms it when they
// switch back to the version that ran under those terms.
func (h *MandatesHandler) restoreDraft(w http.ResponseWriter, r *http.Request) {
	id, tenantID, ok := h.identity(w, r)
	if !ok {
		return
	}
	var body restoreDraftBody
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the body must be {agent_id, label?, revisions: [{id, revision}]}: " + err.Error()})
		return
	}
	agentID, err := agents.NormalizeID(body.AgentID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "agent_id: " + err.Error()})
		return
	}
	label := strings.TrimSpace(body.Label)
	if len([]rune(label)) > 100 || len(body.Revisions) == 0 || len(body.Revisions) > maxDraftCards {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "a restore names 1 to 20 Card revisions, and a label of at most 100 characters"})
		return
	}
	current, err := h.store.List(r.Context(), tenantID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "list Cards failed"})
		return
	}
	cards := make([]json.RawMessage, 0, len(body.Revisions))
	for _, want := range body.Revisions {
		i := slices.IndexFunc(current, func(m mandate.Mandate) bool { return m.ID == want.ID })
		if i < 0 {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "no Card " + want.ID + " on the account", "reason": "no_such_card"})
			return
		}
		revs, err := h.store.Revisions(r.Context(), tenantID, want.ID)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "read the Card's revisions failed"})
			return
		}
		j := slices.IndexFunc(revs, func(rv mandate.Revision) bool { return rv.Number == want.Revision })
		if j < 0 {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "Card " + want.ID + " has no revision " + strconv.FormatInt(want.Revision, 10), "reason": "no_such_revision"})
			return
		}
		back := revisionBody(revs[j], current[i])
		// A later version may have ended the Card this one ran under. It stays ended: its terms come back on a Card of their own,
		// beside those in force, compared with them and signed as any change is.
		if !current[i].Active(h.now()) {
			back.ID = cardrules.BackID(agentID, want.ID, want.Revision, func(id string) bool {
				return slices.ContainsFunc(current, func(m mandate.Mandate) bool { return m.ID == id })
			})
		}
		b, _ := json.Marshal(back)
		cards = append(cards, b)
	}
	h.submitDraft(w, r, id, tenantID, agentID, label, cards, false, false, retiring{rest: true})
}

// redraftDraft submits a revision draft's Cards again, as a new draft that
// waits (kiff/tafs#107): for a version whose draft expired, or went stale
// when a Card it revises moved on. They are checked against the Cards as
// they are now, as any draft is.
func (h *MandatesHandler) redraftDraft(w http.ResponseWriter, r *http.Request) {
	id, tenantID, ok := h.identity(w, r)
	if !ok {
		return
	}
	d, err := h.drafts.Get(r.Context(), tenantID, r.PathValue("id"))
	if err != nil {
		writeDraftError(w, err)
		return
	}
	if !d.Revision || (d.Status != agentdrafts.Draft && d.Status != agentdrafts.Failed) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "only a revision draft that is waiting, expired or failed is drafted again"})
		return
	}
	var raw []json.RawMessage
	if err := json.Unmarshal(d.Cards, &raw); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the draft's Cards can't be read"})
		return
	}
	// Drafted again, it's still the draft of the rules its owner agreed.
	r = withJob(withRules(r, keptOf(d)), d.Job)
	// A restore drafted again still retires what the version didn't hold.
	h.submitDraft(w, r, id, tenantID, d.AgentID, d.Label, raw, false, false, retiringOf(d))
}

// revisionBody is a Card's terms at one of its revisions, as a draft's Card
// body: its grants, limits, holder, policy and expiry from the revision;
// what a revision doesn't keep (domain, environment, location, hold
// expiry) from the Card as it is now.
func revisionBody(rv mandate.Revision, cur mandate.Mandate) mandateBody {
	b := mandateBody{ID: rv.MandateID, Subject: rv.Subject, Domain: cur.Domain, Environment: cur.Environment, Location: cur.Location}
	if b.Subject == "" {
		b.Subject = cur.Subject
	}
	if rv.OnExceed != "" {
		b.OnExceed = policyView(rv.OnExceed)
	}
	if !rv.ValidUntil.IsZero() {
		until := rv.ValidUntil
		b.ValidUntil = &until
	}
	for _, g := range rv.Grants {
		gb := mandateGrantBody{Action: g.Action, EntityStates: g.EntityStates, NextSteps: g.NextSteps, Opens: openingsBody(g.Opens), Purchase: purchaseBody(g.Purchase), Kind: g.Kind, KindFrom: g.KindFrom, SaidOf: g.SaidOf}
		for _, l := range g.PerAction {
			gb.PerActionMax = append(gb.PerActionMax, mandatePerActionBody{Quantity: l.Quantity.String(), Max: l.Max})
		}
		if g.Resources != nil {
			gb.Resources = &mandateResourcesBody{Parameter: g.Resources.Parameter, Values: g.Resources.Values}
		}
		b.Grants = append(b.Grants, gb)
	}
	for _, a := range rv.Aggregates {
		b.Aggregates = append(b.Aggregates, aggregateBody(a))
	}
	return b
}

// payCarried says whether prev, the Card in force under a draft Card's id,
// already grants action with no purchase rule: a pay issued directly, which a
// draft that revises the Card keeps as it was. A Card no longer in force
// (revoked or expired) carries nothing: its pay would be new again.
func payCarried(prev mandate.Mandate, action string, now time.Time) bool {
	if prev.ID == "" || !prev.Active(now) {
		return false
	}
	for _, g := range prev.Grants {
		if strings.EqualFold(strings.TrimSpace(g.Action), strings.TrimSpace(action)) && g.Purchase == nil {
			return true
		}
	}
	return false
}

// draftCurrentKeys keeps a draft's Card in force to the keys the apps'
// "Allow this from now on" check reads: it refuses a Card key it doesn't
// know (kiff/tafs vectors/agent-draft-keys.json, over this answer pinned as
// contracts/kiff-agent-draft-from-hold.json). revision and changeable are
// for a Card change, served on the Card's own views; a draft carries them
// only once every app's check reads them.
func draftCurrentKeys(current map[string]any) {
	delete(current, "revision")
	delete(current, "changeable")
}

// errNoAggregate is mandate's refusal of a Card with no total (Validate).
const errNoAggregate = "a mandate with no aggregate bounds nothing"

// errToolsUnclassed answers a gateway Card with no total whose tools KIFF
// hasn't classed yet, their connection not connected. KIFF adds its own count
// only to the kinds of Card its rules give one (mandate.NeedsGuard), which it
// can tell only once it knows what the tools do: so the agent drafts the Card
// again then, and asks the owner for no figure before KIFF has answered it.
const errToolsUnclassed = "tools_unclassed: KIFF doesn't know yet what this Card's tools do, as their connection isn't connected: " +
	"draft it again once it is, when KIFF adds its own count where its rules give one; until KIFF answers that draft, ask the owner for no figure"

// toolsUnclassed says whether body is a gateway Card one of whose tools KIFF
// has no class for yet (gateway.tools records a tool once its connection is
// connected). A record that can't be read says nothing of a tool, so the
// refusal stays as it was.
func (h *MandatesHandler) toolsUnclassed(r *http.Request, tenantID string, body mandateBody) bool {
	if body.Domain != gatewayDomain || len(body.Grants) == 0 {
		return false
	}
	classes, read := h.toolClassesRead(r, tenantID)
	if !read {
		return false
	}
	for _, g := range body.Grants {
		if tc, ok := classes[g.Action]; !ok || tc.Class == "" {
			return true
		}
	}
	return false
}
