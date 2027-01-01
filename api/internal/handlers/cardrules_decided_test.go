package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/cardrules"
	"github.com/kiff/cloud/api/internal/currency"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// ruled is an agent whose Cards KIFF wrote from its rules, and a day of its calls, decided as KIFF decides them.
type ruled struct {
	t       *testing.T
	store   *mandate.MemoryStore
	a       *mandate.Authorizer
	now     time.Time
	classes map[string]tooloutcome.ToolClass
	ever    map[string]bool
}

func newRuled(t *testing.T) *ruled {
	r := &ruled{t: t, store: mandate.NewMemoryStore(), now: time.Date(2026, 9, 12, 9, 0, 0, 0, time.UTC), ever: map[string]bool{},
		classes: map[string]tooloutcome.ToolClass{
			"refund_charge": {Class: mandate.ClassMoney, Known: true, Amount: "amount", AmountUnit: "EUR"},
			"send_payment":  {Class: mandate.ClassMoney, Known: true, Amount: "amount"}, // in a currency KIFF doesn't know
			"read_charge":   {Class: mandate.ClassRead, Known: true},
			"post_message":  {Class: mandate.ClassWrite, Known: true},
			"send_email":    {Class: mandate.ClassIrreversible, Known: true},
			"delete_note":   {Class: mandate.ClassDelete, Known: true},
			"mystery":       {Class: mandate.ClassIrreversible, Unknown: true},
			"mail_anyone":   {Class: mandate.ClassIrreversible, Known: true, Reaches: &tooloutcome.Reaches{Sends: true, Anyone: true, By: "to"}},
		}}
	clock := func() time.Time { return r.now }
	r.store.SetClock(clock)
	r.a = mandate.NewAuthorizer(r.store, nil, clock)
	return r
}

// sign writes the Cards the rules make and puts them in force, ending those no rule needs.
func (r *ruled) sign(rules ...cardrules.Rule) cardrules.Written {
	r.t.Helper()
	// What's in force is read from the Cards alone.
	inForce, err := r.store.List(context.Background(), "t1")
	if err != nil {
		r.t.Fatal(err)
	}
	var before []cardrules.Held
	for _, m := range inForce {
		if !m.Active(r.now) {
			continue
		}
		h, ok := cardrules.HeldBy(m)
		if !ok {
			r.t.Fatalf("KIFF can't read a Card it wrote: %+v", m)
		}
		before = append(before, h...)
	}
	var actions []cardrules.Action
	for _, rule := range rules {
		actions = append(actions, cardrules.Action{Tool: rule.Tool, Action: rule.Tool})
	}
	w, problems := cardrules.Write(cardrules.From{Agent: "rae", Domain: gatewayDomain, Classes: r.classes, Before: before,
		Taken: func(id string) bool { return r.ever[id] }}, rules, actions)
	if len(problems) > 0 {
		r.t.Fatalf("KIFF can't hold them: %+v", problems)
	}
	raw, cards := make([]json.RawMessage, len(w.Cards)), make([]mandate.Mandate, len(w.Cards))
	read := func(i int) {
		var b mandateBody
		if err := json.Unmarshal(raw[i], &b); err != nil {
			r.t.Fatal(err)
		}
		m, err := draftMandate(b, "t1")
		if err != nil {
			r.t.Fatalf("%s: %v", raw[i], err)
		}
		cards[i] = mandate.AsSignedNow(m, currencyOf(r.classes))
	}
	for i, c := range w.Cards {
		raw[i], _ = json.Marshal(c)
		read(i)
	}
	raw, _ = guardsOnAccept(raw, cards, nil, func(a string) string { return r.classes[a].Class }, r.now)
	for i := range raw {
		read(i)
		if err := mandate.Validate(cards[i], r.actions()); err != nil {
			r.t.Fatalf("%s: %v", raw[i], err)
		}
		if err := r.store.Issue(context.Background(), cards[i], "owner"); err != nil {
			r.t.Fatal(err)
		}
		r.ever[cards[i].ID] = true
	}
	for _, id := range w.Ends {
		if err := r.store.Revoke(context.Background(), "t1", id, r.now); err != nil {
			r.t.Fatal(err)
		}
	}
	r.now = r.now.Add(time.Minute)
	return w
}

