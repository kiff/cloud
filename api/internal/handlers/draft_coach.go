package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/contract"
)

// Coach's own tools come with a job's one yes: the job's card has one line for them, opened to each tool with its limit, and
// the confirm that signs the job names, inside the same signed body, the digest of the list as it was drawn. An app that
// can't draw the line never asks for it (?coach=1), sends no digest, and gives Coach nothing.

// coachChangedMsg refuses a yes to a list that isn't the one KIFF would give now: never taken as a yes to the job alone.
const coachChangedMsg = "the tools for Coach on this card changed since you read them; open it again"

// WithMandatesCoachTools has a job's card offer Coach's own tools too: only where KIFF knows where they are.
func WithMandatesCoachTools(on bool) MandatesOption {
	return func(h *MandatesHandler) { h.coachTools = on }
}

// coachOffered are the tools of Coach's own that a yes to d would give too: nil where there's no offer. It's for a new job,
// whatever its tools, on an account that has given Coach none of them, read by somebody who may connect tools there and confirm it.
func (h *MandatesHandler) coachOffered(r *http.Request, tenantID string, d agentdrafts.D) []contract.CoachGiven {
	id, err := auth.IdentityFrom(r.Context())
	if err != nil || !h.coachTools || id.APIKey || id.AgentID != "" || id.IsVoice() || !mayConfirm(id) || !can(id, membership.CapToolsConnect) ||
		d.Status != agentdrafts.Draft || d.Revision || d.AgentID == auth.SetupAgentID || !h.now().Before(d.ExpiresAt) {
		return nil
	}
	given := contract.CoachWithJob()
	actions, _, err := h.actionsFor(r, tenantID, gatewayDomain)
	if err != nil && !errors.Is(err, domain.ErrDomainNotFound) { // with no tool at all yet, it has none of Coach's
		return nil
	}
	// Any of Coach's own, and not these alone: its tools are given somewhere already, and stay there.
	if slices.ContainsFunc(actions, func(a domain.ActionSpec) bool { _, own := contract.CoachListed(strings.ToLower(a.Name)); return own }) {
		return nil
	}
	// One yes at a time: none while another waits to be carried out, and none on a card made before one was. What its person
	// took away since would come back by a card they'd read before.
	if _, waits, err := coachPending(r.Context(), h.drafts, tenantID); err != nil || len(waits) > 0 {
		return nil
	}
	if since, err := h.drafts.CoachGivenSince(r.Context(), tenantID, d.CreatedAt); err != nil || since {
		return nil
	}
	return given
}

// coachView is the offer as a person reads it, or nil: the one line, each tool under what happens when Coach uses it, and the
// digest that a yes to it names. In a language that has no words for it there's none, since nobody signs what they can't read.
func (h *MandatesHandler) coachView(r *http.Request, tenantID string, d agentdrafts.D) map[string]any {
	given := h.coachOffered(r, tenantID, d)
	wd := wordsIn(replyLanguage(r))
	said, ok := wd.CoachTools()
	if len(given) == 0 || !ok {
		return nil
	}
	ahead, asks := []map[string]any{}, []map[string]any{}
	for _, g := range given {
		t := said.Tools[g.Tool]
		if t.Name == "" || t.Does == "" {
			return nil
		}
		row := map[string]any{"tool": g.Tool, "name": t.Name, "does": t.Does}
		if g.Asks() {
			asks = append(asks, row)
			continue
		}
		// limit is the two in words, on the line that's signed: an app draws it, and words neither itself.
		row["a_day"], row["past"], row["limit"] = g.ADay, g.Past, cardwords.CallsADay(g.ADay, g.Past == "asks", wd)
		ahead = append(ahead, row)
	}
	offer := map[string]any{"digest": contract.CoachDigest(given), "line": said.Line, "goes_ahead": ahead, "asks_first": asks}
	if said.Each != "" {
		offer["each"] = said.Each
	}
	return offer
}

