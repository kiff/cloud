package cardrules

import (
	"slices"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/contract"
)

// Total is what a limit on a purchase's price is of: what the shop's own checkout asks for, which KIFF reads there. The tool
// that pays declares no amount.
const Total = "sum(total)"

// Purchase is what an owner agreed of buying, beside its figures, which are limits like any other: the currency, the ways
// to pay in their order, and the kinds of shop. Where it's delivered isn't here: that's said on the owner's own session,
// after they agreed, and is in the version they sign.
type Purchase struct {
	Currency   string   `json:"currency"`
	Ways       []string `json:"ways,omitempty"`
	Categories []string `json:"categories"`
	// Shops are the only shops it buys at, where they named some, each as they said it (mandate.ShopNamed).
	Shops []string `json:"shops,omitempty"`
}

// shops are p's as a Card keeps them, "" for one that names no one shop.
func (p *Purchase) shops() []string {
	var kept []string
	for _, s := range p.Shops {
		kept = append(kept, mandate.ShopNamed(s))
	}
	return kept
}

// Buys is what the Card an agent buys by holds.
type Buys struct {
	Purchase
	Limits    []Limit
	DeliverTo *mandate.DeliveryAddress
	Alone     bool // a purchase inside its figures goes by itself
	// FillsIn is the tool that fills in and clicks on the shop's pages under its purchases' yes, or "" (mandate.Grant.FillsIn).
	FillsIn string
}

// InTotal is the total that a purchase goes by itself inside, where no figure for each was given (mandate.PurchaseRule.AloneInTotal), or nil.
func (b *Buys) InTotal() (in *Limit) {
	for i, l := range b.Limits {
		switch {
		case l.Of != Total:
		case l.Window == Each || l.Past != PastAsks:
			return nil
		case in == nil || l.Most < in.Most:
			in = &b.Limits[i]
		}
	}
	return in
}

// fillsToBuy says whether r goes under a purchase of rules: it runs, with no figure or kind of its own, and is the page tool
// of the very connection a purchase pays by, where that one goes by itself. Anything else KIFF doesn't know asks, as ever.
func fillsToBuy(f From, rules []Rule, r Rule) bool {
	if _, said := f.Kinds[r.action]; said || r.EachCall != Runs || r.Purchase != nil || len(r.holding()) > 0 {
		return false
	}
	return slices.ContainsFunc(rules, func(p Rule) bool {
		return p.Purchase != nil && contract.ActBesidePay(p.action) == r.action && aloneUpTo(f, p) > 0
	})
}

// Month is the longest time a total on buying is over: the last 30 days. No other limit has it.
const Month = "rolling_30d"

// buyLimit is one figure a purchase rule has: what it's of, over what, and where it stands on the Card.
type buyLimit struct {
	of, window string
	at         func(*contract.CardPurchase) *int64
}

var buyLimits = []buyLimit{
	{Total, Each, func(p *contract.CardPurchase) *int64 { return &p.PerPurchase }},
	{Total, string(mandate.WindowCalendarDay), func(p *contract.CardPurchase) *int64 { return &p.PerDay }},
	{Total, string(mandate.WindowRollingWeek), func(p *contract.CardPurchase) *int64 { return &p.PerWeek }},
	{Total, Month, func(p *contract.CardPurchase) *int64 { return &p.PerMonth }},
}

// buyCounts are the two that count purchases, which a Card keeps as whole numbers of its own.
var buyCounts = map[string]func(*contract.CardPurchase) *int{
	string(mandate.WindowCalendarDay): func(p *contract.CardPurchase) *int { return &p.PerDayCount },
	string(mandate.WindowRollingHour): func(p *contract.CardPurchase) *int { return &p.PerHour },
}

// aloneUpTo is the most a purchase of r may cost to go ahead without asking, or 0 where every one asks: they said it runs, inside a
// total over a time, and KIFF pays such a purchase on this account. With a figure of theirs for each, past which it asks, it's that
// one; with none it's the total itself, or what they said no purchase may cost where that's less. A count is no total. Past such a
// Card's totals and counts a purchase asks too, so with one of them said to refuse, every purchase asks and that one is held.
func aloneUpTo(f From, r Rule) int64 {
	if r.EachCall != Runs || f.PaysAlone == nil || !f.PaysAlone(r.Purchase.Currency) {
		return 0
	}
	var alone, never, total int64
	for _, l := range r.Limits {
		switch {
		case l.Of == Total && l.Window == Each && l.Past == PastAsks:
			alone = l.Most
		case l.Of == Total && l.Window == Each:
			never = l.Most
		case l.Past != PastAsks:
			return 0
		case l.Of == Total && (total == 0 || l.Most < total):
			total = l.Most
		}
	}
	switch {
	case total == 0:
		return 0
	case alone == 0 && never > 0:
		return min(total, never)
	case alone == 0:
		return total
	case alone > total || never > 0 && never <= alone:
		return 0
	}
	return alone
}

