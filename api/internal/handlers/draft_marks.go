package handlers

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/cardrules"
	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
	"github.com/kiff/cloud/contract"
)

// ruleMark is one thing of a draft's rules that was the assistant's idea and not its owner's: a tool, or one of its limits
// by its place in the rule. Its owner reads it so before they sign, and once signed it's theirs: nothing is enforced by it.
type ruleMark struct {
	Tool  string `json:"tool"`
	On    string `json:"on,omitempty"`
	Limit *int   `json:"limit,omitempty"`
}

// errUnmarked refuses to confirm, or try, a draft of rules before that's said.
const errUnmarked = "this draft doesn't say yet which of its rules were the assistant's idea; complete it first (POST …/complete)"

// marksRefusal is why marks can't be said of rules, or "".
func marksRefusal(marks []ruleMark, rules []cardrules.Rule) string {
	seen := map[string]bool{}
	for _, m := range marks {
		i := slices.IndexFunc(rules, func(r cardrules.Rule) bool { return r.Tool == m.Tool && r.On == m.On })
		if i < 0 {
			return "no rule is for " + strconv.Quote(m.Tool)
		}
		key := m.Tool + "\x00" + m.On
		if m.Limit != nil {
			if *m.Limit < 0 || *m.Limit >= len(rules[i].Limits) {
				return "the rule for " + strconv.Quote(m.Tool) + " has no limit " + strconv.Itoa(*m.Limit)
			}
			key += "\x00" + strconv.Itoa(*m.Limit)
		}
		if seen[key] {
			return "suggested names " + strconv.Quote(m.Tool) + " twice for the same thing"
		}
		seen[key] = true
	}
	return ""
}