// actions are the account's tools as its contract declares them.
func (r *ruled) actions() []domain.ActionSpec {
	var out []domain.ActionSpec
	for name, tc := range r.classes {
		a := domain.ActionSpec{Name: name, Parameters: []domain.ParameterSpec{{Name: "customer", Type: "string"}}}
		if tc.Amount != "" {
			a.Parameters = append(a.Parameters, domain.ParameterSpec{Name: tc.Amount, Type: "int"})
		}
		out = append(out, a)
	}
	return out
}

const (
	itRuns    = "runs"
	itAsks    = "asks"
	itRefuses = "refused"
)

// call is what KIFF does with one call of tool, for amount where it carries one.
func (r *ruled) call(id, tool string, amount int64) string { return r.callFor(id, tool, amount, "") }

// callFor is call for one customer, "" for none named.
func (r *ruled) callFor(id, tool string, amount int64, customer string) string {
	r.t.Helper()
	tc := r.classes[tool]
	req := mandate.Request{Subject: "rae", Action: tool, Domain: gatewayDomain}
	if tc.Amount != "" {
		req.Parameters = map[string]int64{tc.Amount: amount}
	}
	if customer != "" {
		req.Resources, req.Declares = map[string]string{"customer": customer}, map[string]bool{"customer": true}
	}
	// As the gateway's class for the call sets it.
	(&ProposalsHandler{}).classInto(context.WithValue(context.Background(), classKey{},
		callClass{class: tc.Class, reviewed: tc.Known, amountArg: tc.Amount, amountUnit: tc.AmountUnit, reachesUnbound: tc.Reaches != nil && tc.Reaches.Anyone}), "t1", &req)
	d, err := r.a.Authorize(context.Background(), "t1", id, req)
	if err != nil {
		r.t.Fatal(err)
	}
	r.now = r.now.Add(time.Second)
	switch {
	case d.Allowed():
		return itRuns
	case d.Outcome == mandate.OutcomeOwnerRequired:
		return itAsks
	}
	return itRefuses
}

func (r *ruled) want(id, tool string, amount int64, want, why string) {
	r.t.Helper()
	if got := r.call(id, tool, amount); got != want {
		r.t.Errorf("%s: %s of %d %s, want it to: %s", why, tool, amount, got, want)
	}
}

func (r *ruled) wantFor(id, tool, customer, want, why string) {
	r.t.Helper()
	if got := r.callFor(id, tool, 0, customer); got != want {
		r.t.Errorf("%s: %s for %s %s, want it to: %s", why, tool, customer, got, want)
	}
}

// approve is the owner's yes to the call id, which then runs.
func (r *ruled) approve(id, tool, customer string) {
	r.t.Helper()
	held, ok, err := r.store.GetException(context.Background(), "t1", id)
	if err != nil || !ok {
		r.t.Fatalf("%s isn't held: %v", id, err)
	}
	if _, err := r.store.ApproveOnce(context.Background(), "t1", held.ID, "owner", r.now); err != nil {
		r.t.Fatal(err)
	}
	r.wantFor(id, tool, customer, itRuns, "after her yes")
}

func upTo(most int64, window, past string) cardrules.Limit {
	return cardrules.Limit{Of: "sum(amount)", Most: most, Currency: "EUR", Window: window, Past: past}
}

