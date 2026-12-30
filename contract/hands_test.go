package contract_test

import (
	"encoding/json"
	"maps"
	"testing"

	"github.com/kiff/cloud/contract"
)

// Invariant: a handed send ends only by an answer that names it, once, with an end
// Category: truth
// Attack: the answer says "waiting", "unknown" or a word nobody knows, names a send that wasn't asked about, or says two things of one
// Refused: none of these is an end; what's said plainly beside them still counts
func TestOnlyAnEndEndsAHandedSend(t *testing.T) {
	asked := []contract.HandAsked{{Op: "a", Hand: "hh_a"}, {Op: "b", Hand: "hh_b"}}
	for name, c := range map[string]struct {
		answer string
		want   map[string]string
	}{
		"each its end":          {`{"hands":[{"op":"a","state":"sent"},{"op":"b","state":"expired","why":"its window ended"}]}`, map[string]string{"a": "sent", "b": "expired"}},
		"declined, and waiting": {`{"hands":[{"op":"a","state":"declined"},{"op":"b","state":"waiting"}]}`, map[string]string{"a": "declined"}},
		"unknown":               {`{"hands":[{"op":"a","state":"unknown"},{"op":"b","state":"done"}]}`, nil},
		"one nobody asked":      {`{"hands":[{"op":"c","state":"sent"},{"op":"","state":"sent"}]}`, nil},
		"two ends":              {`{"hands":[{"op":"a","state":"sent"},{"op":"a","state":"declined"},{"op":"a","state":"sent"},{"op":"b","state":"sent"}]}`, map[string]string{"b": "sent"}},
		"an end, then waiting":  {`{"hands":[{"op":"a","state":"sent"},{"op":"a","state":"waiting"}]}`, nil},
		"no answer to read":     {`"sent"`, nil},
	} {
		if got := contract.HandsEnds(asked, json.RawMessage(c.answer)); !maps.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
