package mandate

import (
	"context"
	"slices"
	"strings"
	"time"
)

// A total begins with what its tools have had. What was counted follows the call and never the Card: as Cards are written, each
// line a call left inside a total's window, on any Card of the same agent, one that has ended among them, is written on the
// total's own Card too, once for each call. So a change that groups tools anew, takes them apart, or brings an older version back
// gives nobody a day twice, and which Card's id a limit lands on decides nothing. A call is decided as before, by its Card's lines.

// CountedLine is one call's line on a Card, with what came back to it since and what its vendor used beyond it.
type CountedLine struct {
	Draw
	Release   *EffectRelease
	Surcharge *EffectSurcharge
}

// net is what the line counts now.
func (l CountedLine) net() int64 {
	n := l.Amount
	if l.Release != nil {
		n = 0
	}
	if l.Surcharge != nil {
		n += l.Surcharge.Amount
	}
	return n
}

// Beginning is what one total of a Card begins with.
type Beginning struct {
	Quantity Quantity
	Window   Window
	Limit    int64
	Used     int64
	// Calls is how many calls it counts, and Unknown how many of its tools' calls inside its window it can't: their amount isn't
	// on any line. First is when the earliest of those it counts was let go.
	Calls, Unknown int
	First          time.Time
	// Earlier is what a limit with no time in it had counted that ended before this one: it isn't carried over the gap.
	Earlier int64
}

// lifetimeOf says whether m, in force at at, limits action over no time by the same measure as q.
func lifetimeOf(m Mandate, q Quantity, action string) bool {
	return slices.ContainsFunc(m.Aggregates, func(a Aggregate) bool {
		return a.Window == WindowLifetime && !a.Guard() && sameMeasured(a.Quantity, q) && countsOn(m, a.Quantity, action)
	})
}

// sameMeasured says whether a and b count the same thing: calls, or one amount.
func sameMeasured(a, b Quantity) bool {
	return a.Kind == b.Kind && strings.EqualFold(a.Parameter, b.Parameter) && a.Per == "" && b.Per == ""
}

// countsOn says whether m's total q counts action's calls.
func countsOn(m Mandate, q Quantity, action string) bool {
	return q.countsAction(action) && slices.ContainsFunc(m.Grants, func(g Grant) bool { return strings.EqualFold(g.Action, action) })
}

