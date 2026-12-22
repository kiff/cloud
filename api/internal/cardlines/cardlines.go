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
	"slices"
	"strings"
)

// Line is one line the owner reads.
type Line struct {
	Group    string `json:"group"`
	Category string `json:"category"`
	// Tool is the one tool the line is about, by its name for people, where
	// the category's tools don't all do the same (Draw); "" for a line that
	// speaks for its whole category.
	Tool string `json:"tool,omitempty"`
	// Actions are the tools the line speaks for, by the actions their Cards
	// grant, lowercase. Never drawn: what a confirmation reads to know which
	// tool its owner was told of (Says).
	Actions []string `json:"actions,omitempty"`
	// Units are the currencies those tools' amounts were read in, by action,
	// where KIFF knew one. Never drawn, like Actions.
	Units map[string]string `json:"units,omitempty"`
}

// Says is whether lines told their owner that action's calls of category are
// in group, their amounts in unit: on a line that speaks for that tool, never
// on another tool's, and in the currency it was read in, never another. A
// kind's line from before lines named their tools speaks for every one.
func Says(lines []Line, group, category, action, unit string) bool {
	action = strings.ToLower(action)
	return slices.ContainsFunc(lines, func(l Line) bool {
		return l.Group == group && l.Category == category &&
			(slices.Contains(l.Actions, action) && l.Units[action] == Unit(unit) || len(l.Actions) == 0 && l.Tool == "")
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

// DataOut is the category of a call that hands out access or lets data leave.
const DataOut = "data_out"

// CategoryOf is the category a grant opens, from structure: a browser
// tool's own (its name without its grant's suffix), else KIFF's class for
// the tool, and unclear for a tool no rule knows. readOnly: its app marks it
// read-only, so a money lookup is a read.
func CategoryOf(action, class string, unknown, readOnly bool) string {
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
	case "send":
		return "send"
	case "write", "delete", "irreversible":
		return "change"
	}
	return "unclear"
}

func browserTool(action string) string {
	if !strings.HasPrefix(action, "browse_") {
		return ""
	}
	if i := strings.LastIndexByte(action, '_'); i > len("browse") && len(action)-i-1 == 4 {
		switch action[:i] {
		case "browse_open", "browse_read", "browse_find", "browse_view", "browse_look", "browse_product", "browse_product_data",
			"browse_checkout", "browse_act", "browse_pay", "browse_hand", "browse_hand_result":
			return action[:i]
		}
	}
	return action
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
	Held, Shut bool
	Pay        bool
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

// Draw is the lines for the tools every Card covering a taf opens, read
// together. A category whose tools all do the same has one line, in the group
// the Cards make true (groupOf). Where they don't, no one line is true of them
// all, so each tool has its own, by its name, and the category has none: a
// person told that reading goes ahead is never asked before a page opens. Then
// the unclear line (asks_first where a Card holds such calls, else cant), then
// the closed line, last under cant.
func Draw(tools []Tool) ([]Line, error) {
	var out []Line
	for _, c := range order {
		var each []Line
		for _, t := range tools {
			if t.Category == c {
				l := Line{Group: groupOf(t), Category: c, Tool: t.Name, Actions: []string{strings.ToLower(t.Action)}}
				if u := Unit(t.Unit); u != "" {
					l.Units = map[string]string{l.Actions[0]: u}
				}
				each = append(each, l)
			}
		}
		if len(each) == 0 {
			continue
		}
		if !slices.ContainsFunc(each, func(l Line) bool { return l.Group != each[0].Group }) {
			kind := Line{Group: each[0].Group, Category: c}
			for _, l := range each {
				kind.Actions = append(kind.Actions, l.Actions...)
				for action, unit := range l.Units {
					if kind.Units == nil {
						kind.Units = map[string]string{}
					}
					kind.Units[action] = unit
				}
			}
			out = append(out, kind)
			continue
		}
		slices.SortStableFunc(each, func(a, b Line) int {
			return cmp.Or(cmp.Compare(slices.Index(groups, a.Group), slices.Index(groups, b.Group)), cmp.Compare(a.Tool, b.Tool), cmp.Compare(a.Actions[0], b.Actions[0]))
		})
		out = append(out, each...)
	}
	unclear := Cant
	for _, t := range tools {
		if t.Category != "unclear" {
			continue
		}
		if !t.Held && !t.Shut {
			return nil, ErrUnclearUnheld
		}
		if t.Held && !t.Shut {
			unclear = AsksFirst
		}
	}
	out = append(out, Line{Group: unclear, Category: "unclear"})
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
