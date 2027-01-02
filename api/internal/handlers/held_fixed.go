package handlers

import (
	"encoding/json"
	"strings"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
	"github.com/kiff/cloud/contract"
)

// heldCall is what a held gateway call goes with: the arguments the gateway
// keeps, what its connection fixes beside them, what they name that the same
// agent made before, and what the app calls the rest of what they name.
type heldCall struct {
	args  json.RawMessage
	fixed tooloutcome.Fixed
	made  []madeBefore
	named []namedBefore
}

// fixedKey is where a held call's view carries what its connection fixes to
// withHeldWords, which writes it and takes it out.
const fixedKey = "\x00fixed"

// fixedShown is a held call's fixed values as its view names them.
type fixedShown struct {
	names  []string
	values map[string]json.RawMessage
	unsaid bool
	made   []madeBefore
	named  []namedBefore
}

// withFixed adds a held call's arguments to its view, and among them each value
// its connection fixes, so every app draws it where it draws the rest. A value
// goes by the last name of its path ("percent_off"), or by the whole path where
// the call has that name already: an app that leaves out the amount's own
// argument, since it's said above, never leaves out a fixed value with it.
func withFixed(v map[string]any, c heldCall, e mandate.Exception) {
	v["arguments"] = c.args
	shown := fixedShown{values: map[string]json.RawMessage{}, unsaid: c.fixed.Unsaid, made: c.made, named: c.named}
	var all map[string]json.RawMessage
	if len(c.fixed.Pins) > 0 && json.Unmarshal(c.args, &all) == nil {
		if all == nil {
			all = map[string]json.RawMessage{}
		}
		taken := map[string]int{strings.ToLower(contract.OperationArg): 1, "kiff_reason": 1, "kiff_about": 1, strings.ToLower(e.Request.FigureArg): 1}
		for k := range all {
			taken[strings.ToLower(k)]++
		}
		for k := range e.Request.Parameters {
			taken[strings.ToLower(k)]++
		}
		for _, p := range c.fixed.Pins {
			taken[strings.ToLower(lastName(p.Path))]++
		}
		for _, p := range c.fixed.Pins {
			value, err := json.Marshal(p.Value)
			if err != nil {
				shown.unsaid = true
				continue
			}
			name := lastName(p.Path)
			if taken[strings.ToLower(name)] > 1 {
				name = p.Path
			}
			all[name] = value
			shown.names, shown.values[name] = append(shown.names, name), value
		}
		if b, err := json.Marshal(all); err == nil {
			v["arguments"] = json.RawMessage(b)
		}
	} else if len(c.fixed.Pins) > 0 {
		shown.unsaid = true
	}
	if len(shown.names) > 0 || shown.unsaid || len(shown.made) > 0 || len(shown.named) > 0 {
		v[fixedKey] = shown
	}
}

func lastName(path string) string { return path[strings.LastIndexByte(path, '.')+1:] }

// without is args with no fixed value among them.
func (f fixedShown) without(args json.RawMessage) json.RawMessage {
	var m map[string]json.RawMessage
	if len(f.names) == 0 || json.Unmarshal(args, &m) != nil {
		return args
	}
	for _, name := range f.names {
		delete(m, name)
	}
	b, err := json.Marshal(m)
	if err != nil {
		return args
	}
	return b
}

// inReason is what a held call's reason says of them, so that it reaches whoever
// is asked on every app: which of the values shown were set when the app was
// connected, by the names they're shown under; and that some can't be shown.
func (f fixedShown) inReason(w *words.Words) []string {
	var out []string
	if len(f.names) > 0 {
		names := make([]string, len(f.names))
		for i, name := range f.names {
			names[i] = visible(name)
		}
		out = append(out, w.FixedByConnection()+" "+strings.Join(names, ", "))
	}
	if f.unsaid {
		out = append(out, w.FixedUnsaid())
	}
	for _, m := range f.made {
		out = append(out, m.inReason(w))
	}
	out = append(out, namedLines(f.named, w)...)
	return out
}

// fixedDetails are the lines under a held call's own: who set the values, then
// each as it's sent; and, where the connection fixes some that the call was
// asked without, that they can't be shown.
func (f fixedShown) fixedDetails(w *words.Words) []string {
	var out []string
	if len(f.names) > 0 {
		out = append(out, w.FixedByConnection())
		for _, name := range f.names {
			out = append(out, argumentLines(visible(name), f.values[name], 1)...)
		}
	}
	if f.unsaid {
		out = append(out, w.FixedUnsaid())
	}
	for _, m := range f.made {
		out = append(out, m.details(w)...)
	}
	out = append(out, namedLines(f.named, w)...)
	return out
}
