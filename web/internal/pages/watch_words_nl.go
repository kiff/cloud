package pages

// watchNL is /tafs/watch's words in Dutch, at /nl/tafs/watch. The watch's
// own lines are quoted as tafs says them in Dutch.
var watchNL = watchWords{
	Lang:        "nl",
	Title:       "tafs op je horloge — KIFF",
	Description: "Zie wat op je wacht, weiger een vastgehouden aanroep, zet een taf stil en vraag Coach vanaf je horloge. Goedkeuren blijft op je telefoon.",
	Badge:       "tafs · horloge",
	Head:        "tafs op je horloge",
	Sub:         "Zie wat op je wacht, weiger een vastgehouden aanroep, zet een taf stil en vraag Coach, vanaf je pols. Goedkeuren blijft op je telefoon.",
	Does: watchSection{
		Head: "1. Wat het doet",
		Items: []string{
			"**Wacht op jou:** hoeveel vastgehouden aanroepen op je wachten, en elke zoals je telefoon hem toont: het taf, wat het wil, het bedrag en waarom.",
			"**Je tafs:** de status van elk taf op één regel.",
			"**Weigeren** van een vastgehouden aanroep, **Nu stilzetten** voor één taf, of **Alles nu stilzetten**, wat het horloge je nog een keer laat bevestigen.",
			"**Coach vragen** met je stem.",
			"**Een tegel** met hoeveel er op je wachten.",
			"**Een tegel ‘Praten’** met de tafs die je hebt vastgezet of het laatst hebt gebeld: een tik start een gesprek met dat taf, zodra het horloge ontgrendeld is.",
			"**Goedkeuren gebeurt nooit op het horloge.** Bij een vastgehouden aanroep, een Card, een betaling of een koppeling zegt het horloge “Keur goed op je telefoon” en opent het daar.",
		},
	},
	Get: watchSection{
		Head: "2. Zo krijg je het",
		Items: []string{
			"**Wear OS: In Google Play.** Wear OS 3 of later. De horloge-app komt mee met tafs voor Android: installeer hem vanuit Google Play op je horloge.",
			"**Apple Watch: Met tafs voor iPhone.** De watch-app komt mee met tafs voor iPhone uit de App Store en doet hetzelfde, met goedkeuren op je iPhone.",
			"**Geen inloggen op het horloge.** Het gebruikt tafs op je telefoon, die ingelogd en in de buurt moet zijn.",
		},
	},
	Act: watchSection{
		Head: "3. Weigeren en stilzetten",
		Items: []string{
			"**Je horloge heeft een schermvergrendeling nodig, en moet ontgrendeld zijn.** Anders zegt het: “Stel een schermvergrendeling in op dit horloge en ontgrendel het om vanaf hier te versturen, te weigeren of stil te zetten.”",
			"**Je telefoon doet het,** met zijn eigen sleutel, en het horloge toont het resultaat zodra het klaar is, zoals “Geweigerd. Er is niets verstuurd.”",
			"Heeft iemand de aanroep intussen beantwoord, dan zegt het horloge “Al beantwoord, of beëindigd.”",
		},
	},
	Coach: watchSection{
		Head: "4. Coach vragen",
		Items: []string{
			"Tik op **Coach vragen** en spreek. De spraakinvoer van je horloge maakt tekst van wat je zegt, en het horloge toont die voordat er iets wordt verzonden: **Verzenden** of **Annuleren**.",
			"**Coach krijgt je woorden als tekst, nooit je stem.**",
			"Sta eerst AI-gebruik toe in tafs op je telefoon, en start Coach daar.",
			"Een kort antwoord staat op het horloge. Een lang antwoord, of een waarop je iets moet antwoorden, toont het begin en **Openen op telefoon**.",
			"Net als voor weigeren en stilzetten heeft je horloge een schermvergrendeling nodig en moet het ontgrendeld zijn.",
		},
	},
	Locked: watchSection{
		Head: "5. Als je horloge vergrendeld is",
		Items: []string{
			"De tegels tonen alleen “tafs” en “Ontgrendel om te praten”, en een melding alleen “Een taf wacht op jou”. Wear OS vergrendelt je horloge als je het van je pols haalt.",
			"Op een horloge van vóór Wear OS 4, of als Android de app heeft gesloten, kan de tegel ‘Praten’ zijn namen nog tot 15 minuten tonen nadat je horloge vergrendelt.",
			"Ontgrendeld toont een melding wat die van je telefoon toont: welk taf en wat het wil, wat een bedrag, een verkoper of een persoon kan noemen.",
			"Op een Apple Watch zijn de meldingen die van je iPhone, dus bepaalt de voorvertoningsinstelling van je iPhone wat ze tonen. Met verborgen voorvertoningen, de instelling van de iPhone als hij vergrendeld is tenzij je die wijzigt, toont een melding alleen “Een taf wacht op jou”.",
		},
	},
	Keeps: watchSection{
		Head: "6. Wat het bewaart",
		Items: []string{
			"Alleen hoeveel er op je wachten, de namen op je tegel ‘Praten’ en welke tafs je hebt vastgezet of het laatst hebt gebeld, als id's. Alles wordt gewist als je uitlogt op je telefoon. Het aantal en de namen worden ook gewist als je horloge vergrendelt, of uiterlijk de volgende keer dat een tegel wordt getoond terwijl het vergrendeld is.",
			"Geen inlog, geen sleutels. Wat het toont, wordt vergeten als je het wegzet, en niets wat je zegt wordt bewaard.",
		},
		Link: watchLink{Before: "De details staan in het ", Text: "privacybeleid van tafs", After: "."},
	},
	Help: watchSection{
		Head: "7. Als er iets niet klopt",
		Items: []string{
			"“Je telefoon is buiten bereik. Breng hem dichterbij en probeer het opnieuw.”",
			"“Log eerst in bij tafs op je telefoon.”",
		},
		Link: watchLink{Before: "Al het andere: **Openen op telefoon**, of ", Text: "schrijf ons", After: "."},
	},
}