// Invariant: the Cards KIFF writes from the rules a person agreed do what each rule says, call by call
// Category: authority
// Attack: a rule is written as Cards that let more through than was agreed, or that refuse what should have been asked: a refund
// over the figure runs; "never more than 200 a day" is only asked about; a payment KIFF must ask about is on Cards that refuse
// alone, so the question comes back as a refusal; a tool that asks each time runs
// Refused: each call runs, asks or is refused as its rule says
func TestTheCardsKIFFWritesDoWhatTheRulesSay(t *testing.T) {
	r := newRuled(t)
	// "Up to 50 is fine, above that ask me. Never more than 200 a day."
	r.sign(cardrules.Rule{Tool: "refund_charge", EachCall: cardrules.Runs, Limits: []cardrules.Limit{
		upTo(5000, cardrules.Each, cardrules.PastAsks), upTo(20000, "calendar_day", cardrules.PastRefused)}},
		cardrules.Rule{Tool: "read_charge", EachCall: cardrules.Runs},
		cardrules.Rule{Tool: "post_message", EachCall: cardrules.Runs},
		cardrules.Rule{Tool: "send_email", EachCall: cardrules.Runs, Limits: []cardrules.Limit{{Of: cardrules.Count, Most: 1, Window: "calendar_day", Past: cardrules.PastAsks}}},
		cardrules.Rule{Tool: "delete_note", EachCall: cardrules.Asks},
		cardrules.Rule{Tool: "mystery", EachCall: cardrules.Runs})
	r.want("a1", "refund_charge", 5000, itRuns, "50")
	r.want("a2", "refund_charge", 6000, itAsks, "60, above 50")
	r.want("a3", "refund_charge", 5000, itRuns, "100 today")
	r.want("a4", "refund_charge", 5000, itRuns, "150 today")
	r.want("a5", "refund_charge", 5000, itRuns, "200 today")
	r.want("a6", "refund_charge", 100, itRefuses, "1 more than 200 today")
	r.want("a7", "read_charge", 0, itRuns, "a look")
	r.want("a8", "post_message", 0, itRuns, "a post")
	r.want("a9", "send_email", 0, itRuns, "one mail a day")
	r.want("a0", "send_email", 0, itAsks, "a second mail")
	r.want("b1", "delete_note", 0, itAsks, "a delete that asks")
	r.want("b2", "mystery", 0, itAsks, "a tool KIFF doesn't know")

	r = newRuled(t)
	r.sign(cardrules.Rule{Tool: "refund_charge", EachCall: cardrules.Asks})
	r.want("c1", "refund_charge", 100, itAsks, "ask me before every payment")

	r = newRuled(t)
	r.sign(cardrules.Rule{Tool: "refund_charge", EachCall: cardrules.Asks, Limits: []cardrules.Limit{upTo(5000, "calendar_day", cardrules.PastRefused)}})
	r.want("c2", "refund_charge", 100, itAsks, "ask each time, never past 50 a day")
	r.want("c3", "refund_charge", 6000, itRefuses, "60, never past 50 a day")

	r = newRuled(t)
	r.sign(cardrules.Rule{Tool: "refund_charge", EachCall: cardrules.Runs, Limits: []cardrules.Limit{upTo(20000, "rolling_7d", cardrules.PastRefused)}})
	r.want("d1", "refund_charge", 19000, itRuns, "200 a week, then stop")
	r.want("d2", "refund_charge", 1100, itRefuses, "past 200 this week")

	r = newRuled(t)
	r.sign(cardrules.Rule{Tool: "refund_charge", EachCall: cardrules.Runs})
	r.want("e1", "refund_charge", 100, itAsks, "money with no figure")

	r = newRuled(t)
	r.sign(cardrules.Rule{Tool: "send_email", EachCall: cardrules.Runs}, cardrules.Rule{Tool: "delete_note", EachCall: cardrules.Runs})
	r.want("e2", "send_email", 0, itAsks, "a mail with no number")
	r.want("e3", "delete_note", 0, itAsks, "a delete with no number")

	r = newRuled(t)
	r.sign(cardrules.Rule{Tool: "refund_charge", EachCall: cardrules.Runs, Limits: []cardrules.Limit{upTo(5000, cardrules.Each, cardrules.PastAsks)}})
	r.want("e4", "refund_charge", 100, itAsks, "above 50 ask me, and no total")

	r = newRuled(t)
	r.sign(cardrules.Rule{Tool: "refund_charge", EachCall: cardrules.Runs, Limits: []cardrules.Limit{upTo(5000, cardrules.Each, cardrules.PastRefused)}})
	r.want("e5", "refund_charge", 100, itAsks, "never above 50, and no total")
	r.want("e6", "refund_charge", 6000, itRefuses, "60, never above 50")

	r = newRuled(t)
	r.sign(cardrules.Rule{Tool: "send_email", EachCall: cardrules.Runs, Limits: []cardrules.Limit{
		{Of: cardrules.Count, Most: 2, Window: "calendar_day", Past: cardrules.PastAsks}, {Of: cardrules.Count, Most: 3, Window: "rolling_7d", Past: cardrules.PastRefused}}})
	r.want("g1", "send_email", 0, itRuns, "two a day, three a week")
	r.want("g2", "send_email", 0, itRuns, "the day's second")
	r.want("g3", "send_email", 0, itAsks, "the day's third")
	r.now = r.now.Add(24 * time.Hour)
	r.want("g4", "send_email", 0, itRuns, "the week's third")
	r.want("g5", "send_email", 0, itRefuses, "the week's fourth")

	// "One a week for each customer, then stop." How many mails in all isn't said, so each asks, and a customer's second is refused.
	r = newRuled(t)
	r.sign(cardrules.Rule{Tool: "send_email", EachCall: cardrules.Runs, Limits: []cardrules.Limit{{Of: cardrules.Count, Most: 1, Window: "rolling_7d", Past: cardrules.PastRefused, Per: "customer"}}})
	r.wantFor("h1", "send_email", "ana", itAsks, "one a week for each customer: her first")
	r.wantFor("h2", "send_email", "bo", itAsks, "his first")
	r.approve("h1", "send_email", "ana")
	r.wantFor("h3", "send_email", "ana", itRefuses, "her second, once the first was sent")

	// "At most two a day", of mails that can go to anybody: each asks, since nothing binds who gets it, and the day's third is
	// refused. Never the first one refused, as on a Card that alone can't ask.
	r = newRuled(t)
	r.sign(cardrules.Rule{Tool: "mail_anyone", EachCall: cardrules.Runs, Limits: []cardrules.Limit{{Of: cardrules.Count, Most: 2, Window: "calendar_day", Past: cardrules.PastRefused}}})
	for _, id := range []string{"i1", "i2"} {
		r.want(id, "mail_anyone", 0, itAsks, "at most two mails a day, to anybody")
		r.approve(id, "mail_anyone", "")
	}
	r.want("i3", "mail_anyone", 0, itRefuses, "the day's third")
	r.now = r.now.Add(24 * time.Hour)
	r.want("i4", "mail_anyone", 0, itAsks, "the next day's first")

	r = newRuled(t)
	week := upTo(20000, "rolling_7d", cardrules.PastRefused)
	week.Currency = ""
	r.sign(cardrules.Rule{Tool: "send_payment", EachCall: cardrules.Runs, Limits: []cardrules.Limit{week}})
	r.want("f1", "send_payment", 100, itAsks, "money in a currency KIFF doesn't know")
	r.want("f2", "send_payment", 20100, itRefuses, "past the week's figure")
}

