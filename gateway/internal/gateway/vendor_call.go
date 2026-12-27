package gateway

import (
	"cmp"
	"maps"
	"strings"

	"github.com/kiff/cloud/contract"
)

// VendorCall is where a tool's calls go at its vendor (contract.VendorCall).
type VendorCall = contract.VendorCall

// calledRow is the reviewed row of a call on a vendor's API, by where it goes: a tool on a person's own key is such a call, and no
// name of it holds. An address with no row is as unknown as before, and the nearest one is never taken.
//
// A row may be of an operation of the vendor's own server instead (its Tool and Operation): it holds only where the connection
// fixes that very operation, and the tool is that one at its vendor. Such a tool runs any operation, so the vendor marks it
// destructive whatever it's fixed to; the row was read for one, and that mark says nothing against it (Tool.destructive).
type calledRow struct {
	VendorCall
	Class Class  `json:"class"`
	Kind  string `json:"kind"`
	// OnlyFixed are the arguments the row was read with, each at one text: it holds of a tool whose connection fixes every one
	// (Tool.heldArgs), so of none that a call could set otherwise.
	OnlyFixed map[string]string `json:"only_fixed"`
	// About is what a look's answer tells of people, as on a row by name (KindOthersRecord).
	About []string `json:"about"`
	Why   string   `json:"why"`
}

// fault is what's wrong with r, or "".
func (r calledRow) fault() string {
	switch {
	case r.Fault() != "":
		return r.Fault()
	case r.Tool != "" && r.Class != ClassWrite:
		return "is of an operation and isn't a plain change: another class has its own list"
	case !r.Class.known() || !kindHolds(r.Kind, r.Class, "") || !aboutHolds(r.Kind, r.Class, r.About):
		return "is of no kind that its class has"
	case strings.TrimSpace(r.Why) == "":
		return "says no why"
	}
	for name, v := range r.OnlyFixed {
		if name == "" || name != argName(name) || v == "" {
			return "rests on an argument that isn't one, or on no value"
		}
	}
	return ""
}

// called are the rows by where a call goes, for every app together: an address names its vendor by itself.
var called map[string]calledRow

// byCall begins the name such a row is under. No tool is stored with a name that holds it.
const byCall = "\x00"

// callKey is the name c's row is under.
func callKey(c VendorCall) string {
	return byCall + strings.Join([]string{c.Method, c.Address, c.Tool, c.Operation}, " ")
}

// calledName is the name of the row of where t's calls go, or "" where it has none. A mark that something else speaks of the tool,
// that it's destructive or moves money, keeps it to what that says; but of a tool that runs any operation, see calledRow.
func (t Tool) calledName() string {
	if t.Calls == nil || t.DestructiveHint && t.Calls.Tool == "" || t.Money || t.HandOver || t.Control {
		return ""
	}
	tablesOnce.Do(loadTables)
	key := callKey(*t.Calls)
	row, ok := called[key]
	if tablesErr != nil || !ok || row.Tool != "" && row.Tool != t.VendorTool {
		return ""
	}
	want := map[string]string{}
	if row.Tool != "" {
		want[operationArgs[0]] = row.Operation // KIFF's own word for what's sent, and not its relay's
	}
	maps.Copy(want, row.OnlyFixed)
	t.Calls = nil // what the connection itself fixes, read with no row
	if len(want) > 0 && !(ClassedTool{Held: t.heldArgs()}).holds(want) {
		return ""
	}
	return key
}

// destructive is the vendor's mark on what t does. The one on a tool that runs any operation isn't about the one it's fixed to,
// where that one has a reviewed row.
func (t Tool) destructive() bool {
	return t.DestructiveHint && t.calledName() == ""
}

// takeCalled reads a table's rows by address, or says what's wrong with one.
func takeCalled(rows []calledRow) string {
	for _, r := range rows {
		if why := r.fault(); why != "" {
			return cmp.Or(strings.TrimSpace(callKey(r.VendorCall)[len(byCall):]), "a call") + " " + why
		}
		key := callKey(r.VendorCall)
		if _, twice := called[key]; twice {
			return key[len(byCall):] + " has two rows"
		}
		called[key] = r
	}
	return ""
}
