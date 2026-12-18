// Package cardlines draws the lines a draft's owner reads: the Card as lines
// by category (its design builds protect-the-job §4), each category the
// Cards open in the one group they make true. KIFF draws them from what it
// enforces (the tools' classes and its own gate), so no line says more or
// less than the Cards; a draft's version names them, and they never change
// what a Card enforces. cardwords words them in the reader's language.
package cardlines

import (
	"errors"
	"slices"
	"strings"
)

// Line is one line the owner reads.
type Line struct {
	Group    string `json:"group"`
	Category string `json:"category"`
	// Door names the taf's door a replying door's line is for.
	Door string `json:"door,omitempty"`
}

// The groups, in the order they're read.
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
	Held, Shut bool
	Pay        bool
}

// Door is a taf's door and how it replies to whoever wrote: "auto", "ask",
// or "" for a door that doesn't reply.
type Door struct {
	ID      string `json:"id"`
	Replies string `json:"replies,omitempty"`
}

// ErrUnclearUnheld: a tool KIFF can't class runs with no Card holding it, so
// no line can say what it does. It goes on a Card that holds it, or off.
var ErrUnclearUnheld = errors.New("unclear_unheld: a tool KIFF can't class runs with no Card holding it; hold it on a Card or take it off")

// Draw is the lines for the tools every Card covering a taf opens, read
// together: each category in the one group the Cards make true (cant when
// every tool of it is shut, hands_to_you for identity and for the
// browser's pay alone, asks_first when every tool of it is held or the
// category isn't live, else goes_ahead), then the unclear line (asks_first
// where a Card holds such calls, else cant), then the closed line, last
// under cant, then one send line per replying door.
func Draw(tools []Tool, doors []Door) ([]Line, error) {
	type state struct{ held, shut, seen bool }
	cats := map[string]*state{}
	payOnly, money := true, 0
	for _, t := range tools {
		s := cats[t.Category]
		if s == nil {
			s = &state{held: true, shut: true}
			cats[t.Category] = s
		}
		// A category's one line speaks for every tool in it: it asks only
		// when every one is held or shut, and can't only when every one is shut.
		s.held = s.held && (t.Held || t.Shut)
		s.shut = s.shut && t.Shut
		if t.Category == "money" {
			money++
			payOnly = payOnly && t.Pay
		}
	}
	payOnly = payOnly && money > 0
	var out []Line
	for _, c := range order {
		s, ok := cats[c]
		if !ok {
			continue
		}
		g := GoesAhead
		switch {
		case s.shut:
			g = Cant
		case c == Identity:
			g = HandsToYou
		case c == "money" && payOnly:
			g = HandsToYou
			if s.held {
				g = AsksFirst
			}
		case s.held || !slices.Contains(live, c):
			g = AsksFirst
		}
		out = append(out, Line{Group: g, Category: c})
	}
	unclear := Cant
	if s, ok := cats["unclear"]; ok {
		if !s.held && !s.shut {
			return nil, ErrUnclearUnheld
		}
		if s.held && !s.shut {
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
	for _, d := range doors {
		switch strings.ToLower(d.Replies) {
		case "auto":
			out = append(out, Line{Group: GoesAhead, Category: "send", Door: d.ID})
		case "ask":
			out = append(out, Line{Group: AsksFirst, Category: "send", Door: d.ID})
		}
	}
	return out, nil
}