// buysAsking is r, whose rule says that it buys by itself, where every purchase asks (aloneUpTo), or nil.
func buysAsking(f From, r Rule) *AsksAnyway {
	if r.EachCall != Runs || aloneUpTo(f, r) > 0 {
		return nil
	}
	a := AsksAnyway{Tool: r.Tool, On: r.On, Action: r.action, Why: WhyBuys, Needs: []string{}}
	total, refuses := false, false
	for _, l := range r.Limits {
		total = total || l.Of == Total && l.Window != Each && l.Past == PastAsks
		refuses = refuses || l.Window != Each && l.Past != PastAsks
	}
	switch {
	case f.PaysAlone == nil || !f.PaysAlone(r.Purchase.Currency):
		a.Why = WhyPaid
	case refuses:
		a.Why = WhyRefuses
	case !total:
		a.Needs = []string{NeedsTotal}
	default: // the one for each purchase is over the total, or over what's never paid
		a.Needs = []string{NeedsEach}
	}
	return &a
}

// buyingCard is the one Card r buys by. It buys by itself only as aloneUpTo says; otherwise every purchase on it asks,
// whatever r says of each call: one the Card's figures decided would be approved and never paid. And where every purchase
// asks, KIFF refuses one past a figure of its rule, so a figure past which they're asked is on no such Card. The lines say
// all of it before they agree.
//
// fills is the rule of the page tool that goes under its yes, or nil.
func buyingCard(f From, r Rule, id string, wait time.Duration, deliverTo *contract.CardAddress, fills *Rule) contract.Card {
	p := &contract.CardPurchase{Mode: mandate.PurchaseAskEachTime, Currency: r.Purchase.Currency, Ways: slices.Clone(r.Purchase.Ways),
		Categories: slices.Clone(r.Purchase.Categories), Shops: r.Purchase.shops(), DeliverTo: deliverTo}
	if p.AloneUpTo = aloneUpTo(f, r); p.AloneUpTo > 0 {
		p.Mode = mandate.PurchaseAsksAbove
	}
	for _, l := range r.Limits {
		if l.Past == PastAsks && (p.AloneUpTo == 0 || l.Window == Each) {
			continue
		}
		if at := buyCounts[l.Window]; l.Of == Count && at != nil {
			*at(p) = int(l.Most)
		}
		for _, b := range buyLimits {
			if b.of == l.Of && b.window == l.Window {
				*b.at(p) = l.Most
			}
		}
	}
	grants := []contract.CardGrant{{Action: r.action, Opens: []contract.CardOpening{{Class: mandate.ClassMoney}}, Purchase: p}}
	if fills != nil {
		grants = append(grants, grantOf(f, *fills, true)) // open as one that asks: what a purchase doesn't need does
	}
	return newCard(f, id, PastAsks, wait, grants)
}

// buysOf reads a Card that buys, or says no rule makes it: one with a figure beside its purchase rule's own, another tool,
// or a term no rule has (a price rule, more addresses, a buyer, an invoice, who it buys as, buying inside its totals with no
// figure past which it asks).
func buysOf(m mandate.Mandate, totals int) (Held, bool) {
	at := slices.IndexFunc(m.Grants, func(g mandate.Grant) bool { return g.Purchase != nil })
	g := m.Grants[at]
	fills := g.FillsIn()
	if totals > 0 || !m.ComesHome() || len(m.Grants) > 2 || len(m.Grants) == 2 && !m.FillsToBuy(m.Grants[1-at].Action) {
		return Held{}, false
	}
	if len(m.Grants) == 1 {
		fills = ""
	}
	p := g.Purchase
	if len(g.PerAction) > 0 || p.PriceRule != nil || len(p.DeliverAlso) > 0 || p.Buyer != nil || p.Invoice != nil || p.As != "" || (p.Mode != mandate.PurchaseAskEachTime && p.Mode != mandate.PurchaseAsksAbove) || (p.Mode == mandate.PurchaseAsksAbove) != (p.AloneUpTo > 0) {
		return Held{}, false
	}
	b := Buys{Purchase: Purchase{Currency: p.Currency, Ways: p.Ways, Categories: p.Categories, Shops: p.Shops}, DeliverTo: p.DeliverTo, Alone: p.AloneUpTo > 0, FillsIn: fills}
	past := PastRefused
	add := func(of, window, currency string, most int64) {
		if most > 0 {
			b.Limits = append(b.Limits, Limit{Of: of, Most: most, Currency: currency, Window: window, Past: past})
		}
	}
	add(Total, Each, p.Currency, p.PerPurchase)
	if p.AloneUpTo > 0 {
		past = PastAsks // past its totals and its counts too (mandate.PurchaseAsksAbove)
		if totals := p.Totals(); p.AloneUpTo != p.PerPurchase && (len(totals) == 0 || p.AloneUpTo != totals[0].Limit) {
			add(Total, Each, p.Currency, p.AloneUpTo) // a figure of theirs, and not the total or what's never paid (aloneUpTo)
		}
	}
	add(Total, string(mandate.WindowCalendarDay), p.Currency, p.PerDay)
	add(Total, string(mandate.WindowRollingWeek), p.Currency, p.PerWeek)
	add(Total, Month, p.Currency, p.PerMonth)
	add(Count, string(mandate.WindowCalendarDay), "", int64(p.PerDayCount))
	add(Count, string(mandate.WindowRollingHour), "", int64(p.PerHour))
	return Held{CardID: m.ID, Tool: g.Action, Wait: m.HoldFor(), Buys: &b}, true
}

