package contract

import (
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// The checks below are KIFF's shape rules for a Registration, in the order
// KIFF's handler runs them. Each returns KIFF's exact error, "" when the
// request passes. They need no network and no store: KIFF's handler runs the
// URL policy and the probe between CheckBasics and CheckGoverned, and the
// caller's own rules (a control server, a connector key) between CheckMode and
// CheckSettled. Check runs them all for one probed tool.

// MaxCredential bounds a connection's credential.
const MaxCredential = 8 << 10

// MaxFixedArgsBytes bounds a connection's fixed arguments.
const MaxFixedArgsBytes = 4 << 10

// PathsSealedOnly: a verify or relay permit binds top-level governed
// arguments, so nested paths are for sealed connections.
const PathsSealedOnly = "amount_path and resource_path work for sealed and relay connections: a verify tool takes its governed arguments at the top level"

// LookupNotVerify: a verify tool checks the permit itself, so an agent could
// take one for an amount it made up straight to it. A looked-up amount is for
// sealed and relay tools, which only the gateway can send to.
const LookupNotVerify = "amount_lookup works only for sealed and relay connections: a verify tool checks its permit itself, so it couldn't tell the amount KIFF read from one an agent made up"

// CheckBasics checks what needs no tool: KIFF's own argument names, the
// outcome contract, the tool's and connection's names and the credential's
// size. It trims r's names and settles an empty Name to the Tool's.
func CheckBasics(r *Registration) string {
	for _, a := range []string{r.AmountArg, r.ResourceArg, r.IdempotencyArg} {
		if ReservedArg(a) {
			return "amount_argument, resource_argument and idempotency_argument can't start with kiff_: those names are KIFF's own parameters"
		}
	}
	r.OutcomeContract = strings.TrimSpace(r.OutcomeContract)
	r.OutcomeLookupTool = strings.TrimSpace(r.OutcomeLookupTool)
	if r.OutcomeContract != "" && (r.OutcomeContract != TerminalNoEffectV1 || r.IdempotencyArg == "") {
		return "outcome_contract must be terminal_no_effect_v1 with an idempotency argument; enable it only for a trusted executor that guarantees terminal non-actions"
	}
	r.Tool = strings.TrimSpace(r.Tool)
	r.Name = strings.TrimSpace(r.Name)
	if r.Name == "" {
		r.Name = r.Tool
	}
	if r.Tool == "" {
		return "tool is required: the name of the tool on the remote server"
	}
	if !ValidToolName(r.Name) {
		return "name must start with a letter and use only letters, digits and underscores (up to 64)"
	}
	if ReservedToolName(r.Name) {
		return r.Name + " is the name of KIFF's own tool; choose another name"
	}
	if len(r.Credential) > MaxCredential {
		return "the credential is too long"
	}
	return ""
}

// CheckOutcomeLookup checks the outcome lookup's name before it is probed.
func CheckOutcomeLookup(r *Registration) string {
	if r.OutcomeLookupTool != "" && (r.OutcomeContract != TerminalNoEffectV1 || r.OutcomeLookupTool == r.Tool || r.IdempotencyArg == "") {
		return "outcome_lookup_tool must be a separate read-only status tool under terminal_no_effect_v1"
	}
	return ""
}

// CheckOutcomeLookupTool checks the probed status tool: read-only, and taking
// the operation's idempotency argument.
func CheckOutcomeLookupTool(r *Registration, schema json.RawMessage, readOnlyHint bool) string {
	if !readOnlyHint || CheckArgs(schema, "", r.IdempotencyArg) != "" {
		return "the status tool must declare readOnlyHint and accept the operation's idempotency argument"
	}
	return ""
}

// CheckMode validates a custody mode and returns it settled, with its
// audience. verify and relay need an audience and an idempotency argument:
// the operation id is part of what the permit binds, and the tool's store
// de-duplicates on it.
func CheckMode(mode, audience, idem string) (string, string, string) {
	mode, audience = strings.TrimSpace(mode), strings.TrimSpace(audience)
	switch mode {
	case "", ModeSealed:
		if audience != "" {
			return "", "", "audience is only for verify and relay connections"
		}
		return ModeSealed, "", ""
	case ModeVerify, ModeRelay:
	default:
		return "", "", "mode must be sealed, verify or relay"
	}
	if audience == "" || len(audience) > 512 || strings.ContainsAny(audience, " \t\r\n") {
		return "", "", "a " + mode + " connection needs an audience: the identifier its tool or relay is configured to expect, such as its URL"
	}
	if idem == "" {
		return "", "", "a " + mode + " connection needs an idempotency_argument: the execution permit binds the operation id the tool de-duplicates on"
	}
	return mode, audience, ""
}

// CheckSettled checks what follows the mode: what a verify tool can't take,
// the pins, the amount's unit and the lookups. It returns the amount's scale.
func CheckSettled(r *Registration, mode string) (int, string) {
	if mode == ModeVerify && (r.AmountPath != "" || r.ResourcePath != "") {
		return 0, PathsSealedOnly
	}
	if mode == ModeVerify && r.AmountLookup != nil {
		return 0, LookupNotVerify
	}
	if mode == ModeVerify && r.Credential != "" {
		return 0, "in verify mode KIFF holds no credential for the tool; leave credential empty"
	}
	if msg := VendorPinsRefusal(r.VendorPins); msg != "" {
		return 0, msg
	}
	scale, msg := CheckUnit(r.AmountArg, strings.TrimSpace(r.AmountUnit), r.AmountScale)
	if msg != "" {
		return 0, msg
	}
	if l := r.UnitLookup; l != nil {
		l.Tool, l.Argument, l.Path = strings.TrimSpace(l.Tool), strings.TrimSpace(l.Argument), strings.TrimSpace(l.Path)
		if msg := l.Valid(LookupTool{Name: r.Name, AmountArg: r.AmountArg, AmountUnit: strings.TrimSpace(r.AmountUnit), ResourceArg: r.ResourceArg, ReadOnly: r.ReadOnly}); msg != "" {
			return 0, msg
		}
	}
	if l := r.AmountLookup; l != nil {
		l.Tool, l.Argument, l.Path = strings.TrimSpace(l.Tool), strings.TrimSpace(l.Argument), strings.TrimSpace(l.Path)
		if msg := l.ValidAmount(LookupTool{Name: r.Name, AmountArg: r.AmountArg, ResourceArg: r.ResourceArg, AmountPath: r.AmountPath, ReadOnly: r.ReadOnly}); msg != "" {
			return 0, msg
		}
	}
	if l := r.RecipientLookup; l != nil {
		if mode == ModeVerify {
			return 0, "in verify mode KIFF can't read the recipient at the call; leave recipient_lookup empty"
		}
		l.RecipientArg, l.Tool, l.Argument = strings.TrimSpace(l.RecipientArg), strings.TrimSpace(l.Tool), strings.TrimSpace(l.Argument)
		if msg := l.Valid(LookupTool{Name: r.Name, AmountArg: r.AmountArg, ResourceArg: r.ResourceArg, ReadOnly: r.ReadOnly}); msg != "" {
			return 0, msg
		}
	}
	return scale, ""
}

// CheckRelayUpdate checks a relay's update before it touches the tool: all
// three fields, and pins KIFF keeps. Whether it may change the tool (the
// registering key, a relay's host, never a lower class) is the handler's.
func CheckRelayUpdate(u RelayUpdate) (int, string) {
	if u.App == nil || u.DestructiveHint == nil || u.VendorPins == nil {
		return http.StatusBadRequest, "a relay's change says app, destructive_hint and vendor_pins, all three"
	}
	if msg := VendorPinsRefusal(*u.VendorPins); msg != "" {
		return http.StatusUnprocessableEntity, msg
	}
	return 0, ""
}

// CheckRelayFixed reads a relay's fixed_arguments (RelayUpdate.FixedArgs)
// against the tool's input schema: a JSON object of at most MaxFixedArgs
// arguments, each a top-level property the schema lists as a string or as a
// boolean and nothing else, given one, and none of reserved (where KIFF reads or sets a governed
// value: the idempotency, amount and resource arguments) or OperationArg.
// It returns the arguments in a canonical form (keys sorted), nil for null
// or {}, and "" or why they're refused. Whether they may be kept (the tool
// has none yet) is the handler's.
func CheckRelayFixed(raw, schema json.RawMessage, reserved ...string) (json.RawMessage, string) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil, ""
	}
	if len(trimmed) > MaxFixedArgsBytes {
		return nil, "fixed_arguments is too long"
	}
	var fixed map[string]json.RawMessage
	if json.Unmarshal([]byte(trimmed), &fixed) != nil {
		return nil, "fixed_arguments must be a JSON object of argument names, each with a string, or true or false"
	}
	if len(fixed) == 0 {
		return nil, ""
	}
	if len(fixed) > MaxFixedArgs {
		return nil, "fixed_arguments can fix at most " + strconv.Itoa(MaxFixedArgs) + " arguments"
	}
	kept := map[string]bool{OperationArg: true}
	for _, n := range reserved {
		if n = firstSegment(n); n != "" {
			kept[n] = true
		}
	}
	props := SchemaProps(schema)
	out := make(map[string]any, len(fixed))
	for k, v := range fixed {
		text, yesNo := slices.Contains(props[k], "string"), onlyBoolean(props[k])
		if !text && !yesNo {
			return nil, "fixed_arguments: " + k + " is not a top-level string argument of the tool, nor a yes or no"
		}
		if kept[k] {
			return nil, "fixed_arguments: " + k + " is where KIFF reads or sets a governed value; it cannot be fixed"
		}
		var s *string // null decodes to no string, without an error
		var b *bool
		switch {
		case text && (json.Unmarshal(v, &s) != nil || s == nil):
			return nil, "fixed_arguments: " + k + " must be given a string"
		case yesNo && (json.Unmarshal(v, &b) != nil || b == nil):
			return nil, "fixed_arguments: " + k + " must be given true or false"
		}
		if msg := fixedValueRefusal(schema, k, v); msg != "" {
			return nil, msg
		}
		if out[k] = any(b); text {
			out[k] = *s
		}
	}
	b, _ := json.Marshal(out)
	return b, ""
}

