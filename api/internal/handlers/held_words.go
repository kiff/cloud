package handlers

import (
	"encoding/json"
	"maps"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/cardwords"
	minorunits "github.com/kiff/cloud/api/internal/currency"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/profile"
	"github.com/kiff/cloud/api/internal/words"
	"golang.org/x/text/currency"

	"github.com/kiff/cloud/contract"
)

// A held call in the owner's words: what it is,
// its amount, why it's held and what it's on, written here so every app
// shows KIFF's own and none builds them. It reads a view after annotate
// has put the units on it and the title on it, and adds:
//
//   - summary: "Refund a payment", or with what it's on when KIFF keeps no
//     arguments ("Refund a payment order-42");
//   - amount {minor, unit, scale} and amount_text ("$45"), when the call
//     has one KIFF can name;
//   - moves {read, minor, currency, scale, text}: for a call of class
//     money, what it moves as KIFF read it (heldMoves), or {read: false}
//     when KIFF couldn't read an amount in a currency; never from the
//     taf's words;
//   - reason_text: "$45 is over the $40 limit for one call", or the
//     breach's own words when its amount isn't in one unit; and, once
//     another run asked for the same call while it waited, that it's one
//     question and done once (count and last_at say how often, and when);
//   - on each breach, outcome_text: what it is ("Over the Card's total"),
//     so an app labels a breach with KIFF's words, never its own;
//   - mail {to, cc, bcc, from, subject, body, format, attachments, ...}: a
//     held mail send in its parts, only when all of it can be drawn
//     (held_mail.go);
//   - details: every argument written out in full, as tafs'
//     contracts/held-arguments.json says (a plain value on its line, a list's
//     items and an object's fields below it, indented), but the amount and
//     the gateway's own (kiff_operation_id, kiff_reason, kiff_about). What
//     its connection fixes stands last, under who set it (held_fixed.go);
//   - answer_url: the hold's own page, where a person answers it (item 23);
//   - install {taf, n}: for Coach's held version_install, the version it
//     installs (item 22);
//   - taf_about and taf_reason: the taf's own words about the call, when it
//     sent them (taf_words.go). Apps show them as the taf's, as plain text,
//     and never in place of KIFF's amount, reason or summary.
//
// Its amount and reason are in w's language.
func withHeldWords(v map[string]any, e mandate.Exception, appBaseURL string, w *words.Words) map[string]any {
	v["answer_url"] = appBaseURL + "/needs-you/" + url.PathEscape(e.ID)
	if in := heldInstall(e.Action, v["arguments"]); in != nil {
		v["install"] = in
	}
	title, _ := v["title"].(string)
	vendor, _ := v["vendor_tool"].(string)
	name := ""
	if signed, ok := v["title"].(signedTitle); ok {
		v["title"] = string(signed)
		name = cardwords.Name(e.Action, string(signed))
	} else {
		name = heldName(e.Action, title, vendor)
	}
	args, _ := v["arguments"].(json.RawMessage)
	fixed, _ := v[fixedKey].(fixedShown)
	delete(v, fixedKey)
	order := "" // that this step may place an order, and of what total
	if len(args) > 0 {
		args, order = mayOrderSaid(e.Action, args, w)
		args = shownArguments(e.Action, args)
		v["arguments"] = args
	}
	if len(args) == 0 {
		v["summary"] = cut(strings.TrimSpace(name+" "+e.EntityID), heldLineMax)
	} else {
		v["summary"] = cut(name, heldLineMax)
	}
	breaches, _ := v["breaches"].([]map[string]any)
	units, _ := v["parameter_units"].(map[string]any)
	amount, ok := heldAmount(e.Request.Parameters, units, breaches)
	if !ok {
		if amount, ok = heldFigure(e.Request, args); ok {
			units = maps.Clone(units)
			if units == nil {
				units = map[string]any{}
			}
			units[e.Request.FigureArg] = nil // said above, so its bare number isn't among the details
		}
	}
	if ok {
		var unit any // a bare number has no unit: null, never ""
		if amount.unit != "" {
			unit = amount.unit
		}
		v["amount"] = map[string]any{"minor": amount.minor, "unit": unit, "scale": amount.scale}
		v["amount_text"] = cardwords.Money(amount.minor, amount.unit, amount.scale, w)
	}
	if e.Request.Class == mandate.ClassMoney {
		v["moves"] = heldMoves(amount, ok, v["amount_text"])
	}
	v["reason_text"] = heldReason(e, breaches, amount, ok, w)
	if order != "" {
		v["reason_text"] = withOrder(order, v["reason_text"].(string), w)
	}
	if line := w.HeldAskedAgain(); e.KindOf() == mandate.KindHold && e.Count > 1 && line != "" {
		// Said where every app already shows why it waits, so its person
		// reads it before they answer, on the app they have.
		v["reason_text"] = v["reason_text"].(string) + " · " + line
	}
	// There too: an app that writes the arguments out itself draws the values
	// its connection fixes, and not who set them, nor that some can't be shown.
	for _, line := range fixed.inReason(w) {
		v["reason_text"] = v["reason_text"].(string) + " · " + line
	}
	for _, b := range breaches {
		b["outcome_text"] = outcomeWords(b, w)
	}
	// A value of the Card's scoped parameter (a recipient) is shown as the
	// string KIFF matches: escaped, so a look-alike reads as one.
	scoped := map[string]bool{}
	for _, b := range breaches {
		if r, _ := b["resource"].(string); r != "" {
			scoped[strings.ToLower(r)] = true
		}
	}
	v["details"] = append(heldDetails(fixed.without(args), e.Request.Parameters, units, scoped), fixed.fixedDetails(w)...)
	tool := vendor
	if tool == "" {
		tool = e.Action
	}
	if mail := heldMail(tool, args, e.Request.ReachesOnly); mail != nil {
		v["mail"] = mail
	}
	if e.Request.TafAbout != "" {
		v["taf_about"] = e.Request.TafAbout
	}
	if e.Request.TafReason != "" {
		v["taf_reason"] = e.Request.TafReason
	}
	return v
}

