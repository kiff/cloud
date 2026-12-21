package mandate

import (
	"fmt"
	"slices"
	"time"

	"github.com/kiff/cloud/api/internal/domain"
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
		{"hold_expiry_default_seconds", *b.HoldExpiryDefaultSeconds, int64(DefaultHoldExpiry / time.Second)},
		{"title_max_characters", int64(*b.TitleMaxCharacters), MaxTitle},
		{"holders_max", int64(*b.HoldersMax), MaxHolders},
		{"resource_values_max", int64(*b.ResourceValuesMax), MaxResourceValues},
		{"resource_value_max_bytes", int64(*b.ResourceValueMaxBytes), MaxResourceLength},
		{"opens_max", int64(*b.OpensMax), MaxOpens},
		{"opening_value_max_bytes", int64(*b.OpeningValueMaxBytes), MaxOpeningValue},
		{"guard.limit", *gd.Limit, GuardLimit},
		{"guard.per_card_max", int64(*gd.PerCardMax), 1},
	}
	for _, p := range pairs {
		if p.file != p.got {
			return fmt.Errorf("%s is %d in the file and %d in KIFF", p.name, p.file, p.got)
		}
	}
	var onExceed []string
	for _, o := range g.OnExceed {
		onExceed = append(onExceed, o.ID)
		// What KIFF does past a total: ComesHome is the hold for the owner.
		card := Mandate{OnExceed: o.ID, Aggregates: []Aggregate{{Quantity: Quantity{Kind: KindCount}, Limit: 0, Window: WindowCalendarDay}}}
		if held := card.ComesHome(); *o.HeldForOwner != held {
			return fmt.Errorf("on_exceed %s is held_for_owner %t in the file and %t in KIFF", o.ID, *o.HeldForOwner, held)
		}
		// A count of 0 asks every call only where asksEveryCall says so.
		if asks, named := asksEveryCall(card), o.ID == b.ZeroCountAsksEveryCallOn; asks != named {
			return fmt.Errorf("a count of 0 on on_exceed %s: the file says asks every call %t, KIFF %t", o.ID, named, asks)
		}
	}
	if want := []string{OnExceedOwner, OnExceedRefuse}; !slices.Equal(onExceed, want) {
		return fmt.Errorf("on_exceed is %v in the file and %v in KIFF", onExceed, want)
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
	for _, w := range g.Windows {
		resets, minutes, err := windowShape(Window(w.ID))
		if err != nil {
			return err
		}
		if w.Resets != resets {
			return fmt.Errorf("window %s resets %s in the file and %s in KIFF", w.ID, w.Resets, resets)
		}
		if (w.Minutes == nil) != (minutes == nil) || (minutes != nil && *w.Minutes != *minutes) {
			return fmt.Errorf("window %s is %s minutes in the file and %s in KIFF", w.ID, minutesText(w.Minutes), minutesText(minutes))
		}
	}
	for _, q := range g.Quantities {
		parameter, perAction, err := quantityShape(q.ID)
		if err != nil {
			return err
		}
		if *q.Parameter != parameter || *q.PerAction != perAction {
			return fmt.Errorf("quantity %s is parameter %t, per_action %t in the file and parameter %t, per_action %t in KIFF",
				q.ID, *q.Parameter, *q.PerAction, parameter, perAction)
		}
	}
	for _, m := range g.Measures {
		q := Quantity{Kind: QuantityKind(m.DefaultFor)}
		if got := (Aggregate{Quantity: q}).EffectiveMeasure(); string(got) != m.ID {
			return fmt.Errorf("measure %s is the default for %s in the file; KIFF defaults %s to %s", m.ID, m.DefaultFor, m.DefaultFor, got)
		}
	}
	return nil
}

// windowShape reads a window's reset and length from Window.Start, the code
// that sums usage, not from a table beside it: a window that never resets
// starts at the zero time; a rolling one starts the same span before any
// instant, in any location; one that resets at midnight starts at midnight
// in the Card's location, and its length is one calendar day there.
func windowShape(w Window) (resets string, minutes *int64, err error) {
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		paris = time.FixedZone("UTC+1", 3600)
	}
	a := time.Date(2026, 3, 4, 15, 17, 0, 0, time.UTC)
	b := time.Date(2026, 7, 9, 3, 41, 0, 0, time.UTC)
	start := func(now time.Time, loc *time.Location) time.Time {
		s, e := w.Start(now, loc)
		if e != nil && err == nil {
			err = e
		}
		return s
	}
	sa, sb, sp := start(a, time.UTC), start(b, time.UTC), start(a, paris)
	if err != nil {
		return "", nil, err
	}
	span := func(d time.Duration) *int64 { m := int64(d / time.Minute); return &m }
	switch {
	case sa.IsZero() && sb.IsZero() && sp.IsZero():
		return "never", nil, nil
	case a.Sub(sa) == b.Sub(sb) && a.Sub(sa) == a.Sub(sp) && a.Sub(sa)%time.Minute == 0:
		return "rolling", span(a.Sub(sa)), nil
	}
	pa := a.In(paris)
	if sp.Equal(time.Date(pa.Year(), pa.Month(), pa.Day(), 0, 0, 0, 0, paris)) && sa.Equal(time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)) {
		next := start(sa.AddDate(0, 0, 1).Add(time.Minute), time.UTC)
		return "midnight_local", span(next.Sub(sa)), err
	}
	return "", nil, fmt.Errorf("window %s resets in a way the grammar has no word for", w)
}

func minutesText(m *int64) string {
	if m == nil {
		return "no"
	}
	return fmt.Sprint(*m)
}

// quantityShape reads a quantity form from what KIFF takes: ParseQuantity
// says whether it names a parameter, and Validate whether a Card may cap
// one call with it (a per_action_max on an action declaring that number).
func quantityShape(id string) (parameter, perAction bool, err error) {
	q, err := ParseQuantity(id)
	if err != nil {
		if q, err = ParseQuantity(id + "(amount)"); err != nil {
			return false, false, fmt.Errorf("quantity %s is not a form KIFF reads", id)
		}
		parameter = true
	}
	actions := []domain.ActionSpec{{Name: "refund", Parameters: []domain.ParameterSpec{{Name: "amount", Type: "integer"}}}}
	card := Mandate{Subject: "a",
		Grants:     []Grant{{Action: "refund", PerAction: []PerActionLimit{{Quantity: q, Max: 1}}}},
		Aggregates: []Aggregate{{Quantity: Quantity{Kind: KindCount}, Limit: 5, Window: WindowCalendarDay}}}
	return parameter, Validate(card, actions) == nil, nil
}

// asksEveryCall says whether every call on m is held for the owner: it
// holds for the owner past its limits, and one of its totals is a count
// of 0 for every call of the Card (a count for some actions holds only
// theirs).
func asksEveryCall(m Mandate) bool {
	if policyOf(m) != OnExceedOwner {
		return false
	}
	for _, a := range m.Aggregates {
		if a.Quantity.Kind == KindCount && a.Quantity.AllCalls() && a.Limit == 0 {
			return true
		}
	}
	return false
}