// checkPurchase is what KIFF can't hold of r, a rule for the tool that pays a checkout.
func checkPurchase(r Rule, say func(field, why string, can ...string)) {
	p := r.Purchase
	if len(p.Currency) != 3 || p.Currency != strings.ToUpper(p.Currency) {
		say("purchase.currency", "a purchase is in one currency, by its code in capitals, as in EUR")
	}
	if len(p.Categories) == 0 || len(p.Categories) > mandate.MaxPurchaseCategories {
		say("purchase.categories", "the kinds of shop it may buy in are named, up to 20", contract.ShopKindCodes()...)
	}
	for i, k := range p.Categories {
		if !slices.Contains(contract.ShopKindCodes(), k) || slices.Contains(p.Categories[:i], k) {
			say("purchase.categories", "each kind of shop is one KIFF has, once: where they named none, every kind that sells the thing", contract.ShopKindCodes()...)
			break
		}
	}
	if why := mandate.ShopsProblem(p.shops()); why != "" {
		say("purchase.shops", why)
	}
	if len(p.Ways) == 0 {
		say("purchase.ways", "how it's paid is said, in the order they prefer", mandate.PurchaseWays...)
	}
	for i, w := range p.Ways {
		if !slices.Contains(mandate.PurchaseWays, w) || slices.Contains(p.Ways[:i], w) {
			say("purchase.ways", "each way to pay is one KIFF has, once", mandate.PurchaseWays...)
			break
		}
	}
	var before []Limit
	for i, l := range r.Limits {
		at := func(field string) string { return limitAt(i, field) }
		can := []string{Each, string(mandate.WindowCalendarDay), string(mandate.WindowRollingWeek), Month}
		if l.Of == Count {
			can = []string{string(mandate.WindowCalendarDay), string(mandate.WindowRollingHour)}
		}
		switch {
		case l.Of != Total && l.Of != Count:
			say(at("of"), "a limit on buying is of what a purchase costs, or of how many", Total, Count)
		case !slices.Contains(can, l.Window):
			say(at("window"), "a Card that buys has no such window", can...)
		case l.Of == Total && l.Currency != p.Currency:
			say(at("currency"), "a purchase's figures are in its currency", p.Currency)
		case l.Of == Count && l.Currency != "":
			say(at("currency"), "a count is in no currency")
		}
		if l.Per != "" {
			say(at("per"), "a limit on buying is on all of it")
		}
		if l.Most <= 0 || l.Most > maxMost || l.Of == Count && l.Most > maxPurchases {
			say(at("most"), "a limit is above zero, and a count at most a million; for none without asking, each_call is asks", Asks)
		}
		if l.Past != PastAsks && l.Past != PastRefused {
			say(at("past"), "past a limit a call asks or is refused", PastAsks, PastRefused)
		}
		if slices.ContainsFunc(before, func(o Limit) bool { return sameLimit(o, l) && o.Past == l.Past }) {
			say(at("window"), "two limits count the same thing over the same time")
		}
		if r.EachCall == Runs && l.Of == Total && l.Window == Each && l.Past == PastAsks && l.Most == leastTotal(r) {
			say(at("most"), "a figure for each purchase that is the total itself says nothing more than the total: leave it out")
		}
		before = append(before, l)
	}
}

// leastTotal is the lowest of r's totals over a time, past which it asks, or 0.
func leastTotal(r Rule) (least int64) {
	for _, l := range r.Limits {
		if l.Of == Total && l.Window != Each && l.Past == PastAsks && (least == 0 || l.Most < least) {
			least = l.Most
		}
	}
	return least
}

const maxPurchases = 1_000_000