// Tool is a remote tool as the probe lists it.
type Tool struct {
	Name         string          `json:"name"`
	InputSchema  json.RawMessage `json:"inputSchema"`
	ReadOnlyHint bool            `json:"readOnlyHint,omitempty"`
}

// Check runs every shape rule on r against the probed tool (and, when r names
// an outcome lookup, its probed status tool), in KIFF's order, and returns
// the status and the error KIFF answers: 0 and "" when r passes them. A
// connector key's caller rules are not in it: it is the check of what the
// request says, the same for every caller.
func Check(r Registration, tool Tool, outcomeLookup *Tool) (int, string) {
	if msg := CheckBasics(&r); msg != "" {
		return http.StatusBadRequest, msg
	}
	if msg := CheckGoverned(tool.InputSchema, &r); msg != "" {
		return http.StatusBadRequest, msg
	}
	if msg := CheckOutcomeLookup(&r); msg != "" {
		return http.StatusBadRequest, msg
	}
	if r.OutcomeLookupTool != "" {
		if outcomeLookup == nil {
			return http.StatusBadGateway, "the server has no tool named " + r.OutcomeLookupTool
		}
		if msg := CheckOutcomeLookupTool(&r, outcomeLookup.InputSchema, outcomeLookup.ReadOnlyHint); msg != "" {
			return http.StatusBadRequest, msg
		}
	}
	mode, _, msg := CheckMode(r.Mode, r.Audience, r.IdempotencyArg)
	if msg != "" {
		return http.StatusBadRequest, msg
	}
	if _, msg := CheckSettled(&r, mode); msg != "" {
		return http.StatusBadRequest, msg
	}
	if l := r.RecipientLookup; l != nil {
		if msg := CheckRecipientArgs(tool.InputSchema, *l); msg != "" {
			return http.StatusBadRequest, msg
		}
	}
	return 0, ""
}

