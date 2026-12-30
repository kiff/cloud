// Package cardwords says a Card's terms in the owner's words, the lines the
// tafs apps show before the owner confirms: "Refund
// a payment: up to €40 each", "€300 in total a day", "20 calls a day"; on a
// Card that holds for the owner, each limit says it asks ("20 calls a day,
// then it asks you"). KIFF writes them, so every app shows the same words and
// none keeps its own copy. Each is in the reader's language (internal/words,
// its Cards block); a tool's title and an action in words stay as they are.
//
// The wording is the one the iOS app used (DraftCard.lines): each action by
// its tool's title, never its name; where two read alike, each adds its
// action in words; an amount in the unit KIFF declares for it, or a bare
// number that says it has no currency, never a guessed one.
package cardwords

import (
	"fmt"
	"github.com/kiff/cloud/contract"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/kiff/cloud/api/internal/currency"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// PerAction is one per-action limit of a grant, as a Card's view shows it.
type PerAction struct {
	Quantity string
	Max      int64
	Unit     string
	Scale    int
}

// Grant is one action a Card allows, with its tool's title when it has one.
type Grant struct {
	Action    string
	Title     string
	PerAction []PerAction
	// Opens are the categories the grant opens (K4), and Purchase how a
	// purchase under it is decided: each has its own line after the grant's.
	Opens    []Opening
	Purchase *Purchase
	// Resources is the grant's scope, when it has one: only these values
	// of one parameter. Its line is on the grant's own, after " · ".
	Resources *Resources
	// Kind is the kind the Card signs for the tool (mandate.Grant.Kind),
	// and Class the tool's class in KIFF's tables. A Kind below Class is
	// one the owner lowered: youSaid writes it on its own line.
	Kind  string
	Class string
	// SaidAlone: beside the kind write, the owner said that nobody else sees what the tool does (mandate.Grant.SaidOf), and
	// SaidStands that the tool is still the one they said it of. SaidStands isn't one of the Card's terms: KIFF sets it as it draws.
	SaidAlone, SaidStands bool
	// Amount is the argument the tool carries its money amount under
	// (gateway.tools.amount_arg), or "": a cap bounds the money only on it.
	Amount string
	// EveryCallAsks: KIFF's served gate on the grant asks the owner before
	// every one of its calls. A lowered kind's line then says it asks each
	// time, never that it runs on its own. It isn't one of the Card's terms:
	// KIFF sets it from the gate when it writes the lines.
	EveryCallAsks bool
	// Runs: KIFF's served gate says that every one of the grant's calls goes
	// ahead within the Card's limits, and none asks. False where it doesn't, or
	// where KIFF served none. Set as EveryCallAsks is.
	Runs bool
	// HomeBeside: on a Card that refuses past its limits, another Card read
	// beside it comes home for this grant's calls (mandate.HomeBeside), so
	// KIFF's ask on them is held for the owner, never refused: its openings
	// say the call asks, never that it is refused. It isn't one of the Card's
	// terms: KIFF sets it from the Cards beside when it writes the lines.
	HomeBeside bool
}

// Resources is a grant's scope: the one parameter it names, and every value
// it allows, in the Card's order. The owner signs for exactly these, so each
// is shown in full, never cut, summarised or prettified.
type Resources struct {
	Parameter string
	Values    []string
}

// Opening is a category a grant opens: its class (mandate.ClassMoney,
// ClassDelete, ClassIrreversible), and only when Argument is Value when it
// names one.
type Opening struct {
	Class, Argument, Value string
	// Sites are, for a step that goes by itself on a page (contract.ClassArgStep), the sites its connection's yes names. It isn't one
	// of the Card's terms: KIFF reads it as it draws. With none read, as once that connection is gone, the opening is said by its
	// class and its value, as any other.
	Sites []string
	// Unproved: the grant's tool is irreversible because no review proves
	// what its write does (gateway.tools.class_unproved). Its irreversible
	// opening reads OpensUnproved. It isn't one of the Card's terms: KIFF
	// sets it from the account's tools when it shows the Card.
	Unproved bool
	// SaidRead: the grant's kind is a read the person said, below its
	// tool's class, and this opening is what lets that read run on its own
	// within the Card's count (handlers.classInto). Its irreversible opening
	// reads OpensSaidRead, why it's there. KIFF sets it from the grant when
	// it writes the lines: it isn't one of the Card's terms.
	SaidRead bool
	// Count is the Card's count phrase ("50 calls a day") a SaidRead
	// opening names: the count that answers its calls (countsCalls).
	Count string
	// EachAsks: KIFF asks the owner before every call this opening lets
	// through, whatever the Card counts. It's the grant's served gate
	// (asks, for all its calls) in this opening's class, so the line says
	// what KIFF does from the one source the apps draw too: "May move
	// money · Each call asks you first". A gate that runs within limits
	// draws nothing. It isn't one of the Card's terms: KIFF sets it from
	// the gate when it writes the lines.
	EachAsks bool
	// AccessAsks: KIFF asks the owner before a call this opening lets
	// through only where it would give someone access (the grant's gate
	// asks, with gate_why access), so the line says so: "May share data ·
	// A call that would give someone access asks you first". Like EachAsks,
	// it is the served gate's, not one of the Card's terms.
	AccessAsks bool
	// Refused: the Card refuses past its limits (OnExceed not owner) and no
	// Card beside it comes home for the call (Grant.HomeBeside). KIFF's ask
	// on a call is then a breach that Card refuses (mandate's refuses), so
	// the call never reaches the owner, and EachAsks and AccessAsks say it is
	// refused instead: "Each call is refused".
	Refused bool
}

// Purchase is a grant's purchase rule as the owner reads it, amounts in
// Currency's minor units.
type Purchase struct {
	Mode                 string
	Currency             string
	PerPurchase, PerDay  int64
	PerHour, PerDayCount int64
	PerWeek, PerMonth    int64
	AloneUpTo            int64
	Categories           []string
	PriceUpTo            int64
	PriceFor             []string
	// DeliverTo is the rule's delivery address, one line as the owner gave
	// it (AddressLine); empty when the rule has none.
	DeliverTo string
	// Shops are the hosts of the shops the rule names (mandate.PurchaseRule.Shops); none when it names none.
	Shops []string
	// Buyer is who the rule's orders are in the name of and Invoice what its
	// invoices say, each one line as typed (BuyerLine, InvoiceLine); empty
	// when the rule has none.
	Buyer, Invoice string
	// FillsIn: the Card holds the tool that fills in and clicks on the shop's pages under this purchase's yes
	// (mandate.Grant.FillsIn).
	FillsIn bool
	// Ways are the ways the rule lets a purchase be paid, in the owner's
	// order (mandate.PurchaseWays' names); empty when it names none.
	Ways []string
	// Zone is where its day begins and ends, as its Card's (Card.Zone).
	Zone *time.Location
	// Bought is what its totals and counts begin with, on a Card that waits for its yes; nil on one in force.
	Bought *Bought
}

// Bought is what a Card that buys has bought by the time of its yes, over each of its times.
type Bought struct{ Day, Week, Month, InHour, InDay int64 }

// AddressesLine is every address a rule delivers to, each an AddressLine,
// joined by " | ".
func AddressesLine(lines []string) string { return strings.Join(lines, " | ") }

// BuyerLine is a rule's buyer on one line, as typed: name, email, phone.
func BuyerLine(name, email, phone string) string {
	return AddressLine(name, email, "", "", "", phone, "")
}

// InvoiceLine is what a rule's invoices say on one line, as typed: the name,
// the address (AddressLine) and the VAT number.
func InvoiceLine(name, address, vat string) string {
	var parts []string
	for _, p := range []string{name, address, vat} {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, ", ")
}

// AddressLine is a delivery address on one line, as typed, never
// translated: its parts joined by ", ", the postal code before the city,
// and the country's code last. Control characters and runs of spaces go.
func AddressLine(name, line1, line2, postal, city, region, country string) string {
	clean := func(s string) string {
		return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f || r == ' ' || r == '\u00a0' }), " ")
	}
	var parts []string
	for _, p := range []string{name, line1, line2, strings.TrimSpace(clean(postal) + " " + clean(city)), region, country} {
		if c := clean(p); c != "" {
			parts = append(parts, c)
		}
	}
	return strings.Join(parts, ", ")
}

