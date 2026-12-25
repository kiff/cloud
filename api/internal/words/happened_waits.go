package words

// HappenedWaits is "Did this happen?" of a call that was sent, and that the app keeps until its owner approves it there. The
// app then does it by itself, so nobody refused it and nothing was lost. vendor is the app's name and taf the one that asks
// for it again; "" for either takes what stands for it.
type HappenedWaits struct {
	Status func(vendor string) string
	Again  func(taf, vendor string) string
	// No is what its person did there, and never that it didn't go through: that's true of one that waits, and somebody can
	// still approve it.
	No       func(vendor string) string
	NoDetail func(vendor string) string
}

// Waits is w's HappenedWaits, or English's where the language has none yet.
func (w Words) Waits() HappenedWaits {
	if w.HappenedWaits.Status == nil {
		return happenedWaitsEN
	}
	return w.HappenedWaits
}

var happenedWaitsEN = HappenedWaits{
	Status: func(vendor string) string {
		v := orSaid(vendor, "the app")
		return "It waits for your approval at " + v + ". Once you approve it there, it's done. Look in " + v + " for what became of it."
	},
	Again: func(taf, vendor string) string {
		return orSaid(taf, "Your taf") + " is about to do this again. The first still waits for your approval at " + orSaid(vendor, "the app") + ", so it isn't sent a second time until you say what became of the first."
	},
	No: func(vendor string) string {
		return "I declined it at " + orSaid(vendor, "the app")
	},
	NoDetail: func(vendor string) string {
		return "Only once it's declined there: until then it can still be approved at " + orSaid(vendor, "the app") + ", by you or a colleague."
	},
}

var happenedWaitsDE = HappenedWaits{
	Status: func(vendor string) string {
		return "Es wartet " + atOr(vendor, "bei ", "in der App") + " auf deine Zustimmung. Sobald du dort zustimmst, wird es ausgeführt. Sieh " + atOr(vendor, "bei ", "in der App") + " nach, was daraus geworden ist."
	},
	Again: func(taf, vendor string) string {
		return orSaid(taf, "Dein taf") + " will das gleich noch einmal tun. Das erste wartet noch " + atOr(vendor, "bei ", "in der App") + " auf deine Zustimmung, deshalb wird es kein zweites Mal gesendet, bis du sagst, was aus dem ersten geworden ist."
	},
	No: func(vendor string) string {
		return "Ich habe es " + atOr(vendor, "bei ", "in der App") + " abgelehnt"
	},
	NoDetail: func(vendor string) string {
		return "Erst, wenn es dort abgelehnt ist: Bis dahin kann es " + atOr(vendor, "bei ", "in der App") + " noch genehmigt werden, von dir oder jemandem aus deinem Team."
	},
}

var happenedWaitsES = HappenedWaits{
	Status: func(vendor string) string {
		v := orSaid(vendor, "la app")
		return "Espera tu aprobación en " + v + ". En cuanto lo apruebes allí, se hace. Mira en " + v + " qué ha pasado."
	},
	Again: func(taf, vendor string) string {
		return orSaid(taf, "Tu taf") + " está a punto de volver a hacerlo. Lo primero todavía espera tu aprobación en " + orSaid(vendor, "la app") + ", así que no se envía una segunda vez hasta que digas qué pasó con lo primero."
	},
	No: func(vendor string) string {
		return "Lo he rechazado en " + orSaid(vendor, "la app")
	},
	NoDetail: func(vendor string) string {
		return "Solo cuando esté rechazado allí: hasta entonces, tú o alguien de tu equipo todavía puede aprobarlo en " + orSaid(vendor, "la app") + "."
	},
}

var happenedWaitsFR = HappenedWaits{
	Status: func(vendor string) string {
		v := atOr(vendor, "dans ", "dans l'app")
		return "Il attend votre accord " + v + ". Dès que vous l'y approuvez, il est exécuté. Regardez " + v + " ce qu'il est devenu."
	},
	Again: func(taf, vendor string) string {
		return orSaid(taf, "Votre taf") + " s'apprête à le refaire. Le premier attend encore votre accord " + atOr(vendor, "dans ", "dans l'app") + ", il n'est donc pas envoyé une deuxième fois tant que vous n'avez pas dit ce que le premier est devenu."
	},
	No: func(vendor string) string {
		return "Je l'ai refusé " + atOr(vendor, "dans ", "dans l'app")
	},
	NoDetail: func(vendor string) string {
		return "Seulement une fois qu'il y est refusé : d'ici là, il peut encore être approuvé " + atOr(vendor, "dans ", "dans l'app") + ", par vous ou par un collègue."
	},
}

