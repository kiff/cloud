package gateway

import (
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// operationRow is a reviewed operation of a broad tool (stripe_api_read
// pinned to GetRefunds), as its app's class table lists it: the
// method and path the vendor's own API reference gives it. It is data about
// that exact tool and operation, never a reading of their words, and the one
// place a table lowers a class: to read, for a GET, under reviewedRead's
// conditions. A tool and operation with no row are classed by the rules,
// unchanged.
type operationRow struct {
	Tool      string `json:"tool"`
	Operation string `json:"operation"`
	// Method and Path are the operation's in the vendor's API reference
	// (GET /v1/refunds).
	Method string `json:"method"`
	Path   string `json:"path"`
	// Class is what the row says the pinned tool is: read, the only one.
	Class Class `json:"class"`
	// HeldArgs are arguments that make the call more than the reviewed read
	// (Stripe's expand returns a linked object whole: a refund's charge, with
	// its receipt_url): a grant that fixes one or lets the agent set it gets no
	// lowering, and a call that sends one is classed as if there were no row.
	HeldArgs []string `json:"held_arguments"`
	// PlanqueCut says the row is a read only because planque cuts the
	// answer to an allow-list (a charge's own fields, never its receipt_url):
	// it lowers the tool only on one of planque's grants (onPlanqueGrant).
	// Anywhere else the answer comes whole, so the tool hands out a link and
	// asks every call (handsOut).
	PlanqueCut bool   `json:"planque_cut"`
	Why        string `json:"why"`
}

// fault says what's wrong with the row, or "".
func (o operationRow) fault() string {
	switch {
	case o.Tool == "" || o.Operation == "":
		return "names no tool or no operation"
	case o.Class != ClassRead:
		return "lowers to " + string(o.Class) + ": a row only says read"
	case o.Method != "GET":
		return "is " + o.Method + " in the vendor's reference: only a GET is a read"
	case !strings.HasPrefix(o.Path, "/"):
		return "has no path from the vendor's reference"
	case strings.TrimSpace(o.Why) == "":
		return "says no why"
	}
	// A tool whose name says it may write is never a read by a row, even
	// fixed to a GET (stripe_api_write).
	for _, w := range strings.Split(strings.ToLower(o.Tool), "_") {
		if w != "" && (contains(nameWriteWords, w) || hasPrefix(w+"_", writeLikeVerbs())) {
			return "is on a tool whose name may write"
		}
	}
	for _, a := range o.HeldArgs {
		if a == "" || a != argName(a) {
			return "holds an argument that isn't a plain lower-case name"
		}
	}
	return ""
}

func contains(ws []string, w string) bool {
	for _, x := range ws {
		if x == w {
			return true
		}
	}
	return false
}

func operationKey(tool, op string) string { return tool + "\x00" + op }

// operationEntry is the reviewed row for tool pinned to op on app, matched
// exactly: the same tool fixed to another operation, or renamed, has none.
func operationEntry(app, tool, op string) (operationRow, bool) {
	tablesOnce.Do(loadTables)
	if tablesErr != nil || app == "" || tool == "" || op == "" {
		return operationRow{}, false
	}
	o, ok := operations[strings.ToLower(app)][operationKey(tool, op)]
	return o, ok
}

// reviewedRead says whether t's pinned operation is a read by its reviewed
// row. It holds only when all of these do:
//   - the row names t's tool and its pinned operation exactly;
//   - planque marks the tool read-only, its vendor marks it neither
//     destructive nor money, and it isn't on the control server;
//   - the grant's settable arguments are known, and none of the row's held
//     arguments (expand) is among them, nor does any object of its input take
//     arguments it doesn't name;
//   - a row that holds by planque's cut (PlanqueCut) is on one of planque's
//     grants.
func reviewedRead(t ClassedTool) bool {
	if !t.ReadOnly || t.Destructive || t.Money || t.Control || t.Settable == nil || t.Settable["*"] {
		return false
	}
	o, ok := operationEntry(t.App, t.Name, t.Operation)
	if !ok || o.PlanqueCut && !t.Planque {
		return false
	}
	for _, a := range o.HeldArgs {
		if t.Settable[a] {
			return false
		}
	}
	return true
}

// operationRow is t's reviewed operation row, if it has one.
func (t Tool) operationRow() (operationRow, bool) {
	return operationEntry(t.App, t.classedName(), t.pinnedOperation())
}

// settable are the arguments t's grant fixes or lets the agent set, at any
// depth, lower-cased: its fixed arguments' keys and every property its input
// schema names, with "*" when an object in it takes arguments it doesn't
// name. nil when either can't be read.
func (t Tool) settable() map[string]bool {
	fixed, err := t.fixedArgs()
	if err != nil {
		return nil
	}
	var schema any
	if len(t.InputSchema) == 0 || json.Unmarshal(t.InputSchema, &schema) != nil {
		return nil
	}
	out := map[string]bool{}
	keysOf(fixed, out)
	if !schemaNames(schema, out) {
		return nil
	}
	return out
}

// argName is the argument a key names: decoded, lower-cased, with a
// form-encoded index or suffix cut, so expand[], expand[0], Expand,
// expand%5B%5D, expand%255B%255D and +expand+ all name expand.
func argName(k string) string {
	k = strings.ToLower(strings.TrimSpace(formDecoded(k)))
	if i := strings.IndexByte(k, '['); i >= 0 {
		k = k[:i]
	}
	return k
}

// formDecoded decodes a key as a form body would, again and again until it
// stops changing, so a key encoded twice or more names what it decodes to.
// Each pass that changes it either drops a %XX or turns + into a space, and
// a space never decodes further, so it ends. A key that isn't valid form
// encoding is kept as it was decoded so far.
func formDecoded(k string) string {
	for {
		d, err := url.QueryUnescape(k)
		if err != nil || d == k {
			return k
		}
		k = d
	}
}

// keysOf adds the argument every key in v names, at any depth.
func keysOf(v any, out map[string]bool) {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			out[argName(k)] = true
			keysOf(e, out)
		}
	case []any:
		for _, e := range x {
			keysOf(e, out)
		}
	}
}

