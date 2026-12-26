package contract

import "testing"

// Invariant: a call's room on a Card comes back only on the app's definite no to a request for one thing
// Category: money
// Attack: a time-out, a server's fault, a conflict, an answer cut short or a list of payments is taken as "nothing was charged", and the person's day pays twice
// Refused: each of them proves nothing
func TestOnlyADefiniteNoProvesNothingHappened(t *testing.T) {
	for _, status := range []int{400, 401, 402, 403, 404, 422, 429} {
		if !(AppRefused{Status: status, Whole: true, One: true}).NothingHappened() {
			t.Errorf("%d: a definite no proves nothing", status)
		}
		for name, a := range map[string]AppRefused{"cut short": {Status: status, One: true}, "a list of things": {Status: status, Whole: true}} {
			if a.NothingHappened() {
				t.Errorf("%d, %s: taken as proof", status, name)
			}
		}
	}
	for _, status := range []int{0, 200, 202, 301, 307, 408, 409, 423, 424, 425, 499, 500, 502, 503, 504} {
		if (AppRefused{Status: status, Whole: true, One: true}).NothingHappened() {
			t.Errorf("%d: taken as proof", status)
		}
	}
}
