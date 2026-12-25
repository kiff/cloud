package words

// "Did this happen?" of a call that isn't money, in KIFF's other languages, each in the register of its own words here.
// at(vendor) is the place, with its preposition, and "" takes the app.

func atOr(vendor, at, otherwise string) string {
	if vendor == "" {
		return otherwise
	}
	return at + vendor
}

var happenedAgainDE = HappenedAgain{
	Why: func(taf string) string {
		return orSaid(taf, "Dein taf") + " will das gleich noch einmal tun. Das erste wurde gesendet, aber seine Antwort ging verloren, deshalb wird es kein zweites Mal gesendet, bis du sagst, ob das erste durchgegangen ist."
	},
	YesDetail: func(taf string) string {
		return "Das zweite wird nicht gesendet. " + orSaid(taf, "Dein taf") + " erfährt, dass das erste erledigt ist."
	},
	NoDetail: func(vendor string) string {
		return "Das zweite geht einmal raus, so wie seine Card es erlaubt. " + atOr(vendor, "Bei ", "In der App") + " wird nichts rückgängig gemacht."
	},
	NotSureDetail: func(vendor string) string {
		return "Coach sieht sich mit dir die Aufzeichnungen " + atOr(vendor, "von ", "der App") + " an. Antwortet niemand rechtzeitig, wird das zweite nicht gesendet."
	},
	AfterTheNo: func(vendor string) string {
		return "Das zweite geht einmal raus, so wie seine Card es erlaubt. Ist das erste doch durchgegangen, ist es dann zweimal passiert: Prüfe es " + atOr(vendor, "bei ", "in der App") + " und sag es Coach."
	},
}

var happenedAgainES = HappenedAgain{
	Why: func(taf string) string {
		return orSaid(taf, "Tu taf") + " está a punto de volver a hacerlo. Lo primero se envió, pero su respuesta se perdió, así que no se envía una segunda vez hasta que digas si lo primero se hizo."
	},
	YesDetail: func(taf string) string {
		return "Lo segundo no se envía. A " + orSaid(taf, "tu taf") + " se le dice que lo primero ya se hizo."
	},
	NoDetail: func(vendor string) string {
		return "Lo segundo sale, una vez, como permite su Card. En " + orSaid(vendor, "la app") + " no se revierte nada."
	},
	NotSureDetail: func(vendor string) string {
		return "Coach mira contigo los registros de " + orSaid(vendor, "la app") + ". Si nadie responde a tiempo, lo segundo no se envía."
	},
	AfterTheNo: func(vendor string) string {
		return "Lo segundo sale, una vez, como permite su Card. Si lo primero sí se hizo, habrá pasado dos veces: compruébalo en " + orSaid(vendor, "la app") + " y díselo a Coach."
	},
}

var happenedAgainFR = HappenedAgain{
	Why: func(taf string) string {
		return orSaid(taf, "Votre taf") + " s'apprête à le refaire. Le premier a été envoyé, mais sa réponse s'est perdue : le second n'est donc pas envoyé tant que vous n'avez pas dit si le premier est passé."
	},
	YesDetail: func(taf string) string {
		return "Le second n'est pas envoyé. " + orSaid(taf, "Votre taf") + " apprend que le premier a été fait."
	},
	NoDetail: func(vendor string) string {
		return "Le second part, une fois, comme sa Card le permet. Rien n'est annulé " + atOr(vendor, "chez ", "dans l'app") + "."
	},
	NotSureDetail: func(vendor string) string {
		return "Coach consulte avec vous l'historique " + atOr(vendor, "de ", "de l'app") + ". Si personne ne répond à temps, le second n'est pas envoyé."
	},
	AfterTheNo: func(vendor string) string {
		return "Le second part, une fois, comme sa Card le permet. Si le premier est passé malgré tout, cela sera arrivé deux fois : vérifiez " + atOr(vendor, "chez ", "dans l'app") + " et dites-le à Coach."
	},
}

