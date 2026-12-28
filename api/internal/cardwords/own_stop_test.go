package cardwords

import (
	"slices"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// Invariant: KIFF's own stop may stand under Details only beside a limit of its person's own
// Category: truth of what's signed
// Attack: a Card with no limit but KIFF's stop, whose one line about it is folded away
// Refused: there it's in sight; beside a count or a sum of theirs it's folded, and theirs isn't
func TestKIFFsStopIsFoldedOnlyBesideALimitOfTheirs(t *testing.T) {
	stop := Aggregate{Quantity: "count", Limit: mandate.GuardLimit, Window: "calendar_day", Origin: string(mandate.OriginGuard)}
	count := Aggregate{Quantity: "count", Limit: 3, Window: "calendar_day"}
	w := words.Of(words.EN)
	for name, c := range map[string]struct {
		totals []Aggregate
		folded bool
	}{"alone": {[]Aggregate{stop}, false}, "beside a count": {[]Aggregate{count, stop}, true}, "said first": {[]Aggregate{stop, count}, true}} {
		said, err := Say(Card{OnExceed: "refuse", Grants: []Grant{{Action: "mail"}}, Aggregates: c.totals}, nil, w)
		if err != nil {
			t.Fatal(name, err)
		}
		at := slices.IndexFunc(said, func(s Said) bool { return s.Words == w.KiffStopRefused })
		if at < 0 || said[at].Folded != c.folded {
			t.Errorf("%s: %+v", name, said)
		}
		for i, s := range said {
			if i != at && s.Folded {
				t.Errorf("%s: %q is folded", name, s.Words)
			}
		}
	}
}
