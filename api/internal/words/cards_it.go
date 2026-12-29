package words

import "strconv"

// Italian Card lines (tu). The call is feminine: "la 21ª".
func init() {
	it.Cards = Cards{
		Money: MoneyStyle{Thousands: ".", CurrencyAfter: true, CurrencyGap: "\u00a0"}, NoCurrency: "(senza valuta)",

		UpToEach:    func(amount string) string { return "fino a " + amount + " per chiamata" },
		AtMost:      func(total string) string { return "quindi al massimo " + total },
		PhoneNotice: "Chi chiama deve sapere che a questa linea risponde un'IA, chi sei e come contattarti, perché le sue chiamate vengono ricevute, come vengono conservate e quali diritti ha. Approvando, confermi che pubblicherai questo avviso prima di dare il numero.",
		PhoneClaim: func(number, credits string) string {
			return number + ": " + credits + " crediti al mese, finché non lo restituisci. Il tuo sì richiede questo numero, una volta: la quota del primo mese viene trattenuta e addebitata solo quando è tuo."
		},
		PhoneRelease: func(number string) string {
			return "Restituire " + number + " ti chiede ogni volta e non si può annullare."
		},
		PhoneClaimName:    "Ottenere un numero di telefono",
		Suggested:         func(term string) string { return "Suggerimento di Coach: " + term },
		Needed:            func(term string) string { return "Serve per quello che hai chiesto: " + term },
		FromWords:         func(quote, term string) string { return "Le tue parole " + quote + ": " + term },
		PhoneReleaseName:  "Restituire un numero di telefono",
		LabelSep:          ": ",
		ListSep:           ", ",
		MoreAsksFirst:     "; oltre, ti chiede prima",
		ThenAsks:          ", poi ti chiede",
		MoreRefused:       "; oltre, viene rifiutato",
		ThenRefused:       ", poi le chiamate vengono rifiutate",
		EachCallAsks:      "Ogni chiamata ti chiede prima",
		AccessCallAsks:    "Una chiamata che darebbe accesso a qualcuno ti chiede prima",
		AccessCallRefused: "Una chiamata che darebbe accesso a qualcuno viene rifiutata",
		EachCallRefused:   "Ogni chiamata viene rifiutata",
		NoAnswerMinutes: func(n int64) string {
			if n == 1 {
				return "Se non rispondi entro 1 minuto, non si fa nulla."
			}
			return "Se non rispondi entro " + it.Count(n) + " minuti, non si fa nulla."
		},
		NoAnswerHours: func(n int64) string {
			if n == 1 {
				return "Se non rispondi entro 1 ora, non si fa nulla."
			}
			return "Se non rispondi entro " + it.Count(n) + " ore, non si fa nulla."
		},
		NoAnswerDays: func(n int64) string {
			if n == 1 {
				return "Se non rispondi entro 1 giorno, non si fa nulla."
			}
			return "Se non rispondi entro " + it.Count(n) + " giorni, non si fa nulla."
		},
		GroupGoesAhead:       "procede senza chiedere",
		GroupAsksFirst:       "ti chiede prima",
		GroupHandsToYou:      "lo passa a te",
		GroupCant:            "non può",
		CatRead:              "Leggere o navigare, pagine dei risultati incluse",
		CatSearch:            "Cercare nella casella del sito, o filtrare",
		CatChange:            "Modificare qualcosa",
		CatSend:              "Inviare o pubblicare",
		CatIdentity:          "Accesso o identità",
		CatDataOut:           "Dati in uscita",
		CatMoney:             "Denaro",
		LineUnclearAsks:      "Se non sa dire cosa farebbe un passaggio, ti chiede prima.",
		LineUnclearCant:      "Se non sa dire cosa farebbe un passaggio, non lo fa.",
		LineClosedCant:       "Non può inviare, modificare né condividere nient'altro.",
		LineClosedCantAll:    "Non può inviare, modificare né condividere nulla.",
		KindYouSaidUndoable:  func(tool string) string { return "Hai detto che «" + tool + "» si può annullare." },
		KindYouSaidOnlyReads: func(tool string) string { return "Hai detto che «" + tool + "» legge soltanto." },
		KindYouSaidNoDelete:  func(tool string) string { return "Hai detto che «" + tool + "» modifica soltanto, non elimina." },
		KindRunsOnItsOwn:     "Lo fa da solo, per questo lavoro.",
		KindAsksEachTime:     "Ti chiede ogni volta.",
		CoachOwnToolsTitle:   "Gli strumenti di Coach",
		CoachOwnToolsLine:    "Gli strumenti che KIFF elenca per Coach, ora e man mano che l'elenco cresce, e solo di questi tipi: leggere (i tuoi taf, le loro esecuzioni, i piani in vendita, pagine web pubbliche e lo schermo di questa app mentre Coach la usa per te); preparare (modifiche a un taf, etichette, missioni e note sulla tua attività conservate nel tuo account); provare una versione senza inviare nulla; e mettere in pausa o fermare un taf, cosa che ti viene chiesta ogni volta. Con questi, Coach non invia, non paga e non elimina mai nulla, non condivide mai i tuoi dati fuori dal tuo account e non mette mai in uso una versione.",
		CoachToolAdded: func(tool string) string {
			return "KIFF ha aggiunto «" + tool + "» agli strumenti di Coach, tra i tipi che hai firmato, senza una nuova firma. Nient'altro è cambiato nella Card."
		},
		CallCount: func(n int64) string {
			if n == 1 {
				return "1 chiamata"
			}
			return it.Count(n) + " chiamate"
		},
		WindowAmount: map[string]string{"calendar_day": "in totale al giorno", "rolling_24h": "in qualsiasi arco di 24 ore",
			"rolling_1h": "in qualsiasi arco di un'ora", "rolling_7d": "in qualsiasi arco di 7 giorni", "lifetime": "in totale"},
		WindowCount: map[string]string{"calendar_day": "al giorno", "rolling_24h": "in qualsiasi arco di 24 ore",
			"rolling_1h": "in qualsiasi arco di un'ora", "rolling_7d": "in qualsiasi arco di 7 giorni", "lifetime": "in totale"},
		ForEach: func(item string) string { return "per ogni " + item },

		Ordinal: func(n int64) string { return strconv.FormatInt(n, 10) + "ª" },
		WouldBe: func(limit, ordinal string) string { return limit + ": questa sarebbe la " + ordinal },
		WouldBeFor: func(limit, ordinal, value string) string {
			return limit + ": questa sarebbe la " + ordinal + " per " + value
		},
		OverCalls: func(limit int64, ordinal string) string {
			return "Oltre il suo limite di " + it.Count(limit) + " chiamate: questa sarebbe la " + ordinal
		},
		KiffStopAsks:    "Se un giorno viene eseguito molto più del solito, KIFF ti chiede prima.",
		KiffStopRefused: "Se un giorno viene eseguito molto più del solito, KIFF lo ferma.",
		OverSafetyCeiling: func(limit int64, ordinal string) string {
			return "Oltre il tetto di sicurezza di KIFF (" + it.Count(limit) + " chiamate al giorno): questa sarebbe la " + ordinal
		},
		OverForOneCall:  func(amount, limit string) string { return amount + " supera il limite di " + limit + " per chiamata" },
		OverTheTotal:    func(amount, limit string) string { return amount + " supererebbe il totale di " + limit },
		OutsideCard:     "Fuori dalla Card",
		OverActionLimit: "Oltre il limite della Card per un'azione",
		OverCardTotal:   "Oltre il totale della Card",
		NotCardResource: "Non è una delle risorse della Card",

		PendingCalls: func(calls int) string {
			if calls == 1 {
				return "1 di esse è una chiamata che lo strumento ha rifiutato. Conta finché KIFF non può confermare che non è successo nulla."
			}
			return it.Count(int64(calls)) + " di esse sono chiamate che lo strumento ha rifiutato. Contano finché KIFF non può confermare che non è successo nulla."
		},
		PendingNoUnit: func(calls int) string {
			return "Una parte viene da " + itRefused(calls) + ". Conta finché KIFF non può confermare che non si è mosso nulla."
		},
		PendingAmount: func(amount string, calls int) string {
			return amount + " ne vengono da " + itRefused(calls) + ". Conta finché KIFF non può confermare che non si è mosso nulla."
		},

		CardOf:                func(label string) string { return "Card di " + label },
		TafCard:               "La Card del taf",
		OpensMoney:            "Può spostare denaro",
		OpensDelete:           "Può eliminare",
		OpensIrreversible:     "Può fare ciò che non si può annullare",
		OnlyWhen:              func(arg, value string) string { return "solo se " + arg + " è " + value + "" },
		OnlyTo:                func(list string) string { return "solo a: " + list },
		OnlyOneOf:             func(arg, list string) string { return "solo se " + arg + " è uno di questi: " + list },
		BuysAsks:              "Acquisti: ti chiede ogni volta",
		BuysWithin:            "Acquista entro questi limiti senza chiederti",
		PerPurchase:           func(amount string) string { return "fino a " + amount + " per acquisto" },
		PerDayBuys:            func(amount string) string { return "fino a " + amount + " al giorno" },
		PerWeekBuys:           func(amount string) string { return "fino a " + amount + " in qualsiasi arco di 7 giorni" },
		PerMonthBuys:          func(amount string) string { return "fino a " + amount + " in qualsiasi arco di 30 giorni" },
		FillsInToBuy:          "per acquistare compila e fa clic da solo sulle pagine del negozio, ma se un modulo chiede i tuoi dati te lo chiede",
		BuysAloneUpTo:         func(amount string) string { return "Acquista fino a " + amount + " per acquisto senza chiederti" },
		PurchasePastAsks:      "oltre uno qualsiasi di questi limiti, ti chiede ogni volta",
		PurchaseNewShop:       "la prima volta in un negozio dove non hai mai acquistato, ti chiede",
		PurchaseOwnStop:       "oltre il limite di sicurezza proprio di KIFF per la giornata, ti chiede",
		PurchaseOverRefusedAt: func(amount string) string { return "un acquisto oltre " + amount + " viene rifiutato" },
		PurchasesADay: func(n int64) string {
			if n == 1 {
				return "1 acquisto al giorno"
			}
			return "" + it.Count(n) + " acquisti al giorno"
		},
		PurchasesAnHour: func(n int64) string {
			if n == 1 {
				return "1 acquisto in qualsiasi arco di un'ora"
			}
			return "" + it.Count(n) + " acquisti in qualsiasi arco di un'ora"
		},
		AtShops:        func(list string) string { return "solo questi tipi di negozio: " + list + "" },
		DeliversOnlyTo: func(address string) string { return "consegna solo a: " + address },
		BuysOnlyAtOne: func(shop string) string {
			return "chiede prima di acquistare altrove che su " + shop + " o uno dei suoi indirizzi"
		},
		BuysOnlyAtSeveral: func(list string) string {
			return "chiede prima di acquistare altrove che su " + list + " o uno dei loro indirizzi"
		},
		OrdersFor:       func(who string) string { return "ordina a nome di: " + who },
		InvoicesTo:      func(who string) string { return "fatture intestate a: " + who },
		TypedNotChecked: "i dati dell'acquirente e della fattura sono inseriti al pagamento, senza verifica sulla pagina del negozio",
		PriceUpTo: func(amount, reasons string) string {
			return "può costare fino a " + amount + " in più di quanto mostrato, per " + reasons + ""
		},
		ShopKinds:           map[string]string{"stationery_stores_office_and_school_supply_stores": "cartolerie", "stationary_office_supplies_printing_and_writing_paper": "negozi di forniture per ufficio e carta", "book_stores": "librerie", "electronics_stores": "negozi di elettronica", "grocery_stores_supermarkets": "alimentari e supermercati"},
		PurchaseOverRefused: "un acquisto oltre un limite viene rifiutato",
		PriceReasons:        map[string]string{"shipping": "la spedizione", "tax": "le tasse"},
		PaysOnly:            func(list string) string { return "paga solo in questi modi, in quest'ordine: " + list },
		PayWays:             map[string]string{"shop_system": "una carta creata solo per questo ordine, tramite il sistema del negozio", "card_on_page": "una carta creata solo per questo ordine, sulla pagina del negozio", "chrome_ready": "pronto nel tuo Chrome, e paghi con la tua carta", "shop_page": "la pagina del negozio, aperta perché paghi tu"},
	}
}

func itRefused(n int) string {
	if n == 1 {
		return "1 chiamata che lo strumento ha rifiutato"
	}
	return it.Count(int64(n)) + " chiamate che lo strumento ha rifiutato"
}