// Aggregate is one of a Card's totals.
type Aggregate struct {
	Quantity string
	Limit    int64
	Window   string
	Unit     string
	Scale    int
	// Per is the parameter a per-item total counts each value of apart
	// ("invoice"): its line ends "for each invoice". Empty for one total.
	Per string
	// Actions, when set, are the only actions whose calls the total counts
	// (mandate.Quantity.Actions): its line starts with their names
	// ("Refund: 3 calls a day"). Empty counts every call of the Card.
	Actions []string
	// Origin "guard" is KIFF's safety ceiling: enforced, and said once in
	// words with no figure (KiffStopAsks, KiffStopRefused), never drawn as a
	// count, since no call count is shown and it isn't the owner's limit.
	// Anything else is the owner's.
	Origin string
	// Room: extra room was granted on this total (mandate.RoomGrant), so
	// its ceiling may be above Limit. Any grant counts, expired or not:
	// a count of 0 with room never reads as refusing every call.
	Room bool
	// Begins is what the total begins with, on a Card that waits for its yes; nil on one in force.
	Begins *Begins
}

// Begins is what a total begins with (mandate.Beginning): what it has counted already, how many of its calls it can't count, what
// one with no time in it had counted before a gap, and the time of the yes.
type Begins struct {
	Used, Earlier  int64
	Calls, Unknown int
	At             time.Time
}

// lines are what a total that begins so tells its person, each a line under its own.
func (b *Begins) lines(a Aggregate, zone *time.Location, asks bool, w *words.Words) (out []string) {
	if b == nil {
		return nil
	}
	of := func(n int64) string {
		if IsSum(a.Quantity) {
			return Money(n, a.Unit, a.Scale, w)
		}
		return strconv.FormatInt(n, 10)
	}
	if b.Used > 0 {
		out = append(out, w.AlreadyCounted(of(b.Used), of(a.Limit), b.Used < a.Limit, asks))
	}
	switch {
	case b.Unknown > 0 && b.Calls > 0:
		out = append(out, w.CallsNotCounted(b.Unknown))
	case b.Unknown > 0:
		if zone == nil {
			zone = time.UTC
		}
		at := b.At.In(zone).Format("15:04")
		if a.Window != string(mandate.WindowCalendarDay) && a.Window != string(mandate.WindowRollingHour) {
			at = w.DateTimeIn(b.At, zone)
		}
		out = append(out, w.CountsFrom(at))
	}
	if b.Earlier > 0 && b.Used == 0 {
		out = append(out, w.CountsFromNow(of(b.Earlier)))
	}
	return out
}

// allCalls says whether a counts every call of the Card: for no item and no
// actions (mandate.Quantity.AllCalls).
func (a Aggregate) allCalls() bool { return a.Per == "" && len(a.Actions) == 0 }

// callsOf says whether a counts every call of action: for no item, and
// every call of the Card or one of the actions it lists
// (mandate.Quantity.CallsOf).
func (a Aggregate) callsOf(action string) bool {
	return a.Per == "" && (len(a.Actions) == 0 || slices.ContainsFunc(a.Actions, func(x string) bool { return strings.EqualFold(x, action) }))
}

// Card is a Card's terms, as the owner reads them.
type Card struct {
	Grants     []Grant
	Aggregates []Aggregate
	// OnExceed is what happens past a limit: mandate.OnExceedOwner holds
	// the call for the owner, so its lines say it asks; anything else
	// refuses it, and its lines read as bare limits.
	OnExceed string
	// HoldFor is how long a call held for the owner waits for their answer
	// before it is refused (mandate.Mandate.HoldExpiry), which a Card that
	// asks says. Zero is a Card with none written on it
	// (mandate.UnsaidHoldExpiry).
	HoldFor time.Duration
	// Together is whether its owner reads it among other Cards, or among rules: then each total of all its calls starts with
	// the tools it counts, as one of some of them does. "€410 in total a day" on two Cards would read as one €410 for both.
	Together bool
	// Zone is where a calendar day of the Card's begins and ends (mandate.Mandate.Loc), which each limit counted by one says.
	// Nil is a Card whose place isn't known here, and says none.
	Zone *time.Location
}

// DayIn is what a limit counted by a calendar day in zone says after it (", Paris time"), "" for any other window.
func DayIn(window string, zone *time.Location, w *words.Words) string {
	if zone == nil || window != string(mandate.WindowCalendarDay) {
		return ""
	}
	return w.ListSep + w.ZoneTime(zone)
}

// IsSum reports whether quantity adds an amount up ("sum(amount)"), not a count.
func IsSum(quantity string) bool { return strings.HasPrefix(strings.ToLower(quantity), "sum(") }

// Alike is the names, lowercased, that more than one of grants' actions
// reads as: those add their action in words, so two tools never read the
// same. One action on two Cards read together is one tool, and reads as
// itself.
func Alike(grants []Grant) map[string]bool {
	seen, twice := map[string]string{}, map[string]bool{}
	for _, g := range grants {
		n := strings.ToLower(Name(g.Action, g.Title))
		if a, ok := seen[n]; ok && a != g.Action {
			twice[n] = true
		}
		seen[n] = g.Action
	}
	return twice
}

// RefusesEveryCall reports whether c refuses each of its calls: it refuses
// past its limits (it doesn't hold for the owner) and one of the owner's
// counts of every call is 0 with no extra room granted on it. KIFF's own
// ceiling (a guard) is never it, and neither is a count for some actions,
// which refuses only theirs (its line says so).
func RefusesEveryCall(c Card) bool {
	if c.OnExceed == mandate.OnExceedOwner {
		return false
	}
	for _, a := range c.Aggregates {
		if a.Origin != string(mandate.OriginGuard) && !IsSum(a.Quantity) && a.Limit == 0 && a.allCalls() && !a.Room {
			return true
		}
	}
	return false
}

