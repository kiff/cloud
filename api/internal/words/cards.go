package words

import (
	"strconv"
	"strings"
)

// Cards are the words of a Card's terms as the owner reads them before
// confirming it ("Refund a payment: up to €40 each", "€300 in total a
// day"), and of the amounts, held reasons and pending use around them.
// internal/cardwords composes them; English is word for word what KIFF
// wrote before they were translated.
type Cards struct {
	// How an amount is written (Money); a bare number says it has no
	// currency with NoCurrency after it.
	Money      MoneyStyle
	NoCurrency string

	// A Card's lines. UpToEach is a grant's cap for one call; a Card that
	// asks past its limits adds MoreAsksFirst to a grant's caps and
	// ThenAsks to a total; EachCallAsks is a count of 0 on such a Card. A
	// Card that refuses past its limits adds MoreRefused and ThenRefused in
	// their places, so no figure reads as a bare limit the owner must guess
	// the end of.
	UpToEach      func(amount string) string
	MoreAsksFirst string
	// LabelSep comes between a grant's name and its caps ("Refund: up to
	// €40 each"), and ListSep between its caps, as the language writes
	// them (French " : ", Japanese and Chinese "：" and "、").
	LabelSep     string
	ListSep      string
	ThenAsks     string
	MoreRefused  string
	ThenRefused  string
	EachCallAsks string
	// AccessCallAsks is said on an opening whose calls KIFF asks the owner
	// about only where one would give someone access (the grant's gate_why
	// is access): the Card's limits don't let such a call run on its own.
	AccessCallAsks string
	// AccessCallRefused is said in its place on a Card that refuses past
	// its limits: KIFF's ask on such a call is a breach that Card refuses,
	// so the call never reaches the owner.
	AccessCallRefused string
	// EachCallRefused is a count of 0 on a Card that refuses past its
	// limits: every call is refused, so it is the Card's one line under its
	// grants' names, with no figure, total or opening that reads as a call
	// it lets through.
	EachCallRefused string
	// NoAnswerMinutes, NoAnswerHours and NoAnswerDays are the line under a
	// Card that asks past its limits when its asks wait other than KIFF's
	// default: a call that asks the owner is refused if they don't answer
	// within that many minutes, hours or days (cardwords picks the unit).
	NoAnswerMinutes func(n int64) string
	NoAnswerHours   func(n int64) string
	NoAnswerDays    func(n int64) string
	// The category lines: what a taf may do, by kind of action, as the
	// person reads it under a Card. A group line is a category's name
	// labelled with its group's words ("Money: asks you first"); the four
	// groups and the seven categories are the apps' own words for them.
	// What a Card can't do is one sentence under GroupCant: LineClosedCantAll,
	// "anything", where every line of a new taf's draft is a look, else
	// LineClosedCant, "anything else".
	// An unclear step reads LineUnclearAsks where a Card holds such calls,
	// else LineUnclearCant. None of these carries a figure.
	GroupGoesAhead    string
	GroupAsksFirst    string
	GroupHandsToYou   string
	GroupCant         string
	CatRead           string
	CatSearch         string
	CatChange         string
	CatSend           string
	CatIdentity       string
	CatDataOut        string
	CatMoney          string
	LineUnclearAsks   string
	LineUnclearCant   string
	LineClosedCant    string
	LineClosedCantAll string
	// A grant whose signed kind is below its tool's class says so on a line
	// of its own, so the owner signs it in words: KindYouSaidUndoable for a
	// write, KindYouSaidNoDelete for a delete lowered to irreversible,
	// KindYouSaidOnlyReads for a tool no rule knows that the person said only
	// reads (each takes the tool's name as the Card writes it), then what KIFF does with
	// the tool, KindRunsOnItsOwn or KindAsksEachTime. Each ends in its own
	// stop.
	KindYouSaidUndoable  func(tool string) string
	KindYouSaidNoDelete  func(tool string) string
	KindYouSaidOnlyReads func(tool string) string
	KindRunsOnItsOwn     string
	KindAsksEachTime     string
	// A Card signed with the ceiling "Coach's listed tools" says what the
	// ceiling is and can never do: CoachOwnToolsTitle above its lines,
	// CoachOwnToolsLine under them. Its history says each tool KIFF added
	// inside that ceiling with no new signature: CoachToolAdded, with the
	// tool's name as the Card writes it.
	CoachOwnToolsTitle string
	CoachOwnToolsLine  string
	CoachToolAdded     func(tool string) string
	// CallCount is a number of calls ("1 call", "20 calls"); a total ends
	// with its window's words, by window: an amount's (WindowAmount, "in
	// total a day") or a count's (WindowCount, "a day"). ForEach ends a
	// per-item total ("for each invoice").
	CallCount    func(n int64) string
	WindowAmount map[string]string
	WindowCount  map[string]string
	ForEach      func(item string) string
	// KiffStopAsks and KiffStopRefused say KIFF's own safety stop on a Card
	// that holds it (a guard), in words and with no figure: a stop the person
	// never set is still said on the Card they sign
	// (d-2026-12-05-send-words-shown), and no call count is shown
	// (d-2026-12-09-owner-protect-job). It's a fixed number of calls a
	// calendar day, not a measure of the taf's habits, so it says "a very
	// large number of times in one day". Past it the Card's own answer
	// applies: KiffStopAsks on a Card that comes home, KiffStopRefused on one
	// that refuses.
	KiffStopAsks    string
	KiffStopRefused string
	// AtMost says, on its own line after a count of all the Card's calls,
	// the most money that count lets the Card move in its window, where a
	// money grant caps each call: "so at most €50 in total a day". It takes
	// that total as a sum's line writes it (the amount, then its window's
	// WindowAmount words), so the window is never worded twice.
	AtMost func(total string) string
	// A taf's phone line, on the Card that claims its number: PhoneClaim says
	// the number, its month in credits, that it goes on until it's given back,
	// and that the one yes claims it once, its first month held and charged
	// only when it's theirs. PhoneNotice is what callers must be told, whole,
	// in its version cardwords.PhoneNoticeVersion. PhoneRelease says that
	// giving the number back asks each time and can't be undone.
	PhoneClaim   func(number, credits string) string
	PhoneNotice  string
	PhoneRelease func(number string) string
	// PhoneClaimName and PhoneReleaseName are those two calls as a line names
	// them ("Get a phone number: goes ahead").
	PhoneClaimName string
	// Suggested is a term, or a tool, that was the assistant's idea and not
	// its owner's, on the line they read before they sign. The assistant is
	// Coach, a name never translated.
	Suggested func(term string) string
	// Needed is a tool that the assistant chose and that what its owner asked for needs: the look that finds the payment to
	// refund. In place of Suggested, which says that they can do without it.
	Needed func(term string) string
	// FromWords is a term whose figure its owner gave in words: quote is those words, as they typed them, between marks
	// (SaidInWords).
	FromWords        func(quote, term string) string
	PhoneReleaseName string

	// A held call's reason: which call it would be (Ordinal, "21st"),
	// against a count ("20 calls a day: this would be the 21st"), or an
	// amount over a limit for one call or a total; and when KIFF has
	// neither, why it's outside the Card.
	Ordinal    func(n int64) string
	WouldBe    func(limit, ordinal string) string
	WouldBeFor func(limit, ordinal, value string) string
	OverCalls  func(limit int64, ordinal string) string
	// OverSafetyCeiling is a held call's reason at KIFF's safety ceiling.
	OverSafetyCeiling func(limit int64, ordinal string) string
	OverForOneCall    func(amount, limit string) string
	OverTheTotal      func(amount, limit string) string
	OutsideCard       string
	OverActionLimit   string
	OverCardTotal     string
	NotCardResource   string

	// A limit's use still pending from calls the tool refused: a count's,
	// an amount's without a unit, and an amount's.
	PendingCalls  func(calls int) string
	PendingNoUnit func(calls int) string
	PendingAmount func(amount string, calls int) string

	// A draft's title, from the name it was submitted with ("Refunds'
	// Card"); TafCard when it has none.
	CardOf  func(label string) string
	TafCard string

	// A grant's openings (K4), one line each after the grant's own: what it
	// may do that is closed until opened, scoped by OnlyWhen when the
	// opening names an argument's value.
	OpensMoney        string
	OpensDelete       string
	OpensIrreversible string
	// OpensUnproved is an irreversible opening on a tool whose write no
	// review proves (gateway.tools.class_unproved): KIFF can't tell from
	// the app what its calls do, so the line says so, never only "May do
	// what can't be undone", a fact KIFF doesn't have. KIFF's Card
	// languages set it in cards_unproved.go; a language with the Card's
	// lines (email_more_cardlines*.go) writes it with them.
	OpensUnproved string
	// OpensSaidRead is the irreversible opening on a tool the person said
	// only reads (a grant whose kind is read, below its class), taking the
	// Card's own count phrase ("50 calls a day"): KIFF can't check that it
	// only reads, and the opening is what lets it run on its own within that
	// count, so the line says so, never only "May do what can't be undone"
	// right after "You said … only reads". KIFF's Card languages set it in
	// cards_said_read.go; a language with the Card's lines
	// (email_more_cardlines*.go) writes it with them, {0} the count phrase.
	OpensSaidRead func(count string) string
	// HeldUnknownMoney is a held call's reason for a call no review classed,
	// held as one that can't be undone, and whose amount KIFF didn't read
	// (OwnerAskUnknownMoney): KIFF can't tell what it does, whether it can
	// be undone or whether it moves money or gives up money. It names no tool.
	HeldUnknownMoney string
	// HeldUnknownPageStep is a held call's reason for a browser step on a
	// web page (a fill, a click) held as HeldUnknownMoney's call is, with no
	// amount read: KIFF can't tell what the step will do there, or whether
	// it can be undone. Not a payment, so it says nothing of money. It names
	// no tool and no site.
	HeldUnknownPageStep string
	// HeldRunRecord is a held call's reason for a call its run asked KIFF to
	// hold (OwnerAskRunRecord): another call in the same task didn't go
	// through, or KIFF doesn't know its outcome. It names no tool.
	HeldRunRecord string
	OnlyWhen      func(arg, value string) string
	// A grant's scope, after its own line: OnlyTo for a mail's recipients
	// (to), OnlyOneOf for any other parameter with more than one value (one
	// value reads as OnlyWhen). The list is every value, joined by ", ".
	OnlyTo    func(list string) string
	OnlyOneOf func(arg, list string) string
	// A grant's purchase rule, one line after its openings: the mode
	// (BuysAsks or BuysWithin), then each limit the rule has,
	// joined by " · ". Amounts are in the rule's currency (Money). The
	// shops are ShopKinds' words for the rule's categories, and a price
	// rule's reasons PriceReasons', each list joined by ", "; a category or
	// reason without words is refused when the draft is made.
	BuysAsks    string
	BuysWithin  string
	PerPurchase func(amount string) string
	PerDayBuys  func(amount string) string
	// PerWeekBuys and PerMonthBuys are a rule's totals over its last 7 and 30 days.
	PerWeekBuys  func(amount string) string
	PerMonthBuys func(amount string) string
	// BuysAloneUpTo is the mode of a rule that buys by itself up to a figure;
	// PurchasePastAsks follows its last figure, in the place of
	// PurchaseOverRefused, and PurchaseOverRefusedAt a ceiling its owner set.
	BuysAloneUpTo func(amount string) string
	// FillsInToBuy follows it where the Card also holds the shop's pages: what it does there by itself, and what still asks.
	FillsInToBuy     string
	PurchasePastAsks string
	// PurchaseNewShop and PurchaseOwnStop are said of every rule that buys
	// by itself: its first purchase at a shop asks, and so does one past
	// KIFF's own stop for the day.
	PurchaseNewShop       string
	PurchaseOwnStop       string
	PurchaseOverRefusedAt func(amount string) string
	PurchasesAnHour       func(n int64) string
	PurchasesADay         func(n int64) string
	AtShops               func(list string) string
	// DeliversOnlyTo is a purchase rule's delivery address, shown as typed.
	DeliversOnlyTo func(address string) string
	// BuysOnlyAtOne and BuysOnlyAtSeveral are a purchase rule's shops, by their hosts: one, or several joined by ListSep
	// (BuysOnlyAt picks). An address that ends in one of them at a dot is that shop's own.
	BuysOnlyAtOne     func(shop string) string
	BuysOnlyAtSeveral func(list string) string
	// OrdersFor is who a purchase rule's orders are in the name of, and
	// InvoicesTo what its invoices say, each shown as typed.
	OrdersFor  func(who string) string
	InvoicesTo func(who string) string
	// TypedNotChecked follows them: they're typed in at checkout, and
	// nothing checks the shop's page kept them.
	TypedNotChecked string
	PriceUpTo       func(amount, list string) string
	ShopKinds       map[string]string
	// PurchaseOverRefused follows a purchase line's last figure: a purchase
	// over any of them is refused without asking, in either mode.
	PurchaseOverRefused string
	PriceReasons        map[string]string
	// PaysOnly is the ways a purchase rule lets a purchase be paid, in the
	// owner's order (PayWays' words, numbered and joined by "; "): shown
	// whenever the rule names ways, since the owner signs them.
	PaysOnly func(list string) string
	PayWays  map[string]string
}

// MoneyStyle is how a language writes an amount: the thousands separator,
// the currency after the amount ("40 €") or before it ("€40"), and what
// goes between them ("" for "€40", a space for "€ 40" or "40 €"). The
// decimal separator is Words.DecimalComma's.
type MoneyStyle struct {
	Thousands     string
	CurrencyAfter bool
	CurrencyGap   string
}

// Count is a whole number as the language writes a count, grouped like its
// amounts: "10,000 calls", "10.000 Aufrufe", "10 000 appels". A count over
// 999 is never written "10000".
func (c *Cards) Count(n int64) string {
	return groupThousands(strconv.FormatInt(n, 10), c.Money.Thousands)
}

// groupThousands puts sep between each group of three digits, from the
// right; a leading "-" stays in front.
func groupThousands(digits, sep string) string {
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
