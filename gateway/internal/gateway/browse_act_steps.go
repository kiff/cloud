package gateway

import (
	"net/url"
	"strings"
)

// browseActTool is planque's fill-and-click tool, by its exact vendor name.
const browseActTool = "browse_act"

// browseActMaxSteps is the most steps planque's schema allows in one call.
const browseActMaxSteps = 20

// browseActStepKeys are the keys each step kind may carry, as planque's
// schema lists them (additionalProperties: false). A step with any other
// key, or of any other kind, is read as submitting.
var browseActStepKeys = map[string][]string{
	"fill":   {"fill", "label", "value", "submits", "keys", "sealed"},
	"select": {"select", "option", "label"},
	"click":  {"click", "label", "submits", "to"},
	"check":  {"check", "label"},
	"press":  {"press", "key", "label", "submits"},
	"scroll": {"scroll"},
	"back":   {"back"},
}

// browseActStepsClass is a planque browse_act call's class from its steps:
// a write when no step submits anything, else irreversible. What submits is
// decided by the page, never by the call: planque's Matches refuses, before
// anything runs and in both browsers, a step whose submits isn't the page's
// (a control the read marks as submitting, Enter or a typed line break in a
// field). So an absent submits reads as false, and these fail closed, each
// classing the whole call irreversible:
//   - steps that isn't a list of 1 to 20 objects;
//   - a step of no known kind, of more than one kind, or with a key its
//     kind doesn't take;
//   - submits that is anything but absent or false;
//   - any press (a key on a focused control can activate it; Enter in a
//     field submits its form);
//   - a fill typed key by key whose value holds a line break, or that isn't
//     text;
//   - a sealed fill (a saved sign-in: the person's, never a write).
//
// It holds only beside the send fence on every act in both browsers and the
// page marking refused-word controls and personal fields as submitting
// (the browser risk table, row 4): until those are live, its switch
// (KIFF_BROWSE_ACT_STEPS) stays off.
//
// With getSearch (the risk table's row 5, its own switch), the call's last
// step may also be a search: see getSearchStep.
func browseActStepsClass(callArgs map[string]any, getSearch bool) Class {
	steps, ok := callArgs["steps"].([]any)
	if !ok || len(steps) == 0 || len(steps) > browseActMaxSteps {
		return ClassIrreversible
	}
	for i, raw := range steps {
		step, ok := raw.(map[string]any)
		if !ok {
			return ClassIrreversible
		}
		if getSearch && i == len(steps)-1 && getSearchStep(step, callArgs["url"]) {
			continue
		}
		if stepSubmits(step) {
			return ClassIrreversible
		}
	}
	return ClassWrite
}

// getSearchStep says whether step is a same-site GET search, the risk
// table's row 5: a press of Enter or a click, marked submitting, that
// carries the form the page submits, as the driver read it at submit and
// checks against the request the page then makes (it sends nothing if the
// method or host differs, and refuses the mark on a form with a personal,
// password, card or code field). KIFF reads only the mark, so each part of
// it fails closed:
//   - the step has exactly its kind's keys plus form, and submits is true;
//   - form is exactly {method, action}; method is "get" (a POST or a
//     dialog submit stays irreversible);
//   - action is an absolute https address with no query, fragment, user or
//     port, and its host is exactly the host of the call's own url, itself
//     https (a site's third-party search host asks: kept to the exact host,
//     never its registrable domain).
//
// Only the last step may be one: the page the search opens is a new read,
// and a step after it would act on a page nobody read.
func getSearchStep(step map[string]any, callURL any) bool {
	kind := ""
	switch {
	case step["press"] != nil && step["click"] == nil:
		kind = "press"
		if step["key"] != "Enter" {
			return false
		}
	case step["click"] != nil && step["press"] == nil:
		kind = "click"
	default:
		return false
	}
	for k := range step {
		if k != "form" && !contains(browseActStepKeys[kind], k) {
			return false
		}
	}
	if step["submits"] != true {
		return false
	}
	form, ok := step["form"].(map[string]any)
	if !ok || len(form) != 2 || form["method"] != "get" {
		return false
	}
	action, ok := form["action"].(string)
	if !ok {
		return false
	}
	page, ok := callURL.(string)
	if !ok {
		return false
	}
	a, err := url.Parse(action)
	if err != nil || !plainHTTPS(a) || a.RawQuery != "" || a.ForceQuery || a.Fragment != "" || strings.Contains(action, "#") {
		return false
	}
	p, err := url.Parse(page)
	if err != nil || !plainHTTPS(p) {
		return false
	}
	return strings.EqualFold(a.Hostname(), p.Hostname())
}

// plainHTTPS: an absolute https address on a named host, with no user and
// no port.
func plainHTTPS(u *url.URL) bool {
	return u.Scheme == "https" && u.Host != "" && u.User == nil && u.Port() == "" && u.Opaque == ""
}

// stepSubmits says whether one step may submit, read as browseActStepsClass
// says: true for anything it can't read as not submitting.
func stepSubmits(step map[string]any) bool {
	kind := ""
	for k := range browseActStepKeys {
		if _, ok := step[k]; ok {
			if kind != "" {
				return true
			}
			kind = k
		}
	}
	if kind == "" {
		return true
	}
	allowed := browseActStepKeys[kind]
	for k := range step {
		if !contains(allowed, k) {
			return true
		}
	}
	if v, ok := step["submits"]; ok && v != false {
		return true
	}
	switch kind {
	case "press":
		return true
	case "fill":
		if _, sealed := step["sealed"]; sealed {
			return true
		}
		if v, ok := step["value"]; ok {
			s, isText := v.(string)
			if !isText {
				return true
			}
			if keys, ok := step["keys"]; ok && keys != false && containsLineBreak(s) {
				return true
			}
		}
		if v, ok := step["keys"]; ok && v != true && v != false {
			return true
		}
	}
	return false
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func containsLineBreak(s string) bool {
	for _, r := range s {
		if r == '\n' || r == '\r' {
			return true
		}
	}
	return false
}
