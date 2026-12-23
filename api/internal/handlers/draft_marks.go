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
// on its owner's own session. It takes the draft, the version read and suggested, and answers the draft at a new version:
// the one read before is confirmed no more. It confirms nothing.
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
		Version   string      `json:"version"`
		Suggested *[]ruleMark `json:"suggested"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil || body.Version == "" || body.Suggested == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the body is {version, suggested}: the version read, and what was the assistant's idea, an empty list where nothing was"})
		return
	}
	d, err := h.drafts.Get(r.Context(), tenantID, r.PathValue("id"))
	if err != nil {
		writeDraftError(w, err)
		return
	}
	var rules []cardrules.Rule
	_ = json.Unmarshal(d.Rules, &rules)
	if why := marksRefusal(*body.Suggested, rules); why != "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": why})
		return
	}
	raw, _ := json.Marshal(*body.Suggested)
	if d, err = h.drafts.Mark(r.Context(), tenantID, d.ID, body.Version, raw, h.now()); err != nil {
		writeDraftError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h.draftViewFor(r, tenantID, d, nil, h.toolTitles(r, tenantID)))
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
		x.Currency, l.Currency = "", "" // a Card holds the tool's own
		return x == l
	})
}

// markHeld marks what the Cards hold.
func markHeld(held []heldTool, marks markedRules) {
	for i := range held {
		held[i].Suggested = marks.tools[strings.ToLower(held[i].Action)]
		for j := range held[i].Limits {
			held[i].Limits[j].Suggested = marks.has(held[i].Action, held[i].Limits[j].Limit)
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
		held, ok := cardrules.HeldBy(m)
		if !ok || held.Limit == nil || !marks.has(held.Tool, *held.Limit) {
			continue
		}
		for i := range terms {
			if terms[i].card != m.ID || !terms[i].Figure {
				continue
			}
			was := terms[i].Words
			terms[i].Words, terms[i].suggested = w.Suggested(was), true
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
