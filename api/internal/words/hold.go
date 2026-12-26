package words

// PurchaseHold is a held purchase's sheet as the apps draw it
// (purchase.ApprovalWith): every line KIFF writes around the shop, the items
// and the amounts, which the apps show as sent. The shop's and the items'
// names, the amounts and an address are never translated. English is word for
// word what the sheet said before it was translated. The delivery lines are
// for the saved-address check (a purchase delivers only to the Card's address): the
// Card's address, the shop's form, and the two refusals.
type PurchaseHold struct {
	// The sheet's title and the one-line prompt beside the fingerprint.
	HoldBuyFrom func(shop string) string
	HoldPrompt  func(shop, total string) string
	// The note under the total, and the toggle over the open lines.
	HoldTotalNote string
	HoldShowMore  string
	HoldShowLess  string
	// The single-use card the purchase gets, and how long the shop has.
	HoldGrant        func(max string) string
	HoldBuysNow      string
	HoldNothingUntil string
	// Why this purchase waits: outside the Card's limits, a Card that asks
	// each time, or the same bought already in the run that asks.
	HoldReasonOutsideLimits string
	HoldReasonAsksEachTime  string
	HoldReasonAgain         string
	// Who sells and who buys, the Card it's under, and the statement name.
	HoldBoughtFor        func(shop string) string
	HoldUnderCard        func(card string) string
	HoldStatement        func(name string) string
	HoldStatementUnknown string
	// The charges' names, and a price rule's margin: its reasons are the
	// Card's PriceReasons, joined by HoldAnd.
	HoldShipping    string
	HoldVATIncluded string
	HoldVATOnTop    string
	HoldPriceRule   func(amount, reasons string) string
	HoldAnd         string
	// The delivery address: the Card's (the destination) and the shop's
	// form (what the page submits); the refusals when they differ, when no
	// address could be read from the form, and a Card with no address.
	HoldDeliversTo    func(address string) string
	HoldShopFormSays  func(address string) string
	DeliveryElsewhere string
	DeliveryUnread    string
	DeliveryNoAddress string
	// Why an account can't have Cards that buy (purchase.AvailabilityWords):
	// its business's country isn't served yet, named in the reader's
	// language, or no country is known for it yet; or, PurchasesNotSetUp,
	// no account at the issuer is recorded for it, which is its setup.
	PurchasesNotInCountry  func(country string) string
	PurchasesNotForAccount string
	PurchasesNotSetUp      string
	// The order screen (design/purchase-companion-eu.md §3): its title and the
	// action beside the fingerprint, which say that it orders and pays.
	HoldOrderTitle  string
	HoldOrderAction func(total string) string
	// Who buys, from the Card: a person, or a business named by its invoice.
	HoldAsPerson   string
	HoldAsBusiness func(company string) string
	// The link to the seller's address and contact, from KIFF's row for the
	// shop, and the line that approving accepts the shop's terms of sale.
	HoldSellerDetails string
	HoldSellerUnread  string
	HoldTermsAccept   func(shop string) string
	// The withdrawal line, one of these, picked from who buys and the shop's
	// row: a person's statutory 14 days, and the shop's own days after it only
	// when they're more; a business's, with the shop's returns, none, or none
	// known; and, with who buys unknown, the shop's terms, claiming no right
	// either way. HoldDays is a count of days, in the language's plural.
	HoldWithdrawConsumer     string
	HoldShopGivesDays        func(shop, days string) string
	HoldWithdrawBusiness     func(company, shop, days string) string
	HoldWithdrawBusinessNone func(company string) string
	HoldWithdrawBusinessOnly func(company string) string
	HoldWithdrawUnknown      func(shop, days string) string
	HoldWithdrawUnknownTerms func(shop string) string
	HoldDays                 func(n int64) string
}