// coachSigned is what a confirm that names digest gives Coach, or the refusal to answer with. Asked before anything is issued.
func (h *MandatesHandler) coachSigned(r *http.Request, tenantID, draftID, digest string) ([]contract.CoachGiven, int, map[string]string) {
	if digest == "" {
		return nil, 0, nil
	}
	if !criticallySigned(r) {
		return nil, http.StatusForbidden, map[string]string{"error": "Coach's tools are given with the approval key, in the confirm it signs", "reason": "critical_key_required"}
	}
	d, err := h.drafts.Get(r.Context(), tenantID, draftID)
	if err != nil {
		return nil, draftStatus(err), draftError(draftMessage(err))
	}
	// A confirm sent again after its answer was lost, or too late, hears of the draft and not of Coach.
	switch {
	case d.Status != agentdrafts.Draft:
		err = agentdrafts.ErrState
	case !h.now().Before(d.ExpiresAt):
		err = agentdrafts.ErrExpired
	}
	if err != nil {
		return nil, draftStatus(err), draftError(draftMessage(err))
	}
	given := h.coachOffered(r, tenantID, d)
	if len(given) == 0 || contract.CoachDigest(given) != digest {
		return nil, http.StatusConflict, map[string]string{"error": coachChangedMsg, "reason": "coach_changed"}
	}
	return given, 0, nil
}

// coachPending is what the account's newest yes gave Coach and isn't carried out yet: none where nothing waits.
func coachPending(ctx context.Context, drafts agentdrafts.Store, tenantID string) (agentdrafts.D, []contract.CoachGiven, error) {
	d, err := drafts.CoachPending(ctx, tenantID)
	if errors.Is(err, agentdrafts.ErrNotFound) {
		return agentdrafts.D{}, nil, nil
	}
	var given []contract.CoachGiven
	if err == nil {
		err = json.Unmarshal(d.CoachGiven, &given)
	}
	// One that left KIFF's list since is connected by nobody, and doesn't keep the others waiting.
	given = slices.DeleteFunc(given, func(g contract.CoachGiven) bool { _, listed := contract.CoachListed(g.Tool); return !listed })
	return d, given, err
}

// CoachSigned are the names of the tools a signed yes gave Coach on an account, until that yes is carried out: what may be
// connected with no other signature (CoachGrantHandler, and the gateway's POST /v1/connections/coach).
func CoachSigned(drafts agentdrafts.Store) func(ctx context.Context, tenantID string) ([]string, error) {
	return func(ctx context.Context, tenantID string) ([]string, error) {
		_, given, err := coachPending(ctx, drafts, tenantID)
		names := make([]string, len(given))
		for i, g := range given {
			names[i] = g.Tool
		}
		return names, err
	}
}

// coachGivenRoute serves GET /v1/me/coach-given {tools}: CoachSigned, for the gateway.
func (h *MandatesHandler) coachGivenRoute(w http.ResponseWriter, r *http.Request) {
	_, tenantID, ok := h.identity(w, r)
	if !ok {
		return
	}
	names, err := CoachSigned(h.drafts)(r.Context(), tenantID)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "what was given couldn't be read"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tools": names})
}

