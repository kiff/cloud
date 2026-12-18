package handlers

import (
	"github.com/kiff/cloud/api/internal/mandate"
)

// kindLadder is the kinds a person may sign a grant as, from the least strict up: a
// money tool is money and nothing else (kindChoices).
var kindLadder = []string{mandate.ClassRead, mandate.ClassWrite, mandate.ClassIrreversible, mandate.ClassDelete}

// kindChoices is what a person may sign a grant's kind as (kind_choices), in order: from
// KIFF's floor for the tool up to delete, a money tool money alone. A read floor below the
// tool's class (a tool no rule knows whose app marks it read-only) offers "it only reads"
// or the class and stricter, never a kind in between, which KIFF refuses to issue
// (kindBelowFloor). None for a class KIFF doesn't name. Served beside tool_class and
// kind_floor, so no app works the list out from them.
func kindChoices(floor, class string) []string {
	if class == mandate.ClassMoney || floor == mandate.ClassMoney {
		return []string{mandate.ClassMoney}
	}
	from := func(k string) []string {
		for i, c := range kindLadder {
			if c == k {
				return append([]string(nil), kindLadder[i:]...)
			}
		}
		return nil
	}
	if floor == "" {
		floor = class
	}
	if floor == mandate.ClassRead && class != mandate.ClassRead {
		if up := from(class); up != nil {
			return append([]string{mandate.ClassRead}, up...)
		}
		return nil
	}
	return from(floor)
}

// withKindChoices puts kind_choices on a grant from the tool_class and kind_floor it
// shows, or takes them off when it shows no class KIFF names.
func withKindChoices(g map[string]any) {
	delete(g, "kind_choices")
	if choices := kindChoices(jsonStr(g["kind_floor"]), jsonStr(g["tool_class"])); len(choices) > 0 && jsonStr(g["tool_class"]) != "" {
		g["kind_choices"] = choices
	}
}
