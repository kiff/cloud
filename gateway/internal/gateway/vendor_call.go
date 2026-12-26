package gateway

import (
	"cmp"
	"strings"

	"github.com/kiff/cloud/contract"
)

// VendorCall is where a tool's calls go at its vendor (contract.VendorCall).
type VendorCall = contract.VendorCall

// calledRow is the reviewed row of a call on a vendor's API, by where it goes: a tool on a person's own key is such a call, and no
// name of it holds. An address with no row is as unknown as before, and the nearest one is never taken.
type calledRow struct {
	VendorCall
	Class Class  `json:"class"`
	Kind  string `json:"kind"`
	// OnlyFixed are the arguments the row was read with, each at one text: it holds of a tool whose connection fixes every one
	// (Tool.heldArgs), so of none that a call could set otherwise.
	OnlyFixed map[string]string `json:"only_fixed"`
	Why       string            `json:"why"`
}

// fault is what's wrong with r, or "".
func (r calledRow) fault() string {
	switch {
	case r.Fault() != "":
		return r.Fault()
	case !r.Class.known() || !kindHolds(r.Kind, r.Class, "") || r.Kind == KindOthersRecord:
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

// calledName is the name of the row of where t's calls go, or "" where it has none. A mark that something else speaks of the tool,
// that it's destructive or moves money, keeps it to what that says.
func (t Tool) calledName() string {
	if t.Calls == nil || t.DestructiveHint || t.Money || t.HandOver || t.Control {
		return ""
	}
	tablesOnce.Do(loadTables)
	key := byCall + t.Calls.Method + " " + t.Calls.Address
	row, ok := called[key]
	t.Calls = nil // what the connection itself fixes, read with no row
	if tablesErr != nil || !ok || len(row.OnlyFixed) > 0 && !(ClassedTool{Held: t.heldArgs()}).holds(row.OnlyFixed) {
		return ""
	}
	return key
}

// takeCalled reads a table's rows by address, or says what's wrong with one.
func takeCalled(rows []calledRow) string {
	for _, r := range rows {
		if why := r.fault(); why != "" {
			return cmp.Or(r.Method+" "+r.Address, "a call") + " " + why
		}
		key := byCall + r.Method + " " + r.Address
		if _, twice := called[key]; twice {
			return r.Method + " " + r.Address + " has two rows"
		}
		called[key] = r
	}
	return ""
}