// Lines is a Card's lines, where a grant whose name is in alike (from every
// Card the owner reads together) adds its action in words. A total in a
// window KIFF doesn't have is an error, never a guessed line: the owner
// signs these words. They are in w's language.
func Lines(c Card, alike map[string]bool, w *words.Words) ([]string, error) {
	said, err := Say(c, alike, w)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(said))
	for i, l := range said {
		out[i] = l.Words
	}
	return out, nil
}

// Said is one of a Card's lines.
type Said struct {
	Words string
	// ByKind is whether the lines by kind (cardlines) say it already: a
	// tool's bare name, what an opening opens for every call, and that each
	// call asks or is refused. Every other line is a term they don't hold,
	// so one nobody thought of is said twice rather than never.
	ByKind bool
	// Action is the tool it's about, "" for the whole Card.
	Action string
	// Counts are the tools whose calls a total counts; none for a line that isn't one.
	Counts []string
	// Total is which of the Card's totals the line is of its own, from 1 in their order; 0 for every other line.
	Total int
	// Figure is whether it says a cap or a total of its owner's, and Money whether it says, of tools it names, how much
	// money: neither a count of calls nor another number a call carries.
	Figure, Money bool
	// AsksPast is whether its words say that what's past its figure asks its owner first, whatever goes ahead within it.
	AsksPast bool
	// Folded is whether it may stand under Details before a yes: KIFF's own stop, where a limit of its owner's stands beside it.
	Folded bool
	// Ceiling is whether it's there for KIFF's own stop alone: the stop, and how long a question waits. Neither says by itself that a
	// rule of the person's asks.
	Ceiling bool
	// Terms are the line's own, where it says several (PurchaseTerms): Words is exactly their join.
	Terms []Term
}

// Say is Lines, each with what it's about.
func Say(c Card, alike map[string]bool, w *words.Words) ([]Said, error) {
	out := make([]Said, 0, len(c.Grants)+len(c.Aggregates))
	byKind := func(line string) { out = append(out, Said{Words: line, ByKind: true}) }
	term := func(line, action string) { out = append(out, Said{Words: line, Action: action}) }
	// A Card that refuses every call names its grants and says so once: a
	// figure, a total or "May move money" would read as a call it lets
	// through (b-tc-money-closed-card-line).
	if RefusesEveryCall(c) {
		for _, a := range c.Aggregates {
			if !KnownWindow(a.Window) {
				return nil, fmt.Errorf("a total in window %q, which KIFF doesn't have", a.Window)
			}
		}
		for _, g := range c.Grants {
			name := Name(g.Action, g.Title)
			if alike[strings.ToLower(name)] {
				name += " · " + ToolWords(g.Action)
			}
			byKind(name)
		}
		byKind(w.EachCallRefused)
		return out, nil
	}
	// Past a limit, a Card that holds for the owner asks them, and any other
	// Card refuses: each figure says which, since a bare limit leaves the
	// owner to guess what happens past it. more is said after a grant's
	// caps, then after a total.
	asks := c.OnExceed == mandate.OnExceedOwner
	more, then := w.MoreRefused, w.ThenRefused
	if asks {
		more, then = w.MoreAsksFirst, w.ThenAsks
	}
	for _, g := range c.Grants {
		name := Name(g.Action, g.Title)
		// On a grant that opens money, a cap on a number that isn't the
		// call's amount (Grant.Amount) bounds that number, not the money: it
		// names what it caps and never says "more asks first", since KIFF
		// asks on each such call whatever it carries.
		money := slices.ContainsFunc(g.Opens, func(o Opening) bool { return o.Class == mandate.ClassMoney })
		caps := make([]string, 0, len(g.PerAction))
		var side []string
		ofMoney := false
		for _, p := range g.PerAction {
			switch {
			case IsSum(p.Quantity) && money && (g.Amount == "" || !strings.EqualFold(sumParameter(p.Quantity), g.Amount)):
				side = append(side, Escaped(sumParameter(p.Quantity))+" "+w.UpToEach(Money(p.Max, p.Unit, p.Scale, w)))
			case IsSum(p.Quantity):
				ofMoney = money
				caps = append(caps, w.UpToEach(Money(p.Max, p.Unit, p.Scale, w)))
			default:
				caps = append(caps, w.UpToEach(strconv.FormatInt(p.Max, 10)))
			}
		}
		action := name
		if alike[strings.ToLower(name)] {
			action = name + " · " + ToolWords(g.Action)
		}
		// Beside a cap on the amount, the side caps go before "more asks
		// first": KIFF asks past either and runs alone only within both.
		// Alone, they say no more than what they cap.
		switch {
		case len(caps) > 0:
			action = labelled(action, strings.Join(append(caps, side...), w.ListSep), w) + more
		case len(side) > 0:
			action = labelled(action, strings.Join(side, w.ListSep), w)
		}
		if g.Resources != nil {
			line, err := resourcesLine(*g.Resources, w)
			if err != nil {
				return nil, err
			}
			action += " · " + line
		}
		phone, notice, isPhone := phoneLines(c, g, w)
		switch {
		case isPhone:
			term(phone, g.Action)
		case len(caps) > 0 || len(side) > 0 || g.Resources != nil:
			out = append(out, Said{Words: action, Action: g.Action, Figure: len(caps) > 0 || len(side) > 0, Money: ofMoney, AsksPast: asks && len(caps) > 0})
		default:
			byKind(action)
		}
		if notice != "" {
			term(notice, g.Action)
		}
		line, err := youSaid(g, name, c, w)
		if err != nil {
			return nil, err
		}
		if line != "" {
			term(line, g.Action)
		}
		if g.SaidAlone && g.SaidStands && runsOnItsOwn(g, c) {
			term(w.SumAsks(), g.Action) // their word is of the tool, and what a call carries decides that call
		}
		for _, o := range g.Opens {
			if g.lookByMark() {
				break // it opens nothing: its line says what goes, and what asks
			}
			// Where the Card already says each call asks (a count of 0) or
			// the grant's own line does (a kind the owner lowered that asks
			// each time), its opening doesn't say it twice.
			if eachCallAsks(c, g.Action) || (line != "" && !runsOnItsOwn(g, c)) {
				o.EachAsks, o.AccessAsks = false, false
			}
			o.Refused = c.OnExceed != mandate.OnExceedOwner && !g.HomeBeside
			// An opening the person's read needs reads why it's there.
			o.SaidRead = g.Kind == mandate.ClassRead && Lowered(g.Kind, g.Class)
			if o.SaidRead {
				o.Count = callsCount(c, g.Action, w)
			}
			line, err := openingLine(o, w)
			if err != nil {
				return nil, err
			}
			if o.Argument != "" || o.SaidRead {
				term(line, g.Action)
			} else {
				byKind(line)
			}
		}
		if g.Purchase != nil {
			terms, err := PurchaseTerms(*g.Purchase, w)
			if err != nil {
				return nil, err
			}
			out = append(out, Said{Words: joined(terms), Action: g.Action, Terms: terms, AsksPast: g.Purchase.Mode == mandate.PurchaseAsksAbove})
		}
	}
	guarded := false
	begins := func(a Aggregate, counts []string) {
		for _, line := range a.Begins.lines(a, c.Zone, asks, w) {
			out = append(out, Said{Words: line, Counts: counts})
		}
	}
	for i, a := range c.Aggregates {
		if !KnownWindow(a.Window) {
			return nil, fmt.Errorf("a total in window %q, which KIFF doesn't have", a.Window)
		}
		if a.Origin == string(mandate.OriginGuard) {
			// KIFF's safety ceiling, validated as its own (a count a calendar
			// day, for no item): enforced as any count, but never drawn as a
			// count. The Card says it once, in words with no figure, after
			// its limits (KiffStop*, below; d-2026-12-09-owner-protect-job,
			// d-2026-12-05-send-words-shown). A call past it is held with
			// KIFF's own reason (OverSafetyCeiling), which says it's KIFF's.
			// "A very large number of times" is true of KIFF's figure
			// (mandate.GuardLimit), never of a guard of 0, which Validate
			// refuses and which would read as one.
			guarded = guarded || a.Limit > 0
			continue
		}
		each := ""
		if a.Per != "" {
			each = " " + EachItem(a.Per, w)
		}
		// A total for some actions starts with their names, so it never
		// reads as a total of every call: "Refund: 3 calls a day".
		of, counts := func(line string) string { return line }, a.Actions
		if len(a.Actions) == 0 {
			counts = make([]string, len(c.Grants))
			for i, g := range c.Grants {
				counts[i] = g.Action
			}
		}
		if len(a.Actions) > 0 {
			names := actionNames(c, a.Actions, alike, w)
			of = func(line string) string { return labelled(names, line, w) }
		}
		total := of
		if len(a.Actions) == 0 && c.Together {
			names := actionNames(c, counts, alike, w)
			total = func(line string) string { return labelled(names, line, w) }
		}
		if IsSum(a.Quantity) {
			line := Money(a.Limit, a.Unit, a.Scale, w) + " " + w.WindowAmount[a.Window] + each + DayIn(a.Window, c.Zone, w) + then
			if sideTotal(c, a) {
				line = Escaped(sumParameter(a.Quantity)) + " " + line
			}
			out = append(out, Said{Words: total(line), Counts: counts, Total: i + 1, Figure: true, Money: !sideTotal(c, a) && (len(a.Actions) > 0 || c.Together), AsksPast: asks})
			begins(a, counts)
			continue
		}
		if a.Limit == 0 && a.Per == "" && (asks || len(a.Actions) > 0 && !a.Room) {
			// A count of 0: each of its calls asks first, or, for some
			// actions on a Card that refuses past its limits, is refused (a
			// count of 0 of every call there makes the whole Card read as
			// refused, RefusesEveryCall).
			said := w.EachCallAsks
			if !asks {
				said = w.EachCallRefused
			}
			byKind(of(said))
			continue
		}
		out = append(out, Said{Words: total(w.CallCount(a.Limit) + " " + w.WindowCount[a.Window] + each + DayIn(a.Window, c.Zone, w) + then), Counts: counts, Total: i + 1, Figure: true, AsksPast: asks})
		begins(a, counts)
		if most, unit, scale, ok := moneyMost(c, a); ok {
			out = append(out, Said{Words: total(w.AtMost(Money(most, unit, scale, w) + " " + w.WindowAmount[a.Window])), Counts: counts})
		}
	}
	// KIFF's own stop, once, with what happens past it on this Card.
	if guarded {
		stop := w.KiffStopRefused
		if asks {
			stop = w.KiffStopAsks
		}
		out = append(out, Said{Words: stop, Ceiling: true, Folded: slices.ContainsFunc(c.Aggregates, func(a Aggregate) bool { return a.Origin != string(mandate.OriginGuard) })})
	}
	// A wait the Card names is said as before; KIFF's default only where a
	// call can ask (mayAsk), so a Card with nothing to pass says no wait.
	if asks && (c.HoldFor > 0 || mayAsk(c)) {
		if line := noAnswer(c.HoldFor, w); line != "" {
			out = append(out, Said{Words: line, Ceiling: true})
		}
	}
	return out, nil
}