// CheckRecipientArgs checks a recipient lookup against the send's schema: its
// recipient_argument is one of the send's string arguments, and every argument
// that may reach someone (addressArg) is it or one of its others, so no
// address goes unchecked beside the one KIFF reads.
func CheckRecipientArgs(schema json.RawMessage, l RecipientLookup) string {
	var s struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if json.Unmarshal(schema, &s) != nil {
		return "recipient_lookup needs the send's schema to list its arguments"
	}
	var rec struct {
		Type string `json:"type"`
	}
	if raw, ok := s.Properties[l.RecipientArg]; !ok || json.Unmarshal(raw, &rec) != nil || rec.Type != "string" {
		return "recipient_lookup.recipient_argument must be one of the send's string arguments"
	}
	named := map[string]bool{l.RecipientArg: true}
	for _, o := range l.Others {
		named[o] = true
	}
	for name, raw := range s.Properties {
		if !named[name] && AddressArg(name, raw) {
			return "recipient_lookup.others must name " + name + ": it may reach someone, and KIFF checks only who the lookup says"
		}
	}
	return ""
}

// AddressArg says whether a call's argument may carry who it reaches: an
// email format, a name that says so (to, cc, bcc, reply_to, recipients, an
// email or an address, or the people invited: attendees, guests, invitees,
// participants), or a field of it, at any depth KIFF reads, that is either
// (attendees: [{"email": …}]). Named wrongly it's only asked to be listed,
// never let through.
func AddressArg(name string, raw json.RawMessage) bool {
	return addressArg(name, raw, maxAddressDepth)
}