type heldMoney struct {
	minor int64
	unit  string
	scale int
}

// heldInstall is the version a held version_install installs, from its
// arguments: {taf, n}, or nil when it isn't one. Only the account's control
// server has a tool of that name (a name is one connection per account),
// so it is Coach's.
func heldInstall(action string, arguments any) map[string]any {
	if action != "version_install" {
		return nil
	}
	raw, _ := arguments.(json.RawMessage)
	var a struct {
		Taf string          `json:"taf"`
		N   json.RawMessage `json:"n"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &a) != nil || strings.TrimSpace(a.Taf) == "" {
		return nil
	}
	n, err := strconv.Atoi(strings.Trim(string(a.N), `"`))
	if err != nil || n <= 0 {
		return nil
	}
	return map[string]any{"taf": a.Taf, "n": n}
}

// signedTitle is a held call's title where the name its person signed the
// tool by says which tool it is: it stands as they signed it, with nothing
// of the tool's own name after it.
type signedTitle string

// titleHeld puts on v what a held call's tool is called: the name its person
// signed it by, else its tool's title. One draft never signs two tools by one
// name, and two drafts can: there the title stays a plain one, so heldName
// says which tool, but only where that tells them apart. The same tool of a
// connection made again reads the same with it, and gets nothing added.
func titleHeld(v map[string]any, e mandate.Exception, signed agentdrafts.NamesByAgent, titles, vendors map[string]string) {
	name := signed.Of(e.Subject, e.Action)
	if name == "" {
		if t := titles[e.Action]; t != "" {
			v["title"] = t
		}
		return
	}
	// A name signed with a tool's stand-in in it is read without it: beside another tool of that name, by the vendor's own.
	if plain := standInSaid.ReplaceAllString(name, ""); plain != name {
		vendor := ""
		for other, n := range signed[e.Subject] {
			if !strings.EqualFold(other, e.Action) && strings.EqualFold(standInSaid.ReplaceAllString(n, ""), plain) {
				vendor = vendors[e.Action]
			}
		}
		if name = plain; vendor != "" {
			name += " · " + strings.ToLower(cardwords.Words(vendor))
		}
		v["title"] = signedTitle(name)
		return
	}
	v["title"] = signedTitle(name)
	called := func(action string) string { // the signed names' actions are in lower case, the vendors' as they came
		for a, vendor := range vendors {
			if strings.EqualFold(a, action) {
				return heldName(action, name, vendor)
			}
		}
		return heldName(action, name, "")
	}
	said := called(e.Action)
	for other, n := range signed[e.Subject] {
		if !strings.EqualFold(other, e.Action) && strings.EqualFold(n, name) && called(other) != said {
			v["title"] = name
			return
		}
	}
}

// heldName is what the owner reads for a held call's action where no signed
// name says which tool it is (signedTitle): its tool's title, with the action
// in words unless the title already names it (a vendor's shared label, "Write
// Stripe API data · refund payment"), so the one call the owner approves says
// which tool.
func heldName(action, title, vendorTool string) string {
	name := cardwords.Name(action, title)
	if strings.TrimSpace(title) == "" {
		if vendorTool != "" {
			return cardwords.Words(vendorTool)
		}
		return name
	}
	// The vendor's own name for the tool, when its relay said it, is the
	// action in words: nothing of the relay's name for it is guessed away.
	if vendorTool != "" {
		words := strings.Fields(strings.ToLower(cardwords.Words(vendorTool)))
		titleWords := map[string]bool{}
		for _, w := range strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }) {
			titleWords[w] = true
		}
		if len(words) == 0 || titleWords[words[len(words)-1]] {
			return name
		}
		return name + " · " + strings.Join(words, " ")
	}
	words := strings.Fields(strings.ToLower(cardwords.ToolWords(action)))
	titleWords := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }) {
		titleWords[w] = true
	}
	// planque ends a tool's name with four letters or digits of its grant
	// ("create_refund_repg"); that's never shown.
	if n := len(words); n > 1 && len(words[n-1]) == 4 && !titleWords[words[n-1]] {
		words = words[:n-1]
	}
	if len(words) == 0 || titleWords[words[len(words)-1]] {
		return name
	}
	return name + " · " + strings.Join(words, " ")
}

