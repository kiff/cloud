package handlers

import (
	"cmp"
	"encoding/json"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/cardlines"
	"github.com/kiff/cloud/api/internal/cardrules"
	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
	"github.com/kiff/cloud/contract"
)

// ruleMark is one thing of a draft's rules that was the assistant's idea and not its owner's: a tool, or one of its limits
// by its place in the rule. A limit with Words is its owner's own, said in words and in no figure ("three times a day"):
// they're those words as they typed them, and stand beside the limit, for the one who can judge whether it says the same.
// Its owner reads it so before they sign, and once signed it's theirs: nothing is enforced by it.
type ruleMark struct {
	Tool  string `json:"tool"`
	On    string `json:"on,omitempty"`
	Limit *int   `json:"limit,omitempty"`
	Words string `json:"words,omitempty"`
	// Kinds says that the kinds of shop a purchase may be at were the assistant's: a Card that buys names some, so where its owner
	// said none, the assistant picked them.
	Kinds bool `json:"kinds,omitempty"`
	// Kind is one kind of shop its owner named, by its code on the rule, with Words, what they typed for it: a quote says that
	// they said it, and not which kind they meant, so they read the two side by side before they sign.
	Kind string `json:"kind,omitempty"`
	// For is the rule's tool that this one was chosen for: a refund, for the look that finds its payment. Its line says that it's
	// needed for what its owner asked, and only where that's so by what KIFF knows itself (needed); else it's an idea like any other.
	For *cardrules.Other `json:"for,omitempty"`
}

// maxQuote is how much of what somebody typed stands beside a limit.
const maxQuote = 120

// errUnmarked refuses to confirm, or try, a draft of rules before that's said.
const errUnmarked = "this draft doesn't say yet which of its rules were the assistant's idea; complete it first (POST …/complete)"

// marksRefusal is why marks can't be said of rules, or "".
func marksRefusal(marks []ruleMark, rules []cardrules.Rule) string {
	seen, named := map[string]bool{}, map[string]int{}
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
		if m.Kinds {
			if rules[i].Purchase == nil || m.Limit != nil || m.Words != "" {
				return "kinds is of a rule that buys, and goes with no limit or words"
			}
			key += "\x00kinds"
		}
		if m.Kind != "" {
			if p := rules[i].Purchase; p == nil || !slices.Contains(p.Categories, m.Kind) || m.Limit != nil || m.Kinds || m.Words == "" {
				return "kind is a kind of shop on the rule of a purchase, and goes with the words its owner named it in, and with no limit or kinds"
			}
			key += "\x00" + m.Kind
		}
		if m.For != nil {
			if m.Limit != nil || m.Words != "" || m.Kinds || m.Kind != "" {
				return "for is of a tool, and goes with no limit, words or kinds of shop"
			}
			if m.For.Tool == m.Tool && m.For.On == m.On || !slices.ContainsFunc(rules, func(r cardrules.Rule) bool { return r.Tool == m.For.Tool && r.On == m.For.On }) {
				return strconv.Quote(m.Tool) + " is said to be for " + strconv.Quote(m.For.Tool) + ", and no other rule is for that"
			}
		}
		if seen[key] {
			return "suggested names " + strconv.Quote(m.Tool) + " twice for the same thing"
		}
		seen[key] = true
		if m.Kind != "" {
			named[m.Tool+"\x00"+m.On]++
		}
		if m.Words != "" && (m.Limit == nil && m.Kind == "" || utf8.RuneCountInString(m.Words) > maxQuote || words.Of(words.EN).SaidInWords(m.Words, "x") == "") {
			return "words go with a limit or a kind of shop, at most " + strconv.Itoa(maxQuote) + " characters of what its owner typed"
		}
	}
	// One left without its owner's words would read as theirs beside the others.
	for _, r := range rules {
		key := r.Tool + "\x00" + r.On
		if n := named[key]; n > 0 && (n != len(r.Purchase.Categories) || seen[key+"\x00kinds"]) {
			return "either each kind of shop on the rule for " + strconv.Quote(r.Tool) + " goes with the words its owner named it in, or kinds says that they were the assistant's"
		}
	}
	return ""
}

