package words

import (
	"fmt"
	"strings"
	"time"
)

// A Card's widening lines (mandate.Widens) in KIFF's Card languages: what
// the owner reads before the fingerprint when a change widens a Card in
// force. Each is keyed by its English format, the words mandate writes,
// with the arguments in the same order; a language uses %[n] to put them
// in its own. A line with no wording here keeps its English words.

// The limit lines of a Card change, as the API says them (handlers,
// limitWords): each takes the Card's own words for the totals or the
// per-call limit it's about ("€300 in total a day", "up to €40 each"),
// joined by an arrow from the Card in force to the next, so none of them
// reads a code ("sum(amount_cents)"), a bare figure or a tool's name.
const (
	LimitRemoved       = "Removes a limit: %s"
	LimitRaised        = "Raises a limit: %s → %s"
	LimitPeriod        = "Changes a limit's period: %s → %s"
	CountAgain         = "Starts a limit's count again: %s"
	CeilingToOwn       = "Puts a limit of your own in place of KIFF's own stop: %s"
	AloneOver          = "Lets %s go by itself, where each over %s asked you first"
	AlonePast          = "Lets %s go by itself, where past %s it asked you first"
	AloneSome          = "Lets %s go by itself, where some of its calls asked you first"
	AlonePlain         = "Lets %s go by itself"
	ActionLimitRemoved = "Removes a limit on %s: %s"
	ActionLimitRaised  = "Raises a limit on %s: %s → %s"
)

// WindowCode is a limit's window as mandate names it ("calendar_day").
type WindowCode string

// widenOnly is the suffix an opening limited to one argument's value adds.
const widenOnly = " (only %s %s)"

