package words

import "fmt"

// English: word for word as the held purchase's sheet said it before it was translated.
func init() {
	en.PurchaseHold = PurchaseHold{
		HoldBuyFrom:   func(shop string) string { return fmt.Sprintf("Buy from %s", shop) },
		HoldPrompt:    func(shop, total string) string { return fmt.Sprintf("Buy from %s · %s", shop, total) },
		HoldTotalNote: "With shipping and VAT, as the checkout shows it",
		HoldShowMore:  "Show more",
		HoldShowLess:  "Show less",
		HoldGrant: func(max string) string {
			return fmt.Sprintf("A card for this purchase: up to %s, at this shop, used once.", max)
		},
		HoldBuysNow:             "It buys now. If the shop doesn't take it within 15 minutes, nothing is bought.",
		HoldNothingUntil:        "Nothing is bought until you approve.",
		HoldReasonOutsideLimits: "It's outside your Card's limits.",
		HoldReasonAsksEachTime:  "Your Card asks you each time.",
		HoldReasonAgain:         "It's the same as another purchase in this task.",
		HoldBoughtFor:           func(shop string) string { return fmt.Sprintf("Sold by %s, bought for you by tafs.", shop) },
		HoldUnderCard:           func(card string) string { return fmt.Sprintf("Under your Card \"%s\".", card) },
		HoldStatement:           func(name string) string { return fmt.Sprintf("Your statement will show \"%s\".", name) },
		HoldStatementUnknown:    "The name on your statement isn't known yet.",
		HoldShipping:            "Shipping",
		HoldVATIncluded:         "VAT included",
		HoldVATOnTop:            "+ VAT",
		HoldPriceRule: func(amount, reasons string) string {
			return fmt.Sprintf("It can go up to %s more for %s.", amount, reasons)
		},
		HoldAnd:           " and ",
		HoldDeliversTo:    func(address string) string { return fmt.Sprintf("Delivers to: %s", address) },
		HoldShopFormSays:  func(address string) string { return fmt.Sprintf("The shop's form says: %s", address) },
		DeliveryElsewhere: "The shop wants to deliver somewhere other than your saved address; nothing was bought.",
		DeliveryUnread:    "tafs can't confirm the delivery address on this page; nothing was bought.",
		DeliveryNoAddress: "This Card has no delivery address: add one to the Card.",
		PurchasesNotInCountry: func(country string) string {
			return fmt.Sprintf("Cards that buy aren't available yet for your business's country (%s).", country)
		},
		PurchasesNotForAccount: "Cards that buy aren't available for this account yet.",
		PurchasesNotSetUp:      "Cards that buy aren't set up for this account yet.",
		HoldOrderTitle:         "Order and pay",
		HoldOrderAction:        func(total string) string { return "Order and pay " + total },
		HoldAsPerson:           "Bought as a person",
		HoldAsBusiness:         func(company string) string { return "Bought as a business: " + company },
		HoldSellerDetails:      "Seller details",
		HoldSellerUnread:       "The seller's details weren't read.",
		HoldTermsAccept:        func(shop string) string { return "By approving, you order and accept " + shop + "'s terms of sale." },
		HoldWithdrawConsumer:   "You can withdraw within 14 days of delivery.",
		HoldShopGivesDays:      func(shop, days string) string { return shop + " gives " + days + "." },
		HoldWithdrawBusiness: func(company, shop, days string) string {
			return "Bought for " + company + ": no legal right to withdraw. " + shop + "'s own returns: " + days + "."
		},
		HoldWithdrawBusinessNone: func(company string) string {
			return "Bought for " + company + ": no legal right to withdraw, and the shop takes no returns."
		},
		HoldWithdrawBusinessOnly: func(company string) string { return "Bought for " + company + ": no legal right to withdraw." },
		HoldWithdrawUnknown:      func(shop, days string) string { return "Returns and withdrawal: " + shop + "'s terms (" + days + ")." },
		HoldWithdrawUnknownTerms: func(shop string) string { return "Returns and withdrawal: " + shop + "'s terms." },
		HoldDays: func(n int64) string {
			if n == 1 {
				return "1 day"
			}
			return en.Count(n) + " days"
		},
	}
}
