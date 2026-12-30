package gateway

import (
	"encoding/json"
	"maps"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kiff/cloud/contract"
)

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
	"press": true, "key": true, "scroll": true, "back": true, "keys": true, "sealed": true, "saved": true, "label": true, "submits": true, "to": true, "form": true}

// safeKeys are the keys a press may be read as submitting nothing on:
// moving focus or the view. Enter, NumpadEnter and Space activate what has
// focus (a submit button among them), so they're never here.
var safeKeys = map[string]bool{"tab": true, "shift+tab": true, "arrowup": true, "arrowdown": true, "arrowleft": true,
	"arrowright": true, "escape": true, "home": true, "end": true, "pageup": true, "pagedown": true}

// stepsSubmitNothing says whether steps is a list of browser steps none of
// which submits anything. It fails closed: false unless every step is read
// and none submits. Submitting is any of:
//   - a step other than scroll without an explicit submits false, or with
//     submits true: a click, a select whose page sends on change, a check,
//     a press acting on whatever has focus, and a back that may land on a
//     page that re-sends a form (a back has no ref, so no driver checks its
//     submits against the page: KIFF takes only an explicit false);
//   - a press of any key but moving focus or the view (safeKeys), whatever
//     submits says;
//   - a submit (a click, or an Enter, with submits true) unless the driver
//     marked what it sends as a GET to an https address (getForm): a GET
//     sends only what's in the form's fields, to the address the driver
//     read, and both drivers stop a submit that would send anything else
//     (form_mismatch) and fence the tab to that form's host. A form holding
//     a password, card, code, personal or file field gets no mark from the
//     drivers, so no step can name it. A POST, a dialog, an http or any
//     other address, a missing or extra key, or a form on any other step
//     stays a submit;
//   - any fill, for now. Where a typed value came from (the person's own
//     records, or the job's words) is the agents runtime's mark, not the
//     step's, and it isn't built yet: a value from the person's mail typed
//     into a page is data leaving, and unknown is the careful case. A fill
//     becomes a write only once KIFF reads that mark from the runtime's side
//     of the call.
//
// An empty list, a step that isn't an object, a key KIFF doesn't know, or
// a step without exactly one kind is never read as submitting nothing.
func stepsSubmitNothing(steps any) bool {
	return stepsSubmitNothingMarked(steps, nil)
}

// MarkRequest and MarkRecords are the agents runtime's marks of where a
// value a call types came from (provenance.go), by the ref of the field it
// fills: the person's own words in this run, or a value read from their
// records. Any other mark, or none, is unknown.
const (
	MarkRequest = "request"
	MarkRecords = "records"
	MarkUnknown = "unknown"
)

// maxTypedSearch is the longest value a fill may type and still submit
// nothing: a search, not a message.
const maxTypedSearch = 100

// stepsSubmitNothingMarked is stepsSubmitNothing for a call the runtime
// marked (marks, by ref). Only MarkRequest on a fill's own ref changes
// anything: that fill then submits nothing when it says submits false,
// isn't typed key by key, and its value is one printable line of at most
// maxTypedSearch characters.
func stepsSubmitNothingMarked(steps any, marks map[string]string) bool {
	list, ok := steps.([]any)
	if !ok || len(list) == 0 {
		return false
	}
	for _, raw := range list {
		st, ok := raw.(map[string]any)
		if !ok || !stepSubmitsNothing(st, marks) {
			return false
		}
	}
	return true
}