// completeDraft serves POST /v1/me/agent-drafts/{id}/complete: what a draft of rules can't say from its agent's key, said
// on its owner's own session. It takes the draft, the version read, suggested, and deliver_to where it buys, and answers the
// draft at a new version: the one read before is confirmed no more. It confirms nothing.
func (h *MandatesHandler) completeDraft(w http.ResponseWriter, r *http.Request) {
	id, tenantID, ok := h.identity(w, r)
	if !ok {
		return
	}
	if !mayConfirm(id) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "only one who may confirm a draft completes it"})
		return
	}
	var body struct {
		Version   string                `json:"version"`
		Suggested *[]ruleMark           `json:"suggested"`
		DeliverTo *contract.CardAddress `json:"deliver_to"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil || body.Version == "" || body.Suggested == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the body is {version, suggested, deliver_to}: the version read, what was the assistant's idea, an empty list where nothing was, and where a draft that buys has it delivered"})
		return
	}
	d, err := h.drafts.Get(r.Context(), tenantID, r.PathValue("id"))
	if err != nil {
		writeDraftError(w, err)
		return
	}
	// Its state first: one that's answered, or another version, is said so, and never "try again".
	if err := agentdrafts.Markable(d, body.Version, h.now()); err != nil {
		writeDraftError(w, err)
		return
	}
	var rules []cardrules.Rule
	_ = json.Unmarshal(d.Rules, &rules)
	if why := marksRefusal(*body.Suggested, rules); why != "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": why})
		return
	}
	cards, why := deliveredTo(d.Cards, body.DeliverTo)
	if why != "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": why})
		return
	}
	raw, _ := json.Marshal(*body.Suggested)
	if refusal := h.marksUnheld(r, tenantID, d.Marked(raw, cards)); refusal != nil {
		writeJSON(w, refusal.status, refusal.body)
		return
	}
	if d, err = h.drafts.Mark(r.Context(), tenantID, d.ID, body.Version, raw, cards, h.now()); err != nil {
		writeDraftError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h.draftViewFor(r, tenantID, d, nil, h.toolTitles(r, tenantID)))
}

// marksUnheld refuses marks of d that none of its Cards holds, each named: taken, they'd be shown nowhere, and the figure
// read as its owner's own. One is a limit that asks on a tool whose every call asks already, which no Card needs; said
// again without it, the rest are taken. Nil where each is held.
func (h *MandatesHandler) marksUnheld(r *http.Request, tenantID string, d agentdrafts.D) *rulesRefusal {
	var marks []ruleMark
	if err := json.Unmarshal(d.Suggested, &marks); err != nil {
		return refuseRules(http.StatusBadRequest, "suggested_unread", err.Error())
	}
	if len(marks) == 0 {
		return nil
	}
	held, ok := h.draftViewFor(r, tenantID, d, nil, h.toolTitles(r, tenantID))["holds"].([]heldTool)
	if !ok {
		return refuseRules(http.StatusServiceUnavailable, "holds_unread", "KIFF couldn't read what these Cards hold; try again")
	}
	var unheld []ruleMark
	var names []string
	for _, m := range marks {
		one := d
		one.Suggested, _ = json.Marshal([]ruleMark{m})
		of := marksOf(one)
		shown := func(action string, limits []cardrules.Limit) bool {
			i := slices.IndexFunc(held, func(t heldTool) bool { return strings.EqualFold(t.Action, action) })
			return i >= 0 && !slices.ContainsFunc(limits, func(l cardrules.Limit) bool {
				return !slices.ContainsFunc(held[i].Limits, func(x heldLimit) bool { return sameFigure(x.Limit, l) })
			})
		}
		ok := len(of.tools)+len(of.limits) > 0
		for action := range of.tools {
			ok = ok && shown(action, nil)
		}
		for action, limits := range of.limits {
			ok = ok && shown(action, limits)
		}
		if !ok {
			name := m.Tool
			if m.Limit != nil {
				name += "'s limit " + strconv.Itoa(*m.Limit)
			}
			unheld, names = append(unheld, m), append(names, name)
		}
	}
	if len(unheld) == 0 {
		return nil
	}
	return &rulesRefusal{status: http.StatusUnprocessableEntity, body: map[string]any{"error": "suggested_not_held", "unheld": unheld,
		"message": "no Card of this draft holds " + strings.Join(names, ", ") + ", so nothing its owner reads could say whose idea it was; say the others again without it"}}
}

// sameFigure says whether a, a rule's limit, and b, one read from a Card, are the same: a Card holds the tool's own currency.
func sameFigure(a, b cardrules.Limit) bool {
	return a.Of == b.Of && a.Most == b.Most && a.Window == b.Window && a.Past == b.Past && a.Per == b.Per
}

// markedRules is what a draft's marks say of the account's own tools: the tools, and the limits, that were the assistant's idea.
type markedRules struct {
	tools  map[string]bool // by action, lowercase
	limits map[string][]cardrules.Limit
}

// marksOf reads d's marks through the tools each of its rules is for.
func marksOf(d agentdrafts.D) markedRules {
	out := markedRules{tools: map[string]bool{}, limits: map[string][]cardrules.Limit{}}
	var marks []ruleMark
	var rules []cardrules.Rule
	var actions []cardrules.Action
	if d.Suggested == nil || json.Unmarshal(d.Suggested, &marks) != nil || json.Unmarshal(d.Rules, &rules) != nil || json.Unmarshal(d.RuleActions, &actions) != nil {
		return out
	}
	for _, m := range marks {
		for _, a := range actions {
			if a.Tool != m.Tool || m.On != "" && a.On != m.On {
				continue
			}
			action := strings.ToLower(a.Action)
			if m.Limit == nil {
				out.tools[action] = true
				continue
			}
			for _, r := range rules {
				if r.Tool == m.Tool && r.On == m.On && *m.Limit < len(r.Limits) {
					out.limits[action] = append(out.limits[action], r.Limits[*m.Limit])
				}
			}
		}
	}
	return out
}

// has says whether l, a figure of action read from a Card, is one of the marked ones.
func (m markedRules) has(action string, l cardrules.Limit) bool {
	return slices.ContainsFunc(m.limits[strings.ToLower(action)], func(x cardrules.Limit) bool {
		return sameFigure(x, l)
	})
}

// hasAny is has for a limit that counts several tools: the mark is under the one whose rule says it.
func (m markedRules) hasAny(actions []string, l cardrules.Limit) bool {
	return slices.ContainsFunc(actions, func(a string) bool { return m.has(a, l) })
}

// markHeld marks what the Cards hold.
func markHeld(held []heldTool, marks markedRules) {
	for i := range held {
		held[i].Suggested = marks.tools[strings.ToLower(held[i].Action)]
		for j := range held[i].Limits {
			held[i].Limits[j].Suggested = marks.hasAny(append([]string{held[i].Action}, held[i].Limits[j].With...), held[i].Limits[j].Limit)
		}
	}
}

// nameTotals writes, on each total that counts several tools together, which ones: read apart from its Card, "€410 in total a
// day" is of nobody knows what. shown is the Cards as they're drawn, whose own lines list their tools already, and signed the
// names the draft's version holds.
func nameTotals(terms []cardTerm, shown []map[string]any, cards []mandate.Mandate, signed []agentdrafts.ToolName, w *words.Words) {
	for _, m := range cards {
		holds, ok := cardrules.HeldBy(m)
		if !ok || len(m.Grants) < 2 {
			continue
		}
		var names []string
		for _, c := range shown {
			if jsonStr(c["id"]) != m.ID {
				continue
			}
			for _, g := range jsonObjects(c["grants"]) {
				action := jsonStr(g["action"])
				// The name its version holds, cleaned as every name from outside is on a line.
				name := toolNamed(action, jsonStr(g["title"]))
				if i := slices.IndexFunc(signed, func(t agentdrafts.ToolName) bool { return strings.EqualFold(t.Action, action) }); i >= 0 {
					name = signed[i].Name
				}
				if slices.Contains(names, name) {
					name += " · " + toolSlugNamed(action) // as the Card's own lines tell two apart
				}
				names = append(names, name)
			}
		}
		totals := 0
		for _, held := range holds {
			if held.Limit != nil && len(held.Tools) > 1 {
				totals++
			}
		}
		// The totals' lines are the last of its lines with a figure (markTerms).
		for i := len(terms) - 1; i >= 0 && totals > 0; i-- {
			if terms[i].card != m.ID || !terms[i].Figure {
				continue
			}
			totals--
			of := strings.Join(names, w.ListSep) + w.LabelSep
			if terms[i].suggested {
				terms[i].Words = w.Suggested(of + terms[i].plain)
			} else {
				terms[i].Words = of + terms[i].Words
			}
		}
	}
}

// markTerms writes, into the lines its owner reads, which figures and tools of d were the assistant's idea: a marked
// figure's line says so, on its Card too, and a marked tool with no figure marked of its own has a line that does.
func markTerms(terms []cardTerm, shown []map[string]any, cards []mandate.Mandate, d agentdrafts.D, w *words.Words) []cardTerm {
	marks := marksOf(d)
	if len(marks.tools) == 0 && len(marks.limits) == 0 {
		return terms
	}
	for _, m := range cards {
		holds, ok := cardrules.HeldBy(m)
		if !ok {
			continue
		}
		if holds[0].Buys != nil {
			terms = append(terms, marks.ofBuying(holds[0], m.ID, w)...)
			continue
		}
		// Its lines with a figure are its tool's own, which says each figure for one call, and then one for each total, in
		// the order they're on the Card. The tool's own takes a mark of any figure it says, so none goes unsaid.
		var figures []int
		for i := range terms {
			if terms[i].card == m.ID && terms[i].Figure {
				figures = append(figures, i)
			}
		}
		each := map[string]bool{} // by tool
		var totals []bool
		for _, held := range holds {
			switch {
			case held.Limit == nil:
			case held.Limit.Window == cardrules.Each:
				each[strings.ToLower(held.Tool)] = each[strings.ToLower(held.Tool)] || marks.has(held.Tool, *held.Limit)
			default:
				totals = append(totals, marks.hasAny(held.Tools, *held.Limit))
			}
		}
		for n, i := range figures {
			marked := slices.Contains(totals, true)
			if at := n - (len(figures) - len(totals)); at >= 0 {
				marked = totals[at]
			} else if of, ok := each[strings.ToLower(terms[i].Action)]; ok {
				marked = of
			}
			if !marked {
				continue
			}
			was := terms[i].Words
			terms[i].Words, terms[i].suggested, terms[i].plain = w.Suggested(was), true, was
			for _, c := range shown {
				if lines, ok := c["lines"].([]string); ok && jsonStr(c["id"]) == m.ID {
					if at := slices.Index(lines, was); at >= 0 {
						lines[at] = terms[i].Words
					}
				}
			}
		}
	}
	said := map[string]bool{}
	for _, c := range shown {
		for _, g := range jsonObjects(c["grants"]) {
			action := jsonStr(g["action"])
			if key := strings.ToLower(action); marks.tools[key] && !said[key] {
				said[key] = true
				terms = append(terms, cardTerm{Said: cardwords.Said{Words: w.Suggested(cardwords.Name(action, jsonStr(g["title"]))), Action: action}, card: jsonStr(c["id"]), suggested: true})
			}
		}
	}
	return terms
}
