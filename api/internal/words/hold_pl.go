package words

import "fmt"

// The held purchase's sheet in this language.
func init() {
	pl.PurchaseHold = PurchaseHold{
		HoldBuyFrom:   func(shop string) string { return fmt.Sprintf("Kup w sklepie %s", shop) },
		HoldPrompt:    func(shop, total string) string { return fmt.Sprintf("Kup w sklepie %s · %s", shop, total) },
		HoldTotalNote: "Z wysyłką i VAT, tak jak pokazuje strona płatności",
		HoldShowMore:  "Pokaż więcej",
		HoldShowLess:  "Pokaż mniej",
		HoldGrant: func(max string) string {
			return fmt.Sprintf("Karta na ten zakup: do %s, w tym sklepie, jednorazowa.", max)
		},
		HoldBuysNow:             "Zakup następuje teraz. Jeśli sklep nie przyjmie karty w ciągu 15 minut, nic nie zostanie kupione.",
		HoldNothingUntil:        "Nic nie zostanie kupione, dopóki nie dotkniesz Zatwierdź.",
		HoldReasonOutsideLimits: "To wykracza poza limity Twojej Card.",
		HoldReasonAsksEachTime:  "Twoja Card pyta Cię za każdym razem.",
		HoldBoughtFor:           func(shop string) string { return fmt.Sprintf("Sprzedaje %s, kupuje dla Ciebie tafs.", shop) },
		HoldUnderCard:           func(card string) string { return fmt.Sprintf("W ramach Twojej Card „%s”.", card) },
		HoldStatement:           func(name string) string { return fmt.Sprintf("Na Twoim wyciągu pojawi się „%s”.", name) },
		HoldStatementUnknown:    "Nazwa na Twoim wyciągu nie jest jeszcze znana.",
		HoldShipping:            "Wysyłka",
		HoldVATIncluded:         "z VAT",
		HoldVATOnTop:            "+ podatek VAT",
		HoldPriceRule: func(amount, reasons string) string {
			return fmt.Sprintf("Może wzrosnąć o maks. %s za %s.", amount, reasons)
		},
		HoldAnd:           " i ",
		HoldDeliversTo:    func(address string) string { return fmt.Sprintf("Dostawa do: %s", address) },
		HoldShopFormSays:  func(address string) string { return fmt.Sprintf("Formularz sklepu podaje: %s", address) },
		DeliveryElsewhere: "Sklep chce dostarczyć gdzie indziej niż na Twój zapisany adres; nic nie zostało kupione.",
		DeliveryUnread:    "tafs nie może potwierdzić adresu dostawy na tej stronie; nic nie zostało kupione.",
		DeliveryNoAddress: "Ta Card nie ma adresu dostawy: dodaj go do Card.",
		PurchasesNotInCountry: func(country string) string {
			return fmt.Sprintf("Cards, które kupują, nie są jeszcze dostępne dla kraju Twojej firmy (%s).", country)
		},
		PurchasesNotForAccount: "Cards, które kupują, nie są jeszcze dostępne dla tego konta.",
		PurchasesNotSetUp:      "Cards, które kupują, nie są jeszcze skonfigurowane dla tego konta.",
	}
}
