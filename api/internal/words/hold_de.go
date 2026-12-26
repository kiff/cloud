package words

import "fmt"

// The held purchase's sheet in this language.
func init() {
	de.PurchaseHold = PurchaseHold{
		HoldBuyFrom:   func(shop string) string { return fmt.Sprintf("Kaufen bei %s", shop) },
		HoldPrompt:    func(shop, total string) string { return fmt.Sprintf("Kaufen bei %s · %s", shop, total) },
		HoldTotalNote: "Mit Versand und MwSt., wie die Kasse es zeigt",
		HoldShowMore:  "Mehr anzeigen",
		HoldShowLess:  "Weniger anzeigen",
		HoldGrant: func(max string) string {
			return fmt.Sprintf("Eine Karte nur für diesen Kauf: bis zu %s, in diesem Shop, einmal verwendbar.", max)
		},
		HoldBuysNow:             "Es kauft jetzt. Nimmt der Shop die Karte nicht innerhalb von 15 Minuten an, wird nichts gekauft.",
		HoldNothingUntil:        "Nichts wird gekauft, bis du auf Genehmigen tippst.",
		HoldReasonOutsideLimits: "Es liegt außerhalb der Limits deiner Card.",
		HoldReasonAsksEachTime:  "Deine Card fragt dich jedes Mal.",
		HoldReasonAgain:         "Das ist derselbe Kauf wie ein anderer in dieser Aufgabe.",
		HoldBoughtFor:           func(shop string) string { return fmt.Sprintf("Verkauft von %s, für dich gekauft von tafs.", shop) },
		HoldUnderCard:           func(card string) string { return fmt.Sprintf("Mit deiner Card „%s“.", card) },
		HoldStatement:           func(name string) string { return fmt.Sprintf("Dein Kontoauszug zeigt „%s“.", name) },
		HoldStatementUnknown:    "Der Name auf deinem Kontoauszug ist noch nicht bekannt.",
		HoldShipping:            "Versand",
		HoldVATIncluded:         "inkl. MwSt.",
		HoldVATOnTop:            "zzgl. MwSt.",
		HoldPriceRule: func(amount, reasons string) string {
			return fmt.Sprintf("Es kann bis zu %s mehr kosten, für %s.", amount, reasons)
		},
		HoldAnd:           " und ",
		HoldDeliversTo:    func(address string) string { return fmt.Sprintf("Liefert an: %s", address) },
		HoldShopFormSays:  func(address string) string { return fmt.Sprintf("Das Formular des Shops sagt: %s", address) },
		DeliveryElsewhere: "Der Shop will an eine andere als deine gespeicherte Adresse liefern; nichts wurde gekauft.",
		DeliveryUnread:    "tafs kann die Lieferadresse auf dieser Seite nicht bestätigen; nichts wurde gekauft.",
		DeliveryNoAddress: "Diese Card hat keine Lieferadresse: füge der Card eine hinzu.",
		PurchasesNotInCountry: func(country string) string {
			return fmt.Sprintf("Cards, die einkaufen, gibt es für das Land deines Unternehmens (%s) noch nicht.", country)
		},
		PurchasesNotForAccount: "Cards, die einkaufen, gibt es für dieses Konto noch nicht.",
		PurchasesNotSetUp:      "Cards, die einkaufen, sind für dieses Konto noch nicht eingerichtet.",
		HoldOrderTitle:         "Zahlungspflichtig bestellen",
		HoldOrderAction:        func(total string) string { return "Zahlungspflichtig bestellen: " + total },
		HoldAsPerson:           "Als Privatperson gekauft",
		HoldAsBusiness:         func(company string) string { return "Als Unternehmen gekauft: " + company },
		HoldSellerDetails:      "Angaben zum Verkäufer",
		HoldSellerUnread:       "Die Angaben zum Verkäufer wurden nicht gelesen.",
		HoldTermsAccept: func(shop string) string {
			return "Mit deiner Genehmigung bestellst du und akzeptierst die Verkaufsbedingungen von " + shop + "."
		},
		HoldWithdrawConsumer: "Du kannst innerhalb von 14 Tagen nach der Lieferung widerrufen.",
		HoldShopGivesDays:    func(shop, days string) string { return shop + " gewährt " + days + "." },
		HoldWithdrawBusiness: func(company, shop, days string) string {
			return "Für " + company + " gekauft: kein gesetzliches Widerrufsrecht. Eigene Rückgabe bei " + shop + ": " + days + "."
		},
		HoldWithdrawBusinessNone: func(company string) string {
			return "Für " + company + " gekauft: kein gesetzliches Widerrufsrecht, und der Shop nimmt nichts zurück."
		},
		HoldWithdrawBusinessOnly: func(company string) string { return "Für " + company + " gekauft: kein gesetzliches Widerrufsrecht." },
		HoldWithdrawUnknown: func(shop, days string) string {
			return "Rückgabe und Widerruf: nach den Bedingungen von " + shop + " (" + days + ")."
		},
		HoldWithdrawUnknownTerms: func(shop string) string { return "Rückgabe und Widerruf: nach den Bedingungen von " + shop + "." },
		HoldDays: func(n int64) string {
			if n == 1 {
				return "1 Tag"
			}
			return de.Count(n) + " Tage"
		},
	}
}