func stepSubmitsNothing(st map[string]any, marks map[string]string) bool {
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
	// A saved step fills a sign-in saved on the owner's phone (and v1's
	// sealed handle one saved in Chrome): never read as submitting nothing.
	if _, sealed := st["sealed"]; sealed {
		return false
	}
	if _, saved := st["saved"]; saved {
		return false
	}
	switch kind {
	case "":
		return false
	case "fill":
		ref, _ := st["fill"].(string)
		return marks[ref] == MarkRequest && fillTypesASearch(st)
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
	if form, marked := st["form"]; marked {
		// Only a submit names the form it sends, and only a GET one lowers it.
		return submitsGet(kind, st) && getForm(form)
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
	}
	return true
}

// submitsGet says whether st is a submit a driver marks with the form it
// sends: a click on a ref, or an Enter in a field, with submits true.
// Space activates whatever has focus, and NumpadEnter is never marked, so
// neither is read here.
func submitsGet(kind string, st map[string]any) bool {
	if st["submits"] != true {
		return false
	}
	switch kind {
	case "click":
		return true
	case "press":
		key, _ := st["key"].(string)
		return key == "Enter"
	}
	return false
}

// getForm says whether v is a driver's mark of a GET submit to an https
// address (planque's browser.FormMark, the owner's Chrome's formMark):
// the keys method and action, alone or with both enctype and fields; the
// method get in any case, as written (the drivers write it from the
// browser's getter, so there's nothing to trim); the action written as
// https:// exactly (a parser would lower HTTPS: or take a scheme no driver
// writes), then parsed, with a host, no user info, no query and no
// fragment. The address is the form's own, as the driver read it, never a
// word on the page.
//
// With enctype and fields, the mark also says what the form can send, so
// the permit KIFF signs names it: enctype is urlencoded, the only one a mark
// is given for, and fields is each name the form can send with the most
// times it can go out, never a value (markFields). The drivers take it from
// the form's structure at the read, so the act's own steps (a box ticked, an
// option picked) never change it, and they hold the request itself to it:
// a name outside it, or sent more often than its count, fails before
// anything leaves. The two-key mark stays read until both drivers write the
// four.
func getForm(v any) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	if search, marked := m[formSearch]; marked {
		if search != true || len(m) != 5 {
			return false
		}
		m = maps.Clone(m)
		delete(m, formSearch)
	}
	switch len(m) {
	case 2:
	case 4:
		if m["enctype"] != formURLEncoded || !markFields(m["fields"]) {
			return false
		}
	default:
		return false
	}
	method, ok := m["method"].(string)
	if !ok || !strings.EqualFold(method, "get") {
		return false
	}
	action, ok := m["action"].(string)
	if !ok || !strings.HasPrefix(action, "https://") {
		return false
	}
	u, err := url.Parse(action)
	return err == nil && u.Host != "" && u.Hostname() != "" && u.User == nil &&
		u.Opaque == "" && u.RawQuery == "" && !u.ForceQuery && u.Fragment == ""
}

// formSearch is the key of a form's mark that says the page itself makes its field a search: an input of type search, or a form
// with a search role or inside a search landmark, with no field of several lines. The browser reads it from the page's structure,
// writes true beside the four other keys, and leaves it out of any other form.
const formSearch = "search"

// formCounts is the key of a form's mark with the small numbers its request sends that no field shows and no step types, as a
// shop's script puts them in: by the name they go under, "1", or "1, 3" for a name that's sent twice (contract.SmallNumbers).
// The connection sends that request with those numbers or not at all.
const formCounts = "counts"

// markCounts says whether v is a mark's counts: at least one name, each one of fields and with no more numbers than it can be sent.
func markCounts(v, fields any) bool {
	counts, _ := v.(map[string]any)
	names, _ := fields.(map[string]any)
	for name, raw := range counts {
		numbers, ok := raw.(string)
		most, sent := markCount(names[name])
		if !ok || !sent || !contract.SmallNumbers(numbers, int(most)) {
			return false
		}
	}
	return len(counts) > 0
}

// saysNumbers says whether any step of steps sends a form whose mark says numbers.
func saysNumbers(steps any) bool {
	list, _ := steps.([]any)
	return slices.ContainsFunc(list, func(raw any) bool {
		st, _ := raw.(map[string]any)
		form, _ := st["form"].(map[string]any)
		_, said := form[formCounts]
		return said
	})
}

// formURLEncoded is the enctype a form mark is given for, and formInParts the other one that a form that posts may have
// (sendsNothingWritten). A form that gets is never sent in parts, so a mark that says so is none.
const (
	formURLEncoded = "application/x-www-form-urlencoded"
	formInParts    = "multipart/form-data"
)

// maxMarkFields, maxMarkCount, maxMarkName and maxMarkNames bound a mark's
// fields: a form the read found with more names, a name sent more times, a
// longer name or longer names in all takes no mark. A name is the page's
// own text, so its bound keeps a value from riding in the mark as a name.
const (
	maxMarkFields = 64
	maxMarkCount  = 64
	maxMarkName   = 128
	maxMarkNames  = 2048
)

