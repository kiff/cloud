// Package cardlines draws the lines a draft's owner reads: the Card as lines
// by category (its design builds protect-the-job §4), each category the
// Cards open in the one group they make true. KIFF draws them from what it
// enforces (the tools' classes and its own gate), so no line says more or
// less than the Cards; a draft's version names them, and they never change
// what a Card enforces. cardwords words them in the reader's language.
package cardlines

import (
	"cmp"
	"errors"
	"maps"
	"slices"
	"strings"
)

// Line is one line the owner reads.
type Line struct {
	Group    string `json:"group"`
	Category string `json:"category"`
	// Tool is the one tool the line is about, by its name for people, where
	// the category's tools don't all do the same (Draw); "" for a line that
	// speaks for its whole category. A draft kept before may name several on a
	// line about what leaves.
	Tool string `json:"tool,omitempty"`
	// Apps are the apps whose tools the line speaks for, as their people know
	// them, sorted; none where KIFF doesn't know one's name.
	Apps []string `json:"apps,omitempty"`
	// Act is "delete" for the change that takes something away, "formula" for one that takes nothing away and whose text may run as
	// a formula, "" for any other.
	Act string `json:"act,omitempty"`
	// Actions are the tools the line speaks for, by the actions their Cards
	// grant, lowercase. Never drawn: what a confirmation reads to know which
	// tool its owner was told of (Says).
	Actions []string `json:"actions,omitempty"`
	// Site is, on a line about a search that goes by itself on a page, the site whose own box it is.
	Site string `json:"site,omitempty"`
	// Units are the currencies those tools' amounts were read in, by action,
	// where KIFF knew one. Never drawn, like Actions.
	Units map[string]string `json:"units,omitempty"`
	// Shut are, on the one line about the tools KIFF doesn't know, those whose calls are refused though the line says that they
	// ask: one that asks shares it with them. Never drawn, like Actions.
	Shut []string `json:"shut,omitempty"`
	// Notice is the version of the callers' notice (cardwords.PhoneNotice) read
	// with the draft, on the line of a tool that claims a phone number. Never
	// drawn, like Actions: it's in the draft's version, so what callers must be
	// told is what was read.
	Notice int `json:"notice,omitempty"`
}

// Says is whether lines told their owner that action's calls of category are
// in group, their amounts in unit: on a line that speaks for that tool, never
// on another tool's, and in the currency it was read in, never another. A line
// stored before lines named their tools says neither, so it tells of none.
func Says(lines []Line, group, category, action, unit string) bool {
	action = strings.ToLower(action)
	return slices.ContainsFunc(lines, func(l Line) bool {
		return l.Group == group && l.Category == category &&
			slices.Contains(l.Actions, action) && l.Units[action] == Unit(unit)
	})
}

// Unit is a currency as lines keep it.
func Unit(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }

// groups are the groups, in the order they're read.
var groups = []string{GoesAhead, AsksFirst, HandsToYou, Cant}

const (
	GoesAhead  = "goes_ahead"
	AsksFirst  = "asks_first"
	HandsToYou = "hands_to_you"
	Cant       = "cant"
)

// Identity is the category of the person's own sign-in, card or code.
const Identity = "identity"

// Send is the category of a call that sends somebody something.
const Send = "send"

// DataOut is the category of a call that hands out access or lets data leave.
const DataOut = "data_out"

// drawKind is the lines of one kind of call.
func drawKind(tools []Tool) []Line {
	alike := func(ts []Tool) bool {
		return !slices.ContainsFunc(ts, func(t Tool) bool { return groupOf(t) != groupOf(ts[0]) })
	}
	switch {
	case len(tools) == 0:
		return nil
	case alike(tools):
		return []Line{lineOf(tools)}
	}
	byApp := map[string][]Tool{}
	for _, t := range tools {
		byApp[t.App] = append(byApp[t.App], t)
	}
	together := map[string][]Tool{} // the tools of the apps told by name, by group
	var out []Line
	for _, app := range slices.Sorted(maps.Keys(byApp)) { // in one order, so the same Cards always read the same
		ts := byApp[app]
		if app != "" && alike(ts) {
			together[groupOf(ts[0])] = append(together[groupOf(ts[0])], ts...)
			continue
		}
		for _, t := range ts {
			l := lineOf([]Tool{t})
			l.Tool = t.Name
			out = append(out, l)
		}
	}
	for _, ts := range together {
		out = append(out, lineOf(ts))
	}
	slices.SortFunc(out, func(a, b Line) int {
		return cmp.Or(cmp.Compare(slices.Index(groups, a.Group), slices.Index(groups, b.Group)), cmp.Compare(a.Tool, b.Tool), cmp.Compare(a.Actions[0], b.Actions[0]))
	})
	return out
}