// schemaWalked are the schema keywords schemaNames reads. Any other keyword
// ($ref, $defs, if/then, prefixItems, dependentSchemas and the rest) may let
// an argument be set without naming it where it is read, so schemaNames
// answers false on it.
var schemaWalked = map[string]bool{
	"type": true, "properties": true, "additionalProperties": true,
	"patternProperties": true, "items": true, "anyOf": true, "oneOf": true,
	"allOf": true, "required": true, "description": true, "title": true,
	"default": true, "enum": true, "const": true, "examples": true,
	"format": true, "minimum": true, "maximum": true, "exclusiveMinimum": true,
	"exclusiveMaximum": true, "multipleOf": true, "minLength": true,
	"maxLength": true, "pattern": true, "minItems": true, "maxItems": true,
	"uniqueItems": true, "minProperties": true, "maxProperties": true,
	"nullable": true, "deprecated": true, "readOnly": true, "writeOnly": true,
	"$schema": true, "$comment": true,
	mcpHeader: true, // read by copiesItself
}

// mcpHeader is the Model Context Protocol's own keyword on a tool's argument (its specification, "Tools", x-mcp-header): the
// client also sends that argument's value as the request header Mcp-Param-<the keyword's value>. It says where a value already
// named is copied, so it lets nothing more be set.
const mcpHeader = "x-mcp-header"

var headerToken = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")

// copiesItself says whether m's x-mcp-header, if it has one, is what the specification gives it: a header's name, on an argument
// that is one text, whole number, or yes or no. Anything else under that name is a keyword nobody has read.
func copiesItself(m map[string]any) bool {
	v, has := m[mcpHeader]
	if !has {
		return true
	}
	name, _ := v.(string)
	return headerToken.MatchString(name) && (m["type"] == "string" || m["type"] == "integer" || m["type"] == "boolean")
}