// markFields says whether v is a form mark's fields: an object of at least
// one and at most maxMarkFields names, each a name (markName), with a count
// that is a whole number from 1 to maxMarkCount, and the names' bytes at
// most maxMarkNames in all. A name the form can't send isn't listed, so a
// zero count is no mark. A count is the most times its name can go out
// (each control carrying it, a multiple select's options), fixed at the
// read; the values stay in the driver.
func markFields(v any) bool {
	fields, ok := v.(map[string]any)
	if !ok || len(fields) == 0 || len(fields) > maxMarkFields {
		return false
	}
	total := 0
	for name, raw := range fields {
		n, ok := markCount(raw)
		if !markName(name) || !ok || n < 1 || n > maxMarkCount {
			return false
		}
		total += len(name)
	}
	return total <= maxMarkNames
}

// stepsToBuy says whether steps do no more than a purchase needs, by their structure and never by a word on the page, and
// gives each text they type that isn't a search or a quantity: only the Card that buys can say those are its person's own
// address. ok is false for anything KIFF can't read whole, as stepsSubmitNothing is.
//
// A form goes only with the page's mark of what it sends, by GET or POST: the connection gives one to no form that holds a
// password, a card, a code, a file, or a field for a person's email, name, phone or address, and holds the request to it. So
// what's put in a cart goes, and a message, a newsletter, a sign-up or an account's settings don't. The job's own words are a
// search only where this call sends them by GET and sends nothing by POST: left in a field, the next call could send them as a
// message, so they're told like any other text. Paying, placing an order
// and typing into a password, card or code field are refused at the page whatever a Card says.
//
// theirs says that one of them sends a form that holds the person's name or address and nothing else of theirs, to the site the page
// is on: that goes only where the Card names the shop.
func stepsToBuy(steps any, marks map[string]string, site string) (typed []string, theirs, ok bool) {
	list, _ := steps.([]any)
	if len(list) == 0 {
		return nil, false, false
	}
	searched := lastSearch(list)
	for i, raw := range list {
		st, _ := raw.(map[string]any)
		of := marks
		if i > searched {
			of = nil
		}
		if stepSubmitsNothing(st, of) {
			continue
		}
		kinds := 0
		for k := range st {
			if !stepKeys[k] {
				return nil, false, false
			}
			if slices.Contains(stepKinds, k) {
				kinds++
			}
		}
		if kinds != 1 || st["sealed"] != nil || st["saved"] != nil || st["keys"] != nil {
			return nil, false, false
		}
		switch {
		case st["fill"] != nil:
			ref, _ := st["fill"].(string)
			value, isText := st["value"].(string)
			// planque's tool asks for the word on a field only where it's true, and runs one left out as false: it refuses at the
			// page a field that sends and doesn't say so (browser.Matches). So left out is false here too, and anything else that
			// isn't true or false is a step KIFF can't read.
			submits, said := st["submits"]
			sends, isBool := submits.(bool)
			if ref == "" || !isText || said && !isBool || st["form"] != nil {
				return nil, false, false
			}
			if !sends && quantity(value) {
				continue
			}
			typed = append(typed, value)
		case st["click"] != nil:
			own := holdsNameAndAddress(st["form"], site)
			if ref, _ := st["click"].(string); ref == "" || st["submits"] != true || !own && !sendsNothingWritten(st["form"]) {
				return nil, false, false
			}
			theirs = theirs || own
		default:
			return nil, false, false
		}
	}
	return typed, theirs, true
}

// formHolds is the key of a form's mark that says which kinds of a person's details the form has a field for, beside its host: the
// browser reads them from the page's structure, and says "other" of any field it can't place.
const formHolds = "holds"

// holdsNameAndAddress says whether v is a page's mark of a form that goes to site, the page's own, letter for letter, and holds
// nothing of a person's but their name and address.
func holdsNameAndAddress(v any, site string) bool {
	m, _ := v.(map[string]any)
	holds, _ := m[formHolds].([]any)
	if len(m) != 2 || site == "" || m[formHost] != "https://"+site || len(holds) == 0 {
		return false
	}
	return !slices.ContainsFunc(holds, func(kind any) bool { return kind != "name" && kind != "address" })
}

// quantity says whether v is how many of a thing: a whole number of at most three digits.
func quantity(v string) bool {
	return contract.SmallNumbers(v, 1)
}

// lastSearch is where list last sends a form by GET, or -1 where it doesn't or sends one by anything else.
func lastSearch(list []any) int {
	last := -1
	for i, raw := range list {
		st, _ := raw.(map[string]any)
		form, sends := st["form"].(map[string]any)
		if !sends {
			continue
		}
		if method, _ := form["method"].(string); !strings.EqualFold(method, "get") {
			return -1
		}
		last = i
	}
	return last
}