var widenings = map[Lang]map[string]string{
	DE: {
		CountAgain:   "Lässt die Zählung eines Limits neu beginnen: %s",
		CeilingToOwn: "Setzt dein eigenes Limit an die Stelle von KIFFs eigener Sicherheitsgrenze: %s",
		AloneOver:    "Lässt %[1]s von allein laufen, wo dich bisher jeder Aufruf über %[2]s zuerst gefragt hat",
		"Removes KIFF's own stop on a taf that loops":                                  "Hebt KIFFs eigene Sicherheitsgrenze für einen taf auf, der sich in einer Schleife wiederholt",
		"Your limit goes, and KIFF's own stop on a taf that loops stands in its place": "Dein Limit entfällt, und KIFFs eigene Sicherheitsgrenze für einen taf, der sich in einer Schleife wiederholt, tritt an seine Stelle",
		"Puts a limit of your own in place of KIFF's own stop":                         "Setzt dein eigenes Limit an die Stelle von KIFFs eigener Sicherheitsgrenze",
		"Starts the count of the limit of %d on %s %s again":                           "Lässt die Zählung des Limits von %[1]d für %[2]s %[3]s neu beginnen",
		"Lets %s go by itself, where each call asked you first":                        "Lässt %s von allein laufen, wo dich bisher jeder Aufruf zuerst gefragt hat",
		"Lowers the kind of %s, so it may ask you less":                                "Senkt die Art von %s, sodass er dich seltener fragen kann",
		"Moves the Card to another domain or environment":                              "Verschiebt die Card in eine andere Domain oder Umgebung",
		"Adds the action %s":                               "Fügt die Aktion %s hinzu",
		"Lets %s act in any state":                         "Lässt %s in jedem Zustand handeln",
		"Lets %s act in %s too":                            "Lässt %[1]s auch in %[2]s handeln",
		"Removes the limit of %d on %s for each %s":        "Hebt das Limit von %[1]d für %[2]s je %[3]s auf",
		"Raises the limit on %s for each %s from %d to %d": "Erhöht das Limit für %[1]s je %[2]s von %[3]d auf %[4]d",
		"Lets %s act on any resource":                      "Lässt %s mit jeder Ressource handeln",
		"Lets %s act on %s too":                            "Lässt %[1]s auch mit %[2]s handeln",
		"Removes the limit of %d on %s %s":                 "Hebt das Limit von %[1]d für %[2]s %[3]s auf",
		"Raises the limit on %s %s from %d to %d":          "Erhöht das Limit für %[1]s %[2]s von %[3]d auf %[4]d",
		"Makes the limit on %s reset %s instead of %s":     "Setzt das Limit für %[1]s %[2]s statt %[3]s zurück",
		LimitRemoved: "Hebt ein Limit auf: %s",
		LimitRaised:  "Erhöht ein Limit: %[1]s → %[2]s",
		LimitPeriod:  "Ändert den Zeitraum eines Limits: %[1]s → %[2]s",
		"Lets KIFF add Coach's listed tools later, with no new signature": "Lässt KIFF die aufgeführten Tools von Coach später hinzufügen, ohne neue Unterschrift",
		ActionLimitRemoved:                                           "Hebt ein Limit für %[1]s auf: %[2]s",
		ActionLimitRaised:                                            "Erhöht ein Limit für %[1]s: %[2]s → %[3]s",
		"Removes the Card's end date":                                "Hebt das Enddatum der Card auf",
		"Moves the Card's end from %s to %s":                         "Verschiebt das Ende der Card vom %[1]s auf den %[2]s",
		"Starts the Card earlier, on %s":                             "Lässt die Card früher beginnen, am %s",
		"Gives the Card to another holder":                           "Gibt die Card einem weiteren Inhaber",
		"Holds work outside the Card for you instead of refusing it": "Hält Arbeit außerhalb der Card für dich zurück, statt sie abzulehnen",
		"Changes another term of the Card":                           "Ändert eine andere Bedingung der Card",
		"Lets %s move money":                                         "Lässt %s Geld bewegen",
		"Lets %s delete":                                             "Lässt %s löschen",
		"Lets %s do what can't be undone":                            "Lässt %s tun, was sich nicht rückgängig machen lässt",
		"Opens %s for %s":                                            "Öffnet %[1]s für %[2]s",
		widenOnly:                                                    " (nur %s %s)",
		"Lets %s buy":                                                "Lässt %s einkaufen",
		"Lets %s buy within its limits without asking you":           "Lässt %s innerhalb seiner Limits einkaufen, ohne dich zu fragen",
		"Lets %s buy in %s":                                          "Lässt %[1]s in %[2]s einkaufen",
		"Raises %s's limit per purchase":                             "Erhöht das Limit von %s pro Einkauf",
		"Delivers %s's purchases to a new address":                   "Liefert die Einkäufe von %s an eine neue Adresse",
		"Changes who %s's orders are in the name of":                 "Ändert, in wessen Namen %s bestellt",
		"Changes what %s's invoices say":                             "Ändert, was auf den Rechnungen von %s steht",
		"Raises %s's limit a day":                                    "Erhöht das Tageslimit von %s",
		"Raises %s's limit in 7 days":                                "Erhöht das Limit von %s in 7 Tagen",
		"Raises %s's limit in 30 days":                               "Erhöht das Limit von %s in 30 Tagen",
		"Raises what %s buys without asking you":                     "Erhöht, was %s ohne Rückfrage kauft",
		"Lets %s ask you past its limits, where it was refused":      "Lässt %s über seine Grenzen hinaus bei dir nachfragen, wo es bisher abgelehnt wurde",
		"Raises %s's limit purchases an hour":                        "Erhöht das Limit von %s an Einkäufen pro Stunde",
		"Raises %s's limit purchases a day":                          "Erhöht das Limit von %s an Einkäufen pro Tag",
		"Lets %s's purchases go up to %d more than shown":            "Lässt die Einkäufe von %[1]s bis zu %[2]d über dem angezeigten Preis liegen",
		"Lets %s's purchases go up for %s":                           "Lässt die Einkäufe von %[1]s bei %[2]s teurer werden",
		"Lets %s pay a new way: a payment card made just for this order, through the shop's own system": "Lässt %s auf eine neue Art bezahlen: eine Karte nur für diese Bestellung, über das eigene System des Shops",
		"Lets %s pay a new way: a payment card made just for this order, on the shop's page":            "Lässt %s auf eine neue Art bezahlen: eine Karte nur für diese Bestellung, auf der Seite des Shops",
		"Lets %s pay a new way: ready in your Chrome, and you pay with your own card":                   "Lässt %s auf eine neue Art bezahlen: bereit in deinem Chrome, und du bezahlst mit deiner eigenen Karte",
		"Lets %s pay a new way: the shop's page, opened for you to pay yourself":                        "Lässt %s auf eine neue Art bezahlen: die Seite des Shops, für dich geöffnet, damit du selbst bezahlst",

		// A tool whose write no review proves (mandate.UnprovedFormat).
		"Lets %s do what its app doesn't say: it could charge you, send, delete or share, maybe for good": "Lässt %s tun, was die App nicht angibt: vielleicht dir etwas berechnen, senden, löschen oder teilen, womöglich endgültig",
	},
	FR: {
		CountAgain:   "Fait repartir de zéro le compte d'une limite : %s",
		CeilingToOwn: "Met votre propre limite à la place de la limite de sécurité propre à KIFF : %s",
		AloneOver:    "Laisse %[1]s se faire sans vous, alors que chaque appel au-delà de %[2]s vous demandait d'abord",
		"Removes KIFF's own stop on a taf that loops":                                  "Retire la limite de sécurité propre à KIFF pour un taf qui tourne en boucle",
		"Your limit goes, and KIFF's own stop on a taf that loops stands in its place": "Votre limite disparaît, et la limite de sécurité propre à KIFF pour un taf qui tourne en boucle prend sa place",
		"Puts a limit of your own in place of KIFF's own stop":                         "Met votre propre limite à la place de la limite de sécurité propre à KIFF",
		"Starts the count of the limit of %d on %s %s again":                           "Fait repartir de zéro le compte de la limite de %[1]d sur %[2]s %[3]s",
		"Lets %s go by itself, where each call asked you first":                        "Laisse %s se faire sans vous, alors que chaque appel vous demandait d'abord",
		"Lowers the kind of %s, so it may ask you less":                                "Abaisse le type de %s, il pourra donc vous demander moins souvent",
		"Moves the Card to another domain or environment":                              "Déplace la Card vers un autre domaine ou environnement",
		"Adds the action %s":                               "Ajoute l'action %s",
		"Lets %s act in any state":                         "Permet à %s d'agir dans n'importe quel état",
		"Lets %s act in %s too":                            "Permet à %[1]s d'agir aussi en %[2]s",
		"Removes the limit of %d on %s for each %s":        "Supprime la limite de %[1]d sur %[2]s pour chaque %[3]s",
		"Raises the limit on %s for each %s from %d to %d": "Relève la limite sur %[1]s pour chaque %[2]s de %[3]d à %[4]d",
		"Lets %s act on any resource":                      "Permet à %s d'agir sur n'importe quelle ressource",
		"Lets %s act on %s too":                            "Permet à %[1]s d'agir aussi sur %[2]s",
		"Removes the limit of %d on %s %s":                 "Supprime la limite de %[1]d sur %[2]s %[3]s",
		"Raises the limit on %s %s from %d to %d":          "Relève la limite sur %[1]s %[2]s de %[3]d à %[4]d",
		"Makes the limit on %s reset %s instead of %s":     "Fait repartir la limite sur %[1]s %[2]s au lieu de %[3]s",
		LimitRemoved: "Supprime une limite : %s",
		LimitRaised:  "Relève une limite : %[1]s → %[2]s",
		LimitPeriod:  "Change la période d'une limite : %[1]s → %[2]s",
		"Lets KIFF add Coach's listed tools later, with no new signature": "Permet à KIFF d'ajouter plus tard les outils listés de Coach, sans nouvelle signature",
		ActionLimitRemoved:                                           "Supprime une limite sur %[1]s : %[2]s",
		ActionLimitRaised:                                            "Relève une limite sur %[1]s : %[2]s → %[3]s",
		"Removes the Card's end date":                                "Supprime la date de fin de la Card",
		"Moves the Card's end from %s to %s":                         "Repousse la fin de la Card du %[1]s au %[2]s",
		"Starts the Card earlier, on %s":                             "Fait commencer la Card plus tôt, le %s",
		"Gives the Card to another holder":                           "Donne la Card à un autre titulaire",
		"Holds work outside the Card for you instead of refusing it": "Retient pour vous le travail hors de la Card au lieu de le refuser",
		"Changes another term of the Card":                           "Modifie une autre condition de la Card",
		"Lets %s move money":                                         "Permet à %s de déplacer de l'argent",
		"Lets %s delete":                                             "Permet à %s de supprimer",
		"Lets %s do what can't be undone":                            "Permet à %s de faire ce qui ne peut pas être annulé",
		"Opens %s for %s":                                            "Ouvre %[1]s pour %[2]s",
		widenOnly:                                                    " (seulement %s %s)",
		"Lets %s buy":                                                "Permet à %s d'acheter",
		"Lets %s buy within its limits without asking you":           "Permet à %s d'acheter dans ses limites sans vous demander",
		"Lets %s buy in %s":                                          "Permet à %[1]s d'acheter en %[2]s",
		"Raises %s's limit per purchase":                             "Relève la limite de %s par achat",
		"Delivers %s's purchases to a new address":                   "Livre les achats de %s à une nouvelle adresse",
		"Changes who %s's orders are in the name of":                 "Change au nom de qui %s commande",
		"Changes what %s's invoices say":                             "Change ce que disent les factures de %s",
		"Raises %s's limit a day":                                    "Relève la limite quotidienne de %s",
		"Raises %s's limit in 7 days":                                "Relève la limite de %s sur 7 jours",
		"Raises %s's limit in 30 days":                               "Relève la limite de %s sur 30 jours",
		"Raises what %s buys without asking you":                     "Relève ce que %s achète sans vous demander",
		"Lets %s ask you past its limits, where it was refused":      "Permet à %s de demander votre accord au-delà de ses limites, là où c'était refusé",
		"Raises %s's limit purchases an hour":                        "Relève la limite d'achats par heure de %s",
		"Raises %s's limit purchases a day":                          "Relève la limite d'achats par jour de %s",
		"Lets %s's purchases go up to %d more than shown":            "Permet aux achats de %[1]s de dépasser de %[2]d le prix affiché",
		"Lets %s's purchases go up for %s":                           "Permet aux achats de %[1]s d'augmenter pour %[2]s",
		"Lets %s pay a new way: a payment card made just for this order, through the shop's own system": "Permet à %s de payer d'une nouvelle façon : une carte créée rien que pour cette commande, via le propre système de la boutique",
		"Lets %s pay a new way: a payment card made just for this order, on the shop's page":            "Permet à %s de payer d'une nouvelle façon : une carte créée rien que pour cette commande, sur la page de la boutique",
		"Lets %s pay a new way: ready in your Chrome, and you pay with your own card":                   "Permet à %s de payer d'une nouvelle façon : prêt dans votre Chrome, et vous payez avec votre propre carte",
		"Lets %s pay a new way: the shop's page, opened for you to pay yourself":                        "Permet à %s de payer d'une nouvelle façon : la page de la boutique, ouverte pour que vous payiez vous-même",

		// A tool whose write no review proves (mandate.UnprovedFormat).
		"Lets %s do what its app doesn't say: it could charge you, send, delete or share, maybe for good": "Permet à %s de faire ce que son app ne précise pas : vous facturer, envoyer, supprimer ou partager, peut-être définitivement",
	},
	ES: {
		CountAgain:   "Hace que la cuenta de un límite empiece de nuevo: %s",
		CeilingToOwn: "Pone un límite tuyo en lugar del límite de seguridad propio de KIFF: %s",
		AloneOver:    "Deja que %[1]s se haga por sí solo, cuando antes cada llamada de más de %[2]s te preguntaba primero",
		"Removes KIFF's own stop on a taf that loops":                                  "Quita el límite de seguridad propio de KIFF para un taf que entra en bucle",
		"Your limit goes, and KIFF's own stop on a taf that loops stands in its place": "Tu límite desaparece y en su lugar queda el límite de seguridad propio de KIFF para un taf que entra en bucle",
		"Puts a limit of your own in place of KIFF's own stop":                         "Pone un límite tuyo en lugar del límite de seguridad propio de KIFF",
		"Starts the count of the limit of %d on %s %s again":                           "Hace que la cuenta del límite de %[1]d en %[2]s %[3]s empiece de nuevo",
		"Lets %s go by itself, where each call asked you first":                        "Deja que %s se haga por sí solo, cuando antes cada llamada te preguntaba primero",
		"Lowers the kind of %s, so it may ask you less":                                "Baja el tipo de %s, así que puede preguntarte menos",
		"Moves the Card to another domain or environment":                              "Mueve la Card a otro dominio o entorno",
		"Adds the action %s":                               "Añade la acción %s",
		"Lets %s act in any state":                         "Permite a %s actuar en cualquier estado",
		"Lets %s act in %s too":                            "Permite a %[1]s actuar también en %[2]s",
		"Removes the limit of %d on %s for each %s":        "Quita el límite de %[1]d en %[2]s por cada %[3]s",
		"Raises the limit on %s for each %s from %d to %d": "Sube el límite en %[1]s por cada %[2]s de %[3]d a %[4]d",
		"Lets %s act on any resource":                      "Permite a %s actuar sobre cualquier recurso",
		"Lets %s act on %s too":                            "Permite a %[1]s actuar también sobre %[2]s",
		"Removes the limit of %d on %s %s":                 "Quita el límite de %[1]d en %[2]s %[3]s",
		"Raises the limit on %s %s from %d to %d":          "Sube el límite en %[1]s %[2]s de %[3]d a %[4]d",
		"Makes the limit on %s reset %s instead of %s":     "Hace que el límite en %[1]s se reinicie %[2]s en lugar de %[3]s",
		LimitRemoved: "Quita un límite: %s",
		LimitRaised:  "Sube un límite: %[1]s → %[2]s",
		LimitPeriod:  "Cambia el periodo de un límite: %[1]s → %[2]s",
		"Lets KIFF add Coach's listed tools later, with no new signature": "Permite que KIFF añada más adelante las herramientas que lista para Coach, sin una nueva firma",
		ActionLimitRemoved:                                           "Quita un límite en %[1]s: %[2]s",
		ActionLimitRaised:                                            "Sube un límite en %[1]s: %[2]s → %[3]s",
		"Removes the Card's end date":                                "Quita la fecha de fin de la Card",
		"Moves the Card's end from %s to %s":                         "Mueve el fin de la Card del %[1]s al %[2]s",
		"Starts the Card earlier, on %s":                             "Hace que la Card empiece antes, el %s",
		"Gives the Card to another holder":                           "Da la Card a otro titular",
		"Holds work outside the Card for you instead of refusing it": "Retiene para ti el trabajo fuera de la Card en lugar de rechazarlo",
		"Changes another term of the Card":                           "Cambia otra condición de la Card",
		"Lets %s move money":                                         "Permite a %s mover dinero",
		"Lets %s delete":                                             "Permite a %s eliminar",
		"Lets %s do what can't be undone":                            "Permite a %s hacer lo que no se puede deshacer",
		"Opens %s for %s":                                            "Abre %[1]s para %[2]s",
		widenOnly:                                                    " (solo %s %s)",
		"Lets %s buy":                                                "Permite a %s comprar",
		"Lets %s buy within its limits without asking you":           "Permite a %s comprar dentro de sus límites sin preguntarte",
		"Lets %s buy in %s":                                          "Permite a %[1]s comprar en %[2]s",
		"Raises %s's limit per purchase":                             "Sube el límite por compra de %s",
		"Delivers %s's purchases to a new address":                   "Envía las compras de %s a una dirección nueva",
		"Changes who %s's orders are in the name of":                 "Cambia a nombre de quién pide %s",
		"Changes what %s's invoices say":                             "Cambia los datos de las facturas de %s",
		"Raises %s's limit a day":                                    "Sube el límite diario de %s",
		"Raises %s's limit in 7 days":                                "Sube el límite de %s en 7 días",
		"Raises %s's limit in 30 days":                               "Sube el límite de %s en 30 días",
		"Raises what %s buys without asking you":                     "Sube lo que %s compra sin preguntarte",
		"Lets %s ask you past its limits, where it was refused":      "Permite a %s preguntarte por encima de sus límites, donde antes se rechazaba",
		"Raises %s's limit purchases an hour":                        "Sube el límite de compras por hora de %s",
		"Raises %s's limit purchases a day":                          "Sube el límite de compras por día de %s",
		"Lets %s's purchases go up to %d more than shown":            "Permite que las compras de %[1]s superen en hasta %[2]d el precio mostrado",
		"Lets %s's purchases go up for %s":                           "Permite que las compras de %[1]s suban por %[2]s",
		"Lets %s pay a new way: a payment card made just for this order, through the shop's own system": "Permite a %s pagar de una forma nueva: una tarjeta creada solo para este pedido, a través del propio sistema de la tienda",
		"Lets %s pay a new way: a payment card made just for this order, on the shop's page":            "Permite a %s pagar de una forma nueva: una tarjeta creada solo para este pedido, en la página de la tienda",
		"Lets %s pay a new way: ready in your Chrome, and you pay with your own card":                   "Permite a %s pagar de una forma nueva: listo en tu Chrome, y pagas con tu propia tarjeta",
		"Lets %s pay a new way: the shop's page, opened for you to pay yourself":                        "Permite a %s pagar de una forma nueva: la página de la tienda, abierta para que pagues tú",

		// A tool whose write no review proves (mandate.UnprovedFormat).
		"Lets %s do what its app doesn't say: it could charge you, send, delete or share, maybe for good": "Permite a %s hacer lo que su app no indica: cobrarte, enviar, eliminar o compartir, quizá para siempre",
	},
	IT: {
		CountAgain:   "Fa ripartire da capo il conteggio di un limite: %s",
		CeilingToOwn: "Mette un tuo limite al posto del limite di sicurezza proprio di KIFF: %s",
		AloneOver:    "Lascia che %[1]s vada da solo, mentre prima ogni chiamata oltre %[2]s ti chiedeva conferma",
		"Removes KIFF's own stop on a taf that loops":                                  "Toglie il limite di sicurezza proprio di KIFF per un taf che va in loop",
		"Your limit goes, and KIFF's own stop on a taf that loops stands in its place": "Il tuo limite sparisce e al suo posto resta il limite di sicurezza proprio di KIFF per un taf che va in loop",
		"Puts a limit of your own in place of KIFF's own stop":                         "Mette un tuo limite al posto del limite di sicurezza proprio di KIFF",
		"Starts the count of the limit of %d on %s %s again":                           "Fa ripartire da capo il conteggio del limite di %[1]d su %[2]s %[3]s",
		"Lets %s go by itself, where each call asked you first":                        "Lascia che %s vada da solo, mentre prima ogni chiamata ti chiedeva conferma",
		"Lowers the kind of %s, so it may ask you less":                                "Abbassa il tipo di %s, quindi può chiederti meno",
		"Moves the Card to another domain or environment":                              "Sposta la Card in un altro dominio o ambiente",
		"Adds the action %s":                               "Aggiunge l'azione %s",
		"Lets %s act in any state":                         "Permette a %s di agire in qualsiasi stato",
		"Lets %s act in %s too":                            "Permette a %[1]s di agire anche in %[2]s",
		"Removes the limit of %d on %s for each %s":        "Toglie il limite di %[1]d su %[2]s per ogni %[3]s",
		"Raises the limit on %s for each %s from %d to %d": "Alza il limite su %[1]s per ogni %[2]s da %[3]d a %[4]d",
		"Lets %s act on any resource":                      "Permette a %s di agire su qualsiasi risorsa",
		"Lets %s act on %s too":                            "Permette a %[1]s di agire anche su %[2]s",
		"Removes the limit of %d on %s %s":                 "Toglie il limite di %[1]d su %[2]s %[3]s",
		"Raises the limit on %s %s from %d to %d":          "Alza il limite su %[1]s %[2]s da %[3]d a %[4]d",
		"Makes the limit on %s reset %s instead of %s":     "Fa ripartire il limite su %[1]s %[2]s invece che %[3]s",
		LimitRemoved: "Toglie un limite: %s",
		LimitRaised:  "Alza un limite: %[1]s → %[2]s",
		LimitPeriod:  "Cambia il periodo di un limite: %[1]s → %[2]s",
		"Lets KIFF add Coach's listed tools later, with no new signature": "Consente a KIFF di aggiungere in seguito gli strumenti elencati per Coach, senza una nuova firma",
		ActionLimitRemoved:                                           "Toglie un limite su %[1]s: %[2]s",
		ActionLimitRaised:                                            "Alza un limite su %[1]s: %[2]s → %[3]s",
		"Removes the Card's end date":                                "Toglie la data di fine della Card",
		"Moves the Card's end from %s to %s":                         "Sposta la fine della Card dal %[1]s al %[2]s",
		"Starts the Card earlier, on %s":                             "Fa iniziare la Card prima, il %s",
		"Gives the Card to another holder":                           "Dà la Card a un altro titolare",
		"Holds work outside the Card for you instead of refusing it": "Trattiene per te il lavoro fuori dalla Card invece di rifiutarlo",
		"Changes another term of the Card":                           "Cambia un'altra condizione della Card",
		"Lets %s move money":                                         "Permette a %s di muovere denaro",
		"Lets %s delete":                                             "Permette a %s di eliminare",
		"Lets %s do what can't be undone":                            "Permette a %s di fare ciò che non si può annullare",
		"Opens %s for %s":                                            "Apre %[1]s per %[2]s",
		widenOnly:                                                    " (solo %s %s)",
		"Lets %s buy":                                                "Permette a %s di acquistare",
		"Lets %s buy within its limits without asking you":           "Permette a %s di acquistare entro i suoi limiti senza chiederti",
		"Lets %s buy in %s":                                          "Permette a %[1]s di acquistare in %[2]s",
		"Raises %s's limit per purchase":                             "Alza il limite per acquisto di %s",
		"Delivers %s's purchases to a new address":                   "Consegna gli acquisti di %s a un nuovo indirizzo",
		"Changes who %s's orders are in the name of":                 "Cambia a nome di chi ordina %s",
		"Changes what %s's invoices say":                             "Cambia i dati delle fatture di %s",
		"Raises %s's limit a day":                                    "Alza il limite giornaliero di %s",
		"Raises %s's limit in 7 days":                                "Alza il limite di %s in 7 giorni",
		"Raises %s's limit in 30 days":                               "Alza il limite di %s in 30 giorni",
		"Raises what %s buys without asking you":                     "Alza quanto %s compra senza chiederti",
		"Lets %s ask you past its limits, where it was refused":      "Permette a %s di chiederti oltre i suoi limiti, dove prima veniva rifiutato",
		"Raises %s's limit purchases an hour":                        "Alza il limite di acquisti all'ora di %s",
		"Raises %s's limit purchases a day":                          "Alza il limite di acquisti al giorno di %s",
		"Lets %s's purchases go up to %d more than shown":            "Permette agli acquisti di %[1]s di superare fino a %[2]d il prezzo mostrato",
		"Lets %s's purchases go up for %s":                           "Permette agli acquisti di %[1]s di salire per %[2]s",
		"Lets %s pay a new way: a payment card made just for this order, through the shop's own system": "Permette a %s di pagare in un modo nuovo: una carta creata solo per questo ordine, tramite il sistema del negozio",
		"Lets %s pay a new way: a payment card made just for this order, on the shop's page":            "Permette a %s di pagare in un modo nuovo: una carta creata solo per questo ordine, sulla pagina del negozio",
		"Lets %s pay a new way: ready in your Chrome, and you pay with your own card":                   "Permette a %s di pagare in un modo nuovo: pronto nel tuo Chrome, e paghi con la tua carta",
		"Lets %s pay a new way: the shop's page, opened for you to pay yourself":                        "Permette a %s di pagare in un modo nuovo: la pagina del negozio, aperta perché paghi tu",

		// A tool whose write no review proves (mandate.UnprovedFormat).
		"Lets %s do what its app doesn't say: it could charge you, send, delete or share, maybe for good": "Permette a %s di fare ciò che la sua app non indica: addebitarti, inviare, eliminare o condividere, forse per sempre",
	},
	PT: {
		CountAgain:   "Faz a contagem de um limite começar de novo: %s",
		CeilingToOwn: "Põe um limite seu no lugar do limite de segurança próprio do KIFF: %s",
		AloneOver:    "Deixa %[1]s avançar sozinho, quando antes cada chamada acima de %[2]s lhe perguntava primeiro",
		"Removes KIFF's own stop on a taf that loops":                                  "Retira o limite de segurança próprio do KIFF para um taf que entra em ciclo",
		"Your limit goes, and KIFF's own stop on a taf that loops stands in its place": "O seu limite desaparece, e o limite de segurança próprio do KIFF para um taf que entra em ciclo fica no lugar dele",
		"Puts a limit of your own in place of KIFF's own stop":                         "Põe um limite seu no lugar do limite de segurança próprio do KIFF",
		"Starts the count of the limit of %d on %s %s again":                           "Faz a contagem do limite de %[1]d em %[2]s %[3]s começar de novo",
		"Lets %s go by itself, where each call asked you first":                        "Deixa %s avançar sozinho, quando antes cada chamada lhe perguntava primeiro",
		"Lowers the kind of %s, so it may ask you less":                                "Baixa o tipo de %s, pelo que lhe pode perguntar menos vezes",
		"Moves the Card to another domain or environment":                              "Move o Card para outro domínio ou ambiente",
		"Adds the action %s":                               "Acrescenta a ação %s",
		"Lets %s act in any state":                         "Permite que %s atue em qualquer estado",
		"Lets %s act in %s too":                            "Permite que %[1]s atue também em %[2]s",
		"Removes the limit of %d on %s for each %s":        "Retira o limite de %[1]d em %[2]s por cada %[3]s",
		"Raises the limit on %s for each %s from %d to %d": "Sobe o limite em %[1]s por cada %[2]s de %[3]d para %[4]d",
		"Lets %s act on any resource":                      "Permite que %s atue sobre qualquer recurso",
		"Lets %s act on %s too":                            "Permite que %[1]s atue também sobre %[2]s",
		"Removes the limit of %d on %s %s":                 "Retira o limite de %[1]d em %[2]s %[3]s",
		"Raises the limit on %s %s from %d to %d":          "Sobe o limite em %[1]s %[2]s de %[3]d para %[4]d",
		"Makes the limit on %s reset %s instead of %s":     "Faz o limite em %[1]s recomeçar %[2]s em vez de %[3]s",
		LimitRemoved: "Retira um limite: %s",
		LimitRaised:  "Sobe um limite: %[1]s → %[2]s",
		LimitPeriod:  "Muda o período de um limite: %[1]s → %[2]s",
		"Lets KIFF add Coach's listed tools later, with no new signature": "Permite ao KIFF adicionar mais tarde as ferramentas que lista para o Coach, sem nova assinatura",
		ActionLimitRemoved:                                           "Retira um limite em %[1]s: %[2]s",
		ActionLimitRaised:                                            "Sobe um limite em %[1]s: %[2]s → %[3]s",
		"Removes the Card's end date":                                "Retira a data de fim do Card",
		"Moves the Card's end from %s to %s":                         "Muda o fim do Card de %[1]s para %[2]s",
		"Starts the Card earlier, on %s":                             "Faz o Card começar mais cedo, a %s",
		"Gives the Card to another holder":                           "Dá o Card a outro titular",
		"Holds work outside the Card for you instead of refusing it": "Retém para si o trabalho fora do Card em vez de o recusar",
		"Changes another term of the Card":                           "Muda outra condição do Card",
		"Lets %s move money":                                         "Permite que %s movimente dinheiro",
		"Lets %s delete":                                             "Permite que %s elimine",
		"Lets %s do what can't be undone":                            "Permite que %s faça o que não se pode desfazer",
		"Opens %s for %s":                                            "Abre %[1]s para %[2]s",
		widenOnly:                                                    " (apenas %s %s)",
		"Lets %s buy":                                                "Permite que %s compre",
		"Lets %s buy within its limits without asking you":           "Permite que %s compre dentro dos seus limites sem lhe perguntar",
		"Lets %s buy in %s":                                          "Permite que %[1]s compre em %[2]s",
		"Raises %s's limit per purchase":                             "Sobe o limite por compra de %s",
		"Delivers %s's purchases to a new address":                   "Entrega as compras de %s para um novo endereço",
		"Changes who %s's orders are in the name of":                 "Muda em nome de quem %s encomenda",
		"Changes what %s's invoices say":                             "Muda o que dizem as faturas de %s",
		"Raises %s's limit a day":                                    "Sobe o limite diário de %s",
		"Raises %s's limit in 7 days":                                "Sobe o limite de %s em 7 dias",
		"Raises %s's limit in 30 days":                               "Sobe o limite de %s em 30 dias",
		"Raises what %s buys without asking you":                     "Sobe o que %s compra sem perguntar",
		"Lets %s ask you past its limits, where it was refused":      "Permite que %s lhe pergunte acima dos seus limites, onde antes era recusado",
		"Raises %s's limit purchases an hour":                        "Sobe o limite de compras por hora de %s",
		"Raises %s's limit purchases a day":                          "Sobe o limite de compras por dia de %s",
		"Lets %s's purchases go up to %d more than shown":            "Permite que as compras de %[1]s ultrapassem em até %[2]d o preço mostrado",
		"Lets %s's purchases go up for %s":                           "Permite que as compras de %[1]s subam por %[2]s",
		"Lets %s pay a new way: a payment card made just for this order, through the shop's own system": "Permite que %s pague de uma nova forma: um cartão criado só para esta encomenda, através do próprio sistema da loja",
		"Lets %s pay a new way: a payment card made just for this order, on the shop's page":            "Permite que %s pague de uma nova forma: um cartão criado só para esta encomenda, na página da loja",
		"Lets %s pay a new way: ready in your Chrome, and you pay with your own card":                   "Permite que %s pague de uma nova forma: pronto no seu Chrome, e paga com o seu próprio cartão",
		"Lets %s pay a new way: the shop's page, opened for you to pay yourself":                        "Permite que %s pague de uma nova forma: a página da loja, aberta para pagar pessoalmente",

		// A tool whose write no review proves (mandate.UnprovedFormat).
		"Lets %s do what its app doesn't say: it could charge you, send, delete or share, maybe for good": "Permite que %s faça o que a sua app não indica: cobrar-lhe, enviar, eliminar ou partilhar, talvez para sempre",
	},
	NL: {
		CountAgain:   "Laat de telling van een limiet opnieuw beginnen: %s",
		CeilingToOwn: "Zet een eigen limiet in de plaats van de eigen veiligheidsgrens van KIFF: %s",
		AloneOver:    "Laat %[1]s vanzelf doorgaan, waar elke aanroep boven %[2]s het je eerst vroeg",
		"Removes KIFF's own stop on a taf that loops":                                  "Haalt de eigen veiligheidsgrens van KIFF weg voor een taf die in een lus raakt",
		"Your limit goes, and KIFF's own stop on a taf that loops stands in its place": "Je limiet vervalt, en de eigen veiligheidsgrens van KIFF voor een taf die in een lus raakt komt ervoor in de plaats",
		"Puts a limit of your own in place of KIFF's own stop":                         "Zet een eigen limiet in de plaats van de eigen veiligheidsgrens van KIFF",
		"Starts the count of the limit of %d on %s %s again":                           "Laat de telling van de limiet van %[1]d op %[2]s %[3]s opnieuw beginnen",
		"Lets %s go by itself, where each call asked you first":                        "Laat %s vanzelf doorgaan, waar elke aanroep het je eerst vroeg",
		"Lowers the kind of %s, so it may ask you less":                                "Verlaagt de soort van %s, zodat het je minder vaak kan vragen",
		"Moves the Card to another domain or environment":                              "Verplaatst de Card naar een ander domein of een andere omgeving",
		"Adds the action %s":                               "Voegt de actie %s toe",
		"Lets %s act in any state":                         "Laat %s in elke status handelen",
		"Lets %s act in %s too":                            "Laat %[1]s ook in %[2]s handelen",
		"Removes the limit of %d on %s for each %s":        "Haalt de limiet van %[1]d op %[2]s per %[3]s weg",
		"Raises the limit on %s for each %s from %d to %d": "Verhoogt de limiet op %[1]s per %[2]s van %[3]d naar %[4]d",
		"Lets %s act on any resource":                      "Laat %s op elke bron handelen",
		"Lets %s act on %s too":                            "Laat %[1]s ook op %[2]s handelen",
		"Removes the limit of %d on %s %s":                 "Haalt de limiet van %[1]d op %[2]s %[3]s weg",
		"Raises the limit on %s %s from %d to %d":          "Verhoogt de limiet op %[1]s %[2]s van %[3]d naar %[4]d",
		"Makes the limit on %s reset %s instead of %s":     "Laat de limiet op %[1]s %[2]s opnieuw beginnen in plaats van %[3]s",
		LimitRemoved: "Haalt een limiet weg: %s",
		LimitRaised:  "Verhoogt een limiet: %[1]s → %[2]s",
		LimitPeriod:  "Verandert de periode van een limiet: %[1]s → %[2]s",
		"Lets KIFF add Coach's listed tools later, with no new signature": "Laat KIFF later de tools toevoegen die het voor Coach opsomt, zonder nieuwe handtekening",
		ActionLimitRemoved:                                           "Haalt een limiet op %[1]s weg: %[2]s",
		ActionLimitRaised:                                            "Verhoogt een limiet op %[1]s: %[2]s → %[3]s",
		"Removes the Card's end date":                                "Haalt de einddatum van de Card weg",
		"Moves the Card's end from %s to %s":                         "Verschuift het einde van de Card van %[1]s naar %[2]s",
		"Starts the Card earlier, on %s":                             "Laat de Card eerder beginnen, op %s",
		"Gives the Card to another holder":                           "Geeft de Card aan een andere houder",
		"Holds work outside the Card for you instead of refusing it": "Houdt werk buiten de Card voor je vast in plaats van het te weigeren",
		"Changes another term of the Card":                           "Wijzigt een andere voorwaarde van de Card",
		"Lets %s move money":                                         "Laat %s geld verplaatsen",
		"Lets %s delete":                                             "Laat %s verwijderen",
		"Lets %s do what can't be undone":                            "Laat %s doen wat niet ongedaan kan worden",
		"Opens %s for %s":                                            "Opent %[1]s voor %[2]s",
		widenOnly:                                                    " (alleen %s %s)",
		"Lets %s buy":                                                "Laat %s aankopen doen",
		"Lets %s buy within its limits without asking you":           "Laat %s binnen zijn limieten aankopen doen zonder het je te vragen",
		"Lets %s buy in %s":                                          "Laat %[1]s aankopen doen in %[2]s",
		"Raises %s's limit per purchase":                             "Verhoogt de limiet per aankoop van %s",
		"Delivers %s's purchases to a new address":                   "Levert de aankopen van %s op een nieuw adres",
		"Changes who %s's orders are in the name of":                 "Wijzigt op wiens naam %s bestelt",
		"Changes what %s's invoices say":                             "Wijzigt wat er op de facturen van %s staat",
		"Raises %s's limit a day":                                    "Verhoogt de daglimiet van %s",
		"Raises %s's limit in 7 days":                                "Verhoogt de limiet van %s in 7 dagen",
		"Raises %s's limit in 30 days":                               "Verhoogt de limiet van %s in 30 dagen",
		"Raises what %s buys without asking you":                     "Verhoogt wat %s koopt zonder het je te vragen",
		"Lets %s ask you past its limits, where it was refused":      "Laat %s het je vragen boven zijn grenzen, waar het eerst werd geweigerd",
		"Raises %s's limit purchases an hour":                        "Verhoogt de limiet van %s op aankopen per uur",
		"Raises %s's limit purchases a day":                          "Verhoogt de limiet van %s op aankopen per dag",
		"Lets %s's purchases go up to %d more than shown":            "Laat de aankopen van %[1]s tot %[2]d boven de getoonde prijs uitkomen",
		"Lets %s's purchases go up for %s":                           "Laat de aankopen van %[1]s duurder worden voor %[2]s",
		"Lets %s pay a new way: a payment card made just for this order, through the shop's own system": "Laat %s op een nieuwe manier betalen: een kaart alleen voor deze bestelling, via het eigen systeem van de winkel",
		"Lets %s pay a new way: a payment card made just for this order, on the shop's page":            "Laat %s op een nieuwe manier betalen: een kaart alleen voor deze bestelling, op de pagina van de winkel",
		"Lets %s pay a new way: ready in your Chrome, and you pay with your own card":                   "Laat %s op een nieuwe manier betalen: klaargezet in je Chrome, en je betaalt met je eigen kaart",
		"Lets %s pay a new way: the shop's page, opened for you to pay yourself":                        "Laat %s op een nieuwe manier betalen: de pagina van de winkel, voor je geopend zodat je zelf betaalt",

		// A tool whose write no review proves (mandate.UnprovedFormat).
		"Lets %s do what its app doesn't say: it could charge you, send, delete or share, maybe for good": "Laat %s doen wat de app niet aangeeft: je iets aanrekenen, verzenden, verwijderen of delen, misschien voorgoed",
	},
	PL: {
		CountAgain:   "Rozpoczyna od nowa liczenie limitu: %s",
		CeilingToOwn: "Stawia Twój własny limit w miejsce własnego limitu bezpieczeństwa KIFF: %s",
		AloneOver:    "Pozwala, by %[1]s działało samo, choć dotąd każde wywołanie powyżej %[2]s najpierw Cię pytało",
		"Removes KIFF's own stop on a taf that loops":                                  "Usuwa własny limit bezpieczeństwa KIFF dla tafa, który się zapętla",
		"Your limit goes, and KIFF's own stop on a taf that loops stands in its place": "Twój limit znika, a w jego miejsce wchodzi własny limit bezpieczeństwa KIFF dla tafa, który się zapętla",
		"Puts a limit of your own in place of KIFF's own stop":                         "Stawia Twój własny limit w miejsce własnego limitu bezpieczeństwa KIFF",
		"Starts the count of the limit of %d on %s %s again":                           "Rozpoczyna od nowa liczenie limitu %[1]d na %[2]s %[3]s",
		"Lets %s go by itself, where each call asked you first":                        "Pozwala, by %s działało samo, choć dotąd każde wywołanie najpierw Cię pytało",
		"Lowers the kind of %s, so it may ask you less":                                "Obniża rodzaj %s, więc może pytać Cię rzadziej",
		"Moves the Card to another domain or environment":                              "Przenosi Card do innej domeny lub środowiska",
		"Adds the action %s":                               "Dodaje akcję %s",
		"Lets %s act in any state":                         "Pozwala %s działać w każdym stanie",
		"Lets %s act in %s too":                            "Pozwala %[1]s działać także w %[2]s",
		"Removes the limit of %d on %s for each %s":        "Usuwa limit %[1]d na %[2]s dla każdego %[3]s",
		"Raises the limit on %s for each %s from %d to %d": "Podnosi limit na %[1]s dla każdego %[2]s z %[3]d do %[4]d",
		"Lets %s act on any resource":                      "Pozwala %s działać na każdym zasobie",
		"Lets %s act on %s too":                            "Pozwala %[1]s działać także na %[2]s",
		"Removes the limit of %d on %s %s":                 "Usuwa limit %[1]d na %[2]s %[3]s",
		"Raises the limit on %s %s from %d to %d":          "Podnosi limit na %[1]s %[2]s z %[3]d do %[4]d",
		"Makes the limit on %s reset %s instead of %s":     "Sprawia, że limit na %[1]s odnawia się %[2]s zamiast %[3]s",
		LimitRemoved: "Usuwa limit: %s",
		LimitRaised:  "Podnosi limit: %[1]s → %[2]s",
		LimitPeriod:  "Zmienia okres limitu: %[1]s → %[2]s",
		"Lets KIFF add Coach's listed tools later, with no new signature": "Pozwala KIFF później dodawać narzędzia wymienione dla Coacha, bez nowego podpisu",
		ActionLimitRemoved:                                           "Usuwa limit dla %[1]s: %[2]s",
		ActionLimitRaised:                                            "Podnosi limit dla %[1]s: %[2]s → %[3]s",
		"Removes the Card's end date":                                "Usuwa datę końca Card",
		"Moves the Card's end from %s to %s":                         "Przesuwa koniec Card z %[1]s na %[2]s",
		"Starts the Card earlier, on %s":                             "Sprawia, że Card zaczyna się wcześniej, %s",
		"Gives the Card to another holder":                           "Daje Card innemu posiadaczowi",
		"Holds work outside the Card for you instead of refusing it": "Wstrzymuje dla Ciebie pracę poza Card zamiast ją odrzucać",
		"Changes another term of the Card":                           "Zmienia inny warunek Card",
		"Lets %s move money":                                         "Pozwala %s przesuwać pieniądze",
		"Lets %s delete":                                             "Pozwala %s usuwać",
		"Lets %s do what can't be undone":                            "Pozwala %s robić to, czego nie da się cofnąć",
		"Opens %s for %s":                                            "Otwiera %[1]s dla %[2]s",
		widenOnly:                                                    " (tylko %s %s)",
		"Lets %s buy":                                                "Pozwala %s kupować",
		"Lets %s buy within its limits without asking you":           "Pozwala %s kupować w ramach limitów bez pytania Cię",
		"Lets %s buy in %s":                                          "Pozwala %[1]s kupować w %[2]s",
		"Raises %s's limit per purchase":                             "Podnosi limit %s na jeden zakup",
		"Delivers %s's purchases to a new address":                   "Dostarcza zakupy %s pod nowy adres",
		"Changes who %s's orders are in the name of":                 "Zmienia, na kogo %s składa zamówienia",
		"Changes what %s's invoices say":                             "Zmienia dane na fakturach %s",
		"Raises %s's limit a day":                                    "Podnosi dzienny limit %s",
		"Raises %s's limit in 7 days":                                "Podnosi limit %s na 7 dni",
		"Raises %s's limit in 30 days":                               "Podnosi limit %s na 30 dni",
		"Raises what %s buys without asking you":                     "Podnosi to, co %s kupuje bez pytania",
		"Lets %s ask you past its limits, where it was refused":      "Pozwala %s pytać Cię powyżej limitów, gdzie dotąd odmawiano",
		"Raises %s's limit purchases an hour":                        "Podnosi limit zakupów %s na godzinę",
		"Raises %s's limit purchases a day":                          "Podnosi limit zakupów %s na dzień",
		"Lets %s's purchases go up to %d more than shown":            "Pozwala, by zakupy %[1]s przekraczały pokazaną cenę o maksymalnie %[2]d",
		"Lets %s's purchases go up for %s":                           "Pozwala, by zakupy %[1]s drożały dla %[2]s",
		"Lets %s pay a new way: a payment card made just for this order, through the shop's own system": "Pozwala %s płacić w nowy sposób: karta utworzona tylko dla tego zamówienia, przez własny system sklepu",
		"Lets %s pay a new way: a payment card made just for this order, on the shop's page":            "Pozwala %s płacić w nowy sposób: karta utworzona tylko dla tego zamówienia, na stronie sklepu",
		"Lets %s pay a new way: ready in your Chrome, and you pay with your own card":                   "Pozwala %s płacić w nowy sposób: gotowe w Twoim Chrome, a Ty płacisz własną kartą",
		"Lets %s pay a new way: the shop's page, opened for you to pay yourself":                        "Pozwala %s płacić w nowy sposób: strona sklepu, otwarta, aby zapłacić samodzielnie",

		// A tool whose write no review proves (mandate.UnprovedFormat).
		"Lets %s do what its app doesn't say: it could charge you, send, delete or share, maybe for good": "Pozwala %s robić to, czego aplikacja nie opisuje: obciążyć cię, wysłać, usunąć lub udostępnić, być może bezpowrotnie",
	},
}

