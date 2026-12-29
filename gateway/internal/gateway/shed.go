package gateway

import (
	"encoding/json"
	"slices"
	"strings"
	"time"
)

// A fact can sit in one argument: making a sheet lets others in only when it
// names a folder they share, and an event reaches somebody only when it has
// guests. The call is held for what it does, so one that doesn't send that
// argument isn't held for it (the row's unless_only).

// MetaDoes is the _meta key a listed tool's facts go under, beside its class
// (MetaClass): what a call of it does, from KIFF's own reviewed row, and the
// arguments that carry it. Absent where no row says, and the class then decides.
const MetaDoes = "dev.kiff/does"

// Does is one fact of a listed tool. A call has it when it sends one of By, each
// an argument the tool lists; with none, every call has it.
type Does struct {
	Fact string   `json:"fact"`
	By   []string `json:"by,omitempty"`
}

// does are the facts t's reviewed row says, or nil.
func (t Tool) does() []Does {
	tt, ok := tableEntry(t.App, t.rowName())
	if !ok || tt.does == "" {
		return nil
	}
	if t.neverCarriesItsFact() {
		return []Does{{Fact: "plain"}}
	}
	d := Does{Fact: tt.does}
	if t.onlySends(nil) {
		// Every argument it lists but the harmless ones. One it doesn't list can
		// still be sent where its schema allows that: KIFF holds that call itself.
		names, _ := topArguments(t.InputSchema)
		for _, k := range slices.Sorted(slices.Values(names)) {
			if t.carries(tt, k) {
				d.By = append(d.By, k)
			}
		}
	}
	return []Does{d}
}

// shedHolds says whether a row's unless_only can stand: on a fact an argument
// can carry (it reaches somebody, or lets somebody in), classed irreversible for
// it, with each argument named as the vendor spells it, once.
func shedHolds(does string, class Class, only []string) bool {
	if class != ClassIrreversible || does != "outside" && does != "lets_in" || len(only) == 0 {
		return false
	}
	seen := map[string]bool{}
	for _, a := range only {
		if a == "" || a == "*" || a != strings.TrimSpace(a) || seen[a] {
			return false
		}
		seen[a] = true
	}
	return true
}

// sheds says whether some call of t doesn't carry its row's fact, and whether a
// call shows which: its relay says that what a call sends is what the vendor
// gets (VendorArgs). Never one its vendor marks destructive, one that moves
// money, or one that pins an operation of a broader tool: its row says nothing
// of those.
func (t Tool) sheds() bool {
	tt, ok := tableEntry(t.App, t.rowName())
	return ok && tt.unlessOnly != nil && t.VendorArgs && !t.Money && !t.DestructiveHint && !t.ReadOnly && !t.HandOver && t.pinnedOperation() == "" && len(t.VendorPins) == 0
}

// onlySends says whether t sheds its fact on a call: it sends no argument but
// those its row says are harmless. An argument is sent when its key is there,
// whatever its value; what the connection fixes is sent too. KIFF's own aren't
// counted. Such a call is a plain change.
func (t Tool) onlySends(callArgs map[string]any) bool {
	if !t.sheds() {
		return false
	}
	tt, _ := tableEntry(t.App, t.rowName())
	fixed, err := t.fixedArgs()
	if err != nil {
		return false
	}
	for _, args := range []map[string]any{callArgs, fixed} {
		for k, v := range args {
			if !t.kiffsOwn(k) && !tt.plainAt(k, v) {
				return false
			}
		}
	}
	return true
}

// ownerAskOn is ownerAsk for one call. A call that sheds its row's fact doesn't
// ask for a link or a key its answer's schema declares, since none reaches the taf:
// its permit says plain (EachCallWhyPlain), and the relay that says VendorArgs
// leaves any way in out of such an answer, as out of a look's.
func (t Tool) ownerAskOn(callArgs map[string]any) string {
	if t.onlySends(callArgs) {
		t.OutputSchema = nil
	}
	return t.ownerAsk()
}

// neverCarriesItsFact says whether no call of t can: its connection takes none
// but the harmless arguments, so the tool is a plain change. A schema that takes
// arguments it doesn't name, or that can't be read, says nothing.
func (t Tool) neverCarriesItsFact() bool {
	if !t.onlySends(nil) {
		return false
	}
	names, closed := topArguments(t.InputSchema)
	tt, _ := tableEntry(t.App, t.rowName())
	return closed && !slices.ContainsFunc(names, func(k string) bool { return t.carries(tt, k) })
}

