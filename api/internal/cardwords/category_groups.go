package cardwords

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// The four groups a category's line is in, as the apps head them.
const (
	GroupGoesAhead  = "goes_ahead"
	GroupAsksFirst  = "asks_first"
	GroupHandsToYou = "hands_to_you"
	GroupCant       = "cant"
)

// liveCategories are the categories whose enforcement is live: only these
// are ever drawn under goes_ahead, failing closed.
var liveCategories = []string{CategoryRead, CategorySearch, CategoryChange, CategorySend, CategoryMoney}

// categoryOrder is the order the lines are drawn in.
var categoryOrder = []string{CategoryRead, CategorySearch, CategoryChange, CategorySend, CategoryIdentity, CategoryDataOut, CategoryMoney}

// Door is a taf's door and how it replies to whoever wrote: DoorAuto, DoorAsk,
// or "" for a door that doesn't reply.
type Door struct{ ID, Replies string }

const (
	DoorAuto = "auto"
	DoorAsk  = "ask"
)

// CategoryLine is one line of the person's lines under their Cards: a
// category in a group, or a replying door's line (Door set, a send).
type CategoryLine struct{ Group, Category, Door string }

// ErrUnclearUnheld: a tool no rule knows runs with no Card holding it, so no
// line can say what it does. It goes on a Card that holds it, or off.
var ErrUnclearUnheld = errors.New("a tool KIFF can't class runs with no Card holding it")

// heldCalls says whether c holds every call of action for its owner: KIFF's
// gate asks each time, or a count of 0 of its calls on a Card that comes home.
func heldCalls(c Card, g Grant) bool { return g.EveryCallAsks || eachCallAsks(c, g.Action) }

// shutCalls says whether c lets no call of action through: a count of 0 of
// its calls, with no extra room, on a Card that doesn't come home.
func shutCalls(c Card, action string) bool {
	if c.OnExceed == mandate.OnExceedOwner {
		return false
	}
	for _, a := range c.Aggregates {
		if a.Origin != string(mandate.OriginGuard) && !IsSum(a.Quantity) && a.Limit == 0 && a.callsOf(action) && !a.Room {
			return true
		}
	}
	return false
}