// maxAddressDepth bounds how deep addressArg reads a schema's fields.
const maxAddressDepth = 6

func addressArg(name string, raw json.RawMessage, depth int) bool {
	var p struct {
		Format     string                     `json:"format"`
		Items      json.RawMessage            `json:"items"`
		Properties map[string]json.RawMessage `json:"properties"`
		AnyOf      []json.RawMessage          `json:"anyOf"`
		OneOf      []json.RawMessage          `json:"oneOf"`
		AllOf      []json.RawMessage          `json:"allOf"`
	}
	_ = json.Unmarshal(raw, &p)
	if p.Format == "email" || p.Format == "idn-email" {
		return true
	}
	if depth > 0 {
		if len(p.Items) > 0 && addressArg("", p.Items, depth-1) {
			return true
		}
		for n, field := range p.Properties {
			if addressArg(n, field, depth-1) {
				return true
			}
		}
		// A field that may be absent is often written as one of two shapes.
		for _, shape := range slices.Concat(p.AnyOf, p.OneOf, p.AllOf) {
			if addressArg("", shape, depth-1) {
				return true
			}
		}
	}
	n := strings.ToLower(strings.NewReplacer("_", "", "-", "", ".", "").Replace(name))
	switch n {
	case "to", "cc", "bcc", "replyto", "sendto":
		return true
	}
	for _, w := range []string{"recipient", "email", "address", "attendee", "guest", "invite", "participant"} {
		if strings.Contains(n, w) {
			return true
		}
	}
	return strings.HasPrefix(n, "cc") || strings.HasPrefix(n, "bcc")
}

// SchemaProps reads the top-level properties of a tool's input schema and the
// types each declares.
func SchemaProps(schema json.RawMessage) map[string][]string {
	var s struct {
		Properties map[string]struct {
			Type any `json:"type"`
		} `json:"properties"`
	}
	_ = json.Unmarshal(schema, &s)
	out := make(map[string][]string, len(s.Properties))
	for name, p := range s.Properties {
		switch t := p.Type.(type) {
		case string:
			out[name] = []string{t}
		case []any:
			for _, v := range t {
				if v, ok := v.(string); ok {
					out[name] = append(out[name], v)
				}
			}
		}
	}
	return out
}

// onlyBoolean says whether an argument of these types is a yes or no, null beside it or not.
func onlyBoolean(types []string) bool {
	return slices.Contains(types, "boolean") && !slices.ContainsFunc(types, func(t string) bool { return t != "boolean" && t != "null" })
}

// fixedValueRefusal says why value can't be fixed for the schema's
// top-level property name, "" when it can. Where the schema says the one
// value the argument takes (a const, or an enum of one value), a fixed
// argument must be that value; an argument that lists several values, or
// another, can't be fixed: KIFF classes the call by what it fixes, so what
// it fixes must be what the tool's own schema says the argument is.
func fixedValueRefusal(schema json.RawMessage, name string, value json.RawMessage) string {
	var s struct {
		Properties map[string]struct {
			Const json.RawMessage   `json:"const"`
			Enum  []json.RawMessage `json:"enum"`
		} `json:"properties"`
	}
	_ = json.Unmarshal(schema, &s)
	p, ok := s.Properties[name]
	if !ok {
		return ""
	}
	if len(p.Const) > 0 && !sameJSON(p.Const, value) {
		return "fixed_arguments: " + name + " is listed with one value, " + string(p.Const) + "; it can be fixed only to that value"
	}
	if p.Enum != nil && (len(p.Enum) != 1 || !sameJSON(p.Enum[0], value)) {
		return "fixed_arguments: " + name + " is listed with its own values; only an argument whose one listed value is the one given can be fixed"
	}
	return ""
}

