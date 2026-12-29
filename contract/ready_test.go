package contract

import (
	"encoding/json"
	"testing"
)

// Invariant: a connection turns a call back before anybody is asked in two ways alone, and any other answer leaves it to its person
// Category: authority
// Attack: an answer that says ready beside a refusal, a code nobody knows with nothing that says it's about this call, "call" said as a
// text, a code that isn't one, or no object at all
// Refused: each is no refusal; and the two that are say the connection's own code and words
func TestAConnectionTurnsACallBackInTwoWaysAlone(t *testing.T) {
	for answer, want := range map[string][2]string{
		`{"ready":false,"code":"signed_out","words":"sign in"}`:                              {"signed_out", "sign in"},
		`{"ready":false,"call":true,"code":"may_place_an_order","words":"say it in step 6"}`: {"may_place_an_order", "say it in step 6"},
		`{"ready":false,"call":true,"code":"a_reason_of_any_app"}`:                           {"a_reason_of_any_app", ""},
		`{"ready":false,"code":"paused","words":"paused"}`:                                   {},
		`{"ready":false,"call":false,"code":"may_place_an_order"}`:                           {},
		`{"ready":false,"call":"true","code":"may_place_an_order"}`:                          {},
		`{"ready":true,"call":true,"code":"may_place_an_order"}`:                             {},
		`{"call":true,"code":"may_place_an_order"}`:                                          {},
		`{"ready":false,"call":true}`:                                                        {},
		`{"ready":false,"call":true,"code":"Not whole!"}`:                                    {},
		`"signed_out"`:                          {},
		`{"ready":false,"code":"signed_out"}`:   {"signed_out", ""},
		`{"ready":true}`:                        {},
		`{"ready":true,"code":"signed_out"}`:    {},
		`{"ready":false}`:                       {},
		`{"code":"signed_out"}`:                 {},
		`{"ready":"false","code":"signed_out"}`: {},
		`[]`:                                    {},
		``:                                      {},
	} {
		if code, words := ReadyRefusal(json.RawMessage(answer)); code != want[0] || words != want[1] {
			t.Errorf("%s: %q, %q", answer, code, words)
		}
	}
}