var happenedAgainIT = HappenedAgain{
	Why: func(taf string) string {
		return orSaid(taf, "Il tuo taf") + " sta per farlo di nuovo. Il primo è stato inviato, ma la sua risposta è andata persa, quindi non viene inviato una seconda volta finché non dici se il primo è andato a buon fine."
	},
	YesDetail: func(taf string) string {
		return "Il secondo non viene inviato. " + orSaid(taf, "Il tuo taf") + " viene avvisato che il primo è stato fatto."
	},
	NoDetail: func(vendor string) string {
		return "Il secondo parte, una volta, come consente la sua Card. " + atOr(vendor, "Su ", "Nell'app") + " non viene annullato nulla."
	},
	NotSureDetail: func(vendor string) string {
		return "Coach controlla con te lo storico " + atOr(vendor, "di ", "dell'app") + ". Se nessuno risponde in tempo, il secondo non viene inviato."
	},
	AfterTheNo: func(vendor string) string {
		return "Il secondo parte, una volta, come consente la sua Card. Se il primo è andato a buon fine comunque, sarà successo due volte: controlla " + atOr(vendor, "su ", "nell'app") + " e dillo a Coach."
	},
}

var happenedAgainNL = HappenedAgain{
	Why: func(taf string) string {
		return orSaid(taf, "Je taf") + " staat op het punt dit opnieuw te doen. Het eerste is verstuurd, maar het antwoord is verloren gegaan, dus het wordt geen tweede keer verstuurd tot jij zegt of het eerste is gelukt."
	},
	YesDetail: func(taf string) string {
		return "Het tweede wordt niet verstuurd. " + orSaid(taf, "Je taf") + " hoort dat het eerste gedaan is."
	},
	NoDetail: func(vendor string) string {
		return "Het tweede gaat, één keer, zoals zijn Card toestaat. " + atOr(vendor, "Bij ", "In de app") + " wordt niets teruggedraaid."
	},
	NotSureDetail: func(vendor string) string {
		return "Coach bekijkt samen met jou de gegevens " + atOr(vendor, "van ", "van de app") + ". Antwoordt er niemand op tijd, dan wordt het tweede niet verstuurd."
	},
	AfterTheNo: func(vendor string) string {
		return "Het tweede gaat, één keer, zoals zijn Card toestaat. Is het eerste toch gelukt, dan is het twee keer gebeurd: kijk " + atOr(vendor, "bij ", "in de app") + " en laat het Coach weten."
	},
}

var happenedAgainPL = HappenedAgain{
	Why: func(taf string) string {
		return orSaid(taf, "Twój taf") + " zaraz zrobi to jeszcze raz. Pierwsze zostało wysłane, ale jego odpowiedź się zgubiła, więc drugie nie zostanie wysłane, dopóki nie powiesz, czy pierwsze przeszło."
	},
	YesDetail: func(taf string) string {
		return "Drugie nie zostanie wysłane. " + orSaid(taf, "Twój taf") + " dowie się, że pierwsze zostało zrobione."
	},
	NoDetail: func(vendor string) string {
		return "Drugie pójdzie, raz, tak jak pozwala jego Card. " + atOr(vendor, "W ", "W aplikacji") + " nic nie jest cofane."
	},
	NotSureDetail: func(vendor string) string {
		return "Coach sprawdzi z Tobą historię " + atOr(vendor, "", "aplikacji") + ". Jeśli nikt nie odpowie na czas, drugie nie zostanie wysłane."
	},
	AfterTheNo: func(vendor string) string {
		return "Drugie pójdzie, raz, tak jak pozwala jego Card. Jeśli pierwsze jednak przeszło, stanie się to dwa razy: sprawdź " + atOr(vendor, "w ", "w aplikacji") + " i powiedz o tym Coachowi."
	},
}

var happenedAgainPT = HappenedAgain{
	Why: func(taf string) string {
		return orSaid(taf, "O seu taf") + " está prestes a fazer isto outra vez. O primeiro foi enviado, mas a resposta perdeu-se, por isso não é enviado uma segunda vez até dizer se o primeiro foi feito."
	},
	YesDetail: func(taf string) string {
		return "O segundo não é enviado. " + orSaid(taf, "O seu taf") + " fica a saber que o primeiro foi feito."
	},
	NoDetail: func(vendor string) string {
		return "O segundo segue, uma vez, como o Card dele permite. Nada é revertido " + atOr(vendor, "em ", "na app") + "."
	},
	NotSureDetail: func(vendor string) string {
		return "O Coach consulta consigo o histórico " + atOr(vendor, "de ", "da app") + ". Se ninguém responder a tempo, o segundo não é enviado."
	},
	AfterTheNo: func(vendor string) string {
		return "O segundo segue, uma vez, como o Card dele permite. Se o primeiro foi feito afinal, terá acontecido duas vezes: verifique " + atOr(vendor, "em ", "na app") + " e diga ao Coach."
	},
}
