package contract

import (
	"regexp"
	"strings"
)

var toolName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,63}$`)

var amountUnit = regexp.MustCompile(`^[A-Za-z]{1,16}$`)

// ValidToolName reports whether name can be a tool or argument name in the
// generated domain contract.
func ValidToolName(name string) bool { return toolName.MatchString(name) }

// ValidAmountUnit reports whether unit and scale can describe an amount
// argument: letters only (a currency code such as EUR, or a word), and 0 to 6
// decimal places.
func ValidAmountUnit(unit string, scale int) bool {
	return amountUnit.MatchString(unit) && scale >= 0 && scale <= 6
}

// OperationArg is the argument the gateway carries its own operation id in.
const OperationArg = "kiff_operation_id"

// ReservedArg says whether an argument name is KIFF's own (kiff_class,
// kiff_owner_ask…): a connection may never name its amount, resource or
// idempotency argument so, or the agent's value would stand in for KIFF's.
func ReservedArg(name string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(name)), "kiff_")
}

// The gateway's own tools: a connected tool may not use their names.
const (
	CardTool    = "kiff_card"
	PendingTool = "kiff_pending"
)

// ReservedToolName reports whether a connected tool may not use name because
// the gateway lists a tool of its own under it.
func ReservedToolName(name string) bool {
	return strings.EqualFold(name, CardTool) || strings.EqualFold(name, PendingTool)
}

// MaxPathSegments bounds how deep a governed argument can sit.
const MaxPathSegments = 4

// MaxFixedArgs bounds how many arguments a connection can fix.
const MaxFixedArgs = 16

// PathSegments splits a dotted argument path ("parameters.amount") and
// reports whether every segment is a valid argument name.
func PathSegments(path string) ([]string, bool) {
	segs := strings.Split(path, ".")
	if len(segs) == 0 || len(segs) > MaxPathSegments {
		return nil, false
	}
	for _, s := range segs {
		if !ValidToolName(s) {
			return nil, false
		}
	}
	return segs, true
}
