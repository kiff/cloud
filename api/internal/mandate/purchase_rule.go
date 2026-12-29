package mandate

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/kiff/cloud/contract"
)

// PurchaseRule is how a purchase under a grant is decided (Thune): every
// purchase asked of the owner; or, in "Buy within these limits", decided by
// KIFF when it's inside each limit; or, in "Ask above", decided by KIFF up to
// AloneUpTo inside the rule's total, and asked of the owner past either. In
// the first two a purchase over one of the rule's figures is refused without
// asking; in "Ask above" only one over PerPurchase is.
// Buying moves money, so the grant must open money (K4). Amounts are in
// Currency's minor units.
type PurchaseRule struct {
	Mode     string
	Currency string
	// PerPurchase and PerDay bound one purchase and a day's purchases;
	// PerHour and PerDayCount count them, so a loop of small buys can't
	// drain the day. Within limits needs both amounts and a count.
	PerPurchase int64 `json:",omitempty"`
	PerDay      int64 `json:",omitempty"`
	PerHour     int   `json:",omitempty"`
	PerDayCount int   `json:",omitempty"`
	// PerWeek and PerMonth bound the purchases of the last 7 and the last 30
	// days, as PerDay bounds today's: the total is over the time its person says.
	PerWeek  int64 `json:",omitempty"`
	PerMonth int64 `json:",omitempty"`
	// AloneUpTo is the most a purchase may charge for KIFF to decide it without
	// its owner, in "Ask above" alone. It's held against the case's most
	// (Price.Max), what a price rule allows on top included.
	AloneUpTo int64 `json:",omitempty"`
	// Categories are the issuer's merchant categories purchases may be in.
	Categories []string `json:",omitempty"`
	// PriceRule is how much more than the shown total a purchase may be
	// without a new decision, and for what; nil is none (the default).
	PriceRule *PurchasePriceRule `json:",omitempty"`
	// DeliverTo is the one address a purchase under this rule is delivered
	// to, signed with the Card: the checkout's shipping fields must match it,
	// and the case carries it, never the page's. A rule without one buys
	// nothing that ships.
	DeliverTo *DeliveryAddress `json:",omitempty"`
	// DeliverAlso are the rule's other delivery addresses, each signed as
	// DeliverTo is: a checkout may ship to any one of them, and the case
	// carries the one it matched. Only beside a DeliverTo, each once.
	DeliverAlso []DeliveryAddress `json:",omitempty"`
	// Shops are the shops the rule's purchases are for, each as ShopNamed keeps it, signed with the Card: where the delivery address
	// may go with nobody asked. None is no shop named, and never any: the address then asks wherever it's sent.
	Shops []string `json:",omitempty"`
	// Buyer is who the rule's orders are in the name of and the email the
	// shop writes to, from the owner's buying profile, signed with the Card.
	Buyer *PurchaseBuyer `json:",omitempty"`
	// Invoice is what the shop's invoice says: a name, an address and, for a
	// company, its VAT number, signed with the Card.
	Invoice *PurchaseInvoice `json:",omitempty"`
	// As is whether the rule's purchases are made as a person or a business
	// (BuysAsPerson, BuysAsBusiness), the owner's answer from their buying
	// profile, signed with the Card. A business's is named by the Invoice.
	// Empty is no answer: the order screen then claims no right to withdraw
	// either way (design/purchase-companion-eu.md §0).
	As string `json:",omitempty"`
	// Ways are the ways a purchase under this rule may be paid, in the
	// owner's order, signed with the Card (tafs's contracts/payment-ways.json):
	// shop_system, card_on_page, chrome_ready, shop_page. A purchase takes the
	// first the checkout's facts allow; when none fits, it's held for the
	// owner with the ways that fit, never stepped to one the owner didn't
	// allow. Asking is never a way.
	Ways []string `json:",omitempty"`
}

// The ways a purchase may be paid (PurchaseRule.Ways).
const (
	WayShopSystem  = "shop_system"
	WayCardOnPage  = "card_on_page"
	WayChromeReady = "chrome_ready"
	WayShopPage    = "shop_page"
)

