package words

import "strings"

// BoughtEmail is the lines of the email that tells an account a purchase was made by its Card alone. English is the source;
// BoughtEmails holds the other languages, and one with no entry reads English whole.
type BoughtEmail struct {
	// Subject and Body say {amount}, {shop} and, in Body, {agent}.
	Subject, Body string
	// Test is said of a purchase on test money.
	Test string
	// Stop is what the button does, and StopButton its label.
	Stop, StopButton string
	// Start is how it buys by itself again.
	Start string
}

var boughtEmailEN = BoughtEmail{
	Subject:    "Bought without asking: {amount} at {shop}",
	Body:       "{agent} paid {amount} at {shop} without asking you, as its Card allows.",
	Test:       "This was test money: nobody was charged.",
	Stop:       "You can have it ask you before every purchase, from now on.",
	StopButton: "Ask me every time",
	Start:      "To let it buy without asking again, sign its Card again.",
}

// BoughtEmails are the other languages' lines, by primary language tag.
var BoughtEmails = map[string]BoughtEmail{
	"de": {
		Subject:    "Ohne Nachfrage gekauft: {amount} bei {shop}",
		Body:       "{agent} hat {amount} bei {shop} bezahlt, ohne dich zu fragen, wie seine Card es erlaubt.",
		Test:       "Das war Testgeld: Niemandem wurde etwas berechnet.",
		Stop:       "Du kannst festlegen, dass es dich ab jetzt vor jedem Kauf fragt.",
		StopButton: "Frag mich jedes Mal",
		Start:      "Damit es wieder ohne Nachfrage kauft, signiere seine Card erneut.",
	},
	"es": {
		Subject:    "Comprado sin preguntarte: {amount} en {shop}",
		Body:       "{agent} pagó {amount} en {shop} sin preguntarte, como permite su Card.",
		Test:       "Era dinero de prueba: no se cobró nada a nadie.",
		Stop:       "Puedes hacer que te pregunte antes de cada compra, a partir de ahora.",
		StopButton: "Pregúntame cada vez",
		Start:      "Para que vuelva a comprar sin preguntarte, firma de nuevo su Card.",
	},
	"fr": {
		Subject:    "Acheté sans vous demander : {amount} chez {shop}",
		Body:       "{agent} a payé {amount} chez {shop} sans vous demander, comme sa Card le permet.",
		Test:       "C'était de l'argent de test : personne n'a été débité.",
		Stop:       "Vous pouvez faire en sorte qu'il vous demande avant chaque achat, à partir de maintenant.",
		StopButton: "Me demander à chaque fois",
		Start:      "Pour qu'il achète de nouveau sans vous demander, signez de nouveau sa Card.",
	},
	"it": {
		Subject:    "Acquistato senza chiederti: {amount} da {shop}",
		Body:       "{agent} ha pagato {amount} da {shop} senza chiederti, come la sua Card consente.",
		Test:       "Erano soldi di prova: a nessuno è stato addebitato nulla.",
		Stop:       "Puoi fare in modo che ti chieda prima di ogni acquisto, da adesso.",
		StopButton: "Chiedimelo ogni volta",
		Start:      "Perché torni ad acquistare senza chiederti, firma di nuovo la sua Card.",
	},
	"nl": {
		Subject:    "Gekocht zonder te vragen: {amount} bij {shop}",
		Body:       "{agent} heeft {amount} betaald bij {shop} zonder het je te vragen, zoals zijn Card toestaat.",
		Test:       "Dit was testgeld: er is niemand iets in rekening gebracht.",
		Stop:       "Je kunt instellen dat het je vanaf nu vóór elke aankoop vraagt.",
		StopButton: "Vraag het me elke keer",
		Start:      "Wil je dat het weer zonder te vragen koopt, onderteken dan zijn Card opnieuw.",
	},
	"pl": {
		Subject:    "Kupiono bez pytania: {amount} w sklepie {shop}",
		Body:       "{agent} zapłacił {amount} w sklepie {shop} bez pytania Cię, tak jak pozwala jego Card.",
		Test:       "To były pieniądze testowe: nikogo nie obciążono.",
		Stop:       "Możesz sprawić, by od teraz pytał Cię przed każdym zakupem.",
		StopButton: "Pytaj mnie za każdym razem",
		Start:      "Aby znów kupował bez pytania, podpisz ponownie jego Card.",
	},
	"pt": {
		Subject:    "Comprado sem lhe perguntar: {amount} em {shop}",
		Body:       "{agent} pagou {amount} em {shop} sem lhe perguntar, como o seu Card permite.",
		Test:       "Era dinheiro de teste: ninguém foi cobrado.",
		Stop:       "Pode fazer com que lhe pergunte antes de cada compra, a partir de agora.",
		StopButton: "Perguntar-me sempre",
		Start:      "Para que volte a comprar sem lhe perguntar, assine de novo o seu Card.",
	},
}

// BoughtEmailFor is the lines in lang and the language they're in: English for one that has none.
func BoughtEmailFor(lang Lang) (BoughtEmail, Lang) {
	if e, ok := BoughtEmails[string(lang)]; ok {
		return e, lang
	}
	return boughtEmailEN, EN
}

// Said is line with what was bought in it. Each value is written as a name from outside is: a shop or an agent called
// "{amount}" fills nothing.
func (BoughtEmail) Said(line, agent, amount, shop string) string {
	return strings.NewReplacer("{agent}", agent, "{amount}", amount, "{shop}", shop).Replace(line)
}
