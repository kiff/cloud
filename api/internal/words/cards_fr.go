package words

import "strconv"

// French Card lines (vous). Thousands and the euro take a non-breaking
// space: "1 250,50 €".
func init() {
	fr.Cards = Cards{
		Money: MoneyStyle{Thousands: " ", CurrencyAfter: true, CurrencyGap: " "}, NoCurrency: "(sans devise)",

		UpToEach:    func(amount string) string { return "jusqu'à " + amount + " par appel" },
		AtMost:      func(total string) string { return "soit au plus " + total },
		PhoneNotice: "Les appelants doivent savoir qu'une IA répond sur cette ligne, qui vous êtes et comment vous joindre, pourquoi leurs appels sont reçus, comment ils sont conservés et quels sont leurs droits. Votre approbation confirme que vous publierez cet avis avant de communiquer le numéro.",
		PhoneClaim: func(number, credits string) string {
			return number + " : " + credits + " crédits par mois, jusqu’à ce que vous le rendiez. Votre accord réserve ce numéro, une fois : les crédits du premier mois sont retenus, et débités seulement une fois qu’il est à vous."
		},
		PhoneRelease: func(number string) string {
			return "Rendre " + number + " vous demande votre accord à chaque fois, et ne peut pas être annulé."
		},
		PhoneClaimName:    "Obtenir un numéro de téléphone",
		Suggested:         func(term string) string { return "Suggestion de Coach : " + term },
		Needed:            func(term string) string { return "Nécessaire pour ce que vous avez demandé\u00a0: " + term },
		FromWords:         func(quote, term string) string { return "Vos mots " + quote + "\u00a0: " + term },
		PhoneReleaseName:  "Rendre un numéro de téléphone",
		LabelSep:          " : ",
		ListSep:           ", ",
		MoreAsksFirst:     " ; au-delà, votre accord est demandé d'abord",
		ThenAsks:          ", puis votre accord est demandé",
		MoreRefused:       " ; au-delà, c'est refusé",
		ThenRefused:       ", puis les appels sont refusés",
		EachCallAsks:      "Chaque appel attend d'abord votre accord",
		AccessCallAsks:    "Un appel qui donnerait un accès à quelqu'un attend d'abord votre accord",
		AccessCallRefused: "Un appel qui donnerait un accès à quelqu'un est refusé",
		EachCallRefused:   "Chaque appel est refusé",
		NoAnswerMinutes: func(n int64) string {
			if n == 1 {
				return "Sans réponse de votre part sous 1 minute, rien n'est fait."
			}
			return "Sans réponse de votre part sous " + fr.Count(n) + " minutes, rien n'est fait."
		},
		NoAnswerHours: func(n int64) string {
			if n == 1 {
				return "Sans réponse de votre part sous 1 heure, rien n'est fait."
			}
			return "Sans réponse de votre part sous " + fr.Count(n) + " heures, rien n'est fait."
		},
		NoAnswerDays: func(n int64) string {
			if n == 1 {
				return "Sans réponse de votre part sous 1 jour, rien n'est fait."
			}
			return "Sans réponse de votre part sous " + fr.Count(n) + " jours, rien n'est fait."
		},
		GroupGoesAhead:       "agit sans demander",
		GroupAsksFirst:       "vous demande d'abord",
		GroupHandsToYou:      "vous le confie",
		GroupCant:            "ne peut pas",
		CatRead:              "Lire ou naviguer, pages de résultats comprises",
		CatSearch:            "Rechercher dans le champ du site, ou filtrer",
		CatChange:            "Modifier quelque chose",
		CatSend:              "Envoyer ou publier",
		CatIdentity:          "Connexion ou identité",
		CatDataOut:           "Données qui sortent",
		CatMoney:             "Argent",
		LineUnclearAsks:      "S'il ne peut pas savoir ce que ferait une étape, il vous demande d'abord.",
		LineUnclearCant:      "S'il ne peut pas savoir ce que ferait une étape, il ne la fait pas.",
		LineClosedCant:       "Il ne peut rien envoyer, modifier ni partager d'autre.",
		LineClosedCantAll:    "Il ne peut rien envoyer, modifier ni partager.",
		KindYouSaidUndoable:  func(tool string) string { return "Vous avez dit que « " + tool + " » peut se défaire." },
		KindYouSaidOnlyReads: func(tool string) string { return "Vous avez dit que « " + tool + " » ne fait que lire." },
		KindYouSaidNoDelete: func(tool string) string {
			return "Vous avez dit que « " + tool + " » modifie seulement, sans supprimer."
		},
		KindRunsOnItsOwn:   "Il agit seul, pour cette tâche.",
		KindAsksEachTime:   "Il vous demande à chaque fois.",
		CoachOwnToolsTitle: "Les outils de Coach",
		CoachOwnToolsLine:  "Les outils que KIFF liste pour Coach, maintenant et à mesure que la liste s'allonge, et seulement de ces types : lire (vos tafs, leurs exécutions, les forfaits en vente, des pages web publiques, et l'écran de cette app pendant que Coach la pilote pour vous) ; préparer (des modifications d'un taf, des libellés, des missions et des notes sur votre activité gardées dans votre compte) ; essayer une version sans rien envoyer ; et mettre en pause ou arrêter un taf, ce qui vous est demandé à chaque fois. Avec eux, Coach n'envoie, ne paie et ne supprime jamais rien, ne partage jamais vos données hors de votre compte et ne met jamais une version en service.",
		CoachToolAdded: func(tool string) string {
			return "KIFF a ajouté « " + tool + " » aux outils de Coach, parmi les types que vous avez signés, sans nouvelle signature. Rien d'autre n'a changé sur la Card."
		},
		CallCount: func(n int64) string {
			if n == 1 {
				return "1 appel"
			}
			return fr.Count(n) + " appels"
		},
		WindowAmount: map[string]string{"calendar_day": "au total par jour", "rolling_24h": "sur 24 heures glissantes",
			"rolling_1h": "sur une heure glissante", "rolling_7d": "sur 7 jours glissants", "lifetime": "au total"},
		WindowCount: map[string]string{"calendar_day": "par jour", "rolling_24h": "sur 24 heures glissantes",
			"rolling_1h": "sur une heure glissante", "rolling_7d": "sur 7 jours glissants", "lifetime": "au total"},
		ForEach: func(item string) string { return "pour chaque " + item },

		Ordinal: func(n int64) string {
			if n == 1 {
				return "1er"
			}
			return strconv.FormatInt(n, 10) + "e"
		},
		WouldBe: func(limit, ordinal string) string { return limit + " : ce serait le " + ordinal },
		WouldBeFor: func(limit, ordinal, value string) string {
			return limit + " : ce serait le " + ordinal + " pour " + value
		},
		OverCalls: func(limit int64, ordinal string) string {
			return "Au-delà de sa limite de " + fr.Count(limit) + " appels : ce serait le " + ordinal
		},
		KiffStopAsks:    "Si un jour il s'exécute bien plus souvent que d'habitude, KIFF vous demande d'abord.",
		KiffStopRefused: "Si un jour il s'exécute bien plus souvent que d'habitude, KIFF l'arrête.",
		OverSafetyCeiling: func(limit int64, ordinal string) string {
			return "Au-delà du plafond de sécurité de KIFF (" + fr.Count(limit) + " appels par jour) : ce serait le " + ordinal
		},
		OverForOneCall:  func(amount, limit string) string { return amount + " dépasse la limite de " + limit + " par appel" },
		OverTheTotal:    func(amount, limit string) string { return amount + " dépasserait le total de " + limit },
		OutsideCard:     "Hors de la Card",
		OverActionLimit: "Au-delà de la limite de la Card pour une action",
		OverCardTotal:   "Au-delà du total de la Card",
		NotCardResource: "Pas l'une des ressources de la Card",

		PendingCalls: func(calls int) string {
			if calls == 1 {
				return "1 d'entre eux est un appel que l'outil a refusé. Il compte jusqu'à ce que KIFF puisse confirmer que rien ne s'est passé."
			}
			return fr.Count(int64(calls)) + " d'entre eux sont des appels que l'outil a refusés. Ils comptent jusqu'à ce que KIFF puisse confirmer que rien ne s'est passé."
		},
		PendingNoUnit: func(calls int) string {
			return "Une partie vient de " + frRefused(calls) + ". Elle compte jusqu'à ce que KIFF puisse confirmer que rien n'a bougé."
		},
		PendingAmount: func(amount string, calls int) string {
			return amount + " en viennent de " + frRefused(calls) + ". Ce montant compte jusqu'à ce que KIFF puisse confirmer que rien n'a bougé."
		},

		CardOf:                func(label string) string { return "Card de " + label },
		TafCard:               "La Card du taf",
		OpensMoney:            "Peut déplacer de l'argent",
		OpensDelete:           "Peut supprimer",
		OpensIrreversible:     "Peut faire ce qui ne peut pas être annulé",
		OnlyWhen:              func(arg, value string) string { return "uniquement si " + arg + " vaut " + value + "" },
		OnlyTo:                func(list string) string { return "uniquement à : " + list },
		OnlyOneOf:             func(arg, list string) string { return "uniquement si " + arg + " vaut l'une de ces valeurs : " + list },
		BuysAsks:              "Achats : votre accord est demandé à chaque fois",
		BuysWithin:            "Achète dans ces limites sans vous demander",
		PerPurchase:           func(amount string) string { return "jusqu'à " + amount + " par achat" },
		PerDayBuys:            func(amount string) string { return "jusqu'à " + amount + " par jour" },
		PerWeekBuys:           func(amount string) string { return "jusqu'à " + amount + " sur 7 jours glissants" },
		PerMonthBuys:          func(amount string) string { return "jusqu'à " + amount + " sur 30 jours glissants" },
		FillsInToBuy:          "pour acheter, il remplit et clique lui-même sur les pages de la boutique, mais pour un formulaire qui demande vos informations, il vous demande",
		BuysAloneUpTo:         func(amount string) string { return "Achète jusqu'à " + amount + " par achat sans vous demander" },
		PurchasePastAsks:      "au-delà de l'une de ces limites, votre accord est demandé à chaque fois",
		PurchaseNewShop:       "la première fois dans une boutique où vous n'avez jamais acheté, votre accord est demandé",
		PurchaseOwnStop:       "au-delà de la limite de sécurité propre à KIFF pour la journée, votre accord est demandé",
		PurchaseOverRefusedAt: func(amount string) string { return "un achat de plus de " + amount + " est refusé" },
		PurchasesADay: func(n int64) string {
			if n == 1 {
				return "1 achat par jour"
			}
			return "" + fr.Count(n) + " achats par jour"
		},
		PurchasesAnHour: func(n int64) string {
			if n == 1 {
				return "1 achat sur une heure glissante"
			}
			return "" + fr.Count(n) + " achats sur une heure glissante"
		},
		AtShops:        func(list string) string { return "uniquement ces types de commerce : " + list + "" },
		DeliversOnlyTo: func(address string) string { return "livre uniquement à : " + address },
		BuysOnlyAtOne: func(shop string) string {
			return "demande avant d'acheter ailleurs que sur " + shop + " ou l'une de ses propres adresses"
		},
		BuysOnlyAtSeveral: func(list string) string {
			return "demande avant d'acheter ailleurs que sur " + list + " ou l'une de leurs propres adresses"
		},
		OrdersFor:       func(who string) string { return "commande au nom de : " + who },
		InvoicesTo:      func(who string) string { return "factures établies au nom de : " + who },
		TypedNotChecked: "les informations d'acheteur et de facture sont saisies au paiement, sans vérification sur la page du marchand",
		PriceUpTo: func(amount, reasons string) string {
			return "peut coûter jusqu'à " + amount + " de plus qu'affiché, pour " + reasons + ""
		},
		ShopKinds:           map[string]string{"stationery_stores_office_and_school_supply_stores": "papeteries", "stationary_office_supplies_printing_and_writing_paper": "magasins de fournitures de bureau et de papier", "book_stores": "librairies", "electronics_stores": "magasins d'électronique", "grocery_stores_supermarkets": "épiceries et supermarchés"},
		PurchaseOverRefused: "un achat au-delà d'une limite est refusé",
		PriceReasons:        map[string]string{"shipping": "la livraison", "tax": "les taxes"},
		PaysOnly:            func(list string) string { return "paie uniquement de ces façons, dans cet ordre : " + list },
		PayWays:             map[string]string{"shop_system": "une carte créée rien que pour cette commande, via le propre système de la boutique", "card_on_page": "une carte créée rien que pour cette commande, sur la page de la boutique", "chrome_ready": "prêt dans votre Chrome, et vous payez avec votre propre carte", "shop_page": "la page de la boutique, ouverte pour que vous payiez vous-même"},
	}
}

func frRefused(n int) string {
	if n == 1 {
		return "1 appel que l'outil a refusé"
	}
	return fr.Count(int64(n)) + " appels que l'outil a refusés"
}
