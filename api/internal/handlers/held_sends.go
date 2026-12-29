package handlers

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"unicode"

	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/words"
	"github.com/kiff/cloud/contract"
)

// A step that types something its agent read from its person's records asks each time. "A value from your records to a site" left
// them to look for the value under Details, on a small screen, to learn that it was the name of a town. So whoever is asked reads
// what goes, and where.

// heldValueMax is how much of one typed value the sentence says: the rest is under Details, whole.
const heldValueMax = 60

// askedAs is a held call's view as whoever is signed in and may answer it reads it: withHeldWords, with what the call sends in its
// sentence. That's read of its arguments as they'll be sent, which withHeldWords puts shorter for show.
func askedAs(v map[string]any, e mandate.Exception, appBaseURL string, w *words.Words) map[string]any {
	args, _ := v["arguments"].(json.RawMessage)
	return sayingWhatGoes(withHeldWords(v, e, appBaseURL, w), e, args, w)
}

// sayingWhatGoes is v, a held call's view as withHeldWords made it, with its sentence naming what the call types and its site. Only
// where its person is signed in and about to answer: what a mail or a notice says of the call keeps the sentence that names
// nothing, since a value of theirs isn't for a lock screen. One KIFF can't read whole, or no longer holds, and a language with
// no such sentence yet, keep it too.
func sayingWhatGoes(v map[string]any, e mandate.Exception, args json.RawMessage, w *words.Words) map[string]any {
	said, _ := v["reason_text"].(string)
	general := w.HeldRecordsOut()
	if e.Request.EachCallWhy != eachCallWhyRecords || general == "" || !strings.Contains(said, general) {
		return v
	}
	vendor, _ := v["vendor_tool"].(string)
	if !contract.IsBrowseAct(e.Action) && !contract.IsBrowseAct(vendor) {
		return v
	}
	values, site := typedInto(args)
	if len(values) == 0 || site == "" {
		return v
	}
	for i, value := range values {
		if !readsAsItIs(value) {
			return v
		}
		values[i] = cut(value, heldValueMax)
	}
	if line := w.HeldSends(values, cardwords.Escaped(site)); line != "" {
		v["reason_text"] = strings.Replace(said, general, line, 1)
	}
	return v
}

// readsAsItIs says that value, set between quote marks in a sentence, is read as what it is: with a character that nobody sees, or a
// quote mark that ends it early and names another site after it, it isn't. Its own letters stay, whatever their script.
func readsAsItIs(value string) bool {
	return !strings.ContainsFunc(value, func(r rune) bool {
		return tenant.HiddenRune(r) || unicode.In(r, unicode.Pi, unicode.Pf) && r != '’' || strings.ContainsRune("\"„‚＂", r)
	})
}

// stepParts are the parts that each kind of step on a page may have, by the part that names it, and what of it is a value that goes
// to the site: "" for a step that types and picks nothing. A kind that isn't here, such as a box that's ticked or a saved value, or
// a part that isn't, may send what no sentence of ours names. "keys" says whether the value beside it is typed one key at a time, and
// "key" is one of the four that may be pressed: neither is text that somebody wrote.
var stepParts = map[string]struct {
	sends string
	with  []string
}{
	"fill":   {"value", []string{"keys"}},
	"select": {"option", nil},
	"click":  {"", []string{"to", "form"}},
	"press":  {"", []string{"key", "form"}},
	"scroll": {"", nil},
	"back":   {"", nil},
}

// typedInto are the values that a call of the browser's page tool types or picks, in order and each once, and the site of the page.
// The page tool runs each step only while the page is the one it was read from, on the site of the call's own url, so that's where
// they go. What's named must be all that the call adds: none where one step isn't wholly known (stepParts), or can't be read. What an
// earlier call typed from their records on that page was asked by itself, and what the page had is its site's own.
func typedInto(args json.RawMessage) (values []string, site string) {
	var call struct {
		URL   string                       `json:"url"`
		Steps []map[string]json.RawMessage `json:"steps"`
	}
	if json.Unmarshal(args, &call) != nil {
		return nil, ""
	}
	seen := map[string]bool{}
	for _, step := range call.Steps {
		value, known := sentBy(step)
		if !known {
			return nil, ""
		}
		if value = strings.Join(strings.Fields(value), " "); value != "" && !seen[value] {
			seen[value] = true
			values = append(values, value)
		}
	}
	u, err := url.Parse(call.URL)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" {
		return nil, ""
	}
	return values, strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}

// sentBy is the value that one step types or picks, "" for none, and whether the step is wholly known: of one kind, with that kind's
// parts alone, and a form whose mark KIFF knows, with no number in it that the page's script puts there (markKeys).
func sentBy(step map[string]json.RawMessage) (value string, known bool) {
	kind := ""
	for part := range step {
		if _, names := stepParts[part]; names {
			if kind != "" {
				return "", false
			}
			kind = part
		}
	}
	of, ok := stepParts[kind]
	if !ok {
		return "", false
	}
	for part, raw := range step {
		if part != kind && part != "label" && part != "submits" && part != of.sends && !slices.Contains(of.with, part) {
			return "", false
		}
		if part != "form" {
			continue
		}
		var form map[string]json.RawMessage
		if json.Unmarshal(raw, &form) != nil {
			return "", false
		}
		for name := range form {
			if !markKeys[name] && name != "host" || name == "counts" {
				return "", false
			}
		}
	}
	if raw, sends := step[of.sends]; sends && json.Unmarshal(raw, &value) != nil {
		return "", false
	}
	return value, true
}