// mayAsk says whether some call on c can reach its owner for an answer: a
// cap or a total it can pass, KIFF's own stop among them (said as
// KiffStopAsks, so its wait is said too), or a gate KIFF serves as asking.
// A Card with none of these never asks, so its lines say no wait. A guard
// of 0 isn't one: Validate refuses it, and its line isn't drawn.
func mayAsk(c Card) bool {
	for _, g := range c.Grants {
		if len(g.PerAction) > 0 || g.EveryCallAsks {
			return true
		}
		for _, o := range g.Opens {
			if o.EachAsks || o.AccessAsks {
				return true
			}
		}
	}
	return slices.ContainsFunc(c.Aggregates, func(a Aggregate) bool { return a.Origin != string(mandate.OriginGuard) || a.Limit > 0 })
}

// noAnswer is the line that says how long a call that asks the owner waits
// for their answer before it is refused: the Card's own wait, or KIFF's
// default where it names none (mandate.UnsaidHoldExpiry), so the owner is
// told the wait on every Card that asks. The wait is said in days, else
// hours, else minutes, whichever is whole, and never longer than it is: a
// wait of 90 seconds reads as one minute, so the owner is never told they
// have time they don't.
func noAnswer(d time.Duration, w *words.Words) string {
	if d <= 0 {
		d = mandate.UnsaidHoldExpiry
	}
	switch {
	case d%(24*time.Hour) == 0:
		return w.NoAnswerDays(int64(d / (24 * time.Hour)))
	case d%time.Hour == 0:
		return w.NoAnswerHours(int64(d / time.Hour))
	case d < time.Minute:
		return w.NoAnswerMinutes(1)
	}
	return w.NoAnswerMinutes(int64(d / time.Minute))
}

// sideTotal says whether a, a sum, totals a number that isn't the amount of
// the Card's money grants (Grant.Amount): on a Card that opens money, such a
// total bounds that number, not the money, and names it. Where no money
// grant's amount argument is known, every sum names its parameter, as a cap
// does.
func sideTotal(c Card, a Aggregate) bool {
	param, money := sumParameter(a.Quantity), false
	for _, g := range c.Grants {
		if !slices.ContainsFunc(g.Opens, func(o Opening) bool { return o.Class == mandate.ClassMoney }) {
			continue
		}
		money = true
		if g.Amount != "" && strings.EqualFold(param, g.Amount) {
			return false
		}
	}
	return money
}

// sumParameter is the parameter a "sum(…)" quantity sums, or "".
func sumParameter(quantity string) string {
	q, err := mandate.ParseQuantity(quantity)
	if err != nil || q.Kind != mandate.KindSum {
		return ""
	}
	return q.Parameter
}