// drawDataOut is the lines on what lets something or somebody out. Of a tool with a line of its own, they're about a few of
// its calls: they name its app and not the tool, which would read as said of the tool, and what's refused of them has no
// line, as the closed line says that of everything not listed. It never says of any that it goes ahead (live). A tool that
// has no other calls has its line by its name, as nothing else on the card names it.
func drawDataOut(all []Tool) []Line {
	var few, every []Tool
	for _, t := range all {
		switch {
		case t.Category != DataOut:
		case !slices.ContainsFunc(all, func(o Tool) bool { return o.Category != DataOut && strings.EqualFold(o.Action, t.Action) }):
			every = append(every, t)
		case groupOf(t) != Cant:
			few = append(few, t)
		}
	}
	var out []Line
	if len(few) > 0 {
		out = append(out, lineOf(few))
	}
	for _, t := range every {
		l := lineOf([]Tool{t})
		l.Tool = t.Name
		out = append(out, l)
	}
	slices.SortStableFunc(out, func(a, b Line) int { return cmp.Compare(slices.Index(groups, a.Group), slices.Index(groups, b.Group)) })
	return out
}

// lineOf is the one line of tools whose calls the Cards treat alike. It names
// their apps only where it can name every one.
func lineOf(tools []Tool) Line {
	l := Line{Group: groupOf(tools[0])}
	for _, t := range tools {
		action := strings.ToLower(t.Action)
		l.Actions = append(l.Actions, action)
		if u := Unit(t.Unit); u != "" {
			if l.Units == nil {
				l.Units = map[string]string{}
			}
			l.Units[action] = u
		}
		l.Apps = append(l.Apps, t.App)
	}
	slices.Sort(l.Apps)
	if l.Apps = slices.Compact(l.Apps); l.Apps[0] == "" {
		l.Apps = nil
	}
	return l
}

// CategoryOf is the category a grant opens, from structure: a browser
// tool's own (its name without its grant's suffix), else KIFF's class for
// the tool, and unclear for a tool no rule knows. readOnly: its app marks it
// read-only, so a money lookup is a read. sends: what it does is send, and
// its class says only how hard that is to undo.
func CategoryOf(action, class string, unknown, readOnly, sends bool) string {
	if unknown {
		return "unclear"
	}
	switch browserTool(strings.ToLower(strings.TrimSpace(action))) {
	case "browse_open", "browse_read", "browse_find", "browse_view", "browse_look", "browse_product", "browse_product_data", "browse_checkout":
		return "read"
	case "browse_act":
		return "search"
	case "browse_pay":
		return "money"
	case "browse_hand", "browse_hand_result":
		return "identity"
	}
	switch strings.ToLower(class) {
	case "read":
		return "read"
	case "money":
		if readOnly {
			return "read"
		}
		return "money"
	case Send:
		return Send
	case "write", "delete", "irreversible":
		if sends {
			return Send
		}
		return "change"
	}
	return "unclear"
}

// browserTools are the browser's own tools, by their names without a grant's suffix.
var browserTools = []string{"browse_open", "browse_read", "browse_find", "browse_view", "browse_look", "browse_product", "browse_product_data",
	"browse_checkout", "browse_act", "browse_pay", "browse_hand", "browse_hand_result"}

func browserTool(action string) string {
	if !strings.HasPrefix(action, "browse_") {
		return ""
	}
	if i := strings.LastIndexByte(action, '_'); len(action)-i-1 == 4 && slices.Contains(browserTools, action[:i]) {
		return action[:i]
	}
	return action
}

// Browser reports whether action is one of the browser's own tools, as CategoryOf reads them: what it opens is a site.
func Browser(action string) bool {
	return slices.Contains(browserTools, browserTool(strings.ToLower(strings.TrimSpace(action))))
}

// The categories, in the order their lines are drawn; closed and unclear
// come after them.
var order = []string{"read", "search", "change", "send", Identity, DataOut, "money"}

// live are the categories whose enforcement is live: only these are ever
// drawn under goes_ahead, failing closed.
var live = []string{"read", "search", "change", "send", "money"}

// Tool is one tool the Cards open, as KIFF decides its calls: its category
// (CategoryOf), whether every call is held for the owner (a Card that comes
// home counts 0 of its calls, or KIFF's gate asks) or shut (a Card that
// refuses counts 0 of its calls, or KIFF's gate is closed), and whether it is
// the browser's pay, which hands its checkout to the person.
type Tool struct {
	Category   string
	Action     string // as its Cards grant it
	Name       string // for people, on a line of its own
	Unit       string // the currency of its amounts, where KIFF knows it
	App        string // its app, as its people know it
	Deletes    bool   // a change that takes something away
	RunsText   bool   // a change that takes nothing away, and whose text may run as a formula
	Held, Shut bool
	Pay        bool
	// Searches are the sites on which a search in the site's own box goes by itself, for a tool whose other steps ask.
	Searches []string
	// AsksUnclear: it goes ahead, but for a call whose doing KIFF can't tell, which asks.
	AsksUnclear bool
}