// CategoryGroups are the person's lines for every Card that covers a taf,
// read together, since KIFF applies every Card covering a call: each
// category a Card opens in the one group its Cards make true, a money tool
// no Card opens money for under cant, the closed line under cant, one
// unclear line, and a line per replying door. readOnly marks the money
// lookups their app marks read-only. The lines carry no figure: the money
// figures are the Card's own lines (Lines).
func CategoryGroups(cards []Card, readOnly map[string]bool, doors []Door) ([]CategoryLine, error) {
	type tool struct {
		category   string
		held, shut bool
		opensMoney bool
	}
	tools := map[string]*tool{}
	var order []string
	for _, c := range cards {
		for _, g := range c.Grants {
			action := strings.ToLower(strings.TrimSpace(g.Action))
			t, ok := tools[action]
			if !ok {
				t = &tool{category: CategoryOf(g, readOnly[action])}
				tools[action] = t
				order = append(order, action)
			}
			t.held = t.held || heldCalls(c, g)
			t.shut = t.shut || shutCalls(c, g.Action)
			t.opensMoney = t.opensMoney || slices.ContainsFunc(g.Opens, func(o Opening) bool { return o.Class == mandate.ClassMoney })
		}
	}
	type state struct{ held, shut bool }
	opened := map[string]*state{}
	closedMoney, payOnly, moneyTools := false, true, 0
	for _, action := range order {
		t := tools[action]
		pay := browserName(action) == "browse_pay"
		if t.category == CategoryMoney {
			moneyTools++
			payOnly = payOnly && pay
			// A money tool no Card opens money for is refused by KIFF on every
			// call: closed, never opened.
			if !pay && !t.opensMoney {
				closedMoney = true
				continue
			}
		}
		s, ok := opened[t.category]
		if !ok {
			s = &state{held: true, shut: true}
			opened[t.category] = s
		}
		// A category's one line speaks for every tool in it: it asks only when
		// every one is held (or shut), and can't only when every one is shut.
		s.held = s.held && (t.held || t.shut)
		s.shut = s.shut && t.shut
	}
	payOnly = payOnly && moneyTools > 0

	var out []CategoryLine
	for _, cat := range categoryOrder {
		s, ok := opened[cat]
		if !ok {
			if cat == CategoryMoney && closedMoney {
				out = append(out, CategoryLine{Group: GroupCant, Category: CategoryMoney})
			}
			continue
		}
		group := GroupGoesAhead
		switch {
		case s.shut:
			group = GroupCant
		case cat == CategoryIdentity:
			group = GroupHandsToYou
		case cat == CategoryMoney && payOnly:
			group = GroupHandsToYou
			if s.held {
				group = GroupAsksFirst
			}
		case s.held || !slices.Contains(liveCategories, cat):
			group = GroupAsksFirst
		}
		out = append(out, CategoryLine{Group: group, Category: cat})
	}
	unclear := GroupCant
	if s, ok := opened[CategoryUnclear]; ok {
		if !s.held && !s.shut {
			return nil, ErrUnclearUnheld
		}
		if s.held && !s.shut {
			unclear = GroupAsksFirst
		}
	}
	out = append(out, CategoryLine{Group: unclear, Category: CategoryUnclear})
	// The closed line is last of every cant line, so "anything else" follows
	// all that's listed. It's true whatever the Cards' policy: an action no
	// Card covers is refused on the gateway, never held (every gateway action
	// requires authority, cmd/api TestConnectorKeyConnectsToolsAndNothingElse,
	// and not_covered is a refusal, handlers
	// TestRequiresAuthority_UncoveredIsRefused), and a class a covering Card
	// hasn't opened is category_closed, refused. If either loosens, those
	// tests go red, not these words. A browser page step under an opened
	// browse_act is held (HeldUnknownPageStep), but it's under the search
	// line, not "anything else".
	out = append(out, CategoryLine{Group: GroupCant, Category: CategoryClosed})
	for _, d := range doors {
		switch d.Replies {
		case DoorAuto:
			out = append(out, CategoryLine{Group: GroupGoesAhead, Category: CategorySend, Door: d.ID})
		case DoorAsk:
			out = append(out, CategoryLine{Group: GroupAsksFirst, Category: CategorySend, Door: d.ID})
		}
	}
	return out, nil
}

// browserName is a browser tool's name without its grant's suffix, or "".
func browserName(action string) string {
	if m := browserTool.FindStringSubmatch(action); m != nil {
		return m[1]
	}
	return ""
}

// CategoryWords are the lines in w's language: a category's name labelled
// with its group's words ("Money: asks you first"), the unclear line as its
// own sentence for its group, and a door's line labelled with the door. A
// group or category KIFF has no words for is an error, never a guessed line.
func CategoryWords(lines []CategoryLine, w *words.Words) ([]string, error) {
	groups := map[string]string{GroupGoesAhead: w.GroupGoesAhead, GroupAsksFirst: w.GroupAsksFirst, GroupHandsToYou: w.GroupHandsToYou, GroupCant: w.GroupCant}
	names := map[string]string{CategoryRead: w.CatRead, CategorySearch: w.CatSearch, CategoryChange: w.CatChange, CategorySend: w.CatSend,
		CategoryIdentity: w.CatIdentity, CategoryDataOut: w.CatDataOut, CategoryMoney: w.CatMoney, CategoryClosed: w.CatClosed}
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		group, ok := groups[l.Group]
		if !ok || group == "" {
			return nil, fmt.Errorf("a group %q, which KIFF has no words for", l.Group)
		}
		switch {
		case l.Door != "":
			out = append(out, labelled(w.Replying(l.Door), group, w))
		case l.Category == CategoryUnclear && l.Group == GroupAsksFirst:
			out = append(out, w.LineUnclearAsks)
		case l.Category == CategoryUnclear && l.Group == GroupCant:
			out = append(out, w.LineUnclearCant)
		default:
			name, ok := names[l.Category]
			if !ok || name == "" {
				return nil, fmt.Errorf("a category %q under %q, which KIFF has no words for", l.Category, l.Group)
			}
			out = append(out, labelled(name, group, w))
		}
	}
	return out, nil
}