// PurchaseWays are the ways, strongest first.
var PurchaseWays = []string{WayShopSystem, WayCardOnPage, WayChromeReady, WayShopPage}

// Whom a rule's purchases are made as (PurchaseRule.As).
const (
	BuysAsPerson   = "person"
	BuysAsBusiness = "business"
)

// PurchaseBuyer is who a rule's orders are in the name of.
type PurchaseBuyer struct {
	Name, Email, Phone string `json:",omitempty"`
}

// PurchaseInvoice is what a rule's invoices say.
type PurchaseInvoice struct {
	Name      string
	Address   DeliveryAddress
	VATNumber string `json:",omitempty"`
}

// MaxDeliverAlso bounds a rule's other delivery addresses: five in all.
const MaxDeliverAlso = 4

var (
	emailPattern = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
	phonePattern = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)
	// vatPattern is a VAT number's shape: its country's letters, then its
	// digits (Switzerland's UID with its suffix). Its format only.
	vatPattern = regexp.MustCompile(`^(CHE[0-9]{9}(MWST|TVA|IVA)?|[A-Z]{2}[A-Z0-9]{2,13})$`)
)

// plainField is one line the owner typed: no hidden character, at most
// MaxAddressField characters.
func plainField(f string) bool {
	return len([]rune(f)) <= MaxAddressField && strings.IndexFunc(f, hidden) < 0
}

// hiddenRanges are the code points no field of a buying profile may hold,
// the same set tafs cloud refuses (its vectors/buying-profile.json "hidden"):
// every control, format character and line or paragraph separator Unicode
// 15.1 names, plus the Hangul fillers, U+034F, the variation selectors, the
// Khmer invisible vowels U+17B4 and U+17B5, the Mongolian variation selectors
// and the braille blank U+2800, which all draw as nothing. The joiners U+200C
// and U+200D aren't in it: names are written with them.
var hiddenRanges = [][2]rune{
	{0x0000, 0x001F}, {0x007F, 0x009F}, {0x00AD, 0x00AD}, {0x034F, 0x034F}, {0x0600, 0x0605}, {0x061C, 0x061C},
	{0x06DD, 0x06DD}, {0x070F, 0x070F}, {0x0890, 0x0891}, {0x08E2, 0x08E2}, {0x115F, 0x1160}, {0x17B4, 0x17B5},
	{0x180B, 0x180F}, {0x200B, 0x200B}, {0x200E, 0x200F}, {0x2028, 0x202E}, {0x2060, 0x2064}, {0x2066, 0x206F},
	{0x2800, 0x2800}, {0x3164, 0x3164},
	{0xFE00, 0xFE0F}, {0xFEFF, 0xFEFF}, {0xFFA0, 0xFFA0}, {0xFFF9, 0xFFFB}, {0x110BD, 0x110BD},
	{0x110CD, 0x110CD}, {0x13430, 0x1343F}, {0x1BCA0, 0x1BCA3}, {0x1D173, 0x1D17A}, {0xE0000, 0xE007F},
}

func hidden(r rune) bool {
	for _, h := range hiddenRanges {
		if r >= h[0] && r <= h[1] {
			return true
		}
	}
	return false
}

// AddressProblem is why a can't be where a purchase is delivered, or "".
func AddressProblem(a DeliveryAddress) string { return addressProblem(a, "delivery address") }

// addressProblem says what's wrong with a delivery or invoice address, or "".
func addressProblem(a DeliveryAddress, what string) string {
	if strings.TrimSpace(a.Line1) == "" || strings.TrimSpace(a.PostalCode) == "" || strings.TrimSpace(a.City) == "" {
		return "its " + what + " names a street, a postal code and a city"
	}
	if len(a.Country) != 2 || a.Country != strings.ToUpper(a.Country) {
		return "its " + what + "'s country is a two-letter country code"
	}
	for _, f := range []string{a.Name, a.Line1, a.Line2, a.PostalCode, a.City, a.Region} {
		if len([]rune(f)) > MaxAddressField {
			return fmt.Sprintf("a %s field over %d characters", what, MaxAddressField)
		}
		if !plainField(f) {
			return "a " + what + " field with a control or invisible character"
		}
	}
	return ""
}

