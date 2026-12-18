package mandate

import (
	"fmt"
	"slices"
	"time"

	"github.com/kiff/cloud/contract"
)

// KIFF's Card grammar (contract/cardgrammar.json) is what KIFF serves as the
// rules a Card may say; the bounds here are what Validate enforces. They are
// one figure: if the file and this package ever differ, KIFF refuses to
// start, so neither can widen what a Card may say without the other (and the
// file's Security read). The constants stay constants: nothing at run time
// can change a bound.
func init() {
	if err := grammarMatches(contract.CardGrammar()); err != nil {
		panic("mandate: the Card grammar and KIFF's checks differ: " + err.Error())
	}
}

func grammarMatches(g contract.Grammar) error {
	b, gd := g.Bounds, g.Guard
	pairs := []struct {
		name      string
		file, got int64
	}{
		{"grants_min", int64(*b.GrantsMin), 1},
		{"totals_min", int64(*b.TotalsMin), 1},
		{"per_action_max_min", *b.PerActionMaxMin, 1},
		{"hold_expiry_min_seconds", *b.HoldExpiryMinSeconds, int64(MinHoldExpiry / time.Second)},
		{"hold_expiry_max_seconds", *b.HoldExpiryMaxSeconds, int64(MaxHoldExpiry / time.Second)},
		{"title_max", int64(*b.TitleMax), MaxTitle},
		{"holders_max", int64(*b.HoldersMax), MaxHolders},
		{"resource_values_max", int64(*b.ResourceValuesMax), MaxResourceValues},
		{"resource_value_length_max", int64(*b.ResourceValueLengthMax), MaxResourceLength},
		{"opens_max", int64(*b.OpensMax), MaxOpens},
		{"opening_value_max", int64(*b.OpeningValueMax), MaxOpeningValue},
		{"guard.limit", *gd.Limit, GuardLimit},
		{"guard.per_card_max", int64(*gd.PerCardMax), 1},
	}
	for _, p := range pairs {
		if p.file != p.got {
			return fmt.Errorf("%s is %d in the file and %d in KIFF", p.name, p.file, p.got)
		}
	}
	if !*b.ZeroCountAsksEveryCall {
		return fmt.Errorf("zero_count_asks_every_call: KIFF asks every call on a count of 0")
	}
	guard := KIFFGuard()
	if gd.Quantity != string(guard.Quantity.Kind) || gd.Window != string(guard.Window) || gd.Measure != string(guard.EffectiveMeasure()) {
		return fmt.Errorf("the guard is %s/%s/%s in the file and %s/%s/%s in KIFF", gd.Quantity, gd.Window, gd.Measure,
			guard.Quantity.Kind, guard.Window, guard.EffectiveMeasure())
	}
	var windows, quantities []string
	for _, w := range g.Windows {
		windows = append(windows, w.ID)
	}
	for _, q := range g.Quantities {
		quantities = append(quantities, q.ID)
	}
	if want := []string{string(WindowCalendarDay), string(WindowRollingHour), string(WindowRollingDay), string(WindowRollingWeek), string(WindowLifetime)}; !slices.Equal(windows, want) {
		return fmt.Errorf("windows are %v in the file and %v in KIFF", windows, want)
	}
	if want := []string{string(KindCount), string(KindSum)}; !slices.Equal(quantities, want) {
		return fmt.Errorf("quantities are %v in the file and %v in KIFF", quantities, want)
	}
	for _, m := range g.Measures {
		q := Quantity{Kind: QuantityKind(m.DefaultFor)}
		if got := (Aggregate{Quantity: q}).EffectiveMeasure(); string(got) != m.ID {
			return fmt.Errorf("measure %s is the default for %s in the file; KIFF defaults %s to %s", m.ID, m.DefaultFor, m.DefaultFor, got)
		}
	}
	return nil
}
