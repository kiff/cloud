package gateway

import "strings"

// A browser act's steps (planque's browse_act), as the call states them and
// its permit signs them. A step does one thing: fill, select, click, check,
// press, scroll or back; names the page's part it acts on by its ref; and
// says whether that part submits a form (submits), as the page read it.
// planque and the owner's Chrome refuse a step whose submits isn't the
// page's (label_mismatch), and both mark as submitting a control whose name
// is a refused word and a fill into a personal field. So the call's own
// steps say whether it submits anything, and KIFF reads only those.
// A step's label is never read here: no word, in any language, decides a
// class. The drivers' refused-word mark can only add a submit, a backstop
// over the page's own structure, never take one away.

// stepKinds are a step's kinds: exactly one is set.
var stepKinds = []string{"fill", "select", "click", "check", "press", "scroll", "back"}

// stepKeys are every key a step may have. A step with any other is read as
// one KIFF can't read.
var stepKeys = map[string]bool{"fill": true, "value": true, "select": true, "option": true, "click": true, "check": true,
	"press": true, "key": true, "scroll": true, "back": true, "keys": true, "sealed": true, "label": true, "submits": true, "to": true}

// safeKeys are the keys a press may be read as submitting nothing on:
// moving focus or the view. Enter, NumpadEnter and Space activate what has
// focus (a submit button among them), so they're never here.
var safeKeys = map[string]bool{"tab": true, "shift+tab": true, "arrowup": true, "arrowdown": true, "arrowleft": true,
	"arrowright": true, "escape": true, "home": true, "end": true, "pageup": true, "pagedown": true}

// stepsSubmitNothing says whether steps is a list of browser steps none of
// which submits anything. It fails closed: false unless every step is read
// and none submits. Submitting is any of:
//   - a step other than scroll without an explicit submits false, or with
//     submits true: a click, a fill or select whose page sends on change, a
//     check, a press acting on whatever has focus, and a back that may land
//     on a page that re-sends a form (the drivers say false only for one
//     read as a GET);
//   - a press of any key but moving focus or the view (safeKeys), whatever
//     submits says;
//   - a key-by-key fill whose value holds a line break (typed as Enter);
//   - a sealed fill (a sign-in the owner's phone releases).
//
// An empty list, a step that isn't an object, a key KIFF doesn't know, or
// a step without exactly one kind is never read as submitting nothing.
func stepsSubmitNothing(steps any) bool {
	list, ok := steps.([]any)
	if !ok || len(list) == 0 {
		return false
	}
	for _, raw := range list {
		st, ok := raw.(map[string]any)
		if !ok || !stepSubmitsNothing(st) {
			return false
		}
	}
	return true
}

func stepSubmitsNothing(st map[string]any) bool {
	for k := range st {
		if !stepKeys[k] {
			return false
		}
	}
	kind := ""
	for _, k := range stepKinds {
		if _, set := st[k]; set {
			if kind != "" {
				return false
			}
			kind = k
		}
	}
	if _, sealed := st["sealed"]; sealed {
		return false
	}
	switch kind {
	case "":
		return false
	case "scroll":
		_, ok := st["scroll"].(string)
		return ok && st["submits"] != true
	case "back":
		if st["back"] != true {
			return false
		}
	default:
		if ref, ok := st[kind].(string); !ok || ref == "" {
			return false
		}
	}
	if submits, ok := st["submits"].(bool); !ok || submits {
		return false
	}
	switch kind {
	case "press":
		key, _ := st["key"].(string)
		if !safeKeys[strings.ToLower(strings.TrimSpace(key))] {
			return false
		}
	case "fill":
		if v, isText := st["value"].(string); isText && st["keys"] == true && strings.ContainsAny(v, "\r\n") {
			return false
		}
	}
	return true
}
