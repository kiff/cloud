package handlers

import (
	"encoding/json"
	"net/url"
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

// sayingWhatGoes is v, a held call's view as withHeldWords made it, with its sentence naming what the call types and its site. Only
// where its person is signed in and about to answer: what a mail or a notice says of the call keeps the sentence that names
// nothing, since a value of theirs isn't for a lock screen. One KIFF can't read whole, or no longer holds, and a language with
// no such sentence yet, keep it too.
func sayingWhatGoes(v map[string]any, e mandate.Exception, w *words.Words) map[string]any {
	said, _ := v["reason_text"].(string)
	general := w.HeldRecordsOut()
	if e.Request.EachCallWhy != eachCallWhyRecords || general == "" || !strings.Contains(said, general) {
		return v
	}
	args, _ := v["arguments"].(json.RawMessage)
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

// typedInto are the values that a call of the browser's page tool types, in order and each once, and the site of the page it types
// them on. None where a step fills in something the agent never read (a saved value) or that can't be read: what's named must be all.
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
		if _, saved := step["saved"]; saved {
			return nil, ""
		}
		raw, types := step["value"]
		if !types {
			continue
		}
		var value string
		if json.Unmarshal(raw, &value) != nil {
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
