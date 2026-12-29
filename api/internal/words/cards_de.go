package words

import "strconv"

// German Card lines (du).
func init() {
	de.Cards = Cards{
		Money: MoneyStyle{Thousands: ".", CurrencyAfter: true, CurrencyGap: "\u00a0"}, NoCurrency: "(keine Währung)",

		UpToEach:    func(amount string) string { return "bis zu " + amount + " pro Aufruf" },
		AtMost:      func(total string) string { return "also höchstens " + total },
		PhoneNotice: "Anrufer müssen erfahren, dass eine KI diese Nummer beantwortet, wer du bist und wie man dich erreicht, warum ihre Anrufe angenommen werden, wie sie aufbewahrt werden und welche Rechte sie haben. Mit deiner Genehmigung bestätigst du, dass du diesen Hinweis veröffentlichst, bevor du die Nummer weitergibst.",
		PhoneClaim: func(number, credits string) string {
			return number + ": " + credits + " Credits im Monat, bis du sie zurückgibst. Mit deinem Ja wird diese Nummer einmal beansprucht: Die Credits des ersten Monats werden zurückgehalten und erst abgebucht, wenn sie dir gehört."
		},
		PhoneRelease: func(number string) string {
			return number + " zurückzugeben fragt dich jedes Mal und lässt sich nicht rückgängig machen."
		},
		PhoneClaimName:    "Eine Telefonnummer bekommen",
		Suggested:         func(term string) string { return "Vorschlag von Coach: " + term },
		Needed:            func(term string) string { return "Nötig für deinen Auftrag: " + term },
		FromWords:         func(quote, term string) string { return "Deine Worte " + quote + ": " + term },
		PhoneReleaseName:  "Eine Telefonnummer zurückgeben",
		LabelSep:          ": ",
		ListSep:           ", ",
		MoreAsksFirst:     "; bei mehr wirst du zuerst gefragt",
		ThenAsks:          ", danach wirst du gefragt",
		MoreRefused:       "; mehr wird abgelehnt",
		ThenRefused:       ", danach werden Aufrufe abgelehnt",
		EachCallAsks:      "Bei jedem Aufruf wirst du zuerst gefragt",
		AccessCallAsks:    "Ein Aufruf, der jemandem Zugriff geben würde, fragt dich zuerst",
		AccessCallRefused: "Ein Aufruf, der jemandem Zugriff geben würde, wird abgelehnt",
		EachCallRefused:   "Jeder Aufruf wird abgelehnt",
		NoAnswerMinutes: func(n int64) string {
			if n == 1 {
				return "Wenn du nicht innerhalb von 1 Minute antwortest, passiert nichts."
			}
			return "Wenn du nicht innerhalb von " + de.Count(n) + " Minuten antwortest, passiert nichts."
		},
		NoAnswerHours: func(n int64) string {
			if n == 1 {
				return "Wenn du nicht innerhalb von 1 Stunde antwortest, passiert nichts."
			}
			return "Wenn du nicht innerhalb von " + de.Count(n) + " Stunden antwortest, passiert nichts."
		},
		NoAnswerDays: func(n int64) string {
			if n == 1 {
				return "Wenn du nicht innerhalb von 1 Tag antwortest, passiert nichts."
			}
			return "Wenn du nicht innerhalb von " + de.Count(n) + " Tagen antwortest, passiert nichts."
		},
		GroupGoesAhead:       "läuft ohne Rückfrage",
		GroupAsksFirst:       "fragt dich zuerst",
		GroupHandsToYou:      "übergibt an dich",
		GroupCant:            "kann er nicht",
		CatRead:              "Lesen oder navigieren, auch Ergebnisseiten",
		CatSearch:            "Im Suchfeld der Website suchen oder filtern",
		CatChange:            "Etwas ändern",
		CatSend:              "Senden oder veröffentlichen",
		CatIdentity:          "Anmeldung oder Identität",
		CatDataOut:           "Weitergabe von Daten",
		CatMoney:             "Geld",
		LineUnclearAsks:      "Wenn er nicht erkennen kann, was ein Schritt bewirken würde, fragt er dich zuerst.",
		LineUnclearCant:      "Wenn er nicht erkennen kann, was ein Schritt bewirken würde, tut er ihn nicht.",
		LineClosedCant:       "Sonst kann er nichts senden, ändern oder teilen.",
		LineClosedCantAll:    "Er kann nichts senden, ändern oder teilen.",
		KindYouSaidUndoable:  func(tool string) string { return "Du hast gesagt, „" + tool + "“ lässt sich rückgängig machen." },
		KindYouSaidOnlyReads: func(tool string) string { return "Du hast gesagt, „" + tool + "“ liest nur." },
		KindYouSaidNoDelete:  func(tool string) string { return "Du hast gesagt, „" + tool + "“ ändert nur und löscht nicht." },
		KindRunsOnItsOwn:     "Es läuft selbstständig, für diesen Auftrag.",
		KindAsksEachTime:     "Es fragt dich jedes Mal.",
		CoachOwnToolsTitle:   "Coachs eigene Tools",
		CoachOwnToolsLine:    "Die Tools, die KIFF für Coach auflistet, jetzt und wenn die Liste wächst, und nur dieser Arten: Lesen (deine tafs, ihre Läufe, die angebotenen Pläne, öffentliche Webseiten und der Bildschirm dieser App, während Coach sie für dich bedient); Entwerfen (Änderungen an einem taf, Labels, Missionen und Notizen zu deinem Unternehmen, die in deinem Konto bleiben); eine Version testen, ohne dass etwas gesendet wird; und einen taf pausieren oder stoppen, was dich jedes Mal fragt. Damit sendet, zahlt oder löscht Coach nie etwas, teilt deine Daten nie außerhalb deines Kontos und schaltet nie eine Version live.",
		CoachToolAdded: func(tool string) string {
			return "KIFF hat „" + tool + "“ zu Coachs eigenen Tools hinzugefügt, von den Arten, für die du unterschrieben hast, ohne neue Unterschrift. Sonst hat sich an der Card nichts geändert."
		},
		CallCount: func(n int64) string {
			if n == 1 {
				return "1 Aufruf"
			}
			return de.Count(n) + " Aufrufe"
		},
		WindowAmount: map[string]string{"calendar_day": "insgesamt pro Tag", "rolling_24h": "in jedem Zeitraum von 24 Stunden",
			"rolling_1h": "in jedem Zeitraum von einer Stunde", "rolling_7d": "in jedem Zeitraum von 7 Tagen", "lifetime": "insgesamt"},
		WindowCount: map[string]string{"calendar_day": "pro Tag", "rolling_24h": "in jedem Zeitraum von 24 Stunden",
			"rolling_1h": "in jedem Zeitraum von einer Stunde", "rolling_7d": "in jedem Zeitraum von 7 Tagen", "lifetime": "insgesamt"},
		ForEach: func(item string) string { return "je " + item },

		Ordinal: func(n int64) string { return strconv.FormatInt(n, 10) + "." },
		WouldBe: func(limit, ordinal string) string { return limit + ": das wäre der " + ordinal },
		WouldBeFor: func(limit, ordinal, value string) string {
			return limit + ": das wäre der " + ordinal + " für " + value
		},
		OverCalls: func(limit int64, ordinal string) string {
			return "Über dem Limit von " + de.Count(limit) + " Aufrufen: das wäre der " + ordinal
		},
		KiffStopAsks:    "Läuft es an einem Tag einmal weit öfter als sonst, fragt KIFF dich zuerst.",
		KiffStopRefused: "Läuft es an einem Tag einmal weit öfter als sonst, stoppt KIFF es.",
		OverSafetyCeiling: func(limit int64, ordinal string) string {
			return "Über KIFFs Sicherheitsobergrenze von " + de.Count(limit) + " Aufrufen pro Tag: das wäre der " + ordinal
		},
		OverForOneCall: func(amount, limit string) string {
			return amount + " liegt über dem Limit von " + limit + " pro Aufruf"
		},
		OverTheTotal: func(amount, limit string) string {
			return amount + " würde die Summe von " + limit + " überschreiten"
		},
		OutsideCard:     "Außerhalb der Card",
		OverActionLimit: "Über dem Limit der Card für eine Aktion",
		OverCardTotal:   "Über der Summe der Card",
		NotCardResource: "Keine der Ressourcen der Card",

		PendingCalls: func(calls int) string {
			if calls == 1 {
				return "1 davon ist ein Aufruf, den das Tool abgelehnt hat. Er zählt, bis KIFF bestätigen kann, dass nichts passiert ist."
			}
			return de.Count(int64(calls)) + " davon sind Aufrufe, die das Tool abgelehnt hat. Sie zählen, bis KIFF bestätigen kann, dass nichts passiert ist."
		},
		PendingNoUnit: func(calls int) string {
			return "Ein Teil davon stammt aus " + deRefused(calls) + ". Er zählt, bis KIFF bestätigen kann, dass nichts bewegt wurde."
		},
		PendingAmount: func(amount string, calls int) string {
			return amount + " davon stammen aus " + deRefused(calls) + ". Das zählt, bis KIFF bestätigen kann, dass nichts bewegt wurde."
		},

		CardOf:                func(label string) string { return "Card von " + label },
		TafCard:               "Die Card des tafs",
		OpensMoney:            "Darf Geld bewegen",
		OpensDelete:           "Darf löschen",
		OpensIrreversible:     "Darf tun, was sich nicht rückgängig machen lässt",
		OnlyWhen:              func(arg, value string) string { return "nur wenn " + arg + " " + value + " ist" },
		OnlyTo:                func(list string) string { return "nur an: " + list },
		OnlyOneOf:             func(arg, list string) string { return "nur wenn " + arg + " eines davon ist: " + list },
		BuysAsks:              "Kauft: fragt dich jedes Mal",
		BuysWithin:            "Kauft innerhalb dieser Grenzen, ohne dich zu fragen",
		PerPurchase:           func(amount string) string { return "bis " + amount + " pro Kauf" },
		PerDayBuys:            func(amount string) string { return "bis " + amount + " pro Tag" },
		PerWeekBuys:           func(amount string) string { return "bis " + amount + " in jedem Zeitraum von 7 Tagen" },
		PerMonthBuys:          func(amount string) string { return "bis " + amount + " in jedem Zeitraum von 30 Tagen" },
		FillsInToBuy:          "zum Kaufen füllt er auf den Seiten des Shops selbst Felder aus und klickt, aber bei einem Formular, das deine Daten verlangt, fragt er dich",
		BuysAloneUpTo:         func(amount string) string { return "Kauft bis " + amount + " pro Kauf, ohne dich zu fragen" },
		PurchasePastAsks:      "über einer dieser Grenzen fragt es dich jedes Mal",
		PurchaseNewShop:       "das erste Mal bei einem Shop, bei dem du noch nichts gekauft hast, fragt es dich",
		PurchaseOwnStop:       "über KIFFs eigener Sicherheitsgrenze für den Tag fragt es dich",
		PurchaseOverRefusedAt: func(amount string) string { return "ein Kauf über " + amount + " wird abgelehnt" },
		PurchasesADay: func(n int64) string {
			if n == 1 {
				return "1 Kauf pro Tag"
			}
			return "" + de.Count(n) + " Käufe pro Tag"
		},
		PurchasesAnHour: func(n int64) string {
			if n == 1 {
				return "1 Kauf in jedem Zeitraum von einer Stunde"
			}
			return "" + de.Count(n) + " Käufe in jedem Zeitraum von einer Stunde"
		},
		AtShops:        func(list string) string { return "nur diese Geschäftsarten: " + list + "" },
		DeliversOnlyTo: func(address string) string { return "liefert nur an: " + address },
		BuysOnlyAtOne: func(shop string) string {
			return "fragt, bevor es anderswo kauft als bei " + shop + " oder unter einer seiner eigenen Adressen"
		},
		BuysOnlyAtSeveral: func(list string) string {
			return "fragt, bevor es anderswo kauft als bei " + list + " oder unter einer ihrer eigenen Adressen"
		},
		OrdersFor:       func(who string) string { return "bestellt im Namen von: " + who },
		InvoicesTo:      func(who string) string { return "Rechnungen ausgestellt auf: " + who },
		TypedNotChecked: "Käufer- und Rechnungsangaben werden an der Kasse eingetragen, aber nicht mit der Seite des Shops abgeglichen",
		PriceUpTo: func(amount, reasons string) string {
			return "darf bis " + amount + " mehr kosten als angezeigt, für " + reasons + ""
		},
		ShopKinds:           map[string]string{"stationery_stores_office_and_school_supply_stores": "Schreibwarenläden", "stationary_office_supplies_printing_and_writing_paper": "Bürobedarf- und Papierläden", "book_stores": "Buchhandlungen", "electronics_stores": "Elektronikgeschäfte", "grocery_stores_supermarkets": "Lebensmittelgeschäfte und Supermärkte"},
		PurchaseOverRefused: "ein Kauf über einer Grenze wird abgelehnt",
		PriceReasons:        map[string]string{"shipping": "Versand", "tax": "Steuern"},
		PaysOnly:            func(list string) string { return "bezahlt nur auf diese Arten, in dieser Reihenfolge: " + list },
		PayWays:             map[string]string{"shop_system": "eine Karte nur für diese Bestellung, über das eigene System des Shops", "card_on_page": "eine Karte nur für diese Bestellung, auf der Seite des Shops", "chrome_ready": "bereit in deinem Chrome, und du bezahlst mit deiner eigenen Karte", "shop_page": "die Seite des Shops, für dich geöffnet, damit du selbst bezahlst"},
	}
}

// deRefused is "1 Aufruf, den das Tool abgelehnt hat", in the dative after "aus".
func deRefused(n int) string {
	if n == 1 {
		return "1 Aufruf, den das Tool abgelehnt hat"
	}
	return de.Count(int64(n)) + " Aufrufen, die das Tool abgelehnt hat"
}