// coachCardsRoute serves POST /v1/me/coach-given/cards: the Cards for the tools a job's yes gave Coach, on the terms its
// person was shown, once those tools are connected. It takes no term and no tool: they're the ones KIFF kept. Sent again it
// issues what's left. A Card the account has already by one of those ids, in force or ended, stays as it is.
func (h *MandatesHandler) coachCardsRoute(w http.ResponseWriter, r *http.Request) {
	id, tenantID, ok := h.identity(w, r)
	if !ok {
		return
	}
	if id.ViewOnly() {
		writeJSON(w, http.StatusForbidden, auth.ViewOnlyRefusal())
		return
	}
	if id.APIKey || id.AgentID != "" || !mayConfirm(id) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Coach's Cards are issued on the session of somebody who may issue Cards and mint keys"})
		return
	}
	fail := func(what string, err error) {
		h.logger.ErrorContext(r.Context(), "coach's Cards: "+what, slog.String("tenant", tenantID), slog.String("err", err.Error()))
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Coach's Cards couldn't be issued now; send this again"})
	}
	d, given, err := coachPending(r.Context(), h.drafts, tenantID)
	if err != nil {
		fail("what was given", err)
		return
	}
	issued := []string{}
	if len(given) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"issued": issued})
		return
	}
	actions, _, err := h.actionsFor(r, tenantID, gatewayDomain)
	if err != nil && !errors.Is(err, domain.ErrDomainNotFound) {
		fail("the account's tools", err)
		return
	}
	for _, g := range given {
		if !slices.ContainsFunc(actions, func(a domain.ActionSpec) bool { return strings.EqualFold(a.Name, g.Tool) }) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": g.Tool + " isn't connected yet: connect Coach's tools first", "reason": "coach_not_connected"})
			return
		}
	}
	has, err := h.store.List(r.Context(), tenantID)
	if err != nil {
		fail("the account's Cards", err)
		return
	}
	// Without its class, a tool whose calls are closed until its Card opens them would be refused for good, and not asked.
	classes, read := h.toolClassesRead(r, tenantID)
	if !read {
		fail("the tools' classes", errors.New("unreadable"))
		return
	}
	if cards := coachCards(given, has, classes); len(cards) > 0 {
		plan, status, msg := h.draftCards(r, tenantID, auth.SetupAgentID, cards, false, retiring{})
		if status != 0 {
			writeJSON(w, status, draftError("Coach's Cards couldn't be issued: "+msg))
			return
		}
		for i := range plan.cards {
			plan.cards[i].DraftID = d.ID // the yes that gave them
			issued = append(issued, plan.cards[i].ID)
		}
		if err := h.store.IssueAll(r.Context(), plan.cards, d.ConfirmedBy, nil, nil, h.now()); err != nil {
			fail("issue", err)
			return
		}
		h.ensureNamedHolder(r, tenantID, auth.SetupAgentID, "Coach", d.ConfirmedBy)
	}
	if err := h.drafts.CoachDone(r.Context(), tenantID, d.ID, h.now()); err != nil {
		fail("done", err)
		return
	}
	h.logger.InfoContext(r.Context(), "coach's tools given with a job", slog.String("event", "coach_tools_given"), slog.String("tenant", tenantID), slog.Any("cards", issued))
	writeJSON(w, http.StatusOK, map[string]any{"issued": issued})
}

// coachCards are the Cards that hold given on its terms, one for each Card it names, without those the account has. Where each
// call asks, one whose calls are closed is opened for that, as any draft's is (draftOpenings): its person read that it asks.
func coachCards(given []contract.CoachGiven, has []mandate.Mandate, classes map[string]tooloutcome.ToolClass) []json.RawMessage {
	var out []json.RawMessage
	for i, g := range given {
		if slices.ContainsFunc(given[:i], func(o contract.CoachGiven) bool { return o.Card == g.Card }) || slices.ContainsFunc(has, func(m mandate.Mandate) bool { return m.ID == g.Card }) {
			continue
		}
		var grants []contract.CardGrant
		for _, o := range given[i:] {
			if o.Card == g.Card {
				grants = append(grants, contract.CardGrant{Action: o.Tool})
			}
		}
		past := map[string]string{"asks": "owner", "refused": "refuse"}[g.Past]
		card, _ := json.Marshal(map[string]any{"id": g.Card, "subject": auth.SetupAgentID, "domain": gatewayDomain, "grants": grants, "on_exceed": past,
			"aggregates": []map[string]any{{"quantity": "count", "limit": g.ADay, "window": string(mandate.WindowCalendarDay)}}})
		if g.Asks() {
			var body mandateBody
			if json.Unmarshal(card, &body) == nil && draftOpenings(&body, classes) {
				card, _ = json.Marshal(body)
			}
		}
		out = append(out, card)
	}
	return out
}
