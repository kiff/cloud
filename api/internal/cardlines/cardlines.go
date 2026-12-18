// Package cardlines reads the lines a draft's owner reads: the Card as lines
// by category (its design builds protect-the-job §4).
// A draft may carry them beside its Cards; they are part of what the owner
// confirms (the draft's version names them), and they never change what a
// Card enforces. KIFF's one check is that no line understates its Cards: a
// category the Cards open is never drawn as one the taf can't do, failing
// closed, by id, never by the words.
package cardlines

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// Line is one line the owner reads.
type Line struct {
	Group    string `json:"group"`
	Category string `json:"category"`
	Words    string `json:"words"`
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

// Groups are the groups a line may be in, in the order they're read, and
// Categories the categories, as a refusal names them.
var (
	Groups     = []string{GoesAhead, AsksFirst, HandsToYou, Cant}
	Categories = []string{"read", "search", "change", "send", Identity, DataOut, "money", "closed", "unclear"}
)

// MaxLines bounds a draft's lines, and MaxWords one line's words.
const (
	MaxLines = 30
	MaxWords = 300
)

// ErrShape is a draft's lines that can't be read.
var ErrShape = errors.New("lines")

// Parse reads a draft's lines: each a known group and category and one
// sentence of words. nil or an empty list is a draft with no lines, drawn
// as before.
func Parse(raw json.RawMessage) ([]Line, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var lines []Line
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&lines); err != nil {
		return nil, fmt.Errorf("%w: a list of {group, category, words, door}: %v", ErrShape, err)
	}
	if len(lines) > MaxLines {
		return nil, fmt.Errorf("%w: at most %d", ErrShape, MaxLines)
	}
	for i, l := range lines {
		words := strings.TrimSpace(l.Words)
		switch {
		// A refused value names the ones KIFF reads, so the drafter fixes
		// that line and keeps the others.
		case !slices.Contains(Groups, l.Group):
			return nil, fmt.Errorf("%w: line %d's group %q: one of %s", ErrShape, i, l.Group, strings.Join(Groups, ", "))
		case !slices.Contains(Categories, l.Category):
			return nil, fmt.Errorf("%w: line %d's category %q: one of %s", ErrShape, i, l.Category, strings.Join(Categories, ", "))
		case words == "" || utf8.RuneCountInString(words) > MaxWords || strings.ContainsAny(words, "\n\r"):
			return nil, fmt.Errorf("%w: line %d's words: one line of 1 to %d characters", ErrShape, i, MaxWords)
		}
		lines[i].Words = words
	}
	return lines, nil
}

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

// Understates is the first category the Cards open (opened) that the lines
// leave out, draw as one the taf can't do, or draw as asking first (or
// handing to the person) where the Cards don't hold every call of it
// (held), whatever the category: a draft's lines that say less than its Cards let through. A draft
// with no lines understates nothing; it is drawn from its Cards as before.
func Understates(lines []Line, opened []string, held map[string]bool) (string, bool) {
	if len(lines) == 0 {
		return "", false
	}
	drawn := map[string]bool{}
	for _, l := range lines {
		if l.Door != "" {
			continue
		}
		switch l.Group {
		case GoesAhead:
			drawn[l.Category] = true
		case AsksFirst, HandsToYou:
			// A hand-over to the person is true of identity by the tool's
			// nature (browse_hand); every other ask needs Cards that hold.
			if held[l.Category] || l.Group == HandsToYou && l.Category == Identity {
				drawn[l.Category] = true
			}
		}
	}
	for _, c := range opened {
		if !drawn[c] {
			return c, true
		}
	}
	return "", false
}
