package mandate

import (
	"reflect"
	"slices"
	"testing"
)

// Invariant: a change to what an agent buys gives more only where a purchase, or a click it needs, goes or can be allowed after it and
// couldn't before, by all the Cards its holder has
// Category: money, authority, truth of what's said
// Attack: a figure past which it asked goes, every purchase asks after it, and the card says "More than before"; the page tool it had is
// "New"; or a limit past which a purchase was refused goes, or clicks go by themselves that asked, and nothing says so
func TestAPurchasesChangeIsHeldAgainstAllItsHolderMayDo(t *testing.T) {
	const pay, act = "browse_pay_vqdf", "browse_act_vqdf"
	stop := []Aggregate{KIFFGuard()}
	none := []Aggregate{countOf(0, WindowCalendarDay)}
	rule := func(mode string, set func(*PurchaseRule)) *PurchaseRule {
		p := &PurchaseRule{Mode: mode, Currency: "EUR", Categories: []string{"book_stores"}, Ways: []string{WayCardOnPage}}
		if set != nil {
			set(p)
		}
		return p
	}
	pays := func(p *PurchaseRule) Grant {
		return Grant{Action: pay, Opens: []Opening{{Class: ClassMoney}}, Purchase: p}
	}
	clicks := Grant{Action: act, Opens: []Opening{{Class: ClassIrreversible}}}
	buys := func(id string, p *PurchaseRule, more ...Grant) Mandate {
		return heldCard(id, OnExceedOwner, stop, append([]Grant{pays(p)}, more...)...)
	}
	asks := heldCard("asks", OnExceedOwner, none, clicks)
	week := func(alone, most int64) *PurchaseRule {
		return rule(PurchaseAsksAbove, func(p *PurchaseRule) { p.AloneUpTo, p.PerWeek = alone, most })
	}
	each := rule(PurchaseAskEachTime, nil)
	refused := func(set func(*PurchaseRule)) *PurchaseRule { return rule(PurchaseAskEachTime, set) }
	within := func(most int64) *PurchaseRule {
		return rule(PurchaseWithinLimits, func(p *PurchaseRule) { p.PerWeek = most })
	}
	const goes = "Lets browse_act_vqdf go by itself, where each call asked you first"
	const dayAgain = "Starts the counts of browse_pay_vqdf's purchases of the day again"
	day := rule(PurchaseAsksAbove, func(p *PurchaseRule) { p.AloneUpTo, p.PerDay = 500, 900 })
	times := rule(PurchaseAsksAbove, func(p *PurchaseRule) { p.AloneUpTo, p.PerWeek, p.PerDayCount = 500, 9000, 2 })
	hours := rule(PurchaseAsksAbove, func(p *PurchaseRule) { p.AloneUpTo, p.PerHour = 500, 2 })
	tokyo := func(m Mandate) Mandate { m.Location = "Asia/Tokyo"; return m }
	for _, c := range []struct {
		name          string
		before, after []Mandate
		want          []string
	}{
		{"the figure goes, and each purchase asks", []Mandate{buys("a", week(500, 10000), clicks)}, []Mandate{buys("a", each), asks}, nil},
		{"its day, its month and its counts go with it", []Mandate{buys("a", rule(PurchaseAsksAbove, func(p *PurchaseRule) {
			p.AloneUpTo, p.PerDay, p.PerMonth, p.PerHour, p.PerDayCount = 500, 900, 9000, 1, 3
		}), clicks)}, []Mandate{buys("a", each), asks}, nil},
		{"and back: it buys by itself, and clicks for it", []Mandate{buys("a", each), asks}, []Mandate{buys("a", week(500, 10000), clicks)},
			[]string{goes, "Lets browse_pay_vqdf buy within its limits without asking you"}},
		{"the clicks alone go under it now", []Mandate{buys("a", week(500, 10000)), asks}, []Mandate{buys("a", week(500, 10000), clicks)}, []string{goes}},
		{"the same, on another Card", []Mandate{buys("a", week(500, 10000), clicks)}, []Mandate{buys("b", week(500, 10000), clicks)}, nil},
		{"less, on another Card", []Mandate{buys("a", week(900, 20000))}, []Mandate{buys("b", week(500, 10000))}, nil},
		{"more, on another Card", []Mandate{buys("a", week(500, 10000))}, []Mandate{buys("b", week(500, 20000))}, []string{"Raises browse_pay_vqdf's limit in 7 days"}},
		{"a total that refuses, on another Card", []Mandate{buys("a", refused(func(p *PurchaseRule) { p.PerWeek = 10000 }))}, []Mandate{buys("b", refused(func(p *PurchaseRule) { p.PerWeek = 10000 }))}, nil},
		{"a count alone, on another Card", []Mandate{buys("a", hours)}, []Mandate{buys("b", hours)}, nil},
		{"a week turned into a month, on another Card", []Mandate{buys("a", week(500, 10000))}, []Mandate{buys("b", rule(PurchaseAsksAbove, func(p *PurchaseRule) { p.AloneUpTo, p.PerMonth = 500, 10000 }))}, []string{"Raises browse_pay_vqdf's limit in 7 days"}},
		{"with nothing counted, on another Card", []Mandate{buys("a", each)}, []Mandate{buys("b", each)}, nil},
		{"each asks now, on another Card", []Mandate{buys("a", week(500, 10000))}, []Mandate{buys("b", refused(func(p *PurchaseRule) { p.PerWeek = 10000 }))}, nil},
		{"each asked, and it goes inside a total alone", []Mandate{buys("a", each)}, []Mandate{buys("a", week(10000, 10000))}, []string{"Lets browse_pay_vqdf buy within its limits without asking you"}},
		{"its figure for each goes, and the total stays", []Mandate{buys("a", week(500, 10000))}, []Mandate{buys("a", week(10000, 10000))}, []string{"Raises what browse_pay_vqdf buys without asking you"}},
		{"a figure for each comes, inside the total", []Mandate{buys("a", week(10000, 10000))}, []Mandate{buys("a", week(500, 10000))}, nil},
		{"a total alone, raised", []Mandate{buys("a", week(10000, 10000))}, []Mandate{buys("a", week(20000, 20000))}, []string{"Raises browse_pay_vqdf's limit in 7 days"}},
		{"a total alone, lowered", []Mandate{buys("a", week(20000, 20000))}, []Mandate{buys("a", week(10000, 10000))}, nil},
		{"a total alone, and never one over €50", []Mandate{buys("a", week(10000, 10000))}, []Mandate{buys("a", rule(PurchaseAsksAbove, func(p *PurchaseRule) { p.AloneUpTo, p.PerPurchase, p.PerWeek = 5000, 5000, 10000 }))}, nil},
		{"never one over €50 goes", []Mandate{buys("a", rule(PurchaseAsksAbove, func(p *PurchaseRule) { p.AloneUpTo, p.PerPurchase, p.PerWeek = 5000, 5000, 10000 }))}, []Mandate{buys("a", week(10000, 10000))},
			[]string{"Raises browse_pay_vqdf's limit per purchase", "Raises what browse_pay_vqdf buys without asking you"}},
		{"a day, and in another place's day", []Mandate{buys("a", day)}, []Mandate{tokyo(buys("a", day))}, []string{dayAgain}},
		{"a day's count, and in another place's day", []Mandate{buys("a", times)}, []Mandate{tokyo(buys("a", times))}, []string{dayAgain}},
		{"both: another Card, in another place", []Mandate{buys("a", times)}, []Mandate{tokyo(buys("b", times))}, []string{dayAgain}},
		{"a week has no place", []Mandate{buys("a", week(500, 10000))}, []Mandate{tokyo(buys("a", week(500, 10000)))}, nil},
		{"a total past which it was refused goes", []Mandate{buys("a", refused(func(p *PurchaseRule) { p.PerWeek = 10000 }))}, []Mandate{buys("a", each)}, []string{"Raises browse_pay_vqdf's limit in 7 days"}},
		{"one that it bought within, and past which it was refused, goes", []Mandate{buys("a", within(10000))}, []Mandate{buys("a", each)}, []string{"Raises browse_pay_vqdf's limit in 7 days"}},
		{"a purchase past what's never paid", []Mandate{buys("a", rule(PurchaseAsksAbove, func(p *PurchaseRule) { p.AloneUpTo, p.PerWeek, p.PerPurchase = 500, 10000, 2000 }))}, []Mandate{buys("a", each)}, []string{"Raises browse_pay_vqdf's limit per purchase"}},
		{"a week turned into more", []Mandate{buys("a", week(500, 10000))}, []Mandate{buys("a", week(500, 20000))}, []string{"Raises browse_pay_vqdf's limit in 7 days"}},
		{"by itself up to more", []Mandate{buys("a", week(500, 10000))}, []Mandate{buys("a", week(900, 10000))}, []string{"Raises what browse_pay_vqdf buys without asking you"}},
		{"less of both", []Mandate{buys("a", week(900, 20000))}, []Mandate{buys("a", week(500, 10000))}, nil},
		{"another kind of shop", []Mandate{buys("a", each)}, []Mandate{buys("a", refused(func(p *PurchaseRule) { p.Categories = []string{"book_stores", "florists"} }))}, []string{"Lets browse_pay_vqdf buy in florists"}},
		{"it bought nothing", []Mandate{asks}, []Mandate{asks, buys("a", each)}, []string{"Adds the action browse_pay_vqdf", "Lets browse_pay_vqdf buy", "Lets browse_pay_vqdf move money"}},
	} {
		ws, sure := WidensTogether("rae", c.before, c.after, togetherAt)
		if !sure {
			t.Errorf("%s: not held together", c.name)
			continue
		}
		var said []string
		for _, w := range ws {
			said = append(said, w.Words)
			if w.Now == nil || w.Kind == "purchase" && w.Was == nil && c.name != "it bought nothing" {
				t.Errorf("%s: %q says no Card", c.name, w.Words)
			}
		}
		slices.Sort(said)
		slices.Sort(c.want)
		if !slices.Equal(said, c.want) {
			t.Errorf("%s:\n said %q\n want %q", c.name, said, c.want)
		}
	}

	// What isn't one rule alone is held Card against Card, where any difference is more.
	counted := heldCard("c", OnExceedRefuse, []Aggregate{countOf(3, WindowCalendarDay)}, Grant{Action: pay, Opens: []Opening{{Class: ClassMoney}}})
	capped := buys("a", each)
	capped.Grants[0].PerAction = upTo(500)
	for name, ms := range map[string][]Mandate{"two rules for one tool": {buys("a", each), buys("b", within(10000))}, "a rule beside a count": {buys("a", each), counted}, "a count alone, before": {counted}, "a cap of its own": {capped}} {
		if _, sure := WidensTogether("rae", ms, []Mandate{buys("a", each)}, togetherAt); sure {
			t.Errorf("%s is held together", name)
		}
		if _, sure := WidensTogether("rae", []Mandate{buys("a", each)}, ms, togetherAt); sure {
			t.Errorf("%s, after, is held together", name)
		}
	}

	// Each term of a rule has its answer: a new one has to say how a change of it compares.
	address := &DeliveryAddress{Name: "Ana", Line1: "1 Rue A", City: "Lyon", PostalCode: "69003", Country: "FR"}
	base := func() *PurchaseRule { p := week(500, 10000); p.PerDay = 9000; return p }
	more := map[string]func(*PurchaseRule){
		"Mode": func(p *PurchaseRule) { p.Mode, p.AloneUpTo = PurchaseWithinLimits, 0 }, "Currency": func(p *PurchaseRule) { p.Currency = "USD" }, "PerDay": func(p *PurchaseRule) { p.PerDay = 0 }, "PerWeek": func(p *PurchaseRule) { p.PerWeek = 20000 },
		"AloneUpTo": func(p *PurchaseRule) { p.AloneUpTo = 600 }, "Categories": func(p *PurchaseRule) { p.Categories = append(p.Categories, "florists") },
		"PriceRule": func(p *PurchaseRule) { p.PriceRule = &PurchasePriceRule{UpTo: 5, For: []string{"shipping"}} }, "DeliverTo": func(p *PurchaseRule) { p.DeliverTo = address },
		"DeliverAlso": func(p *PurchaseRule) { p.DeliverTo, p.DeliverAlso = address, []DeliveryAddress{*address} }, "Buyer": func(p *PurchaseRule) { p.Buyer = &PurchaseBuyer{Name: "Bo"} },
		"Invoice": func(p *PurchaseRule) { p.Invoice = &PurchaseInvoice{Name: "Bo"} }, "As": func(p *PurchaseRule) { p.As = BuysAsBusiness }, "Ways": func(p *PurchaseRule) { p.Ways = append(p.Ways, WayShopPage) }, "Shops": func(p *PurchaseRule) { p.Shops = []string{"stationer.example"} },
	}
	limits := map[string]func(*PurchaseRule){"PerPurchase": func(p *PurchaseRule) { p.PerPurchase = 2000 }, "PerHour": func(p *PurchaseRule) { p.PerHour = 1 }, "PerDayCount": func(p *PurchaseRule) { p.PerDayCount = 1 }, "PerMonth": func(p *PurchaseRule) { p.PerMonth = 30000 }}
	for i := range reflect.TypeFor[PurchaseRule]().NumField() {
		f := reflect.TypeFor[PurchaseRule]().Field(i).Name
		with := base()
		set, gives := more[f], true
		if set == nil {
			set, gives = limits[f], false // one more limit is less, and its going is more
		}
		if set == nil {
			t.Errorf("a purchase rule's %s: say how a change of it compares", f)
			continue
		}
		set(with)
		there, _ := WidensTogether("rae", []Mandate{buys("a", base())}, []Mandate{buys("a", with)}, togetherAt)
		if len(there) > 0 != gives {
			t.Errorf("a purchase rule's %s: said %d lines of more, want some: %v", f, len(there), gives)
		}
		if back, _ := WidensTogether("rae", []Mandate{buys("a", with)}, []Mandate{buys("a", base())}, togetherAt); !gives && len(back) == 0 {
			t.Errorf("a purchase rule's %s goes, and nothing says so", f)
		}
	}
}