// sendsNothingWritten says whether v is a page's mark of a form it sends by GET or POST to an https address. It may say
// numbers that no field shows (formCounts), which no other reader of a mark takes: a call with them never passes for a look.
func sendsNothingWritten(v any) bool {
	m, _ := v.(map[string]any)
	if counts, said := m[formCounts]; said {
		if !markCounts(counts, m["fields"]) {
			return false
		}
		m = maps.Clone(m)
		delete(m, formCounts)
	}
	if method, _ := m["method"].(string); strings.EqualFold(method, "post") {
		m = maps.Clone(m)
		m["method"] = "get"
		// A form that posts may send its fields in parts, as many shops' carts do. The mark says the same of it:
		// each name and how often, never a value.
		if m["enctype"] == formInParts {
			m["enctype"] = formURLEncoded
		}
	}
	return getForm(m)
}

// browseAct is planque's tool that fills in and clicks on a page, by its own name (contract.ActBesidePay), and actSteps is
// the argument with what it does there.
const (
	browseAct = "browse_act"
	actSteps  = "steps"
)

// toBuy is stepsToBuy of a call of the browser's page tool, and byWords whether it's so only by the marks of the person's own
// words, which KIFF takes on a run it checked and on no other (ClassWordsParam). The tool is known as the pay is: by its own
// name on one of planque's grants, with no word from the connection about an app. Its class is another matter, and stays what
// it is. And its connection has its yes: with no approved profile in force the person hasn't signed where it goes, so the call
// asks here, whatever planque would do with it. A mark of the person's records that's on none of the fields filled in here is about something KIFF can't place, so
// the call isn't one a purchase needs.
//
// at is the site it all happens on, where the call types something only the Card can say is the person's own, or sends a form that
// holds it (stepsToBuy); "" where it does neither, or where KIFF can't name the page: a text typed there then asks.
func (t Tool) toBuy(args map[string]any) (typed []string, at string, byWords, ok bool) {
	if t.classedName() != browseAct || !onPlanqueGrant(t) || t.ProfileRevision == nil {
		return nil, "", false, false
	}
	steps := args[actSteps]
	for ref, m := range t.marks {
		if m == MarkRecords && !fills(steps, ref) {
			return nil, "", false, false
		}
	}
	page, _ := args["url"].(string)
	site, _ := siteOf(page)
	typed, theirs, ok := stepsToBuy(steps, t.marks, site)
	if !ok {
		return nil, "", false, false
	}
	if theirs || len(typed) > 0 {
		at = site
	}
	bare, _, asBare := stepsToBuy(steps, nil, site)
	return typed, at, !asBare || !slices.Equal(bare, typed), true
}

// pageStep is which step a call of the browser's page tool is, by what it does (contract.ClassArgStep), or "": one that its
// owner may let go by itself, on a site their yes to the connection names, as planque opens them.
//
//   - A search: one text, in the person's own words by the runtime's mark (fillTypesASearch), then one click or Enter that sends
//     a form the browser marked as only fetching (getForm) and as the page's own search (formSearch), to the page's own site. A
//     message to a shop can fetch too, and fits in a line, so what fits says nothing. The browser marks no form with a password,
//     a card, a file or a personal field, and holds the request to the mark. Nothing else is filled, ticked, picked or pressed, and
//     no value of the call is out of the person's records.
//   - A scroll, alone.
func (t Tool) pageStep(args map[string]any) string {
	if t.classedName() != browseAct || !onPlanqueGrant(t) || t.ProfileRevision == nil || t.carriesARecord(t.marks) {
		return ""
	}
	list, _ := args[actSteps].([]any)
	page, _ := args["url"].(string)
	site, ok := siteOf(page)
	if !ok || !contract.OnSites(site, t.SignedSites) || !stepsSubmitNothingMarked(list, t.marks) {
		return ""
	}
	typed, sent := 0, 0
	for _, raw := range list {
		st, _ := raw.(map[string]any)
		form, _ := st["form"].(map[string]any)
		action, _ := form["action"].(string)
		switch to, ok := siteOf(action); {
		case st["scroll"] != nil:
		case st["fill"] != nil && sent == 0:
			typed++
		case form[formSearch] == true && ok && to == site && typed == 1 && sent == 0:
			sent++
		default:
			return ""
		}
	}
	switch {
	case sent == 1:
		return contract.StepSearch
	case typed == 0:
		return contract.StepScroll
	}
	return ""
}

// formHost is the one key of a driver's mark of a form that holds what a person would mind losing: where the form is sent,
// and nothing of what's in it. An empty one says that the driver couldn't read it.
const formHost = "host"