// heldAmount is the amount to show above the answer: a parameter whose tool
// declares its unit, in that unit; else the parameter a breach sums, as a
// bare number; else none.
func heldAmount(params map[string]int64, units map[string]any, breaches []map[string]any) (heldMoney, bool) {
	names := make([]string, 0, len(params))
	for k := range params {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		for uk, u := range units {
			if strings.EqualFold(uk, k) {
				um, _ := u.(map[string]any)
				return heldMoney{params[k], jsonStr(um["unit"]), int(jsonInt(um["scale"]))}, true
			}
		}
	}
	for _, k := range names {
		for _, b := range breaches {
			q, _ := b["quantity"].(string)
			if strings.EqualFold(q, "sum("+k+")") {
				return heldMoney{minor: params[k]}, true
			}
		}
	}
	return heldMoney{}, false
}

// heldFigure is the sum in a call that no Card counts by it: the argument that the gateway's reviewed row says is money, as this
// call has it, in the currency it was said to be in. The figure is read from the arguments the person is asked about, and never
// from what the gateway says of them. A currency KIFF doesn't know is none, so the card says that and guesses nothing.
func heldFigure(req mandate.Request, args json.RawMessage) (heldMoney, bool) {
	var m map[string]json.RawMessage
	if req.FigureArg == "" || json.Unmarshal(args, &m) != nil {
		return heldMoney{}, false
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(m[req.FigureArg])), 10, 64)
	if err != nil {
		return heldMoney{}, false
	}
	scale, known := minorunits.Exponent(req.FigureCurrency)
	if !known {
		return heldMoney{minor: n}, true
	}
	if req.FigurePlaces != "" {
		if scale, err = strconv.Atoi(req.FigurePlaces); err != nil || scale < 0 || scale > 4 {
			return heldMoney{minor: n}, true
		}
	}
	return heldMoney{minor: n, unit: strings.ToUpper(req.FigureCurrency), scale: scale}, true
}

