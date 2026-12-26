package words

import "strings"

// LateCharge is what a person reads of money taken for a purchase that was over with nothing bought, or on a card KIFF made for
// buying that no purchase is tied to. English is the source; LateCharges holds the other languages, and one with no entry reads
// English whole. {amount} is the sum and {shop} who took it.
type LateCharge struct {
	// Title and Line are the charge after a purchase was over, as a heading and as a sentence of its own.
	Title, Line string
	// NoPurchase is the sentence of a charge that no purchase is tied to.
	NoPurchase string
	// Paused is what KIFF did about it for the one taf, and PausedAll for every taf of the account.
	Paused, PausedAll string
	// Ask is what the person may do about the money, and AskNoShop the same where no shop's name can be read: {shop} is
	// mid-sentence there, where Shop can't stand.
	Ask, AskNoShop string
	// Resume is the button that ends the pause for the one taf, ResumeAll for every one, and Open what the mail says of where it is.
	Resume, ResumeAll, Open string
	// Shop stands for {shop} where it has no name to read.
	Shop string
}

var lateChargeEN = LateCharge{
	Title:      "{shop} charged {amount} after a purchase was over",
	Line:       "{shop} charged {amount} after this purchase was over.",
	NoPurchase: "{shop} charged {amount} on a payment card made for buying, and no purchase goes with it.",
	Paused:     "This taf asks you before every purchase until you let it buy by itself again.",
	PausedAll:  "Every taf asks you before every purchase until you let them buy by themselves again.",
	Ask:        "If you don't know what it's for, ask {shop} for the money back.",
	AskNoShop:  "If you don't know what it's for, ask the shop that took it for the money back.",
	Resume:     "Let it buy by itself again",
	ResumeAll:  "Let them buy by themselves again",
	Open:       "Open tafs to read it there.",
	Shop:       "A shop",
}

