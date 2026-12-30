package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/cardlines"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
)

// Why an agent's Cards in force have no lines by category: the two are told apart, since asking again helps with the first alone.
const (
	groupsNotRead    = "not_read"    // the account's tools or Cards couldn't be read just now
	groupsNotWorded  = "not_worded"  // KIFF doesn't know one of the tools, or has no words for it, well enough for a line
	groupsNotGateway = "not_gateway" // none of the Cards covers a tool of the gateway's
)

// cardLines answers GET /v1/me/agents/{agent}/card-lines: what an agent may do by all its Cards in force, in the four groups its
// approval was read in and by the same code (drawLines, categoryLinesView, withTerms). It's drawn from what's enforced now, never
// kept from the approval: a tool that asks since its app changed it stands under what asks. Where KIFF can't draw it, it says why
// and draws nothing: never fewer lines and no word.
func (h *MandatesHandler) cardLines(w http.ResponseWriter, r *http.Request) {
	id, tenantID, ok := h.identity(w, r)
	if !ok {
		return
	}
	agent := strings.TrimPrefix(r.PathValue("agent"), "agent://")
	ms, err := h.store.List(r.Context(), tenantID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "list mandates failed"})
		return
	}
	now := h.now()
	var cards []mandate.Mandate
	for _, m := range ms {
		if visibleTo(id, m) && m.Active(now) && (m.HeldBy(agent) || m.HeldBy("agent://"+agent)) {
			cards = append(cards, m)
		}
	}
	out := map[string]any{"agent": agent, "cards": len(cards)}
	if len(cards) > 0 {
		r = h.inAgentsLanguage(r, tenantID, agent)
		use := r.URL.Query().Get("include") == "use"
		lines, limits, says, why := h.inForceGroups(r, tenantID, cards, ms, use)
		if why != "" {
			out["unread"] = why
			if said := wordsIn(replyLanguage(r)).BandUnread(why); said != "" {
				out[unreadWordsKey] = said
			}
		} else {
			out["category_lines"] = lines
			says.into(out, wordsIn(replyLanguage(r)))
		}
		if why == "" && use && limits != nil {
			out["limits"] = limits
		}
	}
	if id.IsVoice() {
		out = withoutTheirs(out, cards...)
	}
	writeJSON(w, http.StatusOK, out)
}