// heldReason is why the call is held, in one line. A call over both its
// limit for one call and a total can't be approved once, so it names the
// total. Its amounts are written as every other amount is, when the
// breach's unit is the amount's; otherwise the breach's own words.
func heldReason(e mandate.Exception, breaches []map[string]any, amount heldMoney, hasAmount bool, w *words.Words) string {
	// An invoice's finalise or send: the ask says what leaves, from what the
	// gateway read of the invoice, whichever Card asks.
	for _, x := range breaches {
		if v, _ := x["owner_ask_values"].(map[string]string); len(v) > 0 {
			code, _ := x["owner_ask"].(string)
			if text := w.OwnerAskText(code, v); text != "" {
				return text
			}
		}
	}
	var b map[string]any
	if !e.CanApproveOnce() {
		for _, x := range breaches {
			if x["outcome"] != string(mandate.OutcomePerActionExceeded) {
				b = x
				break
			}
		}
	}
	if b == nil && len(breaches) > 0 {
		b = breaches[0]
	}
	if b != nil && hasAmount && amount.unit != "" {
		unit, _ := b["unit"].(string)
		ambiguous, _ := b["unit_ambiguous"].(bool)
		if limit, ok := b["limit"].(int64); ok && strings.EqualFold(unit, amount.unit) && !ambiguous {
			scale := amount.scale
			if s, ok := b["scale"].(int); ok {
				scale = s
			}
			cap := cardwords.Money(limit, unit, scale, w)
			have := cardwords.Money(amount.minor, amount.unit, amount.scale, w)
			switch b["outcome"] {
			case string(mandate.OutcomePerActionExceeded):
				return w.OverForOneCall(have, cap)
			case string(mandate.OutcomeLimitReached):
				return w.OverTheTotal(have, cap)
			}
		}
	}
	// A count of calls, said as the Card says it: a limit of 0 means each
	// call asks first; otherwise which call this would be.
	if b != nil && b["outcome"] == string(mandate.OutcomeLimitReached) && b["quantity"] == "count" {
		// As the view built them (int64), or read back as JSON (float64, json.Number).
		limit, used, draw := jsonInt(b["limit"]), jsonInt(b["used"]), jsonInt(b["draw"])
		if limit == 0 {
			// Coach's install of a version says what the approval is for,
			// never only that each call asks: in a language without its line,
			// each call asks.
			if line := w.HeldInstall(); e.Action == installAction && line != "" {
				return line
			}
			// A call its run asked KIFF to hold says so: another call in the
			// task didn't go through. The run's code wins, as at the gateway.
			if (e.Request.OwnerAsk == words.OwnerAskRunRecord || asksRunRecord(breaches)) && w.HeldRunRecord != "" {
				return w.HeldRunRecord
			}
			// What KIFF has learned of the tool since its Card was signed is what's asked now: the Card said another thing of it.
			if line := w.HeldLearnedSince(e.Request.Class); e.Request.LearnedSince && line != "" {
				return line
			}
			// A step that sends the Card's own delivery address to a site that's no shop on it says where, and that this is why.
			if to := e.Request.AddressTo; to != "" {
				if line := w.HeldAddressGoes(to, e.Request.AddressNamed); line != "" {
					return line
				}
			}
			// A step that sends a page's form to another site names both, whether
			// it asks for what's in the form or because KIFF can't tell what it
			// does: where it goes is the one thing known of it. In a language
			// without its line, the reason below stands.
			if line := w.HeldFormSentTo(e.Request.FormTo, e.Request.FormFrom); line != "" {
				return line
			}
			// A look at somebody else's record says whose and what, and never that it can't be undone.
			if about := e.Request.ClassArgs[contract.ClassArgAbout]; about != "" && e.Request.Class == mandate.ClassIrreversible {
				if line := w.OthersRecord(about); line != "" {
					return line
				}
			}
			// A read that asks every call for what its answer hands out says
			// so (Request.EachCallWhy), and never that it moves money: it's
			// set only on a read, so no money line below can apply. In a
			// language without its line, each call asks.
			if e.Request.EachCallWhy == eachCallWhyHandOver {
				if line := w.HeldHandOver(); line != "" {
					return line
				}
				return w.EachCallAsks
			}
			if e.Request.EachCallWhy == eachCallWhyHandsOutRead {
				if line := w.HeldHandsOutRead(); line != "" {
					return line
				}
				return w.EachCallAsks
			}
			// An irreversible call no review classed, whose amount KIFF didn't
			// read, says why it asks: KIFF can't tell whether it moves money.
			// Its code is the request's; a Card that already asks each call
			// keeps its own breach, with no code (mandate.withOwnerAsk). Only
			// an amount in a currency turns it off (readMoney): a bare number a
			// Card's sum reads, or a unit that isn't one, may be a count of
			// items, and KIFF still can't tell.
			if !readMoney(amount, hasAmount) && (e.Request.OwnerAsk == words.OwnerAskUnknownMoney || asksUnknownMoney(breaches)) {
				// A browser's step on a page (a fill, a click) is no payment:
				// KIFF can't tell what it does there, by the call's tool alone.
				if profile.BrowserStem(e.Request.Action) == "browse_act" && w.HeldUnknownPageStep != "" {
					return w.HeldUnknownPageStep
				}
				if w.HeldUnknownMoney != "" {
					return w.HeldUnknownMoney
				}
			}
			// A money call KIFF read no amount for says so: the approval
			// would otherwise show neither an amount nor why there's none.
			if !readMoney(amount, hasAmount) && e.Request.Class == mandate.ClassMoney && w.HeldMoneyAmountUnread() != "" {
				return w.HeldMoneyAmountUnread()
			}
			// A call carrying a value from the owner's records out says so,
			// once no money line applies: on a checkout page, a step that may
			// pay keeps the line saying KIFF can't tell, whatever record it
			// carries. In a language without its line, each call asks.
			if e.Request.EachCallWhy == eachCallWhyRecords {
				if line := w.HeldRecordsOut(); line != "" {
					return line
				}
			}
			return w.EachCallAsks
		}
		window, _ := b["window"].(string)
		nth := w.Ordinal(used + draw)
		if b["origin"] == string(mandate.OriginGuard) {
			// KIFF's safety ceiling, never said as the owner's limit.
			return w.OverSafetyCeiling(limit, nth)
		}
		if calls, ok := cardwords.Calls(limit, window, w); ok {
			if per, _ := b["per"].(string); per != "" {
				// "1 call in any 7 days for each invoice: this would be the 2nd for in_42"
				calls += " " + cardwords.EachItem(per, w)
				if v, _ := b["value"].(string); v != "" {
					return w.WouldBeFor(calls, nth, v)
				}
			}
			return w.WouldBe(calls, nth)
		}
		return w.OverCalls(limit, nth)
	}
	if b != nil {
		if r, _ := b["reason"].(string); r != "" {
			return r
		}
	}
	if e.Reason != "" {
		return e.Reason
	}
	if b == nil {
		return w.OutsideCard
	}
	return outcomeWords(b, w)
}

