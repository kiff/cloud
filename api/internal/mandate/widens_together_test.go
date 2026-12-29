package mandate

import (
	"cmp"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

var togetherAt = time.Date(2026, 12, 27, 6, 0, 0, 0, time.UTC)

func countOf(n int64, w Window) Aggregate {
	return Aggregate{Quantity: Quantity{Kind: KindCount}, Limit: n, Window: w}
}

func sumOf(n int64, w Window) Aggregate {
	return Aggregate{Quantity: Quantity{Kind: KindSum, Parameter: "amount"}, Limit: n, Window: w}
}

func upTo(n int64) []PerActionLimit {
	return []PerActionLimit{{Quantity: Quantity{Kind: KindSum, Parameter: "amount"}, Max: n}}
}

func heldCard(id, past string, aggs []Aggregate, gs ...Grant) Mandate {
	return Mandate{ID: id, Subject: "rae", Domain: "gateway", OnExceed: past, Grants: gs, Aggregates: aggs}
}

func tools(names ...string) (gs []Grant) {
	for _, n := range names {
		gs = append(gs, Grant{Action: n})
	}
	return gs
}

func paying(within bool, each []PerActionLimit) Grant {
	return Grant{Action: "refund", PerAction: each, Opens: []Opening{{Class: ClassMoney, Within: within}}}
}

// Invariant: a change is wider only where a call, or a run of calls, passes after it and didn't before, by all the Cards its holder has
// Category: authority
// Attack: a lower total hides that a tool refused before now runs under it, that an ask went with the Card that held it, that a sum may be
// bigger each time, that the day is a week, or that one count became one for each tool
// Refused: each of them is said; and a limit that only moved to another Card, or a stop of KIFF's, is no line of a person's
func TestAChangeIsHeldAgainstAllItsHolderMayDo(t *testing.T) {
	day, week := WindowCalendarDay, WindowRollingWeek
	one := func(a Aggregate) []Aggregate { return []Aggregate{a} }
	none := one(countOf(0, day))
	stop := one(KIFFGuard())
	done := func(a Aggregate) Aggregate { a.Measure = MeasureEffects; return a }
	owner, refuse := OnExceedOwner, OnExceedRefuse
	// One holder's Cards, and two changes of them that were read as seven and eleven widenings, each Card against itself.
	asked := func(gs ...Grant) Mandate { return heldCard("asks", owner, none, gs...) }
	refunds := func(each, total int64, within bool) Mandate {
		return heldCard("limits", refuse, one(sumOf(total, day)), paying(within, upTo(each)))
	}
	before := []Mandate{refunds(20400, 40800, false), heldCard("asks-refunds", owner, none, paying(false, upTo(20400))), heldCard("charges", owner, none, tools("read_charge")...),
		heldCard("payments", owner, none, tools("list_payments", "read_payment")...), heldCard("balance", refuse, stop, tools("read_balance")...), heldCard("looks", refuse, stop, tools("read_account", "list_refunds")...)}
	fourteen := []Mandate{refunds(20400, 10000, true), heldCard("charges", owner, none, append(tools("read_charge", "list_payments", "read_payment"), paying(false, nil))...),
		heldCard("asks-refunds", owner, stop, tools("read_balance", "read_account", "list_refunds")...)}
	fifteen := []Mandate{refunds(204, 100, true), heldCard("charges", owner, none, append(tools("list_payments", "read_payment"), paying(false, nil))...), fourteen[2]}
	inEUR := Grant{Action: "refund", Opens: []Opening{{Class: ClassMoney, Within: true, Total: "EUR"}}}
	alone := "Lets refund go by itself, where each call asked you first"
	home := "Holds work outside the Card for you instead of refusing it"

	for _, c := range []struct {
		name          string
		before, after []Mandate
		want          []string
	}{
		{"1: a tool that was refused runs under a shared total", []Mandate{heldCard("a", refuse, one(countOf(5, day)), tools("mail")...), heldCard("b", refuse, none, tools("post")...)},
			[]Mandate{heldCard("a", refuse, one(countOf(3, day)), tools("mail", "post")...)}, []string{"Adds the action post"}},
		{"1: a tool that asked runs under a shared total", []Mandate{heldCard("a", refuse, one(countOf(5, day)), tools("mail")...), heldCard("b", owner, none, tools("post")...)},
			[]Mandate{heldCard("a", refuse, one(countOf(3, day)), tools("mail", "post")...)}, []string{"Lets post go by itself, where each call asked you first"}},
		{"2: fewer calls, each with a bigger sum", []Mandate{heldCard("a", refuse, one(countOf(5, day)), Grant{Action: "refund", PerAction: upTo(100)})},
			[]Mandate{heldCard("a", refuse, one(countOf(2, day)), Grant{Action: "refund", PerAction: upTo(900)})}, []string{"Raises the limit on sum(amount) for each refund from 100 to 900"}},
		{"2: the same count, to anybody", []Mandate{heldCard("a", refuse, one(countOf(5, day)), Grant{Action: "mail", Resources: &ResourceScope{Parameter: "to", Values: []string{"ana"}}})},
			[]Mandate{heldCard("a", refuse, one(countOf(5, day)), tools("mail")...)}, []string{"Lets mail act on any resource"}},
		{"2: the same count, to one more", []Mandate{heldCard("a", refuse, one(countOf(5, day)), Grant{Action: "mail", Resources: &ResourceScope{Parameter: "to", Values: []string{"ana"}}})},
			[]Mandate{heldCard("a", refuse, one(countOf(5, day)), Grant{Action: "mail", Resources: &ResourceScope{Parameter: "to", Values: []string{"ana", "bo"}}})}, []string{"Lets mail act on to bo too"}},
		{"3: a total and a cap that let a payment go where each one asked", []Mandate{heldCard("a", owner, one(countOf(9, day)), paying(true, nil))},
			[]Mandate{heldCard("a", owner, one(countOf(3, day)), paying(true, upTo(100)))}, []string{alone}},
		{"4: the same count, over a longer time", []Mandate{heldCard("a", refuse, one(countOf(5, week)), tools("mail")...)},
			[]Mandate{heldCard("a", refuse, one(countOf(5, day)), tools("mail")...)}, []string{"Makes the limit on count reset each day instead of in any 7 days"}},
		{"5: one count in all becomes one for each tool", []Mandate{heldCard("a", refuse, one(countOf(5, day)), tools("mail", "post")...)},
			[]Mandate{heldCard("a", refuse, one(countOf(5, day)), tools("mail")...), heldCard("b", refuse, one(countOf(5, day)), tools("post")...)}, []string{"Removes the limit of 5 on count each day"}},
		{"6: what refused now asks", []Mandate{heldCard("a", refuse, one(countOf(5, day)), tools("mail")...)},
			[]Mandate{heldCard("a", owner, one(countOf(5, day)), tools("mail")...)}, []string{home}},
		{"6: the Card that held an ask ends", fourteen, []Mandate{fourteen[0], fourteen[2]}, []string{alone}},
		{"a total that moves to another Card takes its count along", []Mandate{heldCard("a", refuse, one(countOf(5, day)), tools("mail")...)},
			[]Mandate{heldCard("b", refuse, one(countOf(5, day)), tools("mail")...)}, nil},
		{"one for each item can't", []Mandate{heldCard("a", refuse, one(forEach(countOf(5, day))), tools("mail")...)},
			[]Mandate{heldCard("b", refuse, one(forEach(countOf(5, day))), tools("mail")...)}, []string{"Starts the count of the limit of 5 on count each day again"}},
		{"a count of tries becomes one of what was done, with KIFF's stop", []Mandate{heldCard("a", refuse, one(countOf(5, day)), tools("mail")...)},
			[]Mandate{heldCard("a", refuse, []Aggregate{done(countOf(5, day)), KIFFGuard()}, tools("mail")...)}, nil},
		{"the same, on another Card", []Mandate{heldCard("a", refuse, one(countOf(5, day)), tools("mail")...)},
			[]Mandate{heldCard("b", refuse, []Aggregate{done(countOf(5, day)), KIFFGuard()}, tools("mail")...)}, nil},
		{"the same, and one more a day", []Mandate{heldCard("a", refuse, one(countOf(5, day)), tools("mail")...)},
			[]Mandate{heldCard("a", refuse, []Aggregate{done(countOf(6, day)), KIFFGuard()}, tools("mail")...)}, []string{"Raises the limit on count each day from 5 to 6"}},
		{"the same, over a shorter time", []Mandate{heldCard("a", refuse, one(countOf(5, week)), tools("mail")...)},
			[]Mandate{heldCard("a", refuse, []Aggregate{done(countOf(5, day)), KIFFGuard()}, tools("mail")...)}, []string{"Makes the limit on count reset each day instead of in any 7 days"}},
		{"what was done becomes tries", []Mandate{heldCard("a", refuse, []Aggregate{done(countOf(5, day)), KIFFGuard()}, tools("mail")...)},
			[]Mandate{heldCard("a", refuse, one(countOf(5, day)), tools("mail")...)}, []string{"Removes the limit of 5 on count each day"}},
		{"a count of what was done goes, on a Card that asks now", []Mandate{heldCard("a", refuse, []Aggregate{done(countOf(2, day)), KIFFGuard()}, tools("mail")...)},
			[]Mandate{heldCard("a", owner, stop, tools("mail")...)}, []string{"Removes the limit of 2 on count each day"}},
		{"it asks past it now", []Mandate{heldCard("a", refuse, []Aggregate{done(countOf(2, day)), KIFFGuard()}, tools("mail")...)},
			[]Mandate{heldCard("a", owner, []Aggregate{done(countOf(2, day)), KIFFGuard()}, tools("mail")...)}, []string{"Holds work outside the Card for you instead of refusing it"}},
		{"KIFF's stop asks now, and stood alone", []Mandate{heldCard("a", refuse, stop, tools("mail")...)},
			[]Mandate{heldCard("a", owner, stop, tools("mail")...)}, []string{CeilingAsks}},
		{"KIFF's stop goes", []Mandate{heldCard("a", refuse, []Aggregate{countOf(5, day), KIFFGuard()}, tools("mail")...)},
			[]Mandate{heldCard("a", refuse, one(sumOf(5, day)), tools("mail")...)}, []string{"Removes the limit of 5 on count each day", CeilingGone}},

		{"8: a lower total for a day, where the Cards are fewer after it", before, fourteen, []string{CeilingAsks}},
		{"9: a look taken away beside it", before, fifteen, []string{CeilingAsks}},
		{"three a day in all, where nobody had said a number", []Mandate{heldCard("a", owner, stop, tools("mail", "post")...)},
			[]Mandate{heldCard("a", owner, stop, tools("mail", "post")...), heldCard("b", refuse, one(countOf(3, day)), tools("mail", "post")...)}, nil},
		{"a number, on a change by the kind its person signed", []Mandate{heldCard("a", owner, stop, Grant{Action: "post", Kind: ClassWrite})},
			[]Mandate{heldCard("a", owner, stop, Grant{Action: "post", Kind: ClassWrite}), heldCard("b", refuse, one(countOf(3, day)), Grant{Action: "post", Kind: ClassWrite})}, []string{"Lets post go by itself, where each call asked you first"}},
		{"an opening that names its currency, where the other Card's didn't", []Mandate{heldCard("a", owner, stop, paying(true, upTo(8000))), heldCard("b", refuse, one(sumOf(20000, day)), inEUR)},
			[]Mandate{heldCard("b", refuse, one(sumOf(20000, day)), inEUR)}, []string{"Removes the limit of 8000 on sum(amount) for each refund", CeilingGone}},
		{"a higher total beside the same cap", []Mandate{heldCard("a", refuse, one(sumOf(300, day)), paying(true, upTo(100)))},
			[]Mandate{heldCard("a", refuse, one(sumOf(900, day)), paying(true, upTo(100)))}, []string{"Raises the limit on sum(amount) each day from 300 to 900"}},
		{"one tool of them goes", []Mandate{heldCard("a", owner, one(countOf(5, day)), tools("mail", "post")...)}, []Mandate{heldCard("a", owner, one(countOf(5, day)), tools("mail")...)}, nil},
		{"a cap past which it asks, on a tool that asks each time", []Mandate{heldCard("a", owner, none, paying(false, upTo(20400)))}, []Mandate{asked(paying(false, nil))}, nil},
	} {
		got, sure := WidensTogether("rae", c.before, c.after, togetherAt)
		var said []string
		for _, w := range got {
			said = append(said, w.Words)
		}
		if !sure || !slices.Equal(said, c.want) {
			t.Errorf("%s: %q (sure %v), want %q", c.name, said, sure, c.want)
		}
	}
	// What goes by itself is said with each Card that bounds it.
	ws, _ := WidensTogether("rae", fourteen, []Mandate{fourteen[0], fourteen[2]}, togetherAt)
	if len(ws) != 1 || ws[0].Kind != GoesAlone || len(ws[0].Bounds) != 1 || ws[0].Bounds[0].ID != "limits" {
		t.Errorf("how far it goes by itself: %+v", ws)
	}
}

// Invariant: a call that asked its owner and goes by itself after a change is said as that, at whichever figure it asked
// Category: money and sends
// Attack: "up to €80 each, more asks" is taken away beside "€200 a day": a refund of €150 goes by itself, and nothing says so first
// Refused: each figure of either side is tried, and one past it, by KIFF's own decision; one that refused before never asked
func TestWhatAskedPastAFigureAndGoesByItselfIsSaid(t *testing.T) {
	day := WindowCalendarDay
	total := func(past string, n int64, unit string) Mandate {
		return heldCard("total", past, []Aggregate{sumOf(n, day)}, Grant{Action: "refund", Opens: []Opening{{Class: ClassMoney, Within: true, Total: unit}}})
	}
	most := total(OnExceedRefuse, 200, "EUR")
	each := func(past string, n int64) Mandate {
		return heldCard("each", past, []Aggregate{KIFFGuard()}, paying(true, upTo(n)))
	}
	looks := func(past string, n int64) Mandate {
		return heldCard("looks", past, []Aggregate{countOf(n, day)}, tools("mail")...)
	}
	for name, c := range map[string]struct {
		before, after []Mandate
		alone         string
	}{
		"a cap that asked, gone":                   {[]Mandate{each(OnExceedOwner, 80), most}, []Mandate{most}, "refund"},
		"a cap that asked at a large amount, gone": {[]Mandate{each(OnExceedOwner, 500000), total(OnExceedRefuse, 2000000, "EUR")}, []Mandate{total(OnExceedRefuse, 2000000, "EUR")}, "refund"},
		"a cap that asked, raised":                 {[]Mandate{each(OnExceedOwner, 80), most}, []Mandate{each(OnExceedOwner, 120), most}, "refund"},
		"a cap that refused, gone":                 {[]Mandate{each(OnExceedRefuse, 80), most}, []Mandate{most}, ""},
		"a cap that asked, over a total as low":    {[]Mandate{each(OnExceedOwner, 200), most}, []Mandate{most}, ""},
		"a count that asked, raised":               {[]Mandate{looks(OnExceedOwner, 3)}, []Mandate{looks(OnExceedOwner, 9)}, "mail"},
		"two counts that read the same, where the second one asked": {[]Mandate{heldCard("a", OnExceedRefuse, []Aggregate{countOf(3, day)}, tools("post")...), looks(OnExceedOwner, 3)},
			[]Mandate{heldCard("a", OnExceedRefuse, []Aggregate{countOf(9, day)}, tools("post")...), looks(OnExceedOwner, 9)}, "mail"},
		"a count that refused, raised":                   {[]Mandate{looks(OnExceedRefuse, 3)}, []Mandate{looks(OnExceedRefuse, 9)}, ""},
		"a total that asked, raised":                     {[]Mandate{total(OnExceedOwner, 100, "EUR")}, []Mandate{total(OnExceedOwner, 300, "EUR")}, "refund"},
		"a total with no currency, which asks each time": {[]Mandate{total(OnExceedOwner, 100, "")}, []Mandate{total(OnExceedOwner, 300, "")}, ""},
	} {
		got, sure := WidensTogether("rae", c.before, c.after, togetherAt)
		alone := ""
		for _, w := range got {
			alone = cmp.Or(alone, strings.Join(w.Alone, " "))
			if len(w.Alone) > 0 && len(w.Bounds) == 0 {
				t.Errorf("%s: %q goes by itself with no bounds", name, w.Words)
			}
		}
		if !sure || alone != c.alone {
			t.Errorf("%s: alone %q (sure %v), want %q: %+v", name, alone, sure, c.alone, got)
		}
	}
}

// passesMore says whether a call of action goes by itself on t's Cards that didn't on was's, tried at each figure of either side's and
// one past it.
func (t together) passesMore(was together, action string) bool {
	more := func(q Quantity, figure int64) bool {
		return slices.ContainsFunc(at(q, figure), func(try try) bool {
			return slices.ContainsFunc(t.tries(was, action, q, try.amount), func(req Request) bool {
				goes, _ := t.answer(req, q, try.used)
				if !goes {
					return false
				}
				before, _ := was.answer(req, q, try.used)
				return !before
			})
		})
	}
	for _, m := range slices.Concat(was.covering(action), t.covering(action)) {
		for _, g := range m.Grants {
			for _, p := range g.PerAction {
				if strings.EqualFold(g.Action, action) && more(p.Quantity, p.Max) {
					return true
				}
			}
		}
		for _, a := range m.Aggregates {
			if a.Limit > 0 && a.Quantity.countsAction(action) && more(a.Quantity, a.Limit) {
				return true
			}
		}
	}
	return false
}

// Invariant: whatever two sets of Cards one holder has before and after, a call that goes by itself only after the change is never one that
// nothing says
// Category: authority
// Attack: a mix of Cards that nobody thought of, where a limit goes unsaid
// Refused: KIFF's own decision on both sides is held against the lines, at each figure of either and one past it
func TestNoCallPassesUnsaid(t *testing.T) {
	r := rand.New(rand.NewPCG(27, 12))
	pick := func(n int) int { return r.IntN(n) }
	figures := []int64{80, 120, 200}
	cards := func() (ms []Mandate) {
		for i := range 1 + pick(3) {
			var gs []Grant
			var aggs []Aggregate
			if pick(3) > 0 {
				g := Grant{Action: "refund", Opens: []Opening{{Class: ClassMoney, Within: pick(4) > 0}}}
				if g.Opens[0].Within && pick(2) > 0 {
					g.Opens[0].Total = "EUR"
				}
				if pick(2) > 0 {
					g.PerAction = upTo(figures[pick(3)])
				}
				gs = append(gs, g)
			}
			if len(gs) == 0 || pick(2) > 0 {
				gs = append(gs, tools("mail")...)
			}
			switch pick(4) {
			case 0:
				aggs = append(aggs, KIFFGuard())
			case 1:
				aggs = append(aggs, countOf(int64(pick(4)), WindowCalendarDay))
			case 2:
				aggs = append(aggs, countOf(figures[pick(3)], WindowCalendarDay))
			default:
				aggs = append(aggs, sumOf(figures[pick(3)], WindowCalendarDay))
			}
			ms = append(ms, heldCard(string(rune('a'+i)), []string{OnExceedOwner, OnExceedRefuse}[pick(2)], aggs, gs...))
		}
		return ms
	}
	more := 0
	for n := range 4000 {
		before, after := cards(), cards()
		if n%2 == 0 { // one step from it, as most changes are: a Card's caps go, its totals move, or the whole Card does
			next := slices.Clone(before)
			i := pick(len(next))
			next[i].Grants = slices.Clone(next[i].Grants)
			switch pick(3) {
			case 0:
				next[i].Grants[0].PerAction = nil
			case 1:
				next[i].Aggregates = after[0].Aggregates
			default:
				if next = slices.Delete(next, i, i+1); len(next) == 0 {
					next = after
				}
			}
			after = next
		}
		got, sure := WidensTogether("rae", before, after, togetherAt)
		a, b := together{"rae", after, togetherAt}, together{"rae", before, togetherAt}
		if !sure {
			t.Fatalf("pair %d can't be told", n)
		}
		for _, x := range a.actions() {
			said, opens := "", ""
			for _, w := range got {
				if w.Action == x || w.Total != nil && w.Total.Quantity.countsAction(x) || w.Kind == "on_exceed" {
					said = w.Words
				}
				if w.Action == x && w.Kind == "opens" || slices.Contains(w.Alone, x) {
					opens = w.Words
				}
			}
			passes := a.passesMore(b, x)
			if passes {
				more++
			}
			if passes && said == "" || !passes && opens != "" && len(b.covering(x)) > 0 && !b.stopped(x) {
				t.Fatalf("pair %d, %s: more passes: %v, and the line is %q:\nbefore %+v\nafter  %+v", n, x, passes, said, before, after)
			}
		}
	}
	if more < 400 {
		t.Fatalf("only %d pairs let a call through: the mix tries nothing", more)
	}
}

// Invariant: Cards with a term that nobody said how to compare are never called no wider
// Category: authority
// Attack: a term is added to a Card, and a change that opens it reads as nothing more
// Refused: every term of a Card, a grant and a total is one that's compared, one that makes the comparison unsure, or one that's no
// authority; a new one is none of them, and turns this red
func TestACardWithATermThatIsntComparedIsNeverCalledTheSame(t *testing.T) {
	base := func() Mandate {
		return heldCard("a", OnExceedRefuse, []Aggregate{countOf(5, WindowCalendarDay)}, Grant{Action: "mail"})
	}
	same := func(m Mandate) bool {
		ws, sure := WidensTogether("rae", []Mandate{base()}, []Mandate{m}, togetherAt)
		return sure && len(ws) == 0
	}
	if !same(base()) {
		t.Fatal("the same Card reads as wider")
	}
	at := togetherAt
	free := map[string]bool{"ID": true, "TenantID": true, "Subject": true, "Holders": true, "Domain": true, "DomainID": true, "Environment": true, "ArchivedAt": true, "Location": true, "DefaultLocation": true,
		"OnExceed": true, "HoldExpiry": true, "Revision": true, "SignedAt": true, "Title": true, "DraftID": true, "Grants": true, "Aggregates": true}
	unsure := map[string]func(*Mandate){
		"ValidFrom": func(m *Mandate) { m.ValidFrom = at.Add(-time.Hour) }, "ValidUntil": func(m *Mandate) { m.ValidUntil = at.Add(time.Hour) }, "RevokedAt": func(m *Mandate) { m.RevokedAt = &at },
		"FromHold": func(m *Mandate) { m.FromHold = "h" }, "Reask": func(m *Mandate) { m.Reask = "r" },
	}
	for i := range reflect.TypeFor[Mandate]().NumField() {
		f := reflect.TypeFor[Mandate]().Field(i).Name
		change := unsure[f]
		if change == nil && !free[f] {
			t.Errorf("a Card's %s: say how a change of it compares", f)
		}
		if change != nil {
			m := base()
			change(&m)
			if same(m) {
				t.Errorf("a Card with %s is called the same", f)
			}
		}
	}
	grants := map[string]func(*Grant){
		"EntityStates": func(g *Grant) { g.EntityStates = []string{"PAID"} }, "NextSteps": func(g *Grant) { g.NextSteps = []string{"s"} }, "Purchase": func(g *Grant) { g.Purchase = &PurchaseRule{} },
		"Opens": func(g *Grant) { g.Opens = []Opening{{Class: ClassDelete}} }, "Kind": func(g *Grant) { g.Kind = ClassWrite },
		"SaidOf": func(g *Grant) { g.Kind, g.KindFrom, g.SaidOf = ClassWrite, "person", saidOfThis },
	}
	for i := range reflect.TypeFor[Grant]().NumField() {
		f := reflect.TypeFor[Grant]().Field(i).Name
		change := grants[f]
		if change == nil && !slices.Contains([]string{"Action", "PerAction", "Resources", "KindFrom"}, f) {
			t.Errorf("a grant's %s: say how a change of it compares", f)
		}
		if change != nil {
			m := base()
			change(&m.Grants[0])
			if same(m) {
				t.Errorf("a grant with %s is called the same", f)
			}
		}
	}
	for i := range reflect.TypeFor[Aggregate]().NumField() {
		if f := reflect.TypeFor[Aggregate]().Field(i).Name; !slices.Contains([]string{"Quantity", "Limit", "Window", "Measure", "ExtraRoom", "Origin"}, f) {
			t.Errorf("a total's %s: say how a change of it compares", f)
		}
	}
	for i := range reflect.TypeFor[Opening]().NumField() {
		if f := reflect.TypeFor[Opening]().Field(i).Name; !slices.Contains([]string{"Class", "Argument", "Value", "Within", "Total"}, f) {
			t.Errorf("an opening's %s: say how a change of it compares", f)
		}
	}
	room := base()
	room.Aggregates[0].ExtraRoom = []RoomGrant{{ID: "r"}}
	odd := base()
	odd.Aggregates[0].Window = "a_month"
	elsewhere := base()
	elsewhere.Domain = "shop"
	for name, m := range map[string]Mandate{"room given": room, "a time nobody knows": odd, "another domain": elsewhere} {
		if same(m) {
			t.Errorf("a Card with %s is called the same", name)
		}
	}
	moved := base()
	moved.Location = "Asia/Tokyo"
	if ws, _ := WidensTogether("rae", []Mandate{base()}, []Mandate{moved}, togetherAt); len(ws) != 1 || !strings.HasPrefix(ws[0].Words, "Starts the count") {
		t.Errorf("a day of another place: %+v", ws)
	}
}

// forEach is a, counted for each invoice apart.
func forEach(a Aggregate) Aggregate {
	a.Quantity.Per = "invoice"
	return a
}