// plainAt says whether the argument k, sent as v, carries none of the row's fact.
func (tt tableTool) plainAt(k string, v any) bool {
	if slices.Contains(tt.unlessOnly, k) {
		return true
	}
	want, ok := tt.unlessValue[k]
	got, err := json.Marshal(v)
	return ok && err == nil && string(got) == string(want)
}

// plainByValue says whether t's row names an argument that's harmless at one value alone.
func (t Tool) plainByValue() bool {
	tt, _ := tableEntry(t.App, t.rowName())
	return len(tt.unlessValue) > 0
}

// plainSince is since when KIFF can tell t's plain calls, zero where it always could: as its record has it, or now where the record
// hasn't caught up with what t is (PlainUndated).
func (t Tool) plainSince(now time.Time) time.Time {
	if t.PlainUndated {
		return now
	}
	return t.PlainSince
}

// HarmlessAt says whether each of args, a JSON object, is an argument that KIFF's reviewed row for t names as carrying nothing at that
// very value (unless_value). What a relay fixes there only takes something away from what a call can do.
func (t Tool) HarmlessAt(args json.RawMessage) bool {
	tt, ok := tableEntry(t.App, t.rowName())
	var m map[string]any
	if !ok || json.Unmarshal(args, &m) != nil || len(m) == 0 {
		return false
	}
	for k, v := range m {
		if _, named := tt.unlessValue[k]; !named || !tt.plainAt(k, v) {
			return false
		}
	}
	return true
}

// carries says whether the argument k, one the tool lists, can carry the row's fact on a call of a tool that has plain ones
// (onlySends of none): what its connection fixes there is harmless, and can't be sent as anything else.
func (t Tool) carries(tt tableTool, k string) bool {
	fixed, err := t.fixedArgs()
	_, is := fixed[k]
	return err != nil || !is && !t.kiffsOwn(k) && !slices.Contains(tt.unlessOnly, k)
}

// unlessValueHolds says whether a row's unless_value can stand: beside an unless_only, each a text or a yes or no, of an argument that
// isn't harmless whatever it says.
func unlessValueHolds(tt tableTool) bool {
	for k, raw := range tt.unlessValue {
		var v any
		if tt.unlessOnly == nil || k == "" || k != strings.TrimSpace(k) || slices.Contains(tt.unlessOnly, k) || json.Unmarshal(raw, &v) != nil {
			return false
		}
		switch v := v.(type) {
		case bool:
		case string:
			if v == "" {
				return false
			}
		default:
			return false
		}
		if as, err := json.Marshal(v); err != nil || string(as) != string(raw) {
			return false
		}
	}
	return true
}

// runsWith are the arguments t takes that don't carry its row's fact, in the
// row's order, for a connection that would send the vendor just what the taf
// sends (VendorArgs): nil where its row says nothing of it, where t takes none
// of them, or where it takes no other and so never asks for one.
func (t Tool) runsWith() []string {
	t.VendorArgs = true
	if !t.onlySends(nil) || t.neverCarriesItsFact() {
		return nil
	}
	tt, _ := tableEntry(t.App, t.rowName())
	names, _ := topArguments(t.InputSchema)
	var out []string
	for _, k := range tt.unlessOnly {
		if slices.Contains(names, k) {
			out = append(out, k)
		}
	}
	return out
}

// kiffsOwn says whether an argument is KIFF's: the call's operation id, and the
// taf's own words about it, which never reach the vendor.
func (t Tool) kiffsOwn(k string) bool {
	return k == AboutArg || k == ReasonArg || k == OperationArg || t.IdempotencyArg != "" && k == t.IdempotencyArg
}

// topArguments are the arguments an input schema takes at its top level, and
// whether it takes no other.
func topArguments(schema json.RawMessage) (names []string, closed bool) {
	var s struct {
		Properties map[string]json.RawMessage `json:"properties"`
		Additional *bool                      `json:"additionalProperties"`
		Pattern    json.RawMessage            `json:"patternProperties"`
	}
	if len(schema) == 0 || json.Unmarshal(schema, &s) != nil {
		return nil, false
	}
	for k := range s.Properties {
		names = append(names, k)
	}
	return names, s.Additional != nil && !*s.Additional && len(s.Pattern) == 0
}