// moneyMost is the most money a count of all the Card's calls lets it move in
// the count's window, where the Card caps each money call: the count's limit
// times the largest per-call sum on its tool's amount argument among the
// grants that open money, in that sum's unit and scale. None for a count per item, KIFF's own ceiling (never
// drawn) or a count of 0, with no money grant capped, with caps in more than
// one unit or scale (no one figure says them), or past what a figure holds.
func moneyMost(c Card, a Aggregate) (most int64, unit string, scale int, ok bool) {
	if IsSum(a.Quantity) || a.Per != "" || a.Origin == string(mandate.OriginGuard) || a.Limit <= 0 {
		return 0, "", 0, false
	}
	var largest int64
	found := false
	for _, g := range c.Grants {
		// A count for some actions bounds only their calls' money.
		if !a.callsOf(g.Action) || !slices.ContainsFunc(g.Opens, func(o Opening) bool { return o.Class == mandate.ClassMoney }) {
			continue
		}
		for _, p := range g.PerAction {
			if !IsSum(p.Quantity) || p.Max <= 0 || g.Amount == "" || !strings.EqualFold(sumParameter(p.Quantity), g.Amount) {
				continue
			}
			if found && (p.Unit != unit || p.Scale != scale) {
				return 0, "", 0, false
			}
			if !found || p.Max > largest {
				largest = p.Max
			}
			unit, scale, found = p.Unit, p.Scale, true
		}
	}
	if !found || largest > math.MaxInt64/a.Limit {
		return 0, "", 0, false
	}
	return a.Limit * largest, unit, scale, true
}

// youSaid is the line of a kind the owner lowered, "You said “Add a label”
// can be undone. It runs on its own, for this job.", or "" when the grant
// signs none or one at its class or stricter. It reads only the Card's Kind
// and KIFF's class, never where the apps say the kind came from (KindFrom):
// a Card that lowers a kind always says so, whoever drafted it.
//
// Its protection is what KIFF does with the tool: a write runs on its own
// within the Card, and an irreversible one only where the grant opens it
// for every call; anything else asks each time, as does every tool on a
// Card that asks before every call (EachCallAsks). A lowering KIFF has no
// words for is an error, never a Card that lowers a kind in silence: KIFF
// refuses such a Card (Worded).
func youSaid(g Grant, name string, c Card, w *words.Words) (string, error) {
	if g.SaidAlone && !g.SaidStands {
		if g.lookByMark() {
			return w.ChangedSinceApproved(name), nil
		}
		return w.ChangedSinceSaid(name), nil
	}
	if !Lowered(g.Kind, g.Class) {
		return "", nil
	}
	said := saidFor(g.Kind, g.Class, w)
	if said == nil {
		return "", fmt.Errorf("%s's kind is %s, below its class (%s), and KIFF has no words for that", g.Action, g.Kind, g.Class)
	}
	protection := w.KindAsksEachTime
	if runsOnItsOwn(g, c) {
		protection = w.KindRunsOnItsOwn
	}
	if g.lookByMark() {
		return w.LooksByItsApp(name) + " " + protection, nil
	}
	if g.SaidAlone {
		return w.SaidNobodySees(name) + " " + protection, nil
	}
	return said(name) + " " + protection, nil
}

// runsOnItsOwn says whether a grant whose kind the owner lowered runs its
// calls without asking: never where KIFF's gate asks before every call
// (EveryCallAsks) or the Card's count of 0 does, so the lowered kind's line
// can't say "runs on its own" where KIFF asks.
func runsOnItsOwn(g Grant, c Card) bool {
	if g.EveryCallAsks || eachCallAsks(c, g.Action) {
		return false
	}
	if g.lookByMark() {
		return g.SaidStands
	}
	if g.Kind == mandate.ClassRead {
		// A read the person signed on a tool no rule knows stays irreversible
		// at KIFF: it runs on its own only where the grant opens it and the
		// Card counts its calls (handlers.classInto); else it asks each time.
		return opensEveryCall(g) && countsCalls(c, g.Action)
	}
	return g.Kind == mandate.ClassWrite || opensEveryCall(g)
}

// lookByMark says whether the Card names g's tool as a look by its app's own mark (mandate.Grant.LooksByMark).
func (g Grant) lookByMark() bool { return g.SaidAlone && g.Kind == mandate.ClassRead }

// Lowered says whether a grant's signed kind is below its tool's class:
// one the owner lowered. No kind, or no class read, is never lowered.
func Lowered(kind, class string) bool {
	return kind != "" && class != "" && mandate.ClassRank(kind) < mandate.ClassRank(class)
}

// Worded says whether KIFF has a line for a kind lowered from class: a
// write ("can be undone") from anything stricter, a delete lowered to
// irreversible ("only changes, it doesn't delete"), or an irreversible tool
// the person said only reads ("only reads"). A kind that isn't lowered needs
// none.
func Worded(kind, class string) bool {
	return !Lowered(kind, class) || saidFor(kind, class, words.Of(words.EN)) != nil
}

func saidFor(kind, class string, w *words.Words) func(string) string {
	switch {
	case kind == mandate.ClassWrite:
		return w.KindYouSaidUndoable
	case kind == mandate.ClassIrreversible && class == mandate.ClassDelete:
		return w.KindYouSaidNoDelete
	case kind == mandate.ClassRead && class == mandate.ClassIrreversible:
		return w.KindYouSaidOnlyReads
	}
	return nil
}

// opensEveryCall is whether g opens its irreversible calls whatever their
// arguments: an opening on one value leaves the others asking.
func opensEveryCall(g Grant) bool {
	for _, o := range g.Opens {
		if o.Class == mandate.ClassIrreversible && o.Argument == "" {
			return true
		}
	}
	return false
}

// countsCalls says whether c holds a count above 0 of all action's calls
// (no amount, no count per value; every call of the Card, or the actions it
// lists): what lets a Card answer an irreversible call on its own
// (mandate.CountedOpening).
func countsCalls(c Card, action string) bool {
	for _, a := range c.Aggregates {
		if !IsSum(a.Quantity) && a.Limit > 0 && a.callsOf(action) && a.Origin != string(mandate.OriginGuard) {
			return true
		}
	}
	return false
}

// callsCount is the Card's first count of action's calls in words ("50 calls
// a day"), the one countsCalls finds, or "" when it has none: then a person's
// read asks each time, and its opening reads as any other.
func callsCount(c Card, action string, w *words.Words) string {
	for _, a := range c.Aggregates {
		if !IsSum(a.Quantity) && a.Limit > 0 && a.callsOf(action) && a.Origin != string(mandate.OriginGuard) {
			if line, ok := Calls(a.Limit, a.Window, w); ok {
				return line
			}
		}
	}
	return ""
}

// eachCallAsks says whether c holds every call of action for the owner: a
// count of 0 of those calls on a Card that asks past its limits, which Lines
// words as EachCallAsks.
func eachCallAsks(c Card, action string) bool {
	if c.OnExceed != mandate.OnExceedOwner {
		return false
	}
	for _, a := range c.Aggregates {
		if !IsSum(a.Quantity) && a.Limit == 0 && a.callsOf(action) && a.Origin != string(mandate.OriginGuard) {
			return true
		}
	}
	return false
}

// labelled is text said of label, with the reader's own separator ("Refund:
// up to €50 each" in English): the one place a grant's or a total's name is
// joined to what it says.
func labelled(label, text string, w *words.Words) string { return label + w.LabelSep + text }