// schemaNames adds the argument every property a JSON schema names, at any
// depth, and "*" for an object that takes properties it doesn't name (no
// additionalProperties: false, or patternProperties). Keys inside a default,
// const, enum or examples value count as named. It answers false for a
// schema it can't read, a keyword it doesn't walk included.
func schemaNames(v any, out map[string]bool) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return v == nil || v == true
	}
	for k := range m {
		if !schemaWalked[k] {
			return false
		}
	}
	if !copiesItself(m) {
		return false
	}
	props, hasProps := m["properties"].(map[string]any)
	if m["properties"] != nil && !hasProps {
		return false
	}
	if hasProps || m["type"] == "object" {
		if m["additionalProperties"] != false || m["patternProperties"] != nil {
			out["*"] = true
		}
	}
	for k, p := range props {
		out[argName(k)] = true
		if !schemaNames(p, out) {
			return false
		}
	}
	for _, k := range []string{"default", "const", "enum", "examples"} {
		keysOf(m[k], out)
	}
	if subs, ok := m["items"].([]any); ok {
		for _, sub := range subs {
			if !schemaNames(sub, out) {
				return false
			}
		}
	}
	for _, k := range []string{"items", "additionalProperties"} {
		if sub, ok := m[k].(map[string]any); ok && !schemaNames(sub, out) {
			return false
		}
	}
	for _, k := range []string{"anyOf", "oneOf", "allOf"} {
		if m[k] == nil {
			continue
		}
		subs, ok := m[k].([]any)
		if !ok {
			return false
		}
		for _, sub := range subs {
			if !schemaNames(sub, out) {
				return false
			}
		}
	}
	return true
}

// sendsAny says whether the call's arguments name any of args, at any depth,
// with a value set, by the argument each key names (argName).
func sendsAny(v any, args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			if e != nil && contains(args, argName(k)) {
				return true
			}
			if sendsAny(e, args) {
				return true
			}
		}
	case []any:
		for _, e := range x {
			if sendsAny(e, args) {
				return true
			}
		}
	}
	return false
}

// sendsUnnamed says whether a call to t sets an argument its grant doesn't
// name (sendsUnnamed below), or names a fixed argument by any spelling but its
// own (Stripe_Api_Operation_Id, livemode[]): the row lowers by the pinned
// operation, so a call that can name it again isn't that row's read.
func (t Tool) sendsUnnamed(callArgs map[string]any) bool {
	fixed, err := t.fixedArgs()
	if err != nil {
		return true
	}
	for a := range callArgs {
		for k := range fixed {
			if a != k && argName(a) == argName(k) {
				return true
			}
		}
	}
	return sendsUnnamed(callArgs, t.settable())
}

// sendsUnnamed says whether the call's arguments, at any depth, set one
// whose name (argName) isn't in settable. Unknown settable (nil) sends one.
func sendsUnnamed(v any, settable map[string]bool) bool {
	if settable == nil {
		return true
	}
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			if e != nil && !settable[argName(k)] {
				return true
			}
			if sendsUnnamed(e, settable) {
				return true
			}
		}
	case []any:
		for _, e := range x {
			if sendsUnnamed(e, settable) {
				return true
			}
		}
	}
	return false
}

// pinnedTwin is a pinned operation of a broad tool (stripe_api_read pinned to
// GetInvoices) that answers what a named tool of the same table answers
// (STRIPE_LIST_INVOICES): the same call in the vendor's API, so the same
// answer, a hosted invoice page with no sign-in included. The pinned tool
// takes the twin's reviewed class and hands_out, so it asks on each call as
// the twin does. By itself it only raises: a twin is the worse of its class
// and the rules', and a pinned operation with a twin has no reviewed read row.
//
// One that says which arguments make the call more than its twin's (HeldArgs)
// is also as open as its twin: a look where somebody read that the twin only
// looks (sameLook). One that says none only raises.
type pinnedTwin struct {
	Tool      string `json:"tool"`
	Operation string `json:"operation"`
	// Twin is the named tool of the same table whose answer the pinned
	// operation's is.
	Twin string `json:"twin"`
	// HeldArgs are arguments the operation takes and the twin doesn't, each of
	// which makes the call more than the twin's (Stripe's expand returns a linked
	// object whole). A grant that fixes one or lets the agent set it isn't the
	// twin's look, and nor is a call that sends one.
	HeldArgs []string `json:"held_arguments"`
	Why      string   `json:"why"`
}

