package handlers

import (
	"bytes"
	"encoding/json"

	"github.com/kiff/cloud/contract"
)

// A step on a page that sends a form carries the browser's mark of that form: how it's sent, each name it can send and the
// most times each goes out, and, where the page's own script puts in numbers that no field shows, those numbers. KIFF decides by
// the whole mark, the connection holds the request to it, and it stays whole in the call's record. A person decides on where it
// goes and on what goes: beside "quantity: 20", a "quantity: 1" that counts how often the name is sent reads as another
// quantity. So whoever is asked is shown the mark as those two things alone.

// markKeys are the keys of a mark whose names are counted. One that has another is no mark KIFF knows, and is shown whole.
var markKeys = map[string]bool{"method": true, "action": true, "enctype": true, "fields": true, "search": true, "counts": true}

// shownArguments is args, a held call's as it will be sent, as its person is shown them: as they are, but for the marks of the
// forms that the browser's page tool sends (shownMark). Never what is decided on, signed or sent.
func shownArguments(action string, args json.RawMessage) json.RawMessage {
	if !contract.IsBrowseAct(action) {
		return args
	}
	call, ok := object(args)
	if !ok {
		return args
	}
	var steps []json.RawMessage
	if json.Unmarshal(call["steps"], &steps) != nil {
		return args
	}
	changed := false
	for i, raw := range steps {
		step, ok := object(raw)
		if !ok {
			continue
		}
		mark, ok := shownMark(step["form"])
		if !ok {
			continue
		}
		step["form"] = mark
		if b, err := json.Marshal(step); err == nil {
			steps[i], changed = b, true
		}
	}
	if !changed {
		return args
	}
	list, err := json.Marshal(steps)
	if err != nil {
		return args
	}
	call["steps"] = list
	out, err := json.Marshal(call)
	if err != nil {
		return args
	}
	return out
}

// shownMark is a form's mark as its person reads it: "to", the address it goes to, and "sends", each number it sends that no
// step before it says. false where raw isn't such a mark whole, and then it's shown as it came: nothing is left out of what
// KIFF can't read.
func shownMark(raw json.RawMessage) (json.RawMessage, bool) {
	mark, ok := object(raw)
	if !ok {
		return nil, false
	}
	for k := range mark {
		if !markKeys[k] {
			return nil, false
		}
	}
	var to, method string
	if json.Unmarshal(mark["action"], &to) != nil || to == "" || json.Unmarshal(mark["method"], &method) != nil {
		return nil, false
	}
	var fields map[string]int
	if f, said := mark["fields"]; said && json.Unmarshal(f, &fields) != nil {
		return nil, false
	}
	shown := map[string]any{"to": to}
	if c, said := mark["counts"]; said {
		var counts map[string]string
		if json.Unmarshal(c, &counts) != nil || len(counts) == 0 {
			return nil, false
		}
		for name, numbers := range counts {
			if !contract.SmallNumbers(numbers, fields[name]) {
				return nil, false
			}
		}
		shown["sends"] = counts
	}
	b, err := json.Marshal(shown)
	return b, err == nil
}

// object is raw as a JSON object, each value as it was written; false for anything else, null among it.
func object(raw json.RawMessage) (map[string]json.RawMessage, bool) {
	var m map[string]json.RawMessage
	if !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) || json.Unmarshal(raw, &m) != nil {
		return nil, false
	}
	return m, true
}