// actionNames is the names of actions, as their grants read on the Card (a
// name more than one action reads as adds its action in words), in the
// order the total lists them.
func actionNames(c Card, actions []string, alike map[string]bool, w *words.Words) string {
	names := make([]string, 0, len(actions))
	for _, act := range actions {
		name := ToolWords(act)
		for _, g := range c.Grants {
			if strings.EqualFold(g.Action, act) {
				name = Name(g.Action, g.Title)
				if phone := phoneTool(g.Action, w); phone != "" {
					name = phone
				} else if alike[strings.ToLower(name)] {
					name += " · " + ToolWords(g.Action)
				}
				break
			}
		}
		names = append(names, name)
	}
	return strings.Join(names, w.ListSep)
}

// resourcesLine is a grant's scope in words: "only to: a@x.example,
// b@y.example" for a mail's recipients (to); for any other parameter,
// OnlyWhen with one value and OnlyOneOf with more. The values are the
// Card's, in full and in its order, joined by ", " with no "and", so a
// list never reads as a sentence that hides one. A scope with no values,
// which KIFF never keeps, is an error, never a line that allows nothing.
func resourcesLine(r Resources, w *words.Words) (string, error) {
	if len(r.Values) == 0 {
		return "", fmt.Errorf("a scope on %q with no values", r.Parameter)
	}
	shown := make([]string, len(r.Values))
	for i, v := range r.Values {
		shown[i] = Escaped(v)
	}
	list, arg := strings.Join(shown, ", "), Escaped(r.Parameter)
	switch {
	case strings.EqualFold(r.Parameter, "to") && allAddresses(r.Values):
		return w.OnlyTo(list), nil
	case len(r.Values) == 1:
		return w.OnlyWhen(arg, shown[0]), nil
	}
	return w.OnlyOneOf(arg, list), nil
}

// ScopeWords is a scope on one parameter in words, as a grant's scope line
// says it (resourcesLine): KIFF's served gate_when names the condition an
// opening scoped to that parameter's values holds under, in the same words.
func ScopeWords(parameter string, values []string, w *words.Words) (string, error) {
	return resourcesLine(Resources{Parameter: parameter, Values: values}, w)
}

// allAddresses reports whether every value is a mail address (one "@", with
// something on each side): only those read as "only to:". A converter's
// "to": "EUR" or a calendar's "to" date reads as any other scope.
func allAddresses(values []string) bool {
	for _, v := range values {
		local, domain, ok := strings.Cut(v, "@")
		if !ok || local == "" || domain == "" || strings.Contains(domain, "@") {
			return false
		}
	}
	return true
}

// Escaped is a value as the owner must read it to know what KIFF will match:
// printable ASCII as it is, and anything else, a letter from another script
// that looks like a Latin one ("а", U+0430) or a character with no width,
// escaped as \uXXXX (\UXXXXXXXX past the first plane), never drawn as a
// letter. A backslash is doubled, so a typed "\u0430" never reads as an
// escaped one, and a comma is escaped, so one value never reads as two on a
// ", "-joined line.
func Escaped(v string) string {
	var b strings.Builder
	for _, r := range v {
		switch {
		case r == '\\':
			b.WriteString(`\\`)
		case r == ',':
			// A comma would split one value into two on a ", "-joined line.
			b.WriteString(`\u002C`)
		case r >= 0x20 && r < 0x7f:
			b.WriteRune(r)
		case r <= 0xffff:
			fmt.Fprintf(&b, `\u%04X`, r)
		default:
			fmt.Fprintf(&b, `\U%08X`, r)
		}
	}
	return b.String()
}

// openingLine is what a grant may do once opened ("May move money"), and
// only when its argument has its value when the opening names one. A class
// with no words is an error, never a guessed line.
func openingLine(o Opening, w *words.Words) (string, error) {
	if line := w.SearchesAlone(strings.Join(o.Sites, w.ListSep)); line != "" && o.Class == mandate.ClassIrreversible && o.Argument == contract.ClassArgStep && o.Value == contract.StepSearch {
		return line, nil
	}
	if o.Class == mandate.ClassIrreversible && o.Argument == contract.ClassArgAbout {
		// It undoes nothing: what's opened is whose record is read, and what of it.
		if line := w.OthersRecord(o.Value); line != "" {
			return line, nil
		}
		return "", fmt.Errorf("a look at somebody else's record about %q, which KIFF has no words for", o.Value)
	}
	var line string
	switch o.Class {
	case mandate.ClassMoney:
		line = w.OpensMoney
	case mandate.ClassDelete:
		line = w.OpensDelete
	case mandate.ClassIrreversible:
		line = w.OpensIrreversible
		switch {
		case o.Unproved:
			line = w.OpensUnproved
		case o.SaidRead && o.Count != "" && w.OpensSaidRead != nil:
			line = w.OpensSaidRead(o.Count)
		}
	default:
		return "", fmt.Errorf("an opening of class %q, which KIFF has no words for", o.Class)
	}
	if o.Argument != "" {
		line += " · " + w.OnlyWhen(o.Argument, o.Value)
	}
	switch {
	case o.EachAsks && o.Refused:
		line += " · " + w.EachCallRefused
	case o.EachAsks:
		line += " · " + w.EachCallAsks
	case o.AccessAsks && o.Refused:
		line += " · " + w.AccessCallRefused
	case o.AccessAsks:
		line += " · " + w.AccessCallAsks
	}
	return line, nil
}

// PurchaseLine is a grant's purchase rule in words: its mode, then each limit
// it has, joined by " · " ("Buys: asks you each time · up to €5.00 a
// purchase · 3 purchases a day · only in these shops: stationery shops").
// Amounts are in the rule's currency at its ISO 4217 exponent. A mode, a
// currency, a category or a price rule's reason with no words is an error,
// never a guessed line: the owner signs these words.
func PurchaseLine(p Purchase, w *words.Words) (string, error) {
	terms, err := PurchaseTerms(p, w)
	if err != nil {
		return "", err
	}
	return joined(terms), nil
}

// Term is one thing a line of several says, so that an app lays them out and never cuts a signed line itself: an address or a
// shop's name may hold the line's own dot.
type Term struct {
	// Kind is what it's about: one of the Term constants.
	Kind  string
	Words string
	// Folded is that it may stand under Details before a yes. Only a term that limits nothing its person decides by: never a
	// figure, a total, a count, an address, a way to pay, the shops, or anything that asks or is refused.
	Folded bool
	// InSight is that, of a purchase that goes by itself, no yes may be asked for without having it in sight: how much, how it's
	// paid, where, and that past those it asks. The others may open on a tap, before the yes.
	InSight bool
}

// The kinds of a purchase's terms.
const (
	TermBuys     = "buys"      // whether it buys by itself, and up to how much
	TermFillsIn  = "fills_in"  // what it does by itself on the shop's pages
	TermWays     = "ways"      // how it's paid
	TermLimit    = "limit"     // a figure, a total or a count
	TermAsks     = "asks"      // what asks first
	TermRefused  = "refused"   // what's refused
	TermShops    = "shops"     // the kinds of shop
	TermDelivers = "delivers"  // where it's delivered
	TermOrderFor = "order_for" // whom the order and the invoice name
)