// outcomeWords is what a breach is, in w's language: over the Card's limit
// for one action, over its total, each call asking (a count of 0), not one
// of its resources, or outside it.
// Each breach is served with them (outcome_text), so no app labels one
// with its own copy.
func outcomeWords(b map[string]any, w *words.Words) string {
	switch b["outcome"] {
	case string(mandate.OutcomePerActionExceeded):
		return w.OverActionLimit
	case string(mandate.OutcomeLimitReached):
		// A count of 0 is a Card that asks on every call: nothing was over
		// anything (heldReason's EachCallAsks).
		if b["quantity"] == "count" && jsonInt(b["limit"]) == 0 {
			return w.EachCallAsks
		}
		return w.OverCardTotal
	case string(mandate.OutcomeResourceOutside):
		return w.NotCardResource
	}
	return w.OutsideCard
}

// heldDetails is what a held gateway call is on, one line an argument, in
// the order of their names: the amount isn't repeated, nor KIFF's own
// operation id.
func heldDetails(args json.RawMessage, params map[string]int64, units map[string]any, scoped ...map[string]bool) []string {
	out := []string{}
	var m map[string]json.RawMessage
	if len(args) == 0 || json.Unmarshal(args, &m) != nil {
		return out
	}
	// The amount is shown above, and the gateway's own arguments (the
	// operation's id, the taf's words) are said elsewhere.
	shown := map[string]bool{contract.OperationArg: true, "kiff_reason": true, "kiff_about": true}
	for k := range params {
		shown[strings.ToLower(k)] = true
	}
	for k := range units {
		shown[strings.ToLower(k)] = true
	}
	for _, k := range argumentKeys(m) {
		if shown[strings.ToLower(k)] {
			continue
		}
		// An empty string at the top says nothing.
		var s string
		if strings.TrimSpace(string(m[k])) != "null" && json.Unmarshal(m[k], &s) == nil && s == "" {
			continue
		}
		if len(scoped) > 0 && scoped[0][strings.ToLower(k)] && json.Unmarshal(m[k], &s) == nil {
			out = append(out, visible(k)+": "+cardwords.Escaped(s))
			continue
		}
		out = append(out, argumentLines(visible(k), m[k], 0)...)
	}
	return out
}