var happenedWaitsIT = HappenedWaits{
	Status: func(vendor string) string {
		v := atOr(vendor, "su ", "nell'app")
		return "Aspetta la tua approvazione " + v + ". Appena la approvi lì, viene eseguita. Controlla " + v + " che cosa ne è stato."
	},
	Again: func(taf, vendor string) string {
		return orSaid(taf, "Il tuo taf") + " sta per farlo di nuovo. Il primo aspetta ancora la tua approvazione " + atOr(vendor, "su ", "nell'app") + ", quindi non viene inviato una seconda volta finché non dici che cosa ne è stato del primo."
	},
	No: func(vendor string) string {
		return "L'ho rifiutata " + atOr(vendor, "su ", "nell'app")
	},
	NoDetail: func(vendor string) string {
		return "Solo quando lì è stata rifiutata: fino ad allora può ancora essere approvata " + atOr(vendor, "su ", "nell'app") + ", da te o da un collega."
	},
}

var happenedWaitsNL = HappenedWaits{
	Status: func(vendor string) string {
		v := orSaid(vendor, "de app")
		return "De aanroep wacht in " + v + " op je goedkeuring. Zodra je die daar geeft, wordt hij uitgevoerd. Kijk in " + v + " wat ervan geworden is."
	},
	Again: func(taf, vendor string) string {
		return orSaid(taf, "Je taf") + " staat op het punt dit opnieuw te doen. Het eerste wacht in " + orSaid(vendor, "de app") + " nog op je goedkeuring, dus het wordt geen tweede keer verstuurd tot jij zegt wat ervan geworden is."
	},
	No: func(vendor string) string {
		return "Ik heb hem afgewezen in " + orSaid(vendor, "de app")
	},
	NoDetail: func(vendor string) string {
		return "Pas als hij daar is afgewezen: tot dan kan hij in " + orSaid(vendor, "de app") + " nog worden goedgekeurd, door jou of een collega."
	},
}

var happenedWaitsPL = HappenedWaits{
	Status: func(vendor string) string {
		v := atOr(vendor, "w ", "w aplikacji")
		return "Czeka na Twoją zgodę " + v + ". Gdy ją tam dasz, zostanie wykonane. Sprawdź " + v + ", co się z tym stało."
	},
	Again: func(taf, vendor string) string {
		return orSaid(taf, "Twój taf") + " zaraz zrobi to jeszcze raz. Pierwsze wciąż czeka na Twoją zgodę " + atOr(vendor, "w ", "w aplikacji") + ", więc drugie nie zostanie wysłane, dopóki nie powiesz, co się stało z pierwszym."
	},
	No: func(vendor string) string {
		return "To zostało przeze mnie odrzucone " + atOr(vendor, "w ", "w aplikacji")
	},
	NoDetail: func(vendor string) string {
		return "Dopiero gdy zostanie tam odrzucone: do tego czasu można je jeszcze zatwierdzić " + atOr(vendor, "w ", "w aplikacji") + ", możesz to zrobić Ty lub ktoś z Twojego zespołu."
	},
}

var happenedWaitsPT = HappenedWaits{
	Status: func(vendor string) string {
		v := atOr(vendor, "em ", "na app")
		return "Aguarda a sua aprovação " + v + ". Assim que a aprovar aí, é feita. Veja " + v + " o que aconteceu."
	},
	Again: func(taf, vendor string) string {
		return orSaid(taf, "O seu taf") + " está prestes a fazer isto outra vez. O primeiro ainda aguarda a sua aprovação " + atOr(vendor, "em ", "na app") + ", por isso não é enviado uma segunda vez até dizer o que lhe aconteceu."
	},
	No: func(vendor string) string {
		return "Recusei-a " + atOr(vendor, "em ", "na app")
	},
	NoDetail: func(vendor string) string {
		return "Só depois de recusada aí: até lá ainda pode ser aprovada " + atOr(vendor, "em ", "na app") + ", por si ou por um colega."
	},
}