// joined is a line of terms: exactly their words, in their order.
func joined(terms []Term) string {
	said := make([]string, len(terms))
	for i, t := range terms {
		said[i] = t.Words
	}
	return strings.Join(said, " · ")
}

// leastTotal is p's total over the shortest time, which is its least (mandate's validatePurchase), and that time, or none.
func (p Purchase) leastTotal() (window string, most int64) {
	switch {
	case p.PerDay > 0:
		return string(mandate.WindowCalendarDay), p.PerDay
	case p.PerWeek > 0:
		return string(mandate.WindowRollingWeek), p.PerWeek
	case p.PerMonth > 0:
		return "rolling_30d", p.PerMonth
	}
	return "", 0
}

// PurchaseTerms is PurchaseLine term by term.
func PurchaseTerms(p Purchase, w *words.Words) ([]Term, error) {
	var parts []Term
	say := func(kind, line string) {
		parts = append(parts, Term{Kind: kind, Words: line, InSight: kind == TermBuys || kind == TermLimit || kind == TermWays || kind == TermShops})
	}
	sayInSight := func(kind, line string) { parts = append(parts, Term{Kind: kind, Words: line, InSight: true}) }
	scale, ok := currency.Exponent(p.Currency)
	if !ok {
		return nil, fmt.Errorf("a purchase in %q, which isn't a currency KIFF knows", p.Currency)
	}
	money := func(v int64) string { return Money(v, p.Currency, scale, w) }
	asksPast := p.Mode == mandate.PurchaseAsksAbove
	if asksPast != (p.AloneUpTo > 0) {
		return nil, fmt.Errorf("a purchase mode %q with a figure it buys alone up to of %d, which KIFF has no words for", p.Mode, p.AloneUpTo)
	}
	inTotal := "" // the time of the total that the first term says
	switch p.Mode {
	case mandate.PurchaseAsksAbove:
		// With no figure for one purchase, what it buys by itself up to is the total: said so, and not as a limit of each.
		window, least := p.leastTotal()
		if in := w.BuysInTotal(window, money(least)); in != "" && p.PerPurchase == 0 && least == p.AloneUpTo {
			say(TermBuys, in)
			inTotal = window
		} else {
			say(TermBuys, w.BuysAloneUpTo(money(p.AloneUpTo)))
		}
		if p.FillsIn {
			// By itself how it buys folds; what asks on the shop's pages never does. Where a language says both in one
			// sentence, the sentence stays in the open.
			if fills, asks := w.FillsInApart(); asks != "" {
				parts = append(parts, Term{Kind: TermFillsIn, Words: fills, Folded: true}, Term{Kind: TermAsks, Words: asks})
			} else {
				say(TermFillsIn, w.FillsInToBuy)
			}
		}
	case mandate.PurchaseAskEachTime:
		say(TermBuys, w.BuysAsks)
	case mandate.PurchaseWithinLimits:
		say(TermBuys, w.BuysWithin)
	default:
		return nil, fmt.Errorf("a purchase mode %q, which KIFF has no words for", p.Mode)
	}
	// The ways the owner allows, in their order, right after the mode: they
	// sign each one, so each is in words, never a name.
	if len(p.Ways) > 0 {
		ways := make([]string, 0, len(p.Ways))
		for i, k := range p.Ways {
			v, ok := w.PayWays[k]
			if !ok {
				return nil, fmt.Errorf("a way to pay %q, which KIFF has no words for", k)
			}
			ways = append(ways, strconv.Itoa(i+1)+". "+v)
		}
		say(TermWays, w.PaysOnly(strings.Join(ways, "; ")))
	}
	if p.PerPurchase > 0 && !asksPast {
		say(TermLimit, w.PerPurchase(money(p.PerPurchase)))
	}
	// Each total and count, and what it begins with where that isn't nothing.
	var had Bought
	if p.Bought != nil {
		had = *p.Bought
	}
	limit := func(most, used int64, line string, said bool, of func(int64) string) {
		if most == 0 {
			return
		}
		if !said {
			say(TermLimit, line)
		}
		if used > 0 {
			say(TermLimit, w.AlreadyBought(of(used), of(most), used < most, asksPast))
		}
	}
	day := DayIn(string(mandate.WindowCalendarDay), p.Zone, w)
	limit(p.PerDay, had.Day, w.PerDayBuys(money(p.PerDay))+day, inTotal == string(mandate.WindowCalendarDay) && day == "", money)
	limit(p.PerWeek, had.Week, w.PerWeekBuys(money(p.PerWeek)), inTotal == string(mandate.WindowRollingWeek), money)
	limit(p.PerMonth, had.Month, w.PerMonthBuys(money(p.PerMonth)), inTotal == "rolling_30d", money)
	count := func(n int64) string { return strconv.FormatInt(n, 10) }
	limit(int64(p.PerDayCount), had.InDay, w.PurchasesADay(p.PerDayCount)+day, false, count)
	limit(int64(p.PerHour), had.InHour, w.PurchasesAnHour(p.PerHour), false, count)
	// A purchase over any of the figures is refused without asking, but where
	// the rule asks above one: there past any it asks, and only over a ceiling
	// its owner set is it refused. The line says which after the last.
	if asksPast {
		sayInSight(TermAsks, w.PurchasePastAsks)
		if p.PerPurchase > 0 {
			sayInSight(TermRefused, w.PurchaseOverRefusedAt(money(p.PerPurchase)))
		}
	} else if p.PerPurchase > 0 || p.PerDay > 0 || p.PerWeek > 0 || p.PerMonth > 0 || p.PerDayCount > 0 || p.PerHour > 0 {
		sayInSight(TermRefused, w.PurchaseOverRefused)
	}
	if p.Mode != mandate.PurchaseAskEachTime {
		say(TermAsks, w.PurchaseNewShop)
		say(TermAsks, w.PurchaseOwnStop)
	}
	if at := w.BuysOnlyAt(p.Shops); at != "" { // at any other it's their yes, on every Card that names some
		sayInSight(TermAsks, at)
	}
	if p.PriceUpTo > 0 {
		reasons, err := wordsFor(p.PriceFor, w.PriceReasons, w.ListSep, "a price rule's reason")
		if err != nil {
			return nil, err
		}
		say(TermLimit, w.PriceUpTo(Money(p.PriceUpTo, p.Currency, scale, w), reasons))
	}
	shops, err := ShopKinds(p.Categories, w)
	if err != nil {
		return nil, err
	}
	if shops != "" {
		say(TermShops, shops)
	}
	if p.DeliverTo != "" {
		say(TermDelivers, w.DeliversOnlyTo(p.DeliverTo))
	}
	if p.Buyer != "" {
		say(TermOrderFor, w.OrdersFor(p.Buyer))
	}
	if p.Invoice != "" {
		say(TermOrderFor, w.InvoicesTo(p.Invoice))
	}
	if p.Buyer != "" || p.Invoice != "" {
		say(TermOrderFor, w.TypedNotChecked)
	}
	return parts, nil
}