// argumentLines is label's value as lines, as tafs'
// contracts/held-arguments.json writes them for every app: a plain value on
// its label's line; a list's items (1, 2, ...) and an object's fields (by
// key, at every level) below it, two spaces deeper each level. Nothing is
// shortened: a held browser call's steps are what the owner signs, and a
// step a line hid could click what the taf's words never said.
func argumentLines(label string, raw json.RawMessage, depth int) []string {
	pad := strings.Repeat("  ", depth)
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) == nil && list != nil {
		if len(list) == 0 {
			return []string{pad + label + ": []"}
		}
		out := []string{pad + label + ":"}
		for i, item := range list {
			out = append(out, argumentLines(strconv.Itoa(i+1), item, depth+1)...)
		}
		return out
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) == nil && obj != nil {
		if len(obj) == 0 {
			return []string{pad + label + ": {}"}
		}
		out := []string{pad + label + ":"}
		for _, k := range argumentKeys(obj) {
			out = append(out, argumentLines(visible(k), obj[k], depth+1)...)
		}
		return out
	}
	return []string{pad + label + ": " + visible(argumentText(raw))}
}

// argumentKeys is m's keys in byte order, which for UTF-8 is code point order.
func argumentKeys(m map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// visible is a line from a taf as a card draws it: no direction mark
// (U+202A-U+202E, U+2066-U+2069, U+200E, U+200F, U+061C), so a payee's name
// can't reorder what's beside it, and any other control character, a line
// break too, a space, so a value can't draw a line of its own.
func visible(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) || r == 0x200E || r == 0x200F || r == 0x061C:
		case unicode.IsControl(r):
			b.WriteByte(' ')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// plainDigitsMax is the most digits plainNumber writes a number out in.
const plainDigitsMax = 100

// heldLineMax bounds a held call's summary, in runes. Its details are never
// cut: what the owner signs is every argument.
const heldLineMax = 200

// cut is s within max runes, ending in "…" when it was longer.
func cut(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-1]) + "…"
}

// argumentText is one plain argument as text: a string as it is (an empty
// one as "", so a fill with nothing still shows), a number exactly as sent
// but written out plainly ("0.000015", never "1.5e-05"; an integer past 2^53
// too), a flag as true or false, a null as null.
func argumentText(raw json.RawMessage) string {
	t := strings.TrimSpace(string(raw))
	if t == "null" {
		return "null"
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if s == "" {
			return `""`
		}
		return s
	}
	var b bool
	if json.Unmarshal(raw, &b) == nil {
		return strconv.FormatBool(b)
	}
	return plainNumber(t)
}