// fault says what's wrong with the twin, given its table's rows, its drafts
// and its reviewed operations, or "".
func (w pinnedTwin) fault(rows, drafts map[string]tableTool, ops map[string]operationRow) string {
	switch {
	case w.Tool == "" || w.Operation == "" || w.Twin == "":
		return "names no tool, operation or twin"
	case strings.TrimSpace(w.Why) == "":
		return "says no why"
	}
	for k := range ops {
		if tool, op, _ := strings.Cut(k, "\x00"); tool == w.Tool && foldedOperation(op) == foldedOperation(w.Operation) {
			return "also has a reviewed read row: a twin only raises"
		}
	}
	if _, draft := drafts[w.Twin]; draft {
		return "names a draft row as its twin: a twin is reviewed"
	}
	tt, ok := rows[w.Twin]
	if !ok {
		return "names a twin that isn't a row of its table"
	}
	if tt.handsOut == "" {
		return "names a twin that hands out nothing: a twin row carries what the pinned read hands out"
	}
	for _, a := range w.HeldArgs {
		if a == "" || a != argName(a) {
			return "holds an argument that isn't a plain lower-case name"
		}
	}
	return ""
}

// twinKey is a twin row's key: the tool, and its operation folded.
func twinKey(tool, op string) string { return operationKey(tool, foldedOperation(op)) }

// foldedOperation is a pinned operation as a twin row matches it: its ASCII
// letters and digits alone, lower-cased. The operation is the owner's or
// planque's text, and the read path lowers it by its snake form (class.go
// snake), which a vendor may read case-blind, trimmed or with its separators
// and invisible characters dropped. So getInvoices, get_invoices, "GetInvoices ",
// GetInvoices/ and GetInvoices with a zero-width space, a combining grapheme
// joiner or a Hangul filler all raise as GetInvoices does. Only a twin, which
// only raises, matches it this way: a reviewed read row, which lowers, still
// names its operation exactly.
func foldedOperation(op string) string {
	var b strings.Builder
	for _, r := range op {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r >= 'A' && r <= 'Z':
			b.WriteRune(r + ('a' - 'A'))
		}
	}
	return b.String()
}

// twinEntry is the reviewed row of the named tool that tool pinned to op on
// app answers as, however op is spelled (foldedOperation).
func twinEntry(app, tool, op string) (tableTool, bool) {
	tablesOnce.Do(loadTables)
	if tablesErr != nil || app == "" || tool == "" || foldedOperation(op) == "" {
		return tableTool{}, false
	}
	w, ok := twins[strings.ToLower(app)][twinKey(tool, op)]
	if !ok {
		return tableTool{}, false
	}
	return tableEntry(app, w.Twin)
}

// sameLook is the named tool whose look t's pinned operation is, or "". It
// opens, so it asks more than twinEntry, which only raises:
//   - the row says which arguments it holds, and names the operation exactly as
//     t pins it, as a reviewed read row does;
//   - t's settable arguments are known, and none of those is among them, nor
//     does any object of its input take arguments it doesn't name.
func sameLook(t ClassedTool) string {
	tablesOnce.Do(loadTables)
	if tablesErr != nil || t.Settable == nil || t.Settable["*"] {
		return ""
	}
	w := twins[strings.ToLower(t.App)][twinKey(t.Name, t.Operation)]
	if len(w.HeldArgs) == 0 || w.Operation != t.Operation || slices.ContainsFunc(w.HeldArgs, func(a string) bool { return t.Settable[a] }) {
		return ""
	}
	return w.Twin
}

// twinUnsure says whether tool, which has pinned twins on app, is pinned to
// an operation spelled with anything but ASCII letters, digits and
// underscores (plainOperation). Such a spelling folds to no twin, yet a vendor
// that folds Unicode case or compatibility forms may run it as one (GetInvoıces,
// GetＩnvoices), so it hands out as a twin would: it asks every call.
func twinUnsure(app, tool, op string) bool {
	tablesOnce.Do(loadTables)
	if tablesErr != nil || app == "" || tool == "" || op == "" || plainOperation(op) {
		return false
	}
	prefix := operationKey(tool, "")
	for k := range twins[strings.ToLower(app)] {
		if strings.HasPrefix(k, prefix) {
			return true
		}
	}
	return false
}