// formSentTo is the site that a call's form goes to and the page's own, where the browser marked a form that's sent to
// another site than the one the call names. It says so to the person who is asked, and lowers and raises nothing: a step
// with this mark is one KIFF can't class (getForm), and asks as it did. The mark comes in the taf's words, and the browser
// refuses the step where its form isn't sent there, so what's said is so of any call that's made. It's said of the whole
// call: where one step sends a form elsewhere, or doesn't say where, no site is named.
func (t Tool) formSentTo(args map[string]any) (to, from string, ok bool) {
	if t.classedName() != browseAct || !onPlanqueGrant(t) {
		return "", "", false
	}
	page, _ := args["url"].(string)
	if from, ok = siteOf(page); !ok {
		return "", "", false
	}
	steps, _ := args[actSteps].([]any)
	for _, raw := range steps {
		st, _ := raw.(map[string]any)
		// A field filled in sends no form: one for a person's own details says submits for what the page may suggest as it's typed.
		if st["form"] == nil && (st["submits"] != true || st["fill"] != nil && st["keys"] == nil) {
			continue
		}
		form, _ := st["form"].(map[string]any)
		at, _ := form[formHost].(string)
		// A mark is a site and no more: with a path, a query or a name in it, it isn't one the browser wrote.
		site, isSite := siteOf(at)
		if _, holds := form[formHolds]; len(form) != 1 && !(holds && len(form) == 2) || !isSite || at != "https://"+site || site == from || to != "" && site != to {
			return "", "", false
		}
		to = site
	}
	return to, from, to != ""
}

// siteOf is an https address's host as a browser writes it, with its port where that isn't https's own, so that one site has
// one spelling. A name that ends in a dot is another site to a browser and the same one to a person, so it's taken for none.
func siteOf(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Opaque != "" {
		return "", false
	}
	name, port := strings.ToLower(u.Host), u.Port()
	host := strings.TrimSuffix(strings.TrimSuffix(name, port), ":")
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil {
			return "", false
		}
		if n != 443 {
			host += ":" + strconv.Itoa(n)
		}
	}
	if strings.HasSuffix(u.Hostname(), ".") {
		return "", false
	}
	for _, r := range host {
		if r <= ' ' || r > '~' {
			return "", false // a browser writes a host in ASCII: anything else isn't its word
		}
	}
	return host, true
}

// fills says whether a step of steps fills in the field ref.
func fills(steps any, ref string) bool {
	list, _ := steps.([]any)
	return slices.ContainsFunc(list, func(raw any) bool {
		st, _ := raw.(map[string]any)
		return ref != "" && st["fill"] == ref
	})
}

// markName says whether name is a field's name as a mark may carry it: not
// empty, at most maxMarkName bytes of valid UTF-8, with no control
// character (a newline, a tab, a NUL, and the rest of Unicode's Cc).
func markName(name string) bool {
	if name == "" || len(name) > maxMarkName || !utf8.ValidString(name) {
		return false
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// markCount is a count as the call's arguments carry it: a JSON number
// written as a whole number (splitArgs decodes numbers as json.Number;
// another decoder's float64 is read only when it is whole).
func markCount(v any) (int64, bool) {
	switch n := v.(type) {
	case json.Number:
		i, err := strconv.ParseInt(string(n), 10, 64)
		return i, err == nil
	case float64:
		if n != math.Trunc(n) || n < 0 || n > maxMarkCount {
			return 0, false
		}
		return int64(n), true
	}
	return 0, false
}

// fillTypesASearch says whether a fill step, typed with the job's own
// words, submits nothing: an explicit submits false (a personal field
// reads true), not key by key, and a value of one line of at most
// maxTypedSearch characters.
func fillTypesASearch(st map[string]any) bool {
	if ref, ok := st["fill"].(string); !ok || ref == "" {
		return false
	}
	if submits, ok := st["submits"].(bool); !ok || submits {
		return false
	}
	if _, keys := st["keys"]; keys {
		return false
	}
	v, ok := st["value"].(string)
	if !ok || !utf8.ValidString(v) || utf8.RuneCountInString(v) > maxTypedSearch {
		return false
	}
	for _, r := range v {
		// One line, printable only: no control, format (zero-width
		// included) or unassigned character.
		if !unicode.IsPrint(r) && r != ' ' || unicode.Is(unicode.Cf, r) {
			return false
		}
	}
	return true
}