// staysMarked is why marks can't be said of a change's draft, or "": what its owner signed before is theirs, whoever had the idea
// then, and nobody says anew whose it was. A mark with their words is taken there too: it says what they typed, and they may well
// name an old figure beside the new one.
func staysMarked(marks []ruleMark, actions []cardrules.Action) string {
	for _, m := range marks {
		if m.Words != "" {
			continue
		}
		for _, a := range actions {
			if a.Stays == nil || !a.Stays.Kept || a.Tool != m.Tool || m.On != "" && a.On != m.On {
				continue
			}
			if m.Limit == nil && a.Stays.EachCall || m.Limit != nil && slices.Contains(a.Stays.Limits, *m.Limit) {
				return "what's marked on " + strconv.Quote(m.Tool) + " stays as its owner signed it, so whose idea it was isn't said again: mark what the change puts, and nothing else"
			}
		}
	}
	return ""
}

// errOpenedByAnother: a look at somebody else's record that the assistant would open.
const errOpenedByAnother = "opened_by_its_owner"

// lookSuggested is why marks can't be said of these rules' looks, or "": one at somebody else's pay, ids, bank or health runs
// where its owner opened it, and never as the assistant's idea. It may say why it's needed, and lets it ask till then.
func lookSuggested(marks []ruleMark, rules []cardrules.Rule, actions []cardrules.Action, classes map[string]tooloutcome.ToolClass) string {
	for _, m := range marks {
		if m.Limit != nil || m.Kinds || m.Kind != "" {
			continue
		}
		for _, r := range rules {
			for _, a := range actions {
				if r.Tool != m.Tool || r.On != m.On || a.Tool != r.Tool || r.On != "" && a.On != r.On {
					continue
				}
				if tc, _ := toolClassOf(classes, a.Action); cardrules.OpensLook(r, tc) != "" {
					return strconv.Quote(m.Tool) + " reads somebody else's record (" + strings.ReplaceAll(tc.About(), " ", ", ") +
						"), so it isn't an idea of the assistant's that it runs: its rule asks before each call, until its owner says that it may go by itself"
				}
			}
		}
	}
	return ""
}