var widenWindows = map[Lang]map[WindowCode]string{
	DE: {"rolling_1h": "pro Stunde", "calendar_day": "pro Tag", "rolling_24h": "in beliebigen 24 Stunden", "rolling_7d": "in beliebigen 7 Tagen", "lifetime": "für die gesamte Laufzeit der Card"},
	FR: {"rolling_1h": "par heure", "calendar_day": "par jour", "rolling_24h": "sur 24 heures glissantes", "rolling_7d": "sur 7 jours glissants", "lifetime": "pour toute la durée de la Card"},
	ES: {"rolling_1h": "por hora", "calendar_day": "por día", "rolling_24h": "en cualesquiera 24 horas", "rolling_7d": "en cualesquiera 7 días", "lifetime": "durante toda la vida de la Card"},
	IT: {"rolling_1h": "all'ora", "calendar_day": "al giorno", "rolling_24h": "in 24 ore qualsiasi", "rolling_7d": "in 7 giorni qualsiasi", "lifetime": "per tutta la durata della Card"},
	PT: {"rolling_1h": "por hora", "calendar_day": "por dia", "rolling_24h": "em quaisquer 24 horas", "rolling_7d": "em quaisquer 7 dias", "lifetime": "durante toda a vida do Card"},
	NL: {"rolling_1h": "per uur", "calendar_day": "per dag", "rolling_24h": "in elke 24 uur", "rolling_7d": "in elke 7 dagen", "lifetime": "voor de hele looptijd van de Card"},
	PL: {"rolling_1h": "na godzinę", "calendar_day": "na dzień", "rolling_24h": "w dowolnych 24 godzinach", "rolling_7d": "w dowolnych 7 dniach", "lifetime": "przez cały okres Card"},
}

// WideningIn words a widening line in l from its English format and its
// arguments, as mandate keeps them: a date as time.Time, a window as a
// WindowCode. false when l has no wording for it, so the English stays.
func WideningIn(l Lang, format string, args []any) (string, bool) {
	lines := widenings[l]
	if lines == nil {
		if base, ok := variantBase[l]; ok {
			l, lines = base, widenings[base]
		}
	}
	if lines == nil {
		return "", false
	}
	base, only := strings.CutSuffix(format, widenOnly)
	out, ok := lines[base]
	if !ok {
		return "", false
	}
	if only {
		out += lines[widenOnly]
	}
	date := monthsDate(l)
	vals := make([]any, len(args))
	for i, a := range args {
		switch v := a.(type) {
		case time.Time:
			vals[i] = date(v.UTC())
		case WindowCode:
			w, ok := widenWindows[l][v]
			if !ok {
				return "", false
			}
			vals[i] = w
		default:
			vals[i] = a
		}
	}
	s := fmt.Sprintf(out, vals...)
	if strings.Contains(s, "%!") {
		return "", false // a wording that doesn't take its arguments: never shown
	}
	return s, true
}