// LateCharges are the other languages' words, by primary language tag.
var LateCharges = map[string]LateCharge{
	"de": {
		Title:      "{shop} hat {amount} abgebucht, nachdem ein Kauf beendet war",
		Line:       "{shop} hat {amount} abgebucht, nachdem dieser Kauf beendet war.",
		NoPurchase: "{shop} hat {amount} von einer Zahlungskarte abgebucht, die für Käufe gemacht wurde, und kein Kauf gehört dazu.",
		Paused:     "Dieser taf fragt dich vor jedem Kauf, bis du ihn wieder allein kaufen lässt.",
		PausedAll:  "Jeder taf fragt dich vor jedem Kauf, bis du sie wieder allein kaufen lässt.",
		Ask:        "Wenn du nicht weißt, wofür das ist, verlange das Geld von {shop} zurück.",
		AskNoShop:  "Wenn du nicht weißt, wofür das ist, verlange das Geld von dem Geschäft zurück, das es abgebucht hat.",
		Resume:     "Wieder allein kaufen lassen",
		ResumeAll:  "Wieder allein kaufen lassen",
		Open:       "Öffne tafs, um es dort zu lesen.",
		Shop:       "Ein Geschäft",
	},
	"es": {
		Title:      "{shop} cobró {amount} cuando una compra ya había terminado",
		Line:       "{shop} cobró {amount} cuando esta compra ya había terminado.",
		NoPurchase: "{shop} cobró {amount} en una tarjeta de pago hecha para comprar, y no le corresponde ninguna compra.",
		Paused:     "Este taf te pregunta antes de cada compra hasta que le dejes comprar solo otra vez.",
		PausedAll:  "Todos los tafs te preguntan antes de cada compra hasta que les dejes comprar solos otra vez.",
		Ask:        "Si no sabes a qué corresponde, pide a {shop} que te devuelva el dinero.",
		AskNoShop:  "Si no sabes a qué corresponde, pide a la tienda que lo cobró que te devuelva el dinero.",
		Resume:     "Dejar que compre solo otra vez",
		ResumeAll:  "Dejar que compren solos otra vez",
		Open:       "Abre tafs para leerlo allí.",
		Shop:       "Una tienda",
	},
	"fr": {
		Title:      "{shop} a débité {amount} alors qu'un achat était terminé",
		Line:       "{shop} a débité {amount} alors que cet achat était terminé.",
		NoPurchase: "{shop} a débité {amount} sur une carte de paiement faite pour acheter, et aucun achat n'y correspond.",
		Paused:     "Ce taf vous demande avant chaque achat, jusqu'à ce que vous le laissiez de nouveau acheter seul.",
		PausedAll:  "Chaque taf vous demande avant chaque achat, jusqu'à ce que vous les laissiez de nouveau acheter seuls.",
		Ask:        "Si vous ne savez pas à quoi cela correspond, demandez le remboursement à {shop}.",
		AskNoShop:  "Si vous ne savez pas à quoi cela correspond, demandez le remboursement à la boutique qui l'a débité.",
		Resume:     "Le laisser de nouveau acheter seul",
		ResumeAll:  "Les laisser de nouveau acheter seuls",
		Open:       "Ouvrez tafs pour le lire.",
		Shop:       "Une boutique",
	},
	"it": {
		Title:      "{shop} ha addebitato {amount} quando un acquisto era già finito",
		Line:       "{shop} ha addebitato {amount} quando questo acquisto era già finito.",
		NoPurchase: "{shop} ha addebitato {amount} su una carta di pagamento fatta per acquistare, e nessun acquisto vi corrisponde.",
		Paused:     "Questo taf ti chiede prima di ogni acquisto, finché non lo lasci di nuovo acquistare da solo.",
		PausedAll:  "Ogni taf ti chiede prima di ogni acquisto, finché non li lasci di nuovo acquistare da soli.",
		Ask:        "Se non sai a cosa si riferisce, chiedi a {shop} di restituirti i soldi.",
		AskNoShop:  "Se non sai a cosa si riferisce, chiedi al negozio che l'ha addebitato di restituirti i soldi.",
		Resume:     "Lascialo di nuovo acquistare da solo",
		ResumeAll:  "Lasciali di nuovo acquistare da soli",
		Open:       "Apri tafs per leggerlo lì.",
		Shop:       "Un negozio",
	},
	"nl": {
		Title:      "{shop} schreef {amount} af nadat een aankoop voorbij was",
		Line:       "{shop} schreef {amount} af nadat deze aankoop voorbij was.",
		NoPurchase: "{shop} schreef {amount} af van een betaalkaart die voor aankopen is gemaakt, en er hoort geen aankoop bij.",
		Paused:     "Deze taf vraagt het je vóór elke aankoop, tot je hem weer zelf laat kopen.",
		PausedAll:  "Elke taf vraagt het je vóór elke aankoop, tot je ze weer zelf laat kopen.",
		Ask:        "Weet je niet waar dit voor is, vraag het geld dan terug aan {shop}.",
		AskNoShop:  "Weet je niet waar dit voor is, vraag het geld dan terug aan de winkel die het afschreef.",
		Resume:     "Weer zelf laten kopen",
		ResumeAll:  "Weer zelf laten kopen",
		Open:       "Open tafs om het daar te lezen.",
		Shop:       "Een winkel",
	},
	"pl": {
		Title:      "{shop}: pobrano {amount} po zakończeniu zakupu",
		Line:       "{shop}: pobrano {amount} po zakończeniu tego zakupu.",
		NoPurchase: "{shop}: pobrano {amount} z karty płatniczej utworzonej do zakupów i nie odpowiada temu żaden zakup.",
		Paused:     "Ten taf pyta Cię przed każdym zakupem, dopóki znów nie pozwolisz mu kupować samodzielnie.",
		PausedAll:  "Każdy taf pyta Cię przed każdym zakupem, dopóki znów nie pozwolisz im kupować samodzielnie.",
		Ask:        "Jeśli nie wiesz, za co to jest, poproś {shop} o zwrot pieniędzy.",
		AskNoShop:  "Jeśli nie wiesz, za co to jest, poproś sklep, który je pobrał, o zwrot pieniędzy.",
		Resume:     "Pozwól mu znów kupować samodzielnie",
		ResumeAll:  "Pozwól im znów kupować samodzielnie",
		Open:       "Otwórz tafs, aby to przeczytać.",
		Shop:       "Sklep",
	},
	"pt": {
		Title:      "{shop} cobrou {amount} depois de uma compra ter terminado",
		Line:       "{shop} cobrou {amount} depois de esta compra ter terminado.",
		NoPurchase: "{shop} cobrou {amount} num cartão de pagamento feito para comprar, e nenhuma compra lhe corresponde.",
		Paused:     "Este taf pergunta-lhe antes de cada compra, até o deixar comprar sozinho outra vez.",
		PausedAll:  "Todos os tafs lhe perguntam antes de cada compra, até os deixar comprar sozinhos outra vez.",
		Ask:        "Se não sabe a que corresponde, peça a {shop} que lhe devolva o dinheiro.",
		AskNoShop:  "Se não sabe a que corresponde, peça à loja que o cobrou que lhe devolva o dinheiro.",
		Resume:     "Deixá-lo comprar sozinho outra vez",
		ResumeAll:  "Deixá-los comprar sozinhos outra vez",
		Open:       "Abra o tafs para o ler lá.",
		Shop:       "Uma loja",
	},
}

// LateChargeFor is the words in lang, and the language they're in.
func LateChargeFor(lang Lang) (LateCharge, Lang) {
	tag, _, _ := strings.Cut(strings.ToLower(string(lang)), "-")
	if w, ok := LateCharges[tag]; ok {
		return w, Lang(tag)
	}
	return lateChargeEN, EN
}

// AskSaid is what the person may do about the money, naming shop where it has a name: with none (or Shop, which stands for
// none), the line that names no shop.
func (w LateCharge) AskSaid(amount, shop string) string {
	if shop == "" || shop == w.Shop {
		return w.Said(w.AskNoShop, amount, "")
	}
	return w.Said(w.Ask, amount, shop)
}

// Said is one of its lines with the sum and the shop in it, written once each.
func (LateCharge) Said(line, amount, shop string) string {
	return strings.NewReplacer("{amount}", amount, "{shop}", shop).Replace(line)
}