// Delete is the Act of a change that takes something away.
const Delete = "delete"

// Formula is the Act of a change that takes nothing away, and whose text may run as a formula where it lands.
const Formula = "formula"

// act is the Act of t's calls: a delete wins, since more is said by it.
func (t Tool) act() string {
	switch {
	case t.Deletes:
		return Delete
	case t.RunsText:
		return Formula
	}
	return ""
}

// ErrUnclearUnheld: a tool KIFF can't class runs with no Card holding it, so
// no line can say what it does. It goes on a Card that holds it, or off.
var ErrUnclearUnheld = errors.New("unclear_unheld: a tool KIFF can't class runs with no Card holding it; hold it on a Card or take it off")

// groupOf is what the Cards make of t's calls: cant when they're shut,
// asks_first when they're held or t's category isn't live, hands_to_you for
// identity and for the browser's pay, else goes_ahead.
func groupOf(t Tool) string {
	switch {
	case t.Shut:
		return Cant
	case t.Category == Identity:
		return HandsToYou
	case t.Held || !slices.Contains(live, t.Category):
		return AsksFirst
	case t.Category == "money" && t.Pay:
		return HandsToYou
	}
	return GoesAhead
}

// OnlyLooked is whether lines say that action's calls read or search and nothing else: a tool on no line, one that lets something
// out, or one that a line calls unclear isn't said to.
func OnlyLooked(lines []Line, action string) bool {
	about := 0
	for _, l := range lines {
		if !slices.ContainsFunc(l.Actions, func(a string) bool { return strings.EqualFold(a, action) }) {
			continue
		}
		if l.Category != "read" && l.Category != "search" {
			return false
		}
		about++
	}
	return about > 0
}

// Draw is the lines for the tools every Card covering a taf opens, read
// together. What takes something away is told apart from any other change. A
// category whose tools all do the same has one line, in the group the Cards
// make true (groupOf). Where they don't, no one line is true of them all: an
// app whose own tools do the same is told by its name, with the others in that
// group, and in one whose tools differ each tool has its own line (what leaves
// is told apart: drawDataOut). So a person
// told that reading goes ahead is never asked before a page opens. Then the
// unclear line (asks_first where a Card holds such calls, else cant), then the
// closed line, last under cant.
func Draw(tools []Tool) ([]Line, error) {
	var out []Line
	for _, c := range order {
		for _, act := range []string{"", Formula, Delete} {
			var of []Tool
			for _, t := range tools {
				if t.Category == c && t.act() == act {
					of = append(of, t)
				}
			}
			drawn := drawKind(of)
			if c == DataOut && act == "" {
				drawn = drawDataOut(tools)
			}
			for _, l := range drawn {
				l.Category, l.Act = c, act
				out = append(out, l)
			}
			if c == "search" && act == "" {
				for _, t := range tools {
					for _, site := range t.Searches {
						out = append(out, Line{Group: GoesAhead, Category: c, Site: site, Actions: []string{strings.ToLower(t.Action)}})
					}
				}
			}
		}
	}
	unclear, shut := Cant, []string(nil)
	for _, t := range tools {
		if t.AsksUnclear {
			unclear = AsksFirst
		}
		if t.Category != "unclear" {
			continue
		}
		if t.Shut {
			shut = append(shut, strings.ToLower(t.Action))
		}
		if !t.Held && !t.Shut {
			return nil, ErrUnclearUnheld
		}
		if t.Held && !t.Shut {
			unclear = AsksFirst
		}
	}
	if unclear == Cant {
		shut = nil // as the line says
	}
	out = append(out, Line{Group: unclear, Category: "unclear", Shut: shut})
	// Last of every cant line, so "anything else" follows all that's
	// listed. It's true whatever the Cards' policy: an action no Card covers
	// is refused on the gateway, never held (every gateway action requires
	// authority, cmd/api TestConnectorKeyConnectsToolsAndNothingElse, and
	// not_covered is a refusal, handlers TestRequiresAuthority_UncoveredIsRefused),
	// and a class a covering Card hasn't opened is category_closed, refused.
	// If either loosens, those tests go red, not these words. A browser page
	// step under an opened browse_act is held (HeldUnknownPageStep), but it's
	// under the search line, not "anything else".
	out = append(out, Line{Group: Cant, Category: "closed"})
	return out, nil
}