// Invariant: changing a rule never forgets what was already counted under it
// Category: money and sends
// Attack: 120 of 200 a day is spent, then the person changes a figure, a window or what happens past it, or another tool's rule,
// and the day starts again from zero, so 320 goes in one day
// Refused: the 120 counts under every change; only a limit taken away and agreed again later starts anew
func TestAChangedRuleKeepsWhatWasCounted(t *testing.T) {
	refunds := func(ls ...cardrules.Limit) cardrules.Rule {
		return cardrules.Rule{Tool: "refund_charge", EachCall: cardrules.Runs, Limits: ls}
	}
	each, day := upTo(15000, cardrules.Each, cardrules.PastAsks), upTo(20000, "calendar_day", cardrules.PastRefused)
	look := cardrules.Rule{Tool: "read_charge", EachCall: cardrules.Runs}
	for _, c := range []struct {
		name  string
		after []cardrules.Rule
		want  string // of 90 more
	}{
		{"nothing changed", []cardrules.Rule{refunds(each, day), look}, itRefuses},
		{"the figure for each", []cardrules.Rule{refunds(upTo(14000, cardrules.Each, cardrules.PastAsks), day), look}, itRefuses},
		{"the day's figure, lower", []cardrules.Rule{refunds(each, upTo(15000, "calendar_day", cardrules.PastRefused)), look}, itRefuses},
		{"the day's figure, higher", []cardrules.Rule{refunds(each, upTo(30000, "calendar_day", cardrules.PastRefused)), look}, itRuns},
		{"the day is now a week", []cardrules.Rule{refunds(each, upTo(20000, "rolling_7d", cardrules.PastRefused)), look}, itRefuses},
		{"past it, now it asks", []cardrules.Rule{refunds(each, upTo(20000, "calendar_day", cardrules.PastAsks)), look}, itAsks},
		{"the limits in another order", []cardrules.Rule{look, refunds(day, each)}, itRefuses},
		{"a week's total beside the day's", []cardrules.Rule{refunds(upTo(90000, "rolling_7d", cardrules.PastRefused), each, day), look}, itRefuses},
		{"another tool added", []cardrules.Rule{refunds(each, day), look, {Tool: "post_message", EachCall: cardrules.Runs}}, itRefuses},
		{"another tool gone", []cardrules.Rule{refunds(each, day)}, itRefuses},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRuled(t)
			r.sign(refunds(each, day), look)
			r.want("p1", "refund_charge", 12000, itRuns, "120 of 200")
			r.sign(c.after...)
			r.want("p2", "refund_charge", 9000, c.want, "90 more")
		})
	}

	r := newRuled(t)
	first := r.sign(refunds(each, day), look)
	if again := r.sign(refunds(each, day), look); mustJSON(t, again.Cards) != mustJSON(t, first.Cards) || len(again.Ends) != 0 {
		t.Fatalf("the same rules wrote other Cards:\n%s\n%s", mustJSON(t, first.Cards), mustJSON(t, again.Cards))
	}
	if gone := r.sign(refunds(day), look); len(gone.Ends) != 1 {
		t.Fatalf("a limit taken away ends its Card, and no other: %v", gone.Ends)
	}
}