// ShopKinds is the kinds of shop a purchase may be at, as its line says them, or "" for none.
func ShopKinds(kinds []string, w *words.Words) (string, error) {
	shops, err := wordsFor(kinds, w.ShopKinds, w.ListSep, "a purchase category")
	if err != nil || shops == "" {
		return "", err
	}
	return w.AtShops(shops), nil
}

// wordsFor is each of keys in its words from m, joined by ", "; a key with no
// words is an error.
func wordsFor(keys []string, m map[string]string, sep, what string) (string, error) {
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		v, ok := m[k]
		if !ok {
			return "", fmt.Errorf("%s %q, which KIFF has no words for", what, k)
		}
		out = append(out, v)
	}
	return strings.Join(out, sep), nil
}

// EachItem is how a per-item total names what it counts apart: "for each
// invoice", from the parameter's name in words.
func EachItem(per string, w *words.Words) string {
	return w.ForEach(strings.TrimSpace(strings.ReplaceAll(strings.ToLower(per), "_", " ")))
}

// Calls is a count total in words, "20 calls a day" or "1 call in any
// hour"; false for a window KIFF doesn't have.
func Calls(limit int64, window string, w *words.Words) (string, bool) {
	if !KnownWindow(window) {
		return "", false
	}
	return w.CallCount(limit) + " " + w.WindowCount[window], true
}

// KnownWindow reports whether KIFF has window, so its totals have words.
// Every language has words for the same windows (words' completeness test).
func KnownWindow(window string) bool {
	_, ok := words.Of(words.EN).WindowAmount[window]
	return ok
}

// CallsADay is how often a tool may be called in a day, and what happens past it, as a Card's own lines say it: "500 calls a
// day, then it's refused".
func CallsADay(n int64, asks bool, w *words.Words) string {
	then := w.ThenRefused
	if asks {
		then = w.ThenAsks
	}
	return w.CallCount(n) + " " + w.WindowCount[string(mandate.WindowCalendarDay)] + then
}

// Name is what the owner reads for an action: its tool's title, else the
// action in words.
func Name(action, title string) string {
	if t := strings.TrimSpace(visible(title)); t != "" {
		return t
	}
	return ToolWords(action)
}

// visible is a vendor's tool title as a line shows it: one line of what a person sees. A character nobody sees is left out,
// a direction mark among them, and a control character or any gap is one space.
func visible(s string) string {
	return strings.Join(strings.FieldsFunc(strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s), func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
}

var grantPrefix = regexp.MustCompile(`^[a-z0-9]*[0-9][a-z0-9]*_`)

// ToolWords is a tool's name in words: past a server's prefix
// ("stripe.create_refund", "kiff__refund_order") and a grant's own
// ("bxkwf7vi_list_charges"), separators as spaces.
func ToolWords(tool string) string {
	name := tool
	if i := strings.LastIndex(name, "__"); i >= 0 {
		name = name[i+2:]
	}
	if i := strings.LastIndex(name, "."); i >= 0 {
		name = name[i+1:]
	}
	if m := grantPrefix.FindString(name); len(m) >= 7 && len(m) < len(name) {
		name = name[len(m):]
	}
	words := strings.Join(strings.FieldsFunc(name, func(r rune) bool { return r == '_' || r == '-' }), " ")
	if words == "" {
		return tool
	}
	return words
}

// Words is a vendor's own tool name in words, as it is: its separators as
// spaces, nothing taken off. For a name KIFF knows to be the vendor's, so no
// prefix or suffix of a relay's is guessed at.
func Words(name string) string {
	w := strings.Join(strings.FieldsFunc(name, func(r rune) bool { return r == '_' || r == '-' || r == '.' }), " ")
	if w == "" {
		return name
	}
	return w
}

var symbols = map[string]string{"USD": "$", "EUR": "€", "GBP": "£", "JPY": "¥"}

// Money is an amount in its unit, as w's language writes it: in English
// "€40", "€1,250.50", "CHF 1,000", "12 points"; in German "1.250,50 €", in
// Dutch "€ 1.250,50". The unit's decimal places (scale) show only when it
// isn't whole. Without a unit it says so, "30,000 (no currency)", never a
// guessed currency.
func Money(minor int64, unit string, scale int, w *words.Words) string {
	return money(minor, unit, scale, w, false)
}

// MoneyAll is Money with every one of the unit's decimal places shown,
// zeros too: "€17.00", for a figure worked out to the minor unit, which
// reads as one beside "€16.33".
func MoneyAll(minor int64, unit string, scale int, w *words.Words) string {
	return money(minor, unit, scale, w, true)
}

func money(minor int64, unit string, scale int, w *words.Words, all bool) string {
	style := w.Money
	unit = strings.TrimSpace(unit)
	if unit == "" {
		return group(strconv.FormatInt(minor, 10), style.Thousands) + " " + w.NoCurrency
	}
	if scale < 0 {
		scale = 0
	}
	neg := minor < 0
	if neg {
		minor = -minor
	}
	s := strconv.FormatInt(minor, 10)
	for len(s) <= scale {
		s = "0" + s
	}
	whole, frac := s[:len(s)-scale], s[len(s)-scale:]
	n := group(whole, style.Thousands)
	// A currency with a fraction shows two places at least: "€1,250.50",
	// never "€1,250.5".
	_, isSym := symbols[strings.ToUpper(unit)]
	if (isSym || isoCode.MatchString(unit)) && len(frac) == 1 {
		frac += "0"
	}
	if strings.Trim(frac, "0") != "" || (all && frac != "") {
		if w.DecimalComma {
			n += "," + frac
		} else {
			n += "." + frac
		}
	}
	sign := ""
	if neg {
		sign = "-"
	}
	label, gap := "", style.CurrencyGap
	if sym, ok := symbols[strings.ToUpper(unit)]; ok {
		label = sym
	} else if isoCode.MatchString(unit) {
		// A code never touches the number: "CHF 1,000".
		label = strings.ToUpper(unit)
		if gap == "" {
			gap = " "
		}
	} else {
		return sign + n + " " + unit
	}
	if style.CurrencyAfter {
		return sign + n + gap + label
	}
	return sign + label + gap + n
}

var isoCode = regexp.MustCompile(`^[A-Za-z]{3}$`)

// MoneyDecimal is Money for an amount written as a decimal ("45.00"): its
// decimal places are its scale. A value that isn't a decimal number is
// shown as it was written, with its unit.
func MoneyDecimal(value, unit string, w *words.Words) string {
	v := strings.TrimSpace(value)
	whole, frac, _ := strings.Cut(v, ".")
	neg := strings.HasPrefix(whole, "-")
	digits := strings.TrimPrefix(whole, "-") + frac
	minor, err := strconv.ParseInt(digits, 10, 64)
	if err != nil || digits == "" {
		return strings.TrimSpace(v + " " + unit)
	}
	if neg {
		minor = -minor
	}
	return Money(minor, unit, len(frac), w)
}

// group puts sep between thousands in a run of digits.
func group(digits, sep string) string {
	neg := strings.HasPrefix(digits, "-")
	digits = strings.TrimPrefix(digits, "-")
	var b strings.Builder
	for i, r := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteString(sep)
		}
		b.WriteRune(r)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}
