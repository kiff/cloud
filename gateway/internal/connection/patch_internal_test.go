package connection

import (
	"encoding/json"
	"testing"
)

// What a tool keeps as fixed arguments reads as none when it's empty in any
// form (so a relay may still give them once), as kept when it can't be read
// (so a relay can't overwrite it), and with its keys sorted otherwise, as
// contract.CheckRelayFixed returns a relay's.
//
// Fails when an empty object counts as fixed, or unreadable data as none.
func TestKeptFixedArgumentsCompareWithARelays(t *testing.T) {
	for _, raw := range []string{``, `null`, `{}`} {
		if got := canonicalFixed(json.RawMessage(raw)); got != nil {
			t.Errorf("%q reads as fixed: %s", raw, got)
		}
	}
	for _, raw := range []string{`["order"]`, `"order"`, `{`} {
		if got := canonicalFixed(json.RawMessage(raw)); string(got) != raw {
			t.Errorf("%q reads as %q, want it kept as it is", raw, got)
		}
	}
	if got := canonicalFixed(json.RawMessage(` {"b":"2",  "a":"1"} `)); string(got) != `{"a":"1","b":"2"}` {
		t.Errorf("not in the relay's form: %s", got)
	}
}

// Invariant: a class that lets more by is less than the one a tool had, whichever two they are
// Category: authority
// Attack: a relay's update whose app is left out would leave a tool that asked as one that goes by itself
// Refused: read, then a write, then what can't be undone: each is less than the next, and none than itself
func TestAClassThatLetsMoreByIsLess(t *testing.T) {
	order := []string{"read", "write", "irreversible"}
	for i, is := range order {
		for j, was := range order {
			if got := lessThan(is, was); got != (i < j) {
				t.Errorf("%s, was %s: less is %v", is, was, got)
			}
		}
	}
	for _, asks := range []string{"money", "delete"} {
		if !lessThan("write", asks) || lessThan(asks, "write") {
			t.Errorf("a write isn't less than %s", asks)
		}
	}
}