// Invariant: a total in all is held over its tools together, by KIFF's own decision, and goes on as its tools change
// Category: money
// Attack: 200 a day in all lets 200 go by each tool; a payment with no figure of its own isn't held by the total said under
// another; or a tool taken out of it runs on by itself, and takes what it spent with it
// Refused: past the total, whichever tool the money goes out by; what was spent stays in it, and the one taken out asks
func TestATotalInAllIsHeldOverItsTools(t *testing.T) {
	r := newRuled(t)
	r.classes["send_invoice"] = tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, Amount: "amount", AmountUnit: "EUR"}
	inAll := func(most int64, with ...string) []cardrules.Limit {
		l := cardrules.Limit{Of: "sum(amount)", Most: most, Currency: "EUR", Window: "calendar_day", Past: cardrules.PastRefused}
		for _, w := range with {
			l.With = append(l.With, cardrules.Other{Tool: w})
		}
		return []cardrules.Limit{l}
	}
	runs := func(tool string, limits []cardrules.Limit) cardrules.Rule {
		return cardrules.Rule{Tool: tool, EachCall: cardrules.Runs, Limits: limits}
	}
	step := func(id, tool string, amount int64, want string) {
		t.Helper()
		if got := r.call(id, tool, amount); got != want {
			t.Errorf("%s, %d by %s: %s, want %s", id, amount, tool, got, want)
		}
	}
	r.sign(runs("refund_charge", inAll(20000, "send_invoice")), runs("send_invoice", nil))
	step("a1", "refund_charge", 12000, itRuns)
	step("a2", "send_invoice", 7000, itRuns)
	step("a3", "send_invoice", 2000, itRefuses)
	step("a4", "refund_charge", 1000, itRuns)
	step("a5", "refund_charge", 1, itRefuses)

	// The figure goes up, said under the other tool now: 20000 has gone today.
	r.sign(runs("refund_charge", nil), runs("send_invoice", inAll(30000, "refund_charge")))
	step("b1", "refund_charge", 9000, itRuns)
	step("b2", "send_invoice", 2000, itRefuses)

	// One is taken out, and has no total of its own: each of its payments asks, and what it spent stays in the other's.
	r.sign(runs("refund_charge", inAll(30000)), runs("send_invoice", nil))
	step("c1", "send_invoice", 100, itAsks)
	step("c2", "refund_charge", 2000, itRefuses)
	step("c3", "refund_charge", 1000, itRuns)

	// The next day, one that asks each time by its own rule is counted in the other's total: it asks at its very first call,
	// well inside the total, and past the total it's refused, and no question is put to its owner.
	r.now = r.now.Add(24 * time.Hour)
	r.sign(runs("refund_charge", inAll(30000, "send_invoice")), cardrules.Rule{Tool: "send_invoice", EachCall: cardrules.Asks})
	step("d1", "send_invoice", 100, itAsks)
	step("d2", "refund_charge", 29950, itRuns)
	step("d3", "send_invoice", 100, itRefuses)
	step("d4", "send_invoice", 50, itAsks)
}

