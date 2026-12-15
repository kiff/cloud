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
	// Why this purchase waits: outside the Card's limits, or a Card that
	// asks each time.
	HoldReasonOutsideLimits string
	HoldReasonAsksEachTime  string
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
}