// carried is the lines that m, issued at at, begins with and doesn't have yet, and what each of its totals then counts. was are
// the Cards of m's holders as they stood before, and lines those their calls left.
//
// A call let go after at was read, and before its Cards were locked, is among the lines, and counts.
//
// A version that's being tried counts from zero each time, on Cards of its own subject, and its person is told so.
//
// KIFF's own ceiling only stops a loop, and begins with none. A total for each item counts by a digest that is its Card's own, so
// none of its lines can be read for another Card: each call is one it can't count.
func carried(m Mandate, was []Mandate, lines []CountedLine, at time.Time) ([]CountedLine, []Beginning, error) {
	if _, tried := TrialAgent(m.Subject); tried {
		return nil, make([]Beginning, len(slices.DeleteFunc(slices.Clone(m.Aggregates), Aggregate.Guard))), nil
	}
	cards := map[string]Mandate{}
	for _, c := range was {
		cards[c.ID] = c
	}
	holders := m.HolderList()
	add, had := map[string]CountedLine{}, map[string]bool{}
	for _, l := range lines {
		if l.MandateID == m.ID {
			had[key(l.ProposalID, l.QuantityKey)] = true
		}
	}
	var order []string
	var begin []Beginning
	for _, a := range m.Aggregates {
		if a.Guard() {
			continue
		}
		since, err := a.Window.Start(at, m.Loc())
		if err != nil {
			return nil, nil, err
		}
		b := Beginning{Quantity: a.Quantity, Window: a.Window, Limit: a.Limit}
		calls := map[string]*CountedLine{} // by call: the line that says what it counts, or nil
		earlier := map[string]int64{}
		for _, l := range lines {
			c, known := cards[l.MandateID]
			if l.DrawnAt.Before(since) || !known || !strings.EqualFold(c.Domain, m.Domain) || m.Environment != "" && c.Environment != "" && !strings.EqualFold(c.Environment, m.Environment) ||
				!slices.Contains(holders, l.Subject) || !countsOn(m, a.Quantity, l.Action) {
				continue
			}
			says := lineCounts(m.ID, l, a.Quantity)
			if a.Window == WindowLifetime && !lifetimeOf(c, a.Quantity, l.Action) {
				continue // no limit like it stood there: it begins with the yes
			}
			if a.Window == WindowLifetime && l.MandateID != m.ID && !c.Active(at) {
				if says {
					earlier[l.ProposalID] = l.net()
				}
				continue
			}
			had, seen := calls[l.ProposalID]
			if !seen {
				calls[l.ProposalID] = nil
			}
			if says && (had == nil || moreCounted(l, *had)) {
				calls[l.ProposalID] = &l
			}
		}
		for id, n := range earlier {
			if _, still := calls[id]; !still {
				b.Earlier += n
			}
		}
		ids := make([]string, 0, len(calls))
		for id := range calls {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		for _, id := range ids {
			l := calls[id]
			if l == nil {
				b.Unknown++
				continue
			}
			if a.Quantity.Per != "" {
				continue // each item's own, on this Card already
			}
			b.Calls++
			b.Used += countedUnder(*l, a)
			if b.First.IsZero() || l.DrawnAt.Before(b.First) {
				b.First = l.DrawnAt
			}
			k := key(id, a.Quantity.Key())
			if had[k] {
				continue
			}
			n, started := add[k]
			if !started {
				n = *l
				n.Draw.MandateID, n.Draw.QuantityKey, n.Draw.ChargedLimits, n.Draw.AccountingVersion = m.ID, a.Quantity.Key(), nil, CumulativeAccountingVersion
				if a.Quantity.Kind == KindCount {
					n.Draw.Amount = 1
				}
				n.Release, n.Surcharge = l.Release, l.Surcharge
				order = append(order, k)
			}
			terms := chargedLimit(a, m, l.DrawnAt)
			if n.ChargedLimits = append(n.ChargedLimits, terms); len(n.ChargedLimits) == 1 {
				n.Measure, n.Window, n.WindowStart = terms.Measure, terms.Window, terms.WindowStart
			} else {
				if n.Measure != terms.Measure {
					n.Measure = ""
				}
				if n.Window != terms.Window {
					n.Window, n.WindowStart = "", time.Time{}
				}
			}
			add[k] = n
		}
		begin = append(begin, b)
	}
	out := make([]CountedLine, 0, len(order))
	for _, k := range order {
		n := add[k]
		if r := n.Release; r != nil {
			moved, ok, err := eligibleRelease(n.Draw, NoEffectEvidence{TenantID: n.TenantID, ProposalID: n.ProposalID, Subject: n.Subject, Action: n.Action,
				Source: r.Source, EvidenceID: r.EvidenceID, Reason: r.Reason, At: r.At, purchase: r.Source == SourcePurchaseNothingMoved})
			if err != nil {
				return nil, nil, err
			}
			if n.Release = nil; ok {
				n.Release = &moved
			}
		}
		if s := n.Surcharge; s != nil {
			moved := *s
			moved.MandateID, moved.QuantityKey = n.MandateID, n.QuantityKey
			if n.Surcharge = &moved; n.QuantityKey == string(KindCount) || strings.HasPrefix(n.QuantityKey, string(KindCount)+" ") {
				n.Surcharge = nil // of an amount, and this counts calls
			}
		}
		out = append(out, n)
	}
	return out, begin, nil
}

// lineCounts says whether l tells what its call counts for q, a total of the Card of: any line tells that there was a call, and only one of
// the same amount tells how much.
func lineCounts(of string, l CountedLine, q Quantity) bool {
	if q.Per != "" {
		return l.MandateID == of && strings.HasPrefix(l.QuantityKey, q.Key()+"=")
	}
	if q.Kind == KindCount {
		return true
	}
	kept, _ := SplitKey(l.QuantityKey)
	kept, _, _ = strings.Cut(kept, " for ")
	return strings.EqualFold(kept, q.String())
}

// moreCounted says whether l is the one to go by of two lines of a call: the larger, so that nothing one Card knew is lost, and
// of two alike the same one always.
func moreCounted(l, than CountedLine) bool {
	if a, b := l.net(), than.net(); a != b {
		return a > b
	}
	if (l.Release != nil) != (than.Release != nil) {
		return l.Release != nil
	}
	return key(l.MandateID, l.QuantityKey) < key(than.MandateID, than.QuantityKey)
}

// countedUnder is what l counts for a.
func countedUnder(l CountedLine, a Aggregate) int64 {
	if a.Quantity.Kind == KindCount {
		if l.Release != nil && (a.EffectiveMeasure() == MeasureEffects || l.Release.Source == SourcePurchaseNothingMoved) {
			return 0
		}
		return 1
	}
	return l.net()
}

// earliest is when the longest window of ms began, for the lines to read; all says that a total of theirs has no time in it.
func earliest(ms []Mandate, at time.Time) (since time.Time, all bool, err error) {
	since = at
	for _, m := range ms {
		for _, a := range m.Aggregates {
			if a.Guard() {
				continue
			}
			s, err := a.Window.Start(at, m.Loc())
			if err != nil {
				return since, false, err
			}
			if all = all || a.Window == WindowLifetime; a.Window != WindowLifetime && s.Before(since) {
				since = s
			}
		}
	}
	return since, all, nil
}

// holdersOfAll are the holders of ms, each once.
func holdersOfAll(ms []Mandate) []string {
	var out []string
	for _, m := range ms {
		out = append(out, m.HolderList()...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// BeginningReader says what each total of Cards about to be written would begin with, by the Card's id: what the person reads
// before their yes, worked out as the yes itself does it.
type BeginningReader interface {
	Beginnings(ctx context.Context, tenantID string, ms []Mandate, at time.Time) (map[string][]Beginning, error)
}

func beginnings(ms, was []Mandate, lines []CountedLine, at time.Time) (map[string][]Beginning, error) {
	out := map[string][]Beginning{}
	for _, m := range ms {
		m = resolvedMeasures(m)
		if m.Location == "" {
			m.Location = m.DefaultLocation
			for _, w := range was {
				if w.ID == m.ID {
					m.Location = w.Location
				}
			}
		}
		_, b, err := carried(m, was, lines, at)
		if err != nil {
			return nil, err
		}
		out[m.ID] = b
	}
	return out, nil
}
