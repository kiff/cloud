package words

import (
	"strconv"
	"strings"
)

// English Card lines: word for word as KIFF wrote them before they were
// translated.
func init() {
	en.Cards = Cards{
		Money: MoneyStyle{Thousands: ",", CurrencyGap: ""}, NoCurrency: "(no currency)",

		UpToEach: func(amount string) string { return "up to " + amount + " each" },
		AtMost:   func(total string) string { return "so at most " + total },
		PhoneClaim: func(number, credits string) string {
			return number + ": " + credits + " credits a month, until you give it back. Your yes claims this number, once: its first month's credits are held, and charged only once it's yours."
		},
		PhoneNotice: "Callers must be told that an AI answers this line, who you are and how to reach you, why their calls are taken, how they're kept and what rights they have. Approving confirms you'll publish that notice before you give out the number.",
		PhoneRelease: func(number string) string {
			return "Giving " + number + " back asks you each time, and can't be undone."
		},
		PhoneClaimName:    "Get a phone number",
		Suggested:         func(term string) string { return "Coach's suggestion: " + term },
		Needed:            func(term string) string { return "Needed for what you asked: " + term },
		FromWords:         func(quote, term string) string { return "Your words " + quote + ": " + term },
		PhoneReleaseName:  "Give a phone number back",
		LabelSep:          ": ",
		ListSep:           ", ",
		MoreAsksFirst:     "; more asks you first",
		ThenAsks:          ", then it asks you",
		MoreRefused:       "; more is refused",
		ThenRefused:       ", then calls are refused",
		EachCallAsks:      "Each call asks you first",
		AccessCallAsks:    "A call that would give someone access asks you first",
		AccessCallRefused: "A call that would give someone access is refused",
		EachCallRefused:   "Each call is refused",
		NoAnswerMinutes: func(n int64) string {
			if n == 1 {
				return "If you don't answer within 1 minute, nothing is done."
			}
			return "If you don't answer within " + en.Count(n) + " minutes, nothing is done."
		},
		NoAnswerHours: func(n int64) string {
			if n == 1 {
				return "If you don't answer within 1 hour, nothing is done."
			}
			return "If you don't answer within " + en.Count(n) + " hours, nothing is done."
		},
		NoAnswerDays: func(n int64) string {
			if n == 1 {
				return "If you don't answer within 1 day, nothing is done."
			}
			return "If you don't answer within " + en.Count(n) + " days, nothing is done."
		},
		GroupGoesAhead:       "goes ahead",
		GroupAsksFirst:       "asks you first",
		GroupHandsToYou:      "hands to you",
		GroupCant:            "can't",
		CatRead:              "Read or navigate, results pages included",
		CatSearch:            "Search in a site's box, or filter",
		CatChange:            "Change something",
		CatSend:              "Send or publish",
		CatIdentity:          "Sign in or identity",
		CatDataOut:           "Data leaving",
		CatMoney:             "Money",
		LineUnclearAsks:      "If it can't tell what a step would do, it asks you first.",
		LineUnclearCant:      "If it can't tell what a step would do, it doesn't do it.",
		LineClosedCant:       "It can't send, change or share anything else.",
		LineClosedCantAll:    "It can't send, change or share anything.",
		KindYouSaidUndoable:  func(tool string) string { return "You said “" + tool + "” can be undone." },
		KindYouSaidOnlyReads: func(tool string) string { return "You said “" + tool + "” only reads." },
		KindYouSaidNoDelete:  func(tool string) string { return "You said “" + tool + "” only changes, it doesn't delete." },
		KindRunsOnItsOwn:     "It runs on its own, for this job.",
		KindAsksEachTime:     "It asks you each time.",
		CoachOwnToolsTitle:   "Coach's own tools",
		CoachOwnToolsLine: "The tools KIFF lists for Coach, now and as the list grows, and only of these kinds: " +
			"reading (your tafs, their runs, the plans on sale, public web pages, and this app's screen while Coach drives it for you); " +
			"drafting (changes to a taf, labels, missions, and notes about your business kept in your account); " +
			"trying a version with nothing sent; and pausing or stopping a taf, which asks you each time. " +
			"With them Coach never sends, pays, deletes, shares your data outside your account or makes a version live.",
		CoachToolAdded: func(tool string) string {
			return "KIFF added “" + tool + "” to Coach's own tools, inside what you signed for, with no new signature."
		},
		CallCount: func(n int64) string {
			if n == 1 {
				return "1 call"
			}
			return en.Count(n) + " calls"
		},
		// A rolling window says it rolls; it never reads as a day that
		// resets at midnight.
		WindowAmount: map[string]string{"calendar_day": "in total a day", "rolling_24h": "in any 24 hours",
			"rolling_1h": "in any hour", "rolling_7d": "in any 7 days", "lifetime": "in total"},
		WindowCount: map[string]string{"calendar_day": "a day", "rolling_24h": "in any 24 hours",
			"rolling_1h": "in any hour", "rolling_7d": "in any 7 days", "lifetime": "in total"},
		ForEach: func(item string) string { return "for each " + item },

		Ordinal: func(n int64) string {
			s := strconv.FormatInt(n, 10)
			switch {
			case n%100 >= 11 && n%100 <= 13:
				return s + "th"
			case n%10 == 1:
				return s + "st"
			case n%10 == 2:
				return s + "nd"
			case n%10 == 3:
				return s + "rd"
			}
			return s + "th"
		},
		WouldBe: func(limit, ordinal string) string { return limit + ": this would be the " + ordinal },
		WouldBeFor: func(limit, ordinal, value string) string {
			return limit + ": this would be the " + ordinal + " for " + value
		},
		OverCalls: func(limit int64, ordinal string) string {
			return "Over its limit of " + en.Count(limit) + " calls: this would be the " + ordinal
		},
		KiffStopAsks:    "If it ever runs far more than usual in a day, KIFF asks you first.",
		KiffStopRefused: "If it ever runs far more than usual in a day, KIFF stops it.",
		OverSafetyCeiling: func(limit int64, ordinal string) string {
			return "Over KIFF's safety ceiling of " + en.Count(limit) + " calls a day: this would be the " + ordinal
		},
		OverForOneCall:  func(amount, limit string) string { return amount + " is over the " + limit + " limit for one call" },
		OverTheTotal:    func(amount, limit string) string { return amount + " would go over the " + limit + " total" },
		OutsideCard:     "Outside the Card",
		OverActionLimit: "Over the Card's limit for one action",
		OverCardTotal:   "Over the Card's total",
		NotCardResource: "Not one of the Card's resources",

		PendingCalls: func(calls int) string {
			if calls == 1 {
				return "1 of them is a call the tool refused. It counts until KIFF can confirm nothing happened."
			}
			return en.Count(int64(calls)) + " of them are calls the tool refused. They count until KIFF can confirm nothing happened."
		},
		PendingNoUnit: func(calls int) string {
			return "Part of it is from " + enCalls(calls) + " the tool refused. It counts until KIFF can confirm nothing moved."
		},
		PendingAmount: func(amount string, calls int) string {
			return amount + " of it is from " + enCalls(calls) + " the tool refused. It counts until KIFF can confirm nothing moved."
		},

		CardOf: func(label string) string {
			if strings.HasSuffix(label, "s") {
				return label + "' Card" // "Stripe refunds' Card"
			}
			return label + "'s Card"
		},
		TafCard:               "The taf's Card",
		OpensMoney:            "May move money",
		OpensDelete:           "May delete",
		OpensIrreversible:     "May do what can't be undone",
		OnlyWhen:              func(arg, value string) string { return "only when " + arg + " is " + value + "" },
		OnlyTo:                func(list string) string { return "only to: " + list },
		OnlyOneOf:             func(arg, list string) string { return "only when " + arg + " is one of: " + list },
		BuysAsks:              "Buys: asks you each time",
		BuysWithin:            "Buys within these limits without asking you",
		PerPurchase:           func(amount string) string { return "up to " + amount + " a purchase" },
		PerDayBuys:            func(amount string) string { return "up to " + amount + " a day" },
		PerWeekBuys:           func(amount string) string { return "up to " + amount + " in any 7 days" },
		PerMonthBuys:          func(amount string) string { return "up to " + amount + " in any 30 days" },
		FillsInToBuy:          "to buy, it fills in and clicks on the shop's pages by itself, but a form that asks for your details asks you",
		BuysAloneUpTo:         func(amount string) string { return "Buys up to " + amount + " a purchase without asking you" },
		PurchasePastAsks:      "past any of these limits, asks you each time",
		PurchaseNewShop:       "the first time at a shop where you haven't approved a purchase before, asks you",
		PurchaseOwnStop:       "past KIFF's own safety stop for the day, asks you",
		PurchaseOverRefusedAt: func(amount string) string { return "a purchase over " + amount + " is refused" },
		PurchasesADay: func(n int64) string {
			if n == 1 {
				return "1 purchase a day"
			}
			return "" + en.Count(n) + " purchases a day"
		},
		PurchasesAnHour: func(n int64) string {
			if n == 1 {
				return "1 purchase in any hour"
			}
			return "" + en.Count(n) + " purchases in any hour"
		},
		AtShops:        func(list string) string { return "only these kinds of shop: " + list + "" },
		DeliversOnlyTo: func(address string) string { return "delivers only to: " + address },
		BuysOnlyAtOne: func(shop string) string {
			return "asks before buying anywhere but at " + shop + " or one of its own addresses"
		},
		BuysOnlyAtSeveral: func(list string) string {
			return "asks before buying anywhere but at " + list + " or one of their own addresses"
		},
		OrdersFor:       func(who string) string { return "orders in the name of: " + who },
		InvoicesTo:      func(who string) string { return "invoices made out to: " + who },
		TypedNotChecked: "buyer and invoice details are typed in at checkout, not checked against the shop's page",
		PriceUpTo: func(amount, reasons string) string {
			return "may cost up to " + amount + " more than shown, for " + reasons + ""
		},
		ShopKinds:           map[string]string{"stationery_stores_office_and_school_supply_stores": "stationery shops", "stationary_office_supplies_printing_and_writing_paper": "office supply and paper shops", "book_stores": "bookshops", "electronics_stores": "electronics shops", "grocery_stores_supermarkets": "grocery shops and supermarkets"},
		PurchaseOverRefused: "a purchase over a limit is refused",
		PriceReasons:        map[string]string{"shipping": "shipping", "tax": "tax"},
		PaysOnly:            func(list string) string { return "pays only these ways, in this order: " + list },
		PayWays:             map[string]string{"shop_system": "a payment card made just for this order, through the shop's own system", "card_on_page": "a payment card made just for this order, on the shop's page", "chrome_ready": "ready in your Chrome, and you pay with your own card", "shop_page": "the shop's page, opened for you to pay yourself"},
	}
}

func enCalls(n int) string {
	if n == 1 {
		return "1 call"
	}
	return en.Count(int64(n)) + " calls"
}
