package words

import "fmt"

// The held purchase's sheet in this language.
func init() {
	fr.PurchaseHold = PurchaseHold{
		HoldBuyFrom:   func(shop string) string { return fmt.Sprintf("Acheter chez %s", shop) },
		HoldPrompt:    func(shop, total string) string { return fmt.Sprintf("Acheter chez %s · %s", shop, total) },
		HoldTotalNote: "Livraison et TVA comprises, comme l'affiche la page de paiement",
		HoldShowMore:  "Afficher plus",
		HoldShowLess:  "Afficher moins",
		HoldGrant: func(max string) string {
			return fmt.Sprintf("Une carte pour cet achat : jusqu'à %s, dans cette boutique, utilisée une seule fois.", max)
		},
		HoldBuysNow:             "L'achat se fait maintenant. Si la boutique ne l'accepte pas dans les 15 minutes, rien n'est acheté.",
		HoldNothingUntil:        "Rien n'est acheté tant que vous n'approuvez pas.",
		HoldReasonOutsideLimits: "C'est en dehors des limites de votre Card.",
		HoldReasonAsksEachTime:  "Votre Card vous demande à chaque fois.",
		HoldReasonAgain:         "C'est le même achat qu'un autre dans cette tâche.",
		HoldBoughtFor:           func(shop string) string { return fmt.Sprintf("Vendu par %s, acheté pour vous par tafs.", shop) },
		HoldUnderCard:           func(card string) string { return fmt.Sprintf("Avec votre Card « %s ».", card) },
		HoldStatement:           func(name string) string { return fmt.Sprintf("Votre relevé affichera « %s ».", name) },
		HoldStatementUnknown:    "Le nom figurant sur votre relevé n'est pas encore connu.",
		HoldShipping:            "Livraison",
		HoldVATIncluded:         "TVA incluse",
		HoldVATOnTop:            "+ TVA",
		HoldPriceRule: func(amount, reasons string) string {
			return fmt.Sprintf("Le prix peut augmenter de %s au plus pour %s.", amount, reasons)
		},
		HoldAnd:           " et ",
		HoldDeliversTo:    func(address string) string { return fmt.Sprintf("Livraison à : %s", address) },
		HoldShopFormSays:  func(address string) string { return fmt.Sprintf("Le formulaire de la boutique indique : %s", address) },
		DeliveryElsewhere: "La boutique veut livrer ailleurs qu'à votre adresse enregistrée ; rien n'a été acheté.",
		DeliveryUnread:    "tafs ne peut pas confirmer l'adresse de livraison sur cette page ; rien n'a été acheté.",
		DeliveryNoAddress: "Cette Card n'a pas d'adresse de livraison : ajoutez-en une à la Card.",
		PurchasesNotInCountry: func(country string) string {
			return fmt.Sprintf("Les Cards qui achètent ne sont pas encore disponibles pour le pays de votre entreprise (%s).", country)
		},
		PurchasesNotForAccount: "Les Cards qui achètent ne sont pas encore disponibles pour ce compte.",
		PurchasesNotSetUp:      "Les Cards qui achètent ne sont pas encore configurées pour ce compte.",
		HoldOrderTitle:         "Commander et payer",
		HoldOrderAction:        func(total string) string { return "Commander et payer " + total },
		HoldAsPerson:           "Acheté en tant que particulier",
		HoldAsBusiness:         func(company string) string { return "Acheté en tant qu'entreprise : " + company },
		HoldSellerDetails:      "Informations sur le vendeur",
		HoldSellerUnread:       "Les informations sur le vendeur n'ont pas été lues.",
		HoldTermsAccept: func(shop string) string {
			return "En approuvant, vous commandez et acceptez les conditions de vente de " + shop + "."
		},
		HoldWithdrawConsumer: "Vous pouvez vous rétracter dans les 14 jours suivant la livraison.",
		HoldShopGivesDays:    func(shop, days string) string { return shop + " accorde " + days + "." },
		HoldWithdrawBusiness: func(company, shop, days string) string {
			return "Acheté pour " + company + " : pas de droit légal de rétractation. Retours propres à " + shop + " : " + days + "."
		},
		HoldWithdrawBusinessNone: func(company string) string {
			return "Acheté pour " + company + " : pas de droit légal de rétractation, et la boutique ne reprend rien."
		},
		HoldWithdrawBusinessOnly: func(company string) string {
			return "Acheté pour " + company + " : pas de droit légal de rétractation."
		},
		HoldWithdrawUnknown: func(shop, days string) string {
			return "Retours et rétractation : conditions de " + shop + " (" + days + ")."
		},
		HoldWithdrawUnknownTerms: func(shop string) string { return "Retours et rétractation : conditions de " + shop + "." },
		HoldDays: func(n int64) string {
			if n == 1 {
				return "1 jour"
			}
			return fr.Count(n) + " jours"
		},
	}
}