// DeliveryAddress is the owner's delivery address on a purchase rule.
type DeliveryAddress struct {
	Name, Line1, Line2, PostalCode, City, Region, Country string `json:",omitempty"`
}

// MaxAddressField bounds each field of a delivery address.
const MaxAddressField = 200

// PurchasePriceRule is the Card's price rule, copied into each case.
type PurchasePriceRule struct {
	UpTo int64
	For  []string
}

// Purchase modes. Asking each time is every new Card's default.
const (
	PurchaseAskEachTime  = "ask_each_time"
	PurchaseWithinLimits = "within_limits"
	PurchaseAsksAbove    = "asks_above"
)

// DecidesAlone says whether KIFF decides any of the rule's purchases without
// its owner. A Card whose rule does isn't signed until KIFF pays what a Card
// decides: its line would say something that nothing does.
func (p *PurchaseRule) DecidesAlone() bool { return p != nil && p.Mode != PurchaseAskEachTime }

// PurchaseTotal is the most a rule's purchases may charge over its last Days
// days, today the first of them.
type PurchaseTotal struct {
	Limit int64
	Days  int
}

// Totals are the rule's totals, the shortest time first.
func (p *PurchaseRule) Totals() []PurchaseTotal {
	var out []PurchaseTotal
	for _, t := range []PurchaseTotal{{p.PerDay, 1}, {p.PerWeek, 7}, {p.PerMonth, 30}} {
		if t.Limit > 0 {
			out = append(out, t)
		}
	}
	return out
}

// AloneInTotal is the total that a purchase goes by itself inside, where its owner gave no figure for one: the least, which is then
// what the Card buys alone up to. Nil where they gave one, or where each asks.
func (p *PurchaseRule) AloneInTotal() *PurchaseTotal {
	totals := p.Totals()
	if p.Mode != PurchaseAsksAbove || p.PerPurchase > 0 || len(totals) == 0 || totals[0].Limit != p.AloneUpTo {
		return nil
	}
	return &totals[0]
}

// Bounds on a purchase rule.
const (
	MaxPurchaseCategories = 20
	MaxPriceRuleFor       = 3
)

// BuyingGrant is the Card of cards in force at now, held by agent, whose
// grant for action buys in currency, and that grant's purchase rule. The
// currency is the checkout's, as KIFF read it: a purchase in any other
// currency finds no grant, and is refused rather than counted against a
// rule in another currency. The first such Card, in the order given.
func BuyingGrant(cards []Mandate, agent, action, currency string, now time.Time) (Mandate, PurchaseRule, bool) {
	for _, m := range cards {
		if !m.Active(now) || !slices.Contains(m.HolderList(), agent) {
			continue
		}
		for _, g := range m.Grants {
			if g.Action == action && g.Purchase != nil && g.Purchase.Currency == currency {
				return m, *g.Purchase, true
			}
		}
	}
	return Mandate{}, PurchaseRule{}, false
}