// inForceGroups are the lines by category of cards, one agent's Cards in force, read beside all the account's; or why there are none.
// With use, limits are those Cards' limits too, each with what's used and left of it now and the Card it's on, as GET
// /v1/me/mandates?include=use has them, and with its rest in words: an app that shows both asks once, and shows no limit of a Card it
// has no line of. says is what they come to as a whole.
func (h *MandatesHandler) inForceGroups(r *http.Request, tenantID string, cards, all []mandate.Mandate, use bool) (lines, limits []map[string]any, says inForceSays, why string) {
	drawn, err := h.drawLines(r, tenantID, cards)
	switch {
	case errors.Is(err, cardlines.ErrUnclearUnheld):
		return nil, nil, says, groupsNotWorded
	case err != nil:
		return nil, nil, says, groupsNotRead
	case len(drawn) == 0:
		return nil, nil, says, groupsNotGateway
	}
	classes, read := h.toolClassesRead(r, tenantID)
	if !read {
		return nil, nil, says, groupsNotRead
	}
	stored, err := json.Marshal(drawn)
	if err != nil {
		return nil, nil, says, groupsNotWorded
	}
	ws := wordsIn(replyLanguage(r))
	titles := h.toolTitles(r, tenantID)
	v := map[string]any{}
	lines = categoryLinesView(agentdrafts.D{Lines: stored}, titles, classes, ws, h.now())
	if lines == nil {
		return nil, nil, says, groupsNotWorded
	}
	v["category_lines"] = lines
	// Each Card's own terms, worded as a draft's are, stand in the group of the calls they bound.
	unproved := toolsOf(classes, read)
	unproved.unpaid = h.unpaidFor(tenantID)
	now := h.now()
	names := h.currentDomainNames(r, tenantID)
	unitsOf := map[string][]domain.ActionSpec{}
	shown := make([]map[string]any, 0, len(cards))
	totals := map[string][]map[string]any{}
	beside := mandate.InForceByHolder(all, now)
	var together map[string]*cardLimits
	if use {
		together = h.limitsOf(r.Context(), tenantID, cards, now)
	}
	for i := range cards {
		b, err := json.Marshal(mandateView(withCurrentDomainName(cards[i], names), now))
		var c map[string]any
		if err != nil || json.Unmarshal(b, &c) != nil {
			return nil, nil, says, groupsNotWorded
		}
		// Each amount in its currency, by the Card's own domain, as an approval has it.
		sel := cardDomain(cards[i])
		units, seen := unitsOf[sel]
		if !seen {
			units, _, _ = h.actionsFor(r, tenantID, sel)
			unitsOf[sel] = units
		}
		of := cardUnits(units, cards[i])
		withUnits(jsonObjects(c["aggregates"]), of, ws)
		for _, g := range jsonObjects(c["grants"]) {
			withUnits(jsonObjects(g["per_action_max"]), of, ws)
		}
		withTitles(jsonObjects(c["grants"]), titles)
		askingWhereUnpaid(c, unproved.unpaid)
		withKindFloorsBeside(c, &cards[i], classes, beside(cards[i]), now)
		shown = append(shown, c)
		if !use {
			continue
		}
		left, _ := h.limitLines(r.Context(), tenantID, cards[i], now, ws, together[cards[i].ID])
		withUnits(left, of, ws)
		if sel != "" {
			withUnitGaps(left, units, cards[i], titles)
		}
		for _, l := range left {
			l["card"] = cards[i].ID
		}
		withLeftWords(left, ws)
		if len(left) == len(cards[i].Aggregates) { // each total's own, in the Card's order
			totals[cards[i].ID] = left
		}
		limits = append(limits, left...)
	}
	terms := withLines(shown, unproved, false, ws)
	for _, c := range shown {
		if _, ok := c["lines"]; !ok { // a term with no words is never left out in silence
			return nil, nil, says, groupsNotWorded
		}
	}
	withOfWords(totals, terms)
	says = inForceSays{looks: inAppsOnlyLooks(drawn, cards, classes), none: asksNothing(lines, drawn, terms, cards), ceiling: ceilingAsks(cards)}
	withTerms(v, stored, terms, classes)
	withDoes(shown, drawn)
	asLooks(shown)
	if !withTools(v, drawn, grantedOf(shown, nil), titles, classes, ws) {
		return nil, nil, says, groupsNotWorded
	}
	withHeadings(v, ws)
	lines, _ = v["category_lines"].([]map[string]any)
	return lines, limits, says, ""
}

// doesKey is, on a grant as shown, what its tool does on that Card: the category of KIFF's own line about it. It's beside
// tool_class, which is what KIFF holds the call to and may be stricter (a page that's opened is held as a change, since opening
// an address can act). An app heads its list by this one and decides nothing by it.
const doesKey = "does"

// asLooks shows a grant that names its tool as a look by its app's own mark, while that tool stands as it was read, as a read is
// shown: its class, its floor and what may be picked. Its line says that the tool only looks and runs by itself, and an app that
// draws a tool by those fields said under it that the call can't be undone, or that KIFF guessed. It's for reading alone, once the
// lines are written: what a call is held to is the stored class, which nothing here changes, and a tool that has changed since is
// shown as before. An app that heads a tool by doesKey doesn't need it.
func asLooks(cards []map[string]any) {
	for _, c := range cards {
		for _, g := range jsonObjects(c["grants"]) {
			if (mandate.Grant{Kind: strings.TrimSpace(jsonStr(g["kind"])), SaidOf: jsonStr(g["said_of"])}).LooksByMark() && g["said_stands"] == true && jsonStr(g["tool_class"]) == mandate.ClassIrreversible {
				g["tool_class"], g["kind_floor"] = mandate.ClassRead, mandate.ClassRead
				withKindChoices(g)
			}
		}
	}
}

// withDoes puts what each tool does on cards' grants, from the lines as drawn, so a heading never stands against a line. Where two
// lines speak for a tool, the one of its own kind counts, and not the one about the calls that would let something out. A tool on
// no line has none.
func withDoes(cards []map[string]any, lines []cardlines.Line) {
	does := map[string]string{}
	for _, l := range lines {
		for _, a := range l.Actions {
			if a = strings.ToLower(a); does[a] == "" || does[a] == cardlines.DataOut {
				does[a] = l.Category
			}
		}
	}
	for _, c := range cards {
		for _, g := range jsonObjects(c["grants"]) {
			delete(g, doesKey) // KIFF's to say
			if d := does[strings.ToLower(jsonStr(g["action"]))]; d != "" {
				g[doesKey] = d
			}
		}
	}
}