// completeDraft serves POST /v1/me/agent-drafts/{id}/complete: what a draft of rules can't say from its agent's key, said
// on its owner's own session. It takes the draft, the version read, suggested, deliver_to where it buys, and time_zone, where
// its person is, chat_lang (chat_language.go), and starts, when its taf works, and answers the draft at a new version: the one read before is confirmed no more. It confirms nothing.
// A draft with no rules, or one made again with its marks, takes it for its hours and its chat's language alone, each once: it
// needs nothing said, and may be confirmed without.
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
		TimeZone  string                `json:"time_zone"`
		// ChatLang is the language they were answered in where the draft was made (readerSaid).
		ChatLang string `json:"chat_lang"`
		// Starts is when its taf works (draft_starts.go).
		Starts *agentdrafts.Starts `json:"starts"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil || body.Version == "" || body.Suggested == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the body is {version, suggested, deliver_to, time_zone, chat_lang, starts}: the version read, what was the assistant's idea (an empty list where nothing was), where a draft that buys has it delivered, and its person's time zone"})
		return
	}
	if refusal := startsRefusal(body.Starts, h.now()); refusal != nil {
		writeJSON(w, refusal.status, refusal.body)
		return
	}
	d, err := h.drafts.Get(r.Context(), tenantID, r.PathValue("id"))
	if err != nil {
		writeDraftError(w, err)
		return
	}
	// It allows nothing, so what it checks and what it answers are drawn from one reading of the account, as a preview's are.
	r = withAccountRead(r)
	// Its state first: one that's answered, or another version, is said so, and never "try again".
	reader := readerSaid(id, body.ChatLang)
	if err := agentdrafts.Markable(d, body.Version, body.Starts, reader, h.now()); err != nil {
		writeDraftError(w, err)
		return
	}
	if len(d.Connects) > 0 || d.Revision {
		read := h.draftViewFor(r, tenantID, d, nil, h.toolTitles(r, tenantID))
		if h.connectsUnread(d, read) {
			writeJSON(w, http.StatusConflict, draftError(errConnectsUnworded))
			return
		}
		if h.refuseUnreadChange(w, d, read) {
			return
		}
	}
	var rules []cardrules.Rule
	_ = json.Unmarshal(d.Rules, &rules)
	var ruled []cardrules.Action
	_ = json.Unmarshal(d.RuleActions, &ruled)
	if why := cmp.Or(marksRefusal(*body.Suggested, rules), staysMarked(*body.Suggested, ruled)); why != "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": why})
		return
	}
	classes, read := h.toolClassesRead(r, tenantID)
	if !read {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "tools_unread", "message": "KIFF couldn't read what these tools do; try again"})
		return
	}
	if why := lookSuggested(*body.Suggested, rules, ruled, classes); why != "" {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": errOpenedByAnother, "message": why})
		return
	}
	cards, why := deliveredTo(d.Cards, body.DeliverTo)
	if why != "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": why})
		return
	}
	if slices.Contains(missingOf(d), "deliver_to") {
		stands, err := h.allStand(r, tenantID, d, cards)
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "cards_unread", "message": "the account's Cards could not be read; try again"})
			return
		}
		if stands {
			writeJSON(w, http.StatusConflict, map[string]string{"error": errNothingToSign, "message": "it's delivered there already, and nothing else changes; discard this draft"})
			return
		}
	}
	zone, refusal := h.newCardsZone(r, tenantID, body.TimeZone)
	if refusal != nil {
		writeJSON(w, refusal.status, refusal.body)
		return
	}
	delivered := cards
	if delivered == nil {
		delivered = d.Cards
	}
	if counted := countedIn(delivered, zone); counted != nil && d.Unmarked() {
		cards = counted
	}
	raw, _ := json.Marshal(*body.Suggested)
	if !d.Unmarked() {
		// Its marks, its address and its days were said before, and stand: this says its hours alone, or the language of its chat.
		var before []ruleMark
		_ = json.Unmarshal(d.Suggested, &before)
		if len(*body.Suggested) > 0 && !reflect.DeepEqual(*body.Suggested, before) {
			writeDraftError(w, agentdrafts.ErrState)
			return
		}
		raw, cards = nil, nil
	}
	marked := d.Marked(raw, cards, body.Starts)
	if body.Starts != nil && h.draftViewFor(r, tenantID, marked, nil, h.toolTitles(r, tenantID))["category_lines"] == nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": errStartsUnworded})
		return
	}
	if refusal := h.marksUnheld(r, tenantID, marked); refusal != nil {
		writeJSON(w, refusal.status, refusal.body)
		return
	}
	if d, err = h.drafts.Mark(r.Context(), tenantID, d.ID, body.Version, raw, cards, body.Starts, reader, h.now()); err != nil {
		writeDraftError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h.draftViewFor(r, tenantID, d, nil, h.toolTitles(r, tenantID)))
}

// marksUnheld refuses marks of d that none of its Cards holds, each named: taken, they'd be shown nowhere, and the figure
// read as its owner's own. One is a limit that asks on a tool whose every call asks already, which no Card needs; said
// again without it, the rest are taken. Nil where each is held.
func (h *MandatesHandler) marksUnheld(r *http.Request, tenantID string, d agentdrafts.D) *rulesRefusal {
	if d.Suggested == nil {
		return nil // a draft with no rules
	}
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
		shown := func(action string, limits []markedLimit) bool {
			i := slices.IndexFunc(held, func(t heldTool) bool { return strings.EqualFold(t.Action, action) })
			return i >= 0 && !slices.ContainsFunc(limits, func(l markedLimit) bool {
				return !slices.ContainsFunc(held[i].Limits, func(x heldLimit) bool {
					return sameFigure(x.Limit, l.Limit) && slices.Equal(l.tools, countedTools(append([]string{action}, x.With...)...))
				})
			})
		}
		ok := len(of.tools)+len(of.limits)+len(of.kinds)+len(of.named) > 0
		for action := range of.tools {
			ok = ok && shown(action, nil)
		}
		for action := range of.kinds {
			ok = ok && shown(action, nil)
		}
		for action := range of.named {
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

// markedRules is what a draft's marks say of the account's own tools: the tools that were the assistant's idea, and the limits
// that were, or that their owner said in words.
type markedRules struct {
	tools  map[string]bool              // by action, lowercase
	needs  map[string][]string          // of those, by action, the tools its owner asked for that it was chosen for
	kinds  map[string]bool              // the tools that buy, by action, whose kinds of shop were its idea
	named  map[string]map[string]string // the tools that buy, by action, with what its owner typed for each kind of shop, by its code
	limits map[string][]markedLimit
}

// markedLimit is one, with the tools it counts, lowercase and in order: two limits of one figure may differ in those alone,
// a tool's own and one it shares.
type markedLimit struct {
	cardrules.Limit
	tools []string
	mark  figureMark
}

// countedTools are tools as a limit's are compared.
func countedTools(tools ...string) []string {
	out := make([]string, len(tools))
	for i, t := range tools {
		out[i] = strings.ToLower(t)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// figureMark is what's said of whose idea a figure was: nothing (the owner's own figure), the owner's words it's from, or that
// the assistant had it.
type figureMark struct {
	words     string
	suggested bool
}

// with is the mark of a line that says two figures. A line has room for one: the assistant's idea wins, and is what two
// different quotes come to.
func (m figureMark) with(n figureMark) figureMark {
	switch {
	case m == n || n == (figureMark{}):
		return m
	case m == (figureMark{}):
		return n
	}
	return figureMark{suggested: true}
}

// said is a line's words with whose idea it was.
func (m figureMark) said(line string, w *words.Words) string {
	if m.suggested {
		return w.Suggested(line)
	}
	if m.words != "" {
		return w.SaidInWords(m.words, line)
	}
	return line
}

// marksOf reads d's marks through the tools each of its rules is for.
func marksOf(d agentdrafts.D) markedRules {
	out := markedRules{tools: map[string]bool{}, needs: map[string][]string{}, kinds: map[string]bool{}, named: map[string]map[string]string{}, limits: map[string][]markedLimit{}}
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
			if m.Kinds {
				out.kinds[action] = true
				continue
			}
			if m.Kind != "" {
				if out.named[action] == nil {
					out.named[action] = map[string]string{}
				}
				out.named[action][m.Kind] = m.Words
				continue
			}
			if m.Limit == nil {
				out.tools[action] = true
				for _, b := range actions {
					if m.For != nil && b.Tool == m.For.Tool && (m.For.On == "" || b.On == m.For.On) {
						out.needs[action] = append(out.needs[action], strings.ToLower(b.Action))
					}
				}
				continue
			}
			for _, r := range rules {
				if r.Tool != m.Tool || r.On != m.On || *m.Limit >= len(r.Limits) {
					continue
				}
				l := markedLimit{Limit: r.Limits[*m.Limit], tools: []string{a.Action}, mark: figureMark{words: m.Words, suggested: m.Words == ""}}
				for _, other := range l.With {
					for _, b := range actions {
						if b.Tool == other.Tool && (other.On == "" || b.On == other.On) {
							l.tools = append(l.tools, b.Action)
						}
					}
				}
				l.tools = countedTools(l.tools...)
				out.limits[action] = append(out.limits[action], l)
			}
		}
	}
	return out
}

// needed is whether what its owner asked for needs action's tool: it only looks, by the lines KIFF drew of it, and each tool it
// was chosen for is on this card (granted) and is no idea of the assistant's. Nothing here is taken on the assistant's word but
// which tool it's for, and what KIFF can't say of a tool isn't so.
func (m markedRules) needed(action string, granted map[string]bool, lines []cardlines.Line) bool {
	return len(m.needs[action]) > 0 && cardlines.OnlyLooked(lines, action) &&
		!slices.ContainsFunc(m.needs[action], func(a string) bool { return !granted[a] || m.tools[a] })
}

// of is what's said of l, a figure read from a Card that counts tools: of that figure over those tools, and of no other.
func (m markedRules) of(l cardrules.Limit, tools ...string) (mark figureMark) {
	counts := countedTools(tools...)
	for _, a := range counts {
		for _, x := range m.limits[a] {
			if sameFigure(x.Limit, l) && slices.Equal(x.tools, counts) {
				mark = mark.with(x.mark)
			}
		}
	}
	return mark
}

// markHeld marks what the Cards hold.
func markHeld(held []heldTool, marks markedRules) {
	for i := range held {
		held[i].Suggested = marks.tools[strings.ToLower(held[i].Action)]
		for j := range held[i].Limits {
			held[i].Limits[j].Suggested = marks.of(held[i].Limits[j].Limit, append([]string{held[i].Action}, held[i].Limits[j].With...)...).suggested
		}
	}
}

// markTerms writes, into the lines its owner reads, which figures and tools of d were the assistant's idea, and which figures
// are from the owner's own words: a marked figure's line says so, on its Card too, and a marked tool with no figure marked of its own has a line that does.
func markTerms(terms []cardTerm, shown []map[string]any, cards []mandate.Mandate, d agentdrafts.D, w *words.Words) []cardTerm {
	marks := marksOf(d)
	if len(marks.tools)+len(marks.limits)+len(marks.kinds)+len(marks.named) == 0 {
		return terms
	}
	for _, m := range cards {
		holds, ok := cardrules.HeldBy(m)
		if !ok {
			continue
		}
		if holds[0].Buys != nil {
			terms = append(terms, marks.ofBuying(holds[0], m.ID, shownZoneOf(shown, m.ID), w)...)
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
		each := map[string]figureMark{} // by tool
		var totals []figureMark
		for _, held := range holds {
			switch {
			case held.Limit == nil:
			case held.Limit.Window == cardrules.Each:
				each[strings.ToLower(held.Tool)] = each[strings.ToLower(held.Tool)].with(marks.of(*held.Limit, held.Tool))
			default:
				totals = append(totals, marks.of(*held.Limit, held.Tools...))
			}
		}
		for n, i := range figures {
			var marked figureMark
			for _, t := range totals {
				marked = marked.with(t)
			}
			if at := n - (len(figures) - len(totals)); at >= 0 {
				marked = totals[at]
			} else if of, ok := each[strings.ToLower(terms[i].Action)]; ok {
				marked = of
			}
			if marked == (figureMark{}) {
				continue
			}
			was := terms[i].Words
			terms[i].Words, terms[i].suggested = marked.said(was, w), marked.suggested
			for _, c := range shown {
				if lines, ok := c["lines"].([]string); ok && jsonStr(c["id"]) == m.ID {
					if at := slices.Index(lines, was); at >= 0 {
						lines[at] = terms[i].Words
					}
				}
			}
		}
	}
	granted, said := map[string]bool{}, map[string]bool{}
	for _, c := range shown {
		for _, g := range jsonObjects(c["grants"]) {
			granted[strings.ToLower(jsonStr(g["action"]))] = true
		}
	}
	var lines []cardlines.Line
	_ = json.Unmarshal(d.Lines, &lines)
	for _, c := range shown {
		for _, g := range jsonObjects(c["grants"]) {
			action := jsonStr(g["action"])
			if key := strings.ToLower(action); marks.tools[key] && !said[key] {
				said[key] = true
				name, needed := cardwords.Name(action, jsonStr(g["title"])), marks.needed(key, granted, lines)
				line := w.Suggested(name)
				if needed {
					line = w.Needed(name)
				}
				terms = append(terms, cardTerm{Said: cardwords.Said{Words: line, Action: action}, card: jsonStr(c["id"]), suggested: !needed})
			}
		}
	}
	return terms
}