// BoughtBefore are the Cards of cards that somebody who holds m bought by with action, in currency, and that have ended at now, or that
// ends says will have: what they bought counts toward m's totals and counts, inside their time, so terms that come back on a Card of
// their own, or that another Card takes on, never begin at nought. A Card that still stands is another Card, and counts apart.
func BoughtBefore(cards []Mandate, m Mandate, action, currency string, ends func(id string) bool, now time.Time) (ids []string) {
	for _, c := range cards {
		over := c.RevokedAt != nil || !c.ValidUntil.IsZero() && !now.Before(c.ValidUntil) || ends != nil && ends(c.ID)
		if c.ID == m.ID || !over || !slices.ContainsFunc(m.HolderList(), c.HeldBy) {
			continue
		}
		if slices.ContainsFunc(c.Grants, func(g Grant) bool {
			return strings.EqualFold(g.Action, action) && g.Purchase != nil && g.Purchase.Currency == currency
		}) {
			ids = append(ids, c.ID)
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

// oneCurrencyPerBuy refuses a Card that buys one action in two currencies:
// a total over that action's amounts would add one currency to another, a
// figure the owner never set in either. A second currency is another grant
// on another Card, as a Card gains a currency as another action.
func oneCurrencyPerBuy(m Mandate) error {
	currencies := map[string]string{}
	for _, g := range m.Grants {
		if g.Purchase == nil {
			continue
		}
		if c, ok := currencies[g.Action]; ok && c != g.Purchase.Currency {
			return fmt.Errorf("%w: %s buys in %s and %s on one Card; a second currency is another Card", ErrInvalidMandate, g.Action, c, g.Purchase.Currency)
		}
		currencies[g.Action] = g.Purchase.Currency
	}
	return nil
}

func validatePurchase(action string, g Grant) error {
	p := g.Purchase
	if p == nil {
		return nil
	}
	bad := func(why string) error {
		return fmt.Errorf("%w: %s's purchase rule: %s", ErrInvalidMandate, action, why)
	}
	if !slices.ContainsFunc(g.Opens, func(o Opening) bool { return o.Class == ClassMoney }) {
		return bad("buying moves money, so the grant must open money")
	}
	if len(p.Currency) != 3 || p.Currency != strings.ToUpper(p.Currency) {
		return bad("its currency isn't a currency code")
	}
	if p.PerPurchase < 0 || p.PerDay < 0 || p.PerHour < 0 || p.PerDayCount < 0 || p.PerWeek < 0 || p.PerMonth < 0 || p.AloneUpTo < 0 {
		return bad("a limit below zero")
	}
	if len(p.Categories) == 0 || len(p.Categories) > MaxPurchaseCategories {
		return bad(fmt.Sprintf("it names 1 to %d categories", MaxPurchaseCategories))
	}
	totals := p.Totals()
	for i, t := range totals {
		if i > 0 && t.Limit < totals[i-1].Limit {
			return bad("a total over a longer time is at least the one over a shorter")
		}
	}
	if p.AloneUpTo > 0 && p.Mode != PurchaseAsksAbove {
		return bad(fmt.Sprintf("a figure it buys alone up to goes with mode %q", PurchaseAsksAbove))
	}
	switch p.Mode {
	case PurchaseAskEachTime:
	case PurchaseWithinLimits:
		// A total its owner signed is enough by itself; a count is enough beside a figure for each purchase.
		if len(totals) == 0 && (p.PerPurchase == 0 || (p.PerHour == 0 && p.PerDayCount == 0)) {
			return bad("buying within limits needs a total over a day, a week or a month, or a per-purchase limit and a count")
		}
		if len(totals) > 0 && p.PerPurchase > totals[0].Limit {
			return bad("a per-purchase limit over its total")
		}
	case PurchaseAsksAbove:
		if p.AloneUpTo == 0 {
			return bad("asking above a figure names the figure it buys alone up to")
		}
		if len(totals) == 0 && p.PerHour == 0 && p.PerDayCount == 0 {
			return bad("buying alone needs a total over a day, a week or a month, or a count")
		}
		if len(totals) > 0 && p.AloneUpTo > totals[0].Limit {
			return bad("the figure it buys alone up to is over its total")
		}
		if p.PerPurchase > 0 && p.PerPurchase < p.AloneUpTo {
			return bad("a per-purchase limit is at least the figure it buys alone up to")
		}
	default:
		return bad(fmt.Sprintf("mode %q", p.Mode))
	}
	if r := p.PriceRule; r != nil && (r.UpTo <= 0 || len(r.For) == 0 || len(r.For) > MaxPriceRuleFor) {
		return bad("a price rule names an amount and what it's for")
	}
	if a := p.DeliverTo; a != nil {
		if why := addressProblem(*a, "delivery address"); why != "" {
			return bad(why)
		}
	}
	if len(p.DeliverAlso) > 0 {
		if p.DeliverTo == nil {
			return bad("its other delivery addresses go beside a delivery address")
		}
		if len(p.DeliverAlso) > MaxDeliverAlso {
			return bad(fmt.Sprintf("at most %d delivery addresses in all", MaxDeliverAlso+1))
		}
		seen := []DeliveryAddress{*p.DeliverTo}
		for _, a := range p.DeliverAlso {
			if why := addressProblem(a, "delivery address"); why != "" {
				return bad(why)
			}
			if slices.Contains(seen, a) {
				return bad("each delivery address once")
			}
			seen = append(seen, a)
		}
	}
	if why := ShopsProblem(p.Shops); why != "" {
		return bad(why)
	}
	if b := p.Buyer; b != nil {
		if strings.TrimSpace(b.Name) == "" || !plainField(b.Name) {
			return bad(fmt.Sprintf("its buyer's name is one line of 1 to %d characters", MaxAddressField))
		}
		if len(b.Email) > 254 || !plainField(b.Email) || !emailPattern.MatchString(b.Email) {
			return bad("its buyer's email is one address")
		}
		if b.Phone != "" && !phonePattern.MatchString(b.Phone) {
			return bad("its buyer's phone starts with + and the country code")
		}
	}
	for i, w := range p.Ways {
		if !slices.Contains(PurchaseWays, w) {
			return bad(fmt.Sprintf("way %q isn't one of %s", w, strings.Join(PurchaseWays, ", ")))
		}
		if slices.Contains(p.Ways[:i], w) {
			return bad("each way once")
		}
	}
	if i := p.Invoice; i != nil {
		if strings.TrimSpace(i.Name) == "" || !plainField(i.Name) {
			return bad(fmt.Sprintf("its invoice's name is one line of 1 to %d characters", MaxAddressField))
		}
		if why := addressProblem(i.Address, "invoice address"); why != "" {
			return bad(why)
		}
		if i.VATNumber != "" && !vatPattern.MatchString(i.VATNumber) {
			return bad("its VAT number is its country's letters, then its digits")
		}
	}
	switch {
	case p.As != "" && p.As != BuysAsPerson && p.As != BuysAsBusiness:
		return bad(fmt.Sprintf("it buys as %q or %q", BuysAsPerson, BuysAsBusiness))
	case p.As == BuysAsBusiness && p.Invoice == nil:
		return bad("a business's purchases have the invoice that names it")
	}
	return nil
}

// Addresses is every address a rule's purchases may be delivered to, its
// DeliverTo first; none when it has no DeliverTo.
func (p *PurchaseRule) Addresses() []DeliveryAddress {
	if p == nil || p.DeliverTo == nil {
		return nil
	}
	return append([]DeliveryAddress{*p.DeliverTo}, p.DeliverAlso...)
}

// purchaseWidenings says how next's purchase rules widen cur's, per
// action: a rule where there was none, asking turned into buying within
// limits, a limit raised or removed, a category or a price rule added or
// raised, or another currency. A total or a count past which it asked gives
// nothing by going where every purchase asks; one past which it was refused
// does, since a yes can go past it then.
func purchaseWidenings(cur, next []Grant) []phrase {
	was := map[string]*PurchaseRule{}
	for _, g := range cur {
		if g.Purchase != nil {
			was[g.Action] = g.Purchase
		}
	}
	var out []phrase
	for _, g := range next {
		n := g.Purchase
		if n == nil {
			continue
		}
		w := was[g.Action]
		if w == nil {
			out = append(out, phrase{"Lets %s buy", []any{g.Action}})
			continue
		}
		if w.Mode == PurchaseAskEachTime && n.Mode != PurchaseAskEachTime {
			out = append(out, phrase{"Lets %s buy within its limits without asking you", []any{g.Action}})
		}
		// Inside a total alone, before and after, a purchase goes as far as the total does: that one's line says it.
		// Held to its shops no more, it buys by itself at others too.
		anywhere := w.Mode != PurchaseAskEachTime && n.Mode != PurchaseAskEachTime && len(w.Shops) > 0 && len(n.Shops) == 0
		if anywhere || w.Mode == PurchaseAsksAbove && (n.AloneUpTo > w.AloneUpTo && (w.AloneInTotal() == nil || n.AloneInTotal() == nil) || n.Mode == PurchaseWithinLimits) {
			out = append(out, phrase{"Raises what %s buys without asking you", []any{g.Action}})
		}
		// A total or a count that refused, and now asks, is no longer a ceiling.
		if w.Mode != PurchaseAsksAbove && n.Mode == PurchaseAsksAbove && (len(w.Totals()) > 0 || w.PerHour > 0 || w.PerDayCount > 0) {
			out = append(out, phrase{"Lets %s ask you past its limits, where it was refused", []any{g.Action}})
		}
		if n.Currency != w.Currency {
			out = append(out, phrase{"Lets %s buy in %s", []any{g.Action, n.Currency}})
		}
		onlyAsked := w.Mode == PurchaseAsksAbove && n.Mode == PurchaseAskEachTime
		for i, l := range []struct {
			name     string
			was, now int64
		}{
			{"per purchase", w.PerPurchase, n.PerPurchase}, // refused in every mode
			{"a day", w.PerDay, n.PerDay},
			{"in 7 days", w.PerWeek, n.PerWeek},
			{"in 30 days", w.PerMonth, n.PerMonth},
			{"purchases an hour", int64(w.PerHour), int64(n.PerHour)},
			{"purchases a day", int64(w.PerDayCount), int64(n.PerDayCount)},
		} {
			if l.was > 0 && (l.now == 0 || l.now > l.was) && (i == 0 || !onlyAsked) {
				out = append(out, phrase{"Raises %s's limit " + l.name, []any{g.Action}})
			}
		}
		for _, c := range n.Categories {
			if !slices.Contains(w.Categories, c) {
				out = append(out, phrase{"Lets %s buy in %s", []any{g.Action, c}})
			}
		}
		switch {
		case n.PriceRule == nil:
		case w.PriceRule == nil || n.PriceRule.UpTo > w.PriceRule.UpTo:
			out = append(out, phrase{"Lets %s's purchases go up to %d more than shown", []any{g.Action, n.PriceRule.UpTo}})
		default:
			for _, f := range n.PriceRule.For {
				if !slices.Contains(w.PriceRule.For, f) {
					out = append(out, phrase{"Lets %s's purchases go up for %s", []any{g.Action, f}})
				}
			}
		}
		// A way to pay the Card didn't allow is a change the owner signs, said in the way's own words, never its id.
		for _, way := range n.Ways {
			if !slices.Contains(w.Ways, way) {
				out = append(out, wayPhrase(g.Action, way))
			}
		}
		// Goods sent somewhere new is a change the owner signs, as a limit is.
		for _, a := range n.Addresses() {
			if !slices.Contains(w.Addresses(), a) {
				out = append(out, phrase{"Delivers %s's purchases to a new address", []any{g.Action}})
				break
			}
		}
		// So is a shop their address may go to. One that a shop they signed covers is no other shop.
		for _, shop := range n.Shops {
			if !contract.OnSites(shop, w.Shops) {
				out = append(out, phrase{"Sends %s's delivery address to a new shop: %s", []any{g.Action, shop}})
			}
		}
		// Who orders are for and what invoices say are the owner's to sign,
		// as an address is: any change is listed, never only a widening.
		if n.Buyer != nil && (w.Buyer == nil || *n.Buyer != *w.Buyer) {
			out = append(out, phrase{"Changes who %s's orders are in the name of", []any{g.Action}})
		}
		// Whom it buys as decides whose invoice it is, so it's listed as one.
		if (n.Invoice != nil && (w.Invoice == nil || *n.Invoice != *w.Invoice)) || n.As != w.As {
			out = append(out, phrase{"Changes what %s's invoices say", []any{g.Action}})
		}
	}
	return out
}

// wayPhrase is the Card's line for a way to pay it now allows, in the words
// the person chose it by (design/payment-way-chosen-words.md, frame 1).
// Ways are checked when the Card is read, so another word never reaches here;
// if one did, it's said as the shop's page, the way that asks the most of the
// person, never a stronger one.
func wayPhrase(action, way string) phrase {
	switch way {
	case WayShopSystem:
		return phrase{"Lets %s pay a new way: a payment card made just for this order, through the shop's own system", []any{action}}
	case WayCardOnPage:
		return phrase{"Lets %s pay a new way: a payment card made just for this order, on the shop's page", []any{action}}
	case WayChromeReady:
		return phrase{"Lets %s pay a new way: ready in your Chrome, and you pay with your own card", []any{action}}
	default:
		return phrase{"Lets %s pay a new way: the shop's page, opened for you to pay yourself", []any{action}}
	}
}

// PurchaseTerms are a buying grant's signed purchase rule read as Card
// terms, so a purchase is drawn on the Card's own ledger: the per-purchase
// figure is the grant's per-call amount, the day's amount a total of the
// grant's own calls over the Card's calendar day, and the counts totals of
// its own calls (Quantity.Actions), never the Card's other calls. Counts are
// of attempts, so an approval that lapsed unused still counts, as the
// purchase ledger counts it. A figure the rule doesn't set maps to no term. A
// week's and a month's total are kept by the purchases alone (purchase.Store),
// under the Card's lock.
// amount is the parameter the decision's request carries the checkout's
// most it can charge in, set by KIFF, never by the agent. The terms are
// read, never signed: WithPurchaseTerms adds them beside the Card's own.
func PurchaseTerms(g Grant, amount string) ([]PerActionLimit, []Aggregate) {
	p := g.Purchase
	if p == nil {
		return nil, nil
	}
	own := []string{g.Action}
	var per []PerActionLimit
	var totals []Aggregate
	if p.PerPurchase > 0 {
		per = append(per, PerActionLimit{Quantity: Quantity{Kind: KindSum, Parameter: amount}, Max: p.PerPurchase})
	}
	if p.Mode == PurchaseAsksAbove {
		return per, nil // past the rest it asks, and a term read here is a refusal
	}
	if p.PerDay > 0 {
		totals = append(totals, Aggregate{Quantity: Quantity{Kind: KindSum, Parameter: amount, Actions: own}, Limit: p.PerDay, Window: WindowCalendarDay, Measure: MeasureAttempts})
	}
	if p.PerDayCount > 0 {
		totals = append(totals, Aggregate{Quantity: Quantity{Kind: KindCount, Actions: own}, Limit: int64(p.PerDayCount), Window: WindowCalendarDay, Measure: MeasureAttempts})
	}
	if p.PerHour > 0 {
		totals = append(totals, Aggregate{Quantity: Quantity{Kind: KindCount, Actions: own}, Limit: int64(p.PerHour), Window: WindowRollingHour, Measure: MeasureAttempts})
	}
	return per, totals
}

// WithPurchaseTerms is m with each buying grant's PurchaseTerms added beside
// the Card's own terms, never in their place: a Card that holds both keeps
// the tighter of each, as every term on a Card applies. m itself is
// untouched.
func WithPurchaseTerms(m Mandate, amount string) Mandate {
	out := m
	out.Grants = slices.Clone(m.Grants)
	out.Aggregates = slices.Clone(m.Aggregates)
	for i, g := range out.Grants {
		per, totals := PurchaseTerms(g, amount)
		if len(per) > 0 {
			out.Grants[i].PerAction = append(slices.Clone(g.PerAction), per...)
		}
		out.Aggregates = append(out.Aggregates, totals...)
	}
	return out
}

// PurchaseAmountParam is the parameter a purchase's amount is drawn under
// when its rule is read as Card terms: KIFF's, set from the purchase's case
// (Request.PurchaseAmount), and never the agent's, whose own value under
// this name is replaced.
const PurchaseAmountParam = "kiff.purchase_max"

// purchaseTermsFor is ms and req for a purchase drawn on the Card's own
// ledger: req carries KIFF's amount under PurchaseAmountParam, and each Card
// whose grant for the action buys in the purchase's currency reads its rule
// as terms (WithPurchaseTerms); one in another currency, or a purchase with
// no amount or no currency, allows it nothing. A breach of a term read here
// is refused on any Card (Request.purchaseTerm), whatever its OnExceed. A
// request that isn't a purchase (Request.Purchase) is as it came.
func purchaseTermsFor(ms []Mandate, req Request) ([]Mandate, Request) {
	if !req.Purchase {
		return ms, req
	}
	// KIFF's amount, replacing any value the agent put under its name. A
	// case with no amount can't be counted, never as 0: the agent's value is
	// dropped and the amount is uncountable, so every buying grant's figure refuses it. One with no
	// currency matches no rule's (each names one), so it is refused below.
	params := maps.Clone(req.Parameters)
	if params == nil {
		params = map[string]int64{}
	}
	counted := req.PurchaseAmount > 0
	if counted {
		params[PurchaseAmountParam] = req.PurchaseAmount
	} else {
		delete(params, PurchaseAmountParam)
		uncountable := maps.Clone(req.Uncountable)
		if uncountable == nil {
			uncountable = map[string]bool{}
		}
		uncountable[PurchaseAmountParam] = true
		req.Uncountable = uncountable
	}
	req.Parameters = params
	out := make([]Mandate, len(ms))
	for i, m := range ms {
		out[i] = m
		for _, g := range m.Grants {
			if g.Action != req.Action || g.Purchase == nil {
				continue
			}
			if counted && strings.EqualFold(g.Purchase.Currency, req.PurchaseCurrency) {
				out[i] = WithPurchaseTerms(m, PurchaseAmountParam)
			} else {
				// A purchase in another currency than the rule's, or with
				// no amount, is outside the Card, never summed into its
				// totals: any amount is over a per-call figure of 0, and
				// none is uncountable.
				out[i] = withNothingAllowed(m, g.Action)
			}
			// The terms read here are the rule's own: a purchase past one
			// is refused on any Card, never held (purchaseTerm). The Card's
			// own terms and its owner's asks keep its on_exceed.
			if req.purchaseTerms == nil {
				req.purchaseTerms = map[string]bool{}
			}
			for _, k := range ruleTerms(m, counted && strings.EqualFold(g.Purchase.Currency, req.PurchaseCurrency)) {
				req.purchaseTerms[m.ID+"\x00"+k] = true
			}
			break
		}
	}
	return out, req
}

// ruleTerms is the keys (termKey) of the terms purchaseTermsFor read onto
// m from its purchase rules: each buying grant's PurchaseTerms when the
// purchase counts in its rule's currency, else the per-call figure of 0 on
// the action (withNothingAllowed). A term of m's own is never taken for one
// of these unless it is the same figure on the same count, in the same
// window.
func ruleTerms(m Mandate, inCurrency bool) []string {
	var out []string
	if !inCurrency {
		return []string{perKey(PerActionLimit{Quantity: Quantity{Kind: KindSum, Parameter: PurchaseAmountParam}, Max: 0})}
	}
	for _, g := range m.Grants {
		per, totals := PurchaseTerms(g, PurchaseAmountParam)
		for _, p := range per {
			out = append(out, perKey(p))
		}
		for _, a := range totals {
			out = append(out, aggKey(a))
		}
	}
	return out
}

// A term's key as a breach of it names it: its quantity, and for a total
// its window, figure and what it counts (Breach.Window, Limit, Measure).
func perKey(p PerActionLimit) string { return termKey(p.Quantity, "", p.Max, "") }
func aggKey(a Aggregate) string {
	return termKey(a.Quantity, a.Window, a.Limit, fmt.Sprint(a.EffectiveMeasure()))
}
func termKey(q Quantity, w Window, limit int64, measure string) string {
	return fmt.Sprintf("%s\x00%s\x00%d\x00%s", q.Key(), w, limit, measure)
}

// purchaseTerm says whether b is a breach of a term purchaseTermsFor read
// from the purchase rule of b's Card: past the rule, which no Card holds
// for its owner and no approval waives.
func (r Request) purchaseTerm(b Breach) bool {
	measure := ""
	if b.Outcome == OutcomeLimitReached {
		measure = fmt.Sprint(b.Measure)
	}
	return r.purchaseTerms[b.MandateID+"\x00"+termKey(b.Quantity, b.Window, b.Limit, measure)]
}

// withNothingAllowed is m with action's grant allowing no purchase amount
// at all (a per-call figure of 0 on KIFF's amount), so the call is outside
// the Card and its OnExceed decides it.
func withNothingAllowed(m Mandate, action string) Mandate {
	out := m
	out.Grants = slices.Clone(m.Grants)
	for i, g := range out.Grants {
		if g.Action == action {
			out.Grants[i].PerAction = append(slices.Clone(g.PerAction),
				PerActionLimit{Quantity: Quantity{Kind: KindSum, Parameter: PurchaseAmountParam}, Max: 0})
		}
	}
	return out
}
