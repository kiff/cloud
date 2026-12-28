package words

import (
	"unicode"
	"unicode/utf8"
)

// A call no review classed, held with no amount KIFF read
// (OwnerAskUnknownMoney), in KIFF's Card languages: KIFF can't tell what it
// does, whether it can be undone or whether it moves money or gives up
// money, so it waits for the owner each time. KIFF holds it as it would a
// call that can't be undone, and the line says no more than KIFF knows: it
// never says that the call can't be undone. It names no tool, no app and no
// vendor: the reason
// comes from the call's class alone. Each line keeps its file's OwnerAsks
// register (de du, fr vous, es tú, it tu, pt sua, nl je, pl Twoją); as a
// held reason (Cards.HeldUnknownMoney) it starts with a capital, as
// EachCallAsks does. A language with the Card's lines
// (email_more_cardlines*.go) writes it with them.
var unknownMoney = map[*Words]string{
	&en: "KIFF can't tell what this does, whether it can be undone or whether it moves money or gives up money, so it waits for your approval each time",
	&de: "KIFF kann nicht erkennen, was das tut, ob es sich rückgängig machen lässt oder ob es Geld bewegt oder auf Geld verzichtet, daher wartet es jedes Mal auf deine Genehmigung",
	&fr: "KIFF ne peut pas savoir ce que cela fait, si cela peut être annulé ni si cela déplace de l'argent ou renonce à de l'argent, donc cela attend votre approbation à chaque fois",
	&es: "KIFF no puede saber qué hace esto, si se puede deshacer ni si mueve dinero o renuncia a dinero, así que espera tu aprobación cada vez",
	&it: "KIFF non può sapere cosa fa questo, se si può annullare né se muove denaro o rinuncia a del denaro, quindi attende la tua approvazione ogni volta",
	&pt: "o KIFF não consegue saber o que isto faz, se pode ser desfeito nem se movimenta dinheiro ou abdica de dinheiro, por isso espera pela sua aprovação de cada vez",
	&nl: "KIFF kan niet zien wat dit doet, of het ongedaan kan worden gemaakt of dat het geld verplaatst of afziet van geld, dus het wacht elke keer op je goedkeuring",
	&pl: "KIFF nie potrafi stwierdzić, co to robi, czy da się to cofnąć ani czy to przenosi pieniądze, czy zrzeka się pieniędzy, więc za każdym razem czeka na Twoją zgodę",
}

func init() {
	for w, line := range unknownMoney {
		w.OwnerAsks[OwnerAskUnknownMoney] = line
		w.HeldUnknownMoney = capitalised(line)
	}
}

// capitalised is line with its first letter upper case.
func capitalised(line string) string {
	r, n := utf8.DecodeRuneInString(line)
	if n == 0 {
		return ""
	}
	return string(unicode.ToTitle(r)) + line[n:]
}
