package words

import "fmt"

// The held purchase's sheet in this language.
func init() {
	nl.PurchaseHold = PurchaseHold{
		HoldBuyFrom:   func(shop string) string { return fmt.Sprintf("Kopen bij %s", shop) },
		HoldPrompt:    func(shop, total string) string { return fmt.Sprintf("Kopen bij %s · %s", shop, total) },
		HoldTotalNote: "Met verzending en btw, zoals de betaalpagina het toont",
		HoldShowMore:  "Meer tonen",
		HoldShowLess:  "Minder tonen",
		HoldGrant: func(max string) string {
			return fmt.Sprintf("Een kaart voor deze aankoop: tot %s, bij deze winkel, één keer gebruikt.", max)
		},
		HoldBuysNow:             "Er wordt nu gekocht. Als de winkel de kaart niet binnen 15 minuten aanneemt, wordt er niets gekocht.",
		HoldNothingUntil:        "Er wordt niets gekocht tot je op Goedkeuren tikt.",
		HoldReasonOutsideLimits: "Het valt buiten de limieten van je Card.",
		HoldReasonAsksEachTime:  "Je Card vraagt het je elke keer.",
		HoldBoughtFor:           func(shop string) string { return fmt.Sprintf("Verkocht door %s, voor jou gekocht door tafs.", shop) },
		HoldUnderCard:           func(card string) string { return fmt.Sprintf("Met je Card ‘%s’.", card) },
		HoldStatement:           func(name string) string { return fmt.Sprintf("Je afschrift toont ‘%s’.", name) },
		HoldStatementUnknown:    "De naam op je afschrift is nog niet bekend.",
		HoldShipping:            "Verzending",
		HoldVATIncluded:         "incl. btw",
		HoldVATOnTop:            "excl. btw",
		HoldPriceRule: func(amount, reasons string) string {
			return fmt.Sprintf("Het kan tot %s meer worden voor %s.", amount, reasons)
		},
		HoldAnd:           " en ",
		HoldDeliversTo:    func(address string) string { return fmt.Sprintf("Levert aan: %s", address) },
		HoldShopFormSays:  func(address string) string { return fmt.Sprintf("Het formulier van de winkel zegt: %s", address) },
		DeliveryElsewhere: "De winkel wil ergens anders bezorgen dan op je opgeslagen adres; er is niets gekocht.",
		DeliveryUnread:    "tafs kan het bezorgadres op deze pagina niet bevestigen; er is niets gekocht.",
		DeliveryNoAddress: "Deze Card heeft geen bezorgadres: voeg er een toe aan de Card.",
		PurchasesNotInCountry: func(country string) string {
			return fmt.Sprintf("Cards die kopen zijn nog niet beschikbaar voor het land van je bedrijf (%s).", country)
		},
		PurchasesNotForAccount: "Cards die kopen zijn nog niet beschikbaar voor dit account.",
		PurchasesNotSetUp:      "Cards die kopen zijn nog niet ingesteld voor dit account.",
	}
}