// sameJSON reports whether a and b are the same JSON value.
func sameJSON(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

// schemaPropNames lists every property of the tool's schema, typed or not.
func schemaPropNames(schema json.RawMessage) map[string]bool {
	var s struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	_ = json.Unmarshal(schema, &s)
	out := make(map[string]bool, len(s.Properties))
	for name := range s.Properties {
		out[name] = true
	}
	return out
}

// CheckUnit validates the amount's display unit: only with an amount
// argument, letters only, and 0 to 6 decimal places (scale needs a unit).
func CheckUnit(amount, unit string, scale *int) (int, string) {
	s := 0
	if scale != nil {
		s = *scale
	}
	if unit == "" && scale == nil {
		return 0, ""
	}
	if amount == "" {
		return 0, "amount_unit and amount_scale need an amount_argument"
	}
	if unit == "" {
		return 0, "amount_scale needs an amount_unit"
	}
	if !ValidAmountUnit(unit, s) {
		return 0, "amount_unit must be letters only (a currency code such as EUR, or a word such as points), and amount_scale 0 to 6 decimal places (2 for cents)"
	}
	return s, ""
}

// CheckArgs requires the amount argument to be an integer property and the
// idempotency argument a string property of the tool's schema.
func CheckArgs(schema json.RawMessage, amount, idem string) string {
	props := SchemaProps(schema)
	has := func(arg, typ string) bool { return slices.Contains(props[arg], typ) }
	if amount != "" {
		if !ValidToolName(amount) {
			return "amount_argument is not a valid argument name"
		}
		if !has(amount, "integer") {
			return "amount_argument " + amount + " must be an integer argument of the tool; a Card sums whole numbers (use cents if the tool takes decimals)"
		}
	}
	if idem != "" && !has(idem, "string") {
		return "idempotency_argument " + idem + " must be a string argument of the tool"
	}
	if amount != "" && amount == idem {
		return "amount_argument and idempotency_argument must differ"
	}
	return ""
}

// CheckGoverned checks the amount, the resource and the fixed arguments and
// settles their names. A one-part path is the argument itself. A nested path
// starts at an object argument of the tool; the amount and the resource are
// then named after the path's last part unless the request names them. Fixed
// arguments must be arguments of the tool, and can't be the operation id, the
// idempotency argument, or where the amount or the resource is read.
func CheckGoverned(schema json.RawMessage, r *Registration) string {
	names := schemaPropNames(schema)
	props := SchemaProps(schema)
	settle := func(kind string, path, name *string) string {
		*path = strings.TrimSpace(*path)
		*name = strings.TrimSpace(*name)
		if *path == "" {
			return ""
		}
		segs, ok := PathSegments(*path)
		if !ok {
			return kind + "_path must be argument names separated by dots, at most " + strconv.Itoa(MaxPathSegments)
		}
		last := segs[len(segs)-1]
		if len(segs) == 1 {
			if *name != "" && *name != last {
				return kind + "_argument and a one-part " + kind + "_path must be the same"
			}
			*name, *path = last, ""
			return ""
		}
		if !names[segs[0]] || (len(props[segs[0]]) > 0 && !slices.Contains(props[segs[0]], "object")) {
			return kind + "_path must start at an object argument of the tool; " + segs[0] + " is not one"
		}
		if segs[0] == OperationArg || segs[0] == r.IdempotencyArg {
			return kind + "_path cannot start at " + segs[0]
		}
		if *name == "" {
			*name = last
		}
		if !ValidToolName(*name) {
			return kind + "_argument is not a valid argument name"
		}
		return ""
	}
	if msg := settle("amount", &r.AmountPath, &r.AmountArg); msg != "" {
		return msg
	}
	if msg := settle("resource", &r.ResourcePath, &r.ResourceArg); msg != "" {
		return msg
	}
	// Top-level arguments keep their type checks; a nested one is checked
	// on each call (the tool's schema rarely types nested fields).
	topAmount, topResource := r.AmountArg, r.ResourceArg
	// An amount KIFF reads from the resource isn't one of the tool's arguments.
	if r.AmountPath != "" || r.AmountLookup != nil {
		topAmount = ""
	}
	if r.ResourcePath != "" {
		topResource = ""
	}
	switch r.AmountFormat {
	case "", FormatMinor:
		r.AmountFormat = ""
		if msg := CheckArgs(schema, topAmount, r.IdempotencyArg); msg != "" {
			return msg
		}
	case FormatDecimal:
		// Counted exactly in minor units at the scale the unit takes.
		if r.AmountArg == "" || r.AmountLookup != nil || r.AmountUnit == "" || r.AmountScale == nil {
			return "amount_format decimal_string needs the amount argument, its amount_unit and amount_scale; KIFF reads it, it isn't looked up"
		}
		if topAmount != "" && !slices.Contains(SchemaProps(schema)[topAmount], "string") {
			return "amount_argument " + topAmount + " must be a string argument of the tool for amount_format decimal_string"
		}
		if msg := CheckArgs(schema, "", r.IdempotencyArg); msg != "" {
			return msg
		}
	default:
		return "amount_format is integer_minor (the default) or decimal_string"
	}
	if r.AmountArg != "" && r.AmountArg == r.IdempotencyArg {
		return "amount_argument and idempotency_argument must differ"
	}
	if topResource != "" {
		if msg := CheckResourceArg(schema, topResource, r.AmountArg, r.IdempotencyArg); msg != "" {
			return msg
		}
	} else if r.ResourceArg != "" && (r.ResourceArg == r.AmountArg || r.ResourceArg == r.IdempotencyArg || r.ResourceArg == OperationArg) {
		return "resource_argument must differ from amount_argument, idempotency_argument and " + OperationArg
	}
	return checkFixed(r, schema, names, topAmount, topResource)
}

func checkFixed(r *Registration, schema json.RawMessage, names map[string]bool, topAmount, topResource string) string {
	raw := strings.TrimSpace(string(r.FixedArgs))
	if raw == "" || raw == "null" {
		r.FixedArgs = nil
		return ""
	}
	if len(raw) > MaxFixedArgsBytes {
		return "fixed_arguments is too long"
	}
	var fixed map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &fixed) != nil {
		return "fixed_arguments must be a JSON object of argument names and values"
	}
	if len(fixed) == 0 {
		r.FixedArgs = nil
		return ""
	}
	if len(fixed) > MaxFixedArgs {
		return "fixed_arguments can fix at most " + strconv.Itoa(MaxFixedArgs) + " arguments"
	}
	reserved := map[string]bool{OperationArg: true}
	for _, n := range []string{r.IdempotencyArg, topAmount, topResource, firstSegment(r.AmountPath), firstSegment(r.ResourcePath)} {
		if n != "" {
			reserved[n] = true
		}
	}
	for k := range fixed {
		if !names[k] {
			return "fixed_arguments: " + k + " is not an argument of the tool"
		}
		if reserved[k] {
			return "fixed_arguments: " + k + " is where KIFF reads or sets a governed value; it cannot be fixed"
		}
		if msg := fixedValueRefusal(schema, k, fixed[k]); msg != "" {
			return msg
		}
	}
	r.FixedArgs = json.RawMessage(raw)
	return ""
}

func firstSegment(path string) string {
	first, _, _ := strings.Cut(path, ".")
	return first
}

// CheckResourceArg requires the resource argument to be a string property of
// the tool's schema, distinct from the amount, from the idempotency argument
// (which the gateway overwrites with the operation id), and from the gateway's
// own operation argument (which it removes before reading the call's
// parameters).
func CheckResourceArg(schema json.RawMessage, resource, amount, idem string) string {
	if resource == "" {
		return ""
	}
	if !ValidToolName(resource) {
		return "resource_argument is not a valid argument name"
	}
	if ReservedArg(resource) {
		return "resource_argument can't start with kiff_: those names are KIFF's own parameters"
	}
	if !slices.Contains(SchemaProps(schema)[resource], "string") {
		return "resource_argument " + resource + " must be a string argument of the tool, such as an order or customer id"
	}
	if resource == amount || resource == idem {
		return "resource_argument must differ from amount_argument and idempotency_argument"
	}
	if resource == OperationArg {
		return "resource_argument cannot be " + OperationArg + ", which KIFF uses for its own operation id"
	}
	return ""
}
