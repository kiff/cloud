package words

import "strconv"

// Dutch Card lines (je). The euro goes before the amount: "€ 1.250,50".
func init() {
	nl.Cards = Cards{
		Money: MoneyStyle{Thousands: ".", CurrencyGap: "\u00a0"}, NoCurrency: "(geen valuta)",

		UpToEach:    func(amount string) string { return "tot " + amount + " per aanroep" },
		AtMost:      func(total string) string { return "dus hooguit " + total },
		PhoneNotice: "Bellers moeten horen dat een AI deze lijn beantwoordt, wie je bent en hoe ze je bereiken, waarom hun gesprekken worden aangenomen, hoe ze worden bewaard en welke rechten ze hebben. Met je goedkeuring bevestig je dat je die melding publiceert voordat je het nummer bekendmaakt.",
		PhoneClaim: func(number, credits string) string {
			return number + ": " + credits + " credits per maand, tot je het teruggeeft. Met je ja claim je dit nummer, één keer: de credits van de eerste maand worden vastgehouden en pas afgeschreven als het van jou is."
		},
		PhoneRelease: func(number string) string {
			return "Voor het teruggeven van " + number + " wordt het je elke keer gevraagd, en het kan niet ongedaan worden gemaakt."
		},
		PhoneClaimName:    "Een telefoonnummer krijgen",
		Suggested:         func(term string) string { return "Voorstel van Coach: " + term },
		Needed:            func(term string) string { return "Nodig voor wat je vroeg: " + term },
		FromWords:         func(quote, term string) string { return "Je eigen woorden " + quote + ": " + term },
		PhoneReleaseName:  "Een telefoonnummer teruggeven",
		LabelSep:          ": ",
		ListSep:           ", ",
		MoreAsksFirst:     "; voor meer vraagt het je eerst",
		ThenAsks:          ", daarna vraagt het je",
		MoreRefused:       "; meer wordt geweigerd",
		ThenRefused:       ", daarna worden aanroepen geweigerd",
		EachCallAsks:      "Elke aanroep vraagt je eerst",
		AccessCallAsks:    "Een aanroep die iemand toegang zou geven, vraagt je eerst",
		AccessCallRefused: "Een aanroep die iemand toegang zou geven, wordt geweigerd",
		EachCallRefused:   "Elke aanroep wordt geweigerd",
		NoAnswerMinutes: func(n int64) string {
			if n == 1 {
				return "Als je niet binnen 1 minuut antwoordt, gebeurt er niets."
			}
			return "Als je niet binnen " + nl.Count(n) + " minuten antwoordt, gebeurt er niets."
		},
		NoAnswerHours: func(n int64) string {
			if n == 1 {
				return "Als je niet binnen 1 uur antwoordt, gebeurt er niets."
			}
			return "Als je niet binnen " + nl.Count(n) + " uur antwoordt, gebeurt er niets."
		},
		NoAnswerDays: func(n int64) string {
			if n == 1 {
				return "Als je niet binnen 1 dag antwoordt, gebeurt er niets."
			}
			return "Als je niet binnen " + nl.Count(n) + " dagen antwoordt, gebeurt er niets."
		},
		GroupGoesAhead:       "gaat door zonder te vragen",
		GroupAsksFirst:       "vraagt het je eerst",
		GroupHandsToYou:      "geeft het aan jou",
		GroupCant:            "kan het niet",
		CatRead:              "Lezen of navigeren, ook resultatenpagina's",
		CatSearch:            "Zoeken in het zoekvak van de site, of filteren",
		CatChange:            "Iets wijzigen",
		CatSend:              "Verzenden of publiceren",
		CatIdentity:          "Inloggen of identiteit",
		CatDataOut:           "Gegevens die naar buiten gaan",
		CatMoney:             "Geld",
		LineUnclearAsks:      "Als het niet kan zien wat een stap zou doen, vraagt het je eerst.",
		LineUnclearCant:      "Als het niet kan zien wat een stap zou doen, doet het die niet.",
		LineClosedCant:       "Verder kan het niets versturen, wijzigen of delen.",
		LineClosedCantAll:    "Het kan niets versturen, wijzigen of delen.",
		KindYouSaidUndoable:  func(tool string) string { return "Je zei dat “" + tool + "” ongedaan kan worden gemaakt." },
		KindYouSaidOnlyReads: func(tool string) string { return "Je zei dat “" + tool + "” alleen leest." },
		KindYouSaidNoDelete:  func(tool string) string { return "Je zei dat “" + tool + "” alleen wijzigt en niets verwijdert." },
		KindRunsOnItsOwn:     "Hij doet het zelf, voor deze taak.",
		KindAsksEachTime:     "Hij vraagt het je elke keer.",
		CoachOwnToolsTitle:   "Coachs eigen tools",
		CoachOwnToolsLine:    "De tools die KIFF voor Coach opsomt, nu en naarmate de lijst groeit, en alleen van deze soorten: lezen (je tafs, hun runs, de abonnementen die te koop zijn, openbare webpagina's en het scherm van deze app terwijl Coach die voor je bedient); voorbereiden (wijzigingen aan een taf, labels, missies en notities over je bedrijf die in je account blijven); een versie proberen zonder iets te versturen; en een taf pauzeren of stoppen, wat je elke keer gevraagd wordt. Daarmee verstuurt, betaalt of verwijdert Coach nooit iets, deelt je gegevens nooit buiten je account en zet nooit een versie live.",
		CoachToolAdded: func(tool string) string {
			return "KIFF heeft “" + tool + "” toegevoegd aan Coachs eigen tools, van de soorten waarvoor je hebt getekend, zonder nieuwe handtekening. Verder is er niets aan de Card veranderd."
		},
		CallCount: func(n int64) string {
			if n == 1 {
				return "1 aanroep"
			}
			return nl.Count(n) + " aanroepen"
		},
		WindowAmount: map[string]string{"calendar_day": "in totaal per dag", "rolling_24h": "in elke periode van 24 uur",
			"rolling_1h": "in elke periode van een uur", "rolling_7d": "in elke periode van 7 dagen", "lifetime": "in totaal"},
		WindowCount: map[string]string{"calendar_day": "per dag", "rolling_24h": "in elke periode van 24 uur",
			"rolling_1h": "in elke periode van een uur", "rolling_7d": "in elke periode van 7 dagen", "lifetime": "in totaal"},
		ForEach: func(item string) string { return "per " + item },

		Ordinal: func(n int64) string { return strconv.FormatInt(n, 10) + "e" },
		WouldBe: func(limit, ordinal string) string { return limit + ": dit zou de " + ordinal + " zijn" },
		WouldBeFor: func(limit, ordinal, value string) string {
			return limit + ": dit zou de " + ordinal + " voor " + value + " zijn"
		},
		OverCalls: func(limit int64, ordinal string) string {
			return "Boven de limiet van " + nl.Count(limit) + " aanroepen: dit zou de " + ordinal + " zijn"
		},
		KiffStopAsks:    "Als het op een dag veel vaker draait dan normaal, vraagt KIFF het je eerst.",
		KiffStopRefused: "Als het op een dag veel vaker draait dan normaal, stopt KIFF het.",
		OverSafetyCeiling: func(limit int64, ordinal string) string {
			return "Boven het veiligheidsplafond van KIFF (" + nl.Count(limit) + " aanroepen per dag): dit zou de " + ordinal + " zijn"
		},
		OverForOneCall: func(amount, limit string) string {
			return amount + " ligt boven de limiet van " + limit + " per aanroep"
		},
		OverTheTotal:    func(amount, limit string) string { return amount + " zou boven het totaal van " + limit + " gaan" },
		OutsideCard:     "Buiten de Card",
		OverActionLimit: "Boven de limiet van de Card voor één actie",
		OverCardTotal:   "Boven het totaal van de Card",
		NotCardResource: "Niet een van de bronnen van de Card",

		PendingCalls: func(calls int) string {
			if calls == 1 {
				return "1 daarvan is een aanroep die de tool weigerde. Die telt mee tot KIFF kan bevestigen dat er niets is gebeurd."
			}
			return nl.Count(int64(calls)) + " daarvan zijn aanroepen die de tool weigerde. Die tellen mee tot KIFF kan bevestigen dat er niets is gebeurd."
		},
		PendingNoUnit: func(calls int) string {
			return "Een deel komt van " + nlRefused(calls) + ". Dat telt mee tot KIFF kan bevestigen dat er niets is verplaatst."
		},
		PendingAmount: func(amount string, calls int) string {
			return amount + " daarvan komt van " + nlRefused(calls) + ". Dat telt mee tot KIFF kan bevestigen dat er niets is verplaatst."
		},

		CardOf:                func(label string) string { return "Card van " + label },
		TafCard:               "De Card van het taf",
		OpensMoney:            "Mag geld verplaatsen",
		OpensDelete:           "Mag verwijderen",
		OpensIrreversible:     "Mag doen wat niet ongedaan kan worden",
		OnlyWhen:              func(arg, value string) string { return "alleen als " + arg + " " + value + " is" },
		OnlyTo:                func(list string) string { return "alleen aan: " + list },
		OnlyOneOf:             func(arg, list string) string { return "alleen als " + arg + " een van deze is: " + list },
		BuysAsks:              "Aankopen: vraagt het je elke keer",
		BuysWithin:            "Koopt binnen deze grenzen zonder het je te vragen",
		PerPurchase:           func(amount string) string { return "tot " + amount + " per aankoop" },
		PerDayBuys:            func(amount string) string { return "tot " + amount + " per dag" },
		PerWeekBuys:           func(amount string) string { return "tot " + amount + " in elke periode van 7 dagen" },
		PerMonthBuys:          func(amount string) string { return "tot " + amount + " in elke periode van 30 dagen" },
		FillsInToBuy:          "om te kopen vult het zelf velden in en klikt het op de pagina's van de winkel, maar bij een formulier dat om je gegevens vraagt, vraagt het eerst jou",
		BuysAloneUpTo:         func(amount string) string { return "Koopt tot " + amount + " per aankoop zonder het je te vragen" },
		PurchasePastAsks:      "boven een van deze grenzen vraagt het je elke keer",
		PurchaseNewShop:       "de eerste keer bij een winkel waar je nog niet hebt gekocht, vraagt het je",
		PurchaseOwnStop:       "boven de eigen veiligheidsgrens van KIFF voor de dag vraagt het je",
		PurchaseOverRefusedAt: func(amount string) string { return "een aankoop boven " + amount + " wordt geweigerd" },
		PurchasesADay: func(n int64) string {
			if n == 1 {
				return "1 aankoop per dag"
			}
			return "" + nl.Count(n) + " aankopen per dag"
		},
		PurchasesAnHour: func(n int64) string {
			if n == 1 {
				return "1 aankoop in elke periode van een uur"
			}
			return "" + nl.Count(n) + " aankopen in elke periode van een uur"
		},
		AtShops:        func(list string) string { return "alleen deze soorten winkels: " + list + "" },
		DeliversOnlyTo: func(address string) string { return "levert alleen af op: " + address },
		BuysOnlyAtOne: func(shop string) string {
			return "vraagt het eerst voordat het ergens anders koopt dan bij " + shop + " of op een van zijn eigen adressen"
		},
		BuysOnlyAtSeveral: func(list string) string {
			return "vraagt het eerst voordat het ergens anders koopt dan bij " + list + " of op een van hun eigen adressen"
		},
		OrdersFor:       func(who string) string { return "bestelt op naam van: " + who },
		InvoicesTo:      func(who string) string { return "facturen op naam van: " + who },
		TypedNotChecked: "koper- en factuurgegevens worden bij het afrekenen ingevuld, niet gecontroleerd op de pagina van de winkel",
		PriceUpTo: func(amount, reasons string) string {
			return "mag tot " + amount + " meer kosten dan getoond, voor " + reasons + ""
		},
		ShopKinds:           map[string]string{"stationery_stores_office_and_school_supply_stores": "kantoorboekhandels", "stationary_office_supplies_printing_and_writing_paper": "winkels voor kantoorartikelen en papier", "book_stores": "boekhandels", "electronics_stores": "elektronicawinkels", "grocery_stores_supermarkets": "levensmiddelenwinkels en supermarkten"},
		PurchaseOverRefused: "een aankoop boven een grens wordt geweigerd",
		PriceReasons:        map[string]string{"shipping": "verzending", "tax": "belasting"},
		PaysOnly:            func(list string) string { return "betaalt alleen op deze manieren, in deze volgorde: " + list },
		PayWays:             map[string]string{"shop_system": "een kaart alleen voor deze bestelling, via het eigen systeem van de winkel", "card_on_page": "een kaart alleen voor deze bestelling, op de pagina van de winkel", "chrome_ready": "klaargezet in je Chrome, en je betaalt met je eigen kaart", "shop_page": "de pagina van de winkel, voor je geopend zodat je zelf betaalt"},
	}
}

func nlRefused(n int) string {
	if n == 1 {
		return "1 aanroep die de tool weigerde"
	}
	return nl.Count(int64(n)) + " aanroepen die de tool weigerde"
}