// plainNumber is a JSON number written without an exponent and without
// trailing zeros after its point, as every app writes it (the iPhone reads a
// number as a Double, which keeps no scale): "1.5e-05" is "0.000015", "1E+3"
// is "1000", "1.50" is "1.5", "2.0" is "2". One that would take more than
// plainDigitsMax digits written so (counting the 0 before a point, and no
// trailing zero) is written as sent, still exact: "1e99" is a 1 and 99 zeros,
// "1e100" stays "1e100", and a taf's 1e999999999 is never a gigabyte of zeros
// (tafs' contracts/held-arguments.json, case 7).
func plainNumber(n string) string {
	sent := n
	sign := ""
	if strings.HasPrefix(n, "-") {
		sign, n = "-", n[1:]
	}
	mant, expText := n, ""
	if i := strings.IndexAny(n, "eE"); i >= 0 {
		mant, expText = n[:i], strings.TrimPrefix(n[i+1:], "+")
	}
	whole, frac, _ := strings.Cut(mant, ".")
	digits := strings.TrimLeft(whole+frac, "0")
	// A zero is one written digit, whatever its exponent ("0e500" is 0, and
	// so is a zero whose exponent is too large to read).
	if digits == "" {
		return "0"
	}
	exp := 0
	if expText != "" {
		e, err := strconv.Atoi(expText)
		if err != nil {
			return sent
		}
		exp = e
	}
	// Past these, the number can't be written in plainDigitsMax digits: no
	// arithmetic on an exponent that large.
	if exp > plainDigitsMax+len(mant) || exp < -plainDigitsMax-len(mant) {
		return sent
	}
	scale := len(frac) - exp
	for strings.HasSuffix(digits, "0") {
		digits, scale = digits[:len(digits)-1], scale-1
	}
	written := len(digits)
	switch {
	case scale <= 0:
		written = len(digits) - scale
	case scale >= len(digits):
		written = scale + 1
	}
	switch {
	case written > plainDigitsMax:
		return sent
	case scale <= 0:
		return sign + digits + strings.Repeat("0", -scale)
	case scale >= len(digits):
		return sign + "0." + strings.Repeat("0", scale-len(digits)) + digits
	}
	return sign + digits[:len(digits)-scale] + "." + digits[len(digits)-scale:]
}

// asksRunRecord reports whether a breach carries words.OwnerAskRunRecord.
func asksRunRecord(breaches []map[string]any) bool {
	for _, b := range breaches {
		if code, _ := b["owner_ask"].(string); code == words.OwnerAskRunRecord {
			return true
		}
	}
	return false
}

// asksUnknownMoney is whether a hold's breaches carry the ask of an
// irreversible call no review classed (words.OwnerAskUnknownMoney).
func asksUnknownMoney(breaches []map[string]any) bool {
	for _, b := range breaches {
		if code, _ := b["owner_ask"].(string); code == words.OwnerAskUnknownMoney {
			return true
		}
	}
	return false
}

// heldMoves is what a held money call moves, as KIFF's own fields: the
// amount it read for the call, in the unit the tool declares, when that unit
// is an ISO 4217 currency (readMoney), with its ISO code and amount_text; else
// only {read: false}, so an app shows no amount for it and never draws one
// from anywhere else.
func heldMoves(amount heldMoney, hasAmount bool, text any) map[string]any {
	if !readMoney(amount, hasAmount) {
		return map[string]any{"read": false}
	}
	unit, _ := currency.ParseISO(amount.unit)
	return map[string]any{"read": true, "minor": amount.minor, "currency": unit.String(), "scale": amount.scale, "text": text}
}

// readMoney is whether the hold's amount is money: one KIFF read, in a unit
// that is an ISO 4217 currency (the platform's data, never a list of KIFF's),
// other than XXX, ISO's own "no currency".
func readMoney(amount heldMoney, hasAmount bool) bool {
	if !hasAmount || amount.unit == "" || strings.EqualFold(amount.unit, "XXX") {
		return false
	}
	_, err := currency.ParseISO(amount.unit)
	return err == nil
}
