package words

import "fmt"

// The held purchase's sheet in this language.
func init() {
	it.PurchaseHold = PurchaseHold{
		HoldBuyFrom:   func(shop string) string { return fmt.Sprintf("Acquista da %s", shop) },
		HoldPrompt:    func(shop, total string) string { return fmt.Sprintf("Acquista da %s · %s", shop, total) },
		HoldTotalNote: "Con spedizione e IVA, come lo mostra la pagina di pagamento",
		HoldShowMore:  "Mostra di più",
		HoldShowLess:  "Mostra di meno",
		HoldGrant: func(max string) string {
			return fmt.Sprintf("Una carta per questo acquisto: fino a %s, in questo negozio, usata una volta.", max)
		},
		HoldBuysNow:             "Acquista ora. Se il negozio non la accetta entro 15 minuti, non si acquista nulla.",
		HoldNothingUntil:        "Non si acquista nulla finché non tocchi Approva.",
		HoldReasonOutsideLimits: "È fuori dai limiti della tua Card.",
		HoldReasonAsksEachTime:  "La tua Card ti chiede ogni volta.",
		HoldReasonAgain:         "È lo stesso acquisto di un altro in questa attività.",
		HoldBoughtFor:           func(shop string) string { return fmt.Sprintf("Venduto da %s, acquistato per te da tafs.", shop) },
		HoldUnderCard:           func(card string) string { return fmt.Sprintf("Con la tua Card «%s».", card) },
		HoldStatement:           func(name string) string { return fmt.Sprintf("Il tuo estratto conto mostrerà «%s».", name) },
		HoldStatementUnknown:    "Il nome sul tuo estratto conto non è ancora noto.",
		HoldShipping:            "Spedizione",
		HoldVATIncluded:         "IVA inclusa",
		HoldVATOnTop:            "+ IVA",
		HoldPriceRule: func(amount, reasons string) string {
			return fmt.Sprintf("Può aumentare fino a %s in più per %s.", amount, reasons)
		},
		HoldAnd:           " e ",
		HoldDeliversTo:    func(address string) string { return fmt.Sprintf("Consegna a: %s", address) },
		HoldShopFormSays:  func(address string) string { return fmt.Sprintf("Il modulo del negozio indica: %s", address) },
		DeliveryElsewhere: "Il negozio vuole consegnare a un indirizzo diverso da quello salvato; non è stato acquistato nulla.",
		DeliveryUnread:    "tafs non può confermare l'indirizzo di consegna in questa pagina; non è stato acquistato nulla.",
		DeliveryNoAddress: "Questa Card non ha un indirizzo di consegna: aggiungine uno alla Card.",
		PurchasesNotInCountry: func(country string) string {
			return fmt.Sprintf("Le Card che acquistano non sono ancora disponibili per il paese della tua azienda (%s).", country)
		},
		PurchasesNotForAccount: "Le Card che acquistano non sono ancora disponibili per questo account.",
		PurchasesNotSetUp:      "Le Card che acquistano non sono ancora configurate per questo account.",
		HoldOrderTitle:         "Ordina e paga",
		HoldOrderAction:        func(total string) string { return "Ordina e paga " + total },
		HoldAsPerson:           "Acquistato come privato",
		HoldAsBusiness:         func(company string) string { return "Acquistato come azienda: " + company },
		HoldSellerDetails:      "Dati del venditore",
		HoldSellerUnread:       "I dati del venditore non sono stati letti.",
		HoldTermsAccept: func(shop string) string {
			return "Approvando, ordini e accetti le condizioni di vendita di " + shop + "."
		},
		HoldWithdrawConsumer: "Puoi recedere entro 14 giorni dalla consegna.",
		HoldShopGivesDays:    func(shop, days string) string { return shop + " concede " + days + "." },
		HoldWithdrawBusiness: func(company, shop, days string) string {
			return "Acquistato per " + company + ": nessun diritto di recesso per legge. Resi propri di " + shop + ": " + days + "."
		},
		HoldWithdrawBusinessNone: func(company string) string {
			return "Acquistato per " + company + ": nessun diritto di recesso per legge, e il negozio non accetta resi."
		},
		HoldWithdrawBusinessOnly: func(company string) string {
			return "Acquistato per " + company + ": nessun diritto di recesso per legge."
		},
		HoldWithdrawUnknown:      func(shop, days string) string { return "Resi e recesso: condizioni di " + shop + " (" + days + ")." },
		HoldWithdrawUnknownTerms: func(shop string) string { return "Resi e recesso: condizioni di " + shop + "." },
		HoldDays: func(n int64) string {
			if n == 1 {
				return "1 giorno"
			}
			return it.Count(n) + " giorni"
		},
	}
}