// A plumber's day: deposits up to €120 each, jobs up to €250 each, and never more than €410 in all, both together.
func TestAPlumbersDayInAll(t *testing.T) {
	r := newRuled(t)
	for _, tool := range []string{"take_deposit", "charge_job"} {
		r.classes[tool] = tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, Amount: "amount", AmountUnit: "EUR"}
	}
	each := func(most int64) cardrules.Limit {
		return cardrules.Limit{Of: "sum(amount)", Most: most, Currency: "EUR", Window: cardrules.Each, Past: cardrules.PastRefused}
	}
	inAll := cardrules.Limit{Of: "sum(amount)", Most: 41000, Currency: "EUR", Window: "calendar_day", Past: cardrules.PastRefused, With: []cardrules.Other{{Tool: "charge_job"}}}
	r.sign(cardrules.Rule{Tool: "take_deposit", EachCall: cardrules.Runs, Limits: []cardrules.Limit{each(12000), inAll}},
		cardrules.Rule{Tool: "charge_job", EachCall: cardrules.Runs, Limits: []cardrules.Limit{each(25000)}})
	for _, c := range []struct {
		id, tool string
		amount   int64
		want     string
	}{{"p1", "take_deposit", 12000, itRuns}, {"p2", "charge_job", 25000, itRuns}, {"p3", "take_deposit", 6000, itRefuses}, {"p4", "take_deposit", 4000, itRuns}, {"p5", "charge_job", 1, itRefuses}} {
		if got := r.call(c.id, c.tool, c.amount); got != c.want {
			t.Errorf("%s, %d by %s: %s, want %s", c.id, c.amount, c.tool, got, c.want)
		}
	}
}

// Invariant: a limit in a currency of three places is read, counted and refused in its thousandths, and one of none in whole units
// Category: money
// Attack: 99.500 dinars are held as hundredths, so 995 go out, or the line says a tenth of what is held; or yen are held as cents
// Refused: the line her yes is on says the figure as the currency has it, and the payment that passes that figure is refused
func TestALimitIsHeldInItsCurrencysOwnPlaces(t *testing.T) {
	for _, c := range []struct {
		currency string
		most     int64
		line     string
		calls    []int64 // each runs but the second and the last
	}{
		{"TND", 99500, "TND 99.500 in total a day, UTC, then calls are refused", []int64{60000, 50000, 39500, 1}},
		{"KWD", 1005, "KWD 1.005 in total a day, UTC, then calls are refused", []int64{1000, 6, 5, 1}},
		{"JPY", 60500, "¥60,500 in total a day, UTC, then calls are refused", []int64{48000, 12501, 12500, 1}},
	} {
		t.Run(c.currency, func(t *testing.T) {
			r := newRuled(t)
			r.classes["take_deposit"] = tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, Amount: "amount", AmountUnit: c.currency}
			r.sign(cardrules.Rule{Tool: "take_deposit", EachCall: cardrules.Runs, Limits: []cardrules.Limit{
				{Of: "sum(amount)", Most: c.most, Currency: c.currency, Window: "calendar_day", Past: cardrules.PastRefused}}})
			signed, err := r.store.List(t.Context(), "t1")
			if err != nil || len(signed) != 1 {
				t.Fatalf("%d Cards, %v", len(signed), err)
			}
			b, err := json.Marshal(mandateView(signed[0], r.now))
			if err != nil {
				t.Fatal(err)
			}
			var shown map[string]any
			if err := json.Unmarshal(b, &shown); err != nil {
				t.Fatal(err)
			}
			// The tool's amount as planque registers it, at its currency's own places.
			places, ok := currency.Exponent(c.currency)
			if !ok {
				t.Fatalf("%s is no currency KIFF counts in", c.currency)
			}
			tools := []domain.ActionSpec{{Name: "take_deposit", Parameters: []domain.ParameterSpec{{Name: "amount", Type: "int", Unit: c.currency, Scale: places}}}}
			withUnits(jsonObjects(shown["aggregates"]), cardUnits(tools, signed[0]), wordsIn("en"))
			withOwnLines(shown, toolsOf(r.classes, true), wordsIn("en"))
			if lines, _ := shown["lines"].([]string); !slices.Contains(lines, c.line) {
				t.Errorf("she reads %q, want %q among them", lines, c.line)
			}
			for i, amount := range c.calls {
				want := itRuns
				if i == 1 || i == len(c.calls)-1 {
					want = itRefuses
				}
				r.want(fmt.Sprint("p", i), "take_deposit", amount, want, c.line)
			}
		})
	}
}