// twinClass is the reviewed class of the pinned operation's twin.
func twinClass(app, tool, op string) (Class, bool) {
	tt, ok := twinEntry(app, tool, op)
	return tt.class, ok
}

// describerRow is a vendor's describing tool, as its app's class table lists
// it: the tool that answers an operation's parameters (Stripe's
// stripe_api_details), never the operation's data. Whatever operation it's
// asked about, a GET or a refund, it reads the vendor's own reference and
// moves, sends and hands out nothing, so the operation it names never raises
// it. It is data about that exact tool, never a reading of its words, and
// lowers it to read only under reviewedDescriber's conditions. A tool with no
// row is classed by the rules, unchanged.
type describerRow struct {
	Tool string `json:"tool"`
	// Arguments are every argument the reviewed tool takes (the operation it
	// describes, and the account and mode it reads that in): a grant that
	// fixes or lets the agent set any other gets no lowering, and a call that
	// sends any other is classed as if there were no row.
	Arguments []string `json:"arguments"`
	Why       string   `json:"why"`
}

// fault says what's wrong with the row, or "".
func (d describerRow) fault() string {
	switch {
	case d.Tool == "":
		return "names no tool"
	case len(d.Arguments) == 0:
		return "names no argument"
	case strings.TrimSpace(d.Why) == "":
		return "says no why"
	}
	for _, w := range strings.Split(strings.ToLower(d.Tool), "_") {
		if w != "" && (contains(nameWriteWords, w) || hasPrefix(w+"_", writeLikeVerbs())) {
			return "is on a tool whose name may write"
		}
	}
	for _, a := range d.Arguments {
		if a == "" || a != argName(a) || strings.ContainsAny(a, ". ") {
			return "takes an argument that isn't a plain lower-case name"
		}
	}
	return ""
}

// asks says whether a call sends the row's arguments and nothing else: each by its exact name (another spelling is another
// argument to the vendor), and each a plain value, so nothing stands inside one.
func (d describerRow) asks(callArgs map[string]any) bool {
	for a, v := range callArgs {
		if !slices.Contains(d.Arguments, a) {
			return false
		}
		switch v.(type) {
		case map[string]any, []any:
			return false
		}
	}
	return true
}

// describerEntry is the reviewed describing row for tool on app, matched
// exactly: a renamed tool, or the same name on another app, has none.
func describerEntry(app, tool string) (describerRow, bool) {
	tablesOnce.Do(loadTables)
	if tablesErr != nil || app == "" || tool == "" {
		return describerRow{}, false
	}
	d, ok := describers[strings.ToLower(app)][tool]
	return d, ok
}

// reviewedDescriber says whether t is its app's reviewed describing tool,
// whatever operation it's pinned to or asked about. It holds only when all of
// these do:
//   - the row names t's tool exactly, on t's app;
//   - planque marks the tool read-only, its vendor marks it neither
//     destructive nor money, and it isn't on the control server;
//   - the grant's settable arguments are known, and every one it names is
//     among the row's, beside the one KIFF sets itself on every call (Own).
//
// Its input needn't say that it takes no other: Stripe's own doesn't. What a
// call sends is held to the row's instead (callClassMarkedBy,
// describerRow.asks): one that sends any other is classed as if there were no
// row.
func reviewedDescriber(t ClassedTool) bool {
	if !t.ReadOnly || t.Destructive || t.Money || t.Control || t.Settable == nil {
		return false
	}
	d, ok := describerEntry(t.App, t.Name)
	if !ok {
		return false
	}
	for a := range t.Settable {
		if a != "*" && a != t.Own && !contains(d.Arguments, a) {
			return false
		}
	}
	return true
}

// describerRow is t's reviewed describing row, if it has one.
func (t Tool) describerRow() (describerRow, bool) {
	return describerEntry(t.App, t.classedName())
}
