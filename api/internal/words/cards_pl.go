package words

import "strconv"

// Polish Card lines (ty). Counts take Polish's plural forms; thousands and
// the euro take a non-breaking space: "1 250,50 €".
func init() {
	pl.Cards = Cards{
		Money: MoneyStyle{Thousands: " ", CurrencyAfter: true, CurrencyGap: " "}, NoCurrency: "(bez waluty)",

		UpToEach:    func(amount string) string { return "do " + amount + " na wywołanie" },
		AtMost:      func(total string) string { return "czyli najwyżej " + total },
		PhoneNotice: "Dzwoniący muszą wiedzieć, że na tej linii odpowiada AI, kim jesteś i jak się z tobą skontaktować, po co przyjmowane są ich połączenia, jak są przechowywane i jakie mają prawa. Zatwierdzając, potwierdzasz, że opublikujesz tę informację, zanim podasz numer.",
		PhoneClaim: func(number, credits string) string {
			return number + ": kredyty miesięcznie: " + credits + ", dopóki go nie oddasz. Twoje „tak” zajmuje ten numer jeden raz: kredyty za pierwszy miesiąc pozostają oczekujące i są pobierane dopiero, gdy numer będzie Twój."
		},
		PhoneRelease: func(number string) string {
			return "Oddanie numeru " + number + " za każdym razem wymaga Twojej zgody i nie da się go cofnąć."
		},
		PhoneClaimName:    "Uzyskanie numeru telefonu",
		Suggested:         func(term string) string { return "Propozycja Coacha: " + term },
		Needed:            func(term string) string { return "Potrzebne do tego, o co prosisz: " + term },
		FromWords:         func(quote, term string) string { return "Twoje słowa " + quote + ": " + term },
		PhoneReleaseName:  "Oddanie numeru telefonu",
		LabelSep:          ": ",
		ListSep:           ", ",
		MoreAsksFirst:     "; powyżej tego najpierw Cię zapyta",
		ThenAsks:          ", potem Cię zapyta",
		MoreRefused:       "; powyżej tego jest odrzucane",
		ThenRefused:       ", potem wywołania są odrzucane",
		EachCallAsks:      "Każde wywołanie wymaga najpierw Twojej zgody",
		AccessCallAsks:    "Wywołanie, które dałoby komuś dostęp, wymaga najpierw Twojej zgody",
		AccessCallRefused: "Wywołanie, które dałoby komuś dostęp, jest odrzucane",
		EachCallRefused:   "Każde wywołanie jest odrzucane",
		NoAnswerMinutes: func(n int64) string {
			unit := "minut"
			if n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14) {
				unit = "minut"
			}
			if n == 1 {
				return "Jeśli nie odpowiesz w ciągu 1 minuty, nic się nie dzieje."
			}
			return "Jeśli nie odpowiesz w ciągu " + pl.Count(n) + " " + unit + ", nic się nie dzieje."
		},
		NoAnswerHours: func(n int64) string {
			unit := "godzin"
			if n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14) {
				unit = "godzin"
			}
			if n == 1 {
				return "Jeśli nie odpowiesz w ciągu 1 godziny, nic się nie dzieje."
			}
			return "Jeśli nie odpowiesz w ciągu " + pl.Count(n) + " " + unit + ", nic się nie dzieje."
		},
		NoAnswerDays: func(n int64) string {
			unit := "dni"
			if n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14) {
				unit = "dni"
			}
			if n == 1 {
				return "Jeśli nie odpowiesz w ciągu 1 dnia, nic się nie dzieje."
			}
			return "Jeśli nie odpowiesz w ciągu " + pl.Count(n) + " " + unit + ", nic się nie dzieje."
		},
		GroupGoesAhead:       "działa bez pytania",
		GroupAsksFirst:       "najpierw pyta Ciebie",
		GroupHandsToYou:      "przekazuje Tobie",
		GroupCant:            "nie może",
		CatRead:              "Czytanie lub nawigacja, w tym strony wyników",
		CatSearch:            "Wyszukiwanie w polu witryny lub filtrowanie",
		CatChange:            "Zmiana czegoś",
		CatSend:              "Wysyłanie lub publikowanie",
		CatIdentity:          "Logowanie lub tożsamość",
		CatDataOut:           "Dane wychodzące na zewnątrz",
		CatMoney:             "Pieniądze",
		LineUnclearAsks:      "Jeśli nie potrafi rozpoznać, co zrobiłby dany krok, najpierw pyta Ciebie.",
		LineUnclearCant:      "Jeśli nie potrafi rozpoznać, co zrobiłby dany krok, nie robi go.",
		LineClosedCant:       "Nie może wysłać, zmienić ani udostępnić niczego więcej.",
		LineClosedCantAll:    "Nie może niczego wysłać, zmienić ani udostępnić.",
		KindYouSaidUndoable:  func(tool string) string { return "Według Ciebie „" + tool + "” da się cofnąć." },
		KindYouSaidOnlyReads: func(tool string) string { return "Według Ciebie „" + tool + "” tylko odczytuje." },
		KindYouSaidNoDelete:  func(tool string) string { return "Według Ciebie „" + tool + "” tylko zmienia, nie usuwa." },
		KindRunsOnItsOwn:     "Robi to sam, dla tego zadania.",
		KindAsksEachTime:     "Pyta Cię za każdym razem.",
		CoachOwnToolsTitle:   "Własne narzędzia Coacha",
		CoachOwnToolsLine:    "Narzędzia, które KIFF wymienia dla Coacha, teraz i w miarę rozrastania się listy, i tylko tych rodzajów: odczyt (Twoje tafy, ich uruchomienia, plany w sprzedaży, publiczne strony internetowe oraz ekran tej aplikacji, gdy Coach ją za Ciebie obsługuje); przygotowanie (zmiany w tafie, etykiety, misje i notatki o Twojej firmie przechowywane na Twoim koncie); wypróbowanie wersji bez wysyłania czegokolwiek; oraz wstrzymanie lub zatrzymanie tafa, o co pyta Cię za każdym razem. Dzięki nim Coach nigdy niczego nie wysyła, nie płaci, nie usuwa, nie udostępnia Twoich danych poza Twoim kontem ani nie uruchamia wersji.",
		CoachToolAdded: func(tool string) string {
			return "KIFF dodał „" + tool + "” do własnych narzędzi Coacha, z rodzajów, które podpisałeś, bez nowego podpisu. Nic innego w Card się nie zmieniło."
		},
		CallCount: func(n int64) string { return pl.Count(n) + " " + plCalls(n) },
		WindowAmount: map[string]string{"calendar_day": "łącznie dziennie", "rolling_24h": "w dowolnych 24 godzinach",
			"rolling_1h": "w dowolnej godzinie", "rolling_7d": "w dowolnych 7 dniach", "lifetime": "łącznie"},
		WindowCount: map[string]string{"calendar_day": "dziennie", "rolling_24h": "w dowolnych 24 godzinach",
			"rolling_1h": "w dowolnej godzinie", "rolling_7d": "w dowolnych 7 dniach", "lifetime": "łącznie"},
		ForEach: func(item string) string { return "dla każdej wartości " + item },

		Ordinal: func(n int64) string { return strconv.FormatInt(n, 10) + "." },
		WouldBe: func(limit, ordinal string) string { return limit + ": to byłoby " + ordinal + " wywołanie" },
		WouldBeFor: func(limit, ordinal, value string) string {
			return limit + ": to byłoby " + ordinal + " wywołanie dla " + value
		},
		OverCalls: func(limit int64, ordinal string) string {
			of := "wywołań"
			if limit == 1 {
				of = "wywołania"
			}
			return "Ponad limit " + pl.Count(limit) + " " + of + ": to byłoby " + ordinal + " wywołanie"
		},
		KiffStopAsks:    "Jeśli któregoś dnia uruchomi się znacznie częściej niż zwykle, KIFF najpierw Cię zapyta.",
		KiffStopRefused: "Jeśli któregoś dnia uruchomi się znacznie częściej niż zwykle, KIFF go zatrzyma.",
		OverSafetyCeiling: func(limit int64, ordinal string) string {
			of := "wywołań"
			if limit == 1 {
				of = "wywołania"
			}
			return "Ponad pułap bezpieczeństwa KIFF (" + pl.Count(limit) + " " + of + " dziennie): to byłoby " + ordinal + " wywołanie"
		},
		OverForOneCall: func(amount, limit string) string {
			return amount + " przekracza limit " + limit + " na jedno wywołanie"
		},
		OverTheTotal:    func(amount, limit string) string { return amount + " przekroczyłoby sumę " + limit },
		OutsideCard:     "Poza Card",
		OverActionLimit: "Ponad limit Card dla jednej akcji",
		OverCardTotal:   "Ponad sumę Card",
		NotCardResource: "Nie jest jednym z zasobów Card",

		PendingCalls: func(calls int) string {
			if calls == 1 {
				return "1 z nich to wywołanie, które narzędzie odrzuciło. Liczy się, dopóki KIFF nie potwierdzi, że nic się nie stało."
			}
			return pl.Count(int64(calls)) + " z nich to " + plCalls(int64(calls)) + ", które narzędzie odrzuciło. Liczą się, dopóki KIFF nie potwierdzi, że nic się nie stało."
		},
		PendingNoUnit: func(calls int) string {
			return "Część pochodzi z " + plRefused(calls) + ". Liczy się, dopóki KIFF nie potwierdzi, że nic się nie zmieniło."
		},
		PendingAmount: func(amount string, calls int) string {
			return amount + " z tego pochodzi z " + plRefused(calls) + ". Liczy się, dopóki KIFF nie potwierdzi, że nic się nie zmieniło."
		},

		CardOf:                func(label string) string { return "Card – " + label },
		TafCard:               "Card tafa",
		OpensMoney:            "Może przenosić pieniądze",
		OpensDelete:           "Może usuwać",
		OpensIrreversible:     "Może robić to, czego nie da się cofnąć",
		OnlyWhen:              func(arg, value string) string { return "tylko gdy " + arg + " to " + value + "" },
		OnlyTo:                func(list string) string { return "tylko do: " + list },
		OnlyOneOf:             func(arg, list string) string { return "tylko gdy " + arg + " to jedno z: " + list },
		BuysAsks:              "Zakupy: pyta Cię za każdym razem",
		BuysWithin:            "Kupuje w tych limitach bez pytania Cię",
		PerPurchase:           func(amount string) string { return "do " + amount + " za zakup" },
		PerDayBuys:            func(amount string) string { return "do " + amount + " dziennie" },
		PerWeekBuys:           func(amount string) string { return "do " + amount + " w dowolnych 7 dniach" },
		PerMonthBuys:          func(amount string) string { return "do " + amount + " w dowolnych 30 dniach" },
		FillsInToBuy:          "aby kupić, sam wypełnia i klika na stronach sklepu, ale przy formularzu, który prosi o Twoje dane, pyta Ciebie",
		BuysAloneUpTo:         func(amount string) string { return "Kupuje do " + amount + " za zakup bez pytania Cię" },
		PurchasePastAsks:      "powyżej któregokolwiek z tych limitów pyta Cię za każdym razem",
		PurchaseNewShop:       "za pierwszym razem w sklepie, w którym jeszcze nic nie kupiono, pyta Cię",
		PurchaseOwnStop:       "powyżej własnego dziennego limitu bezpieczeństwa KIFF pyta Cię",
		PurchaseOverRefusedAt: func(amount string) string { return "zakup powyżej " + amount + " jest odrzucany" },
		PurchasesADay: func(n int64) string {
			switch {
			case n == 1:
				return "1 zakup dziennie"
			case n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14):
				return "" + pl.Count(n) + " zakupy dziennie"
			}
			return "" + pl.Count(n) + " zakupów dziennie"
		},
		PurchasesAnHour: func(n int64) string {
			switch {
			case n == 1:
				return "1 zakup w dowolnej godzinie"
			case n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14):
				return "" + pl.Count(n) + " zakupy w dowolnej godzinie"
			}
			return "" + pl.Count(n) + " zakupów w dowolnej godzinie"
		},
		AtShops:        func(list string) string { return "tylko te rodzaje sklepów: " + list + "" },
		DeliversOnlyTo: func(address string) string { return "dostarcza tylko na adres: " + address },
		BuysOnlyAtOne: func(shop string) string {
			return "pyta, zanim kupi gdziekolwiek poza " + shop + " lub jednym z jego własnych adresów"
		},
		BuysOnlyAtSeveral: func(list string) string {
			return "pyta, zanim kupi gdziekolwiek poza " + list + " lub jednym z ich własnych adresów"
		},
		OrdersFor:       func(who string) string { return "zamawia w imieniu: " + who },
		InvoicesTo:      func(who string) string { return "faktury na: " + who },
		TypedNotChecked: "dane kupującego i faktury są wpisywane przy płatności, bez sprawdzania na stronie sklepu",
		PriceUpTo: func(amount, reasons string) string {
			return "może kosztować do " + amount + " więcej niż pokazano, za " + reasons + ""
		},
		ShopKinds:           map[string]string{"stationery_stores_office_and_school_supply_stores": "sklepy papiernicze", "stationary_office_supplies_printing_and_writing_paper": "sklepy z artykułami biurowymi i papierem", "book_stores": "księgarnie", "electronics_stores": "sklepy z elektroniką", "grocery_stores_supermarkets": "sklepy spożywcze i supermarkety"},
		PurchaseOverRefused: "zakup ponad limit jest odrzucany",
		PriceReasons:        map[string]string{"shipping": "wysyłkę", "tax": "podatki"},
		PaysOnly:            func(list string) string { return "płaci tylko w te sposoby, w tej kolejności: " + list },
		PayWays:             map[string]string{"shop_system": "karta utworzona tylko dla tego zamówienia, przez własny system sklepu", "card_on_page": "karta utworzona tylko dla tego zamówienia, na stronie sklepu", "chrome_ready": "gotowe w Twoim Chrome, a Ty płacisz własną kartą", "shop_page": "strona sklepu, otwarta, aby zapłacić samodzielnie"},
	}
}

// plCalls is "wywołanie" in the form n takes: 1 wywołanie, 2 wywołania,
// 5 wywołań.
func plCalls(n int64) string {
	switch {
	case n == 1:
		return "wywołanie"
	case plFew(int(n % 1000)):
		return "wywołania"
	}
	return "wywołań"
}

// plRefused is the refused calls after "z", in the genitive: "z 1
// wywołania", "z 3 wywołań".
func plRefused(n int) string {
	if n == 1 {
		return "1 wywołania, które narzędzie odrzuciło"
	}
	return pl.Count(int64(n)) + " wywołań, które narzędzie odrzuciło"
}
