package words

import (
	"unicode"
	"unicode/utf8"
)

// An irreversible call no review classed, held with no amount KIFF read
// (OwnerAskUnknownMoney), in KIFF's Card languages: it can't be undone, and
// KIFF can't tell whether it moves money or gives up money, so it waits for
// the owner each time. It names no tool, no app and no vendor: the reason
// comes from the call's class alone. Each line keeps its file's OwnerAsks
// register (de du, fr vous, es tú, it tu, pt sua, nl je, pl Twoją); as a
// held reason (Cards.HeldUnknownMoney) it starts with a capital, as
// EachCallAsks does. A language with the Card's lines
// (email_more_cardlines*.go) writes it with them.
var unknownMoney = map[*Words]string{
	&en: "this can't be undone, and KIFF can't tell whether it moves money or gives up money, so it waits for your approval each time",
	&de: "das lässt sich nicht rückgängig machen, und KIFF kann nicht erkennen, ob es Geld bewegt oder auf Geld verzichtet, daher wartet es jedes Mal auf deine Genehmigung",
	&fr: "cela ne peut pas être annulé, et KIFF ne peut pas savoir si cela déplace de l'argent ou renonce à de l'argent, donc cela attend votre approbation à chaque fois",
	&es: "esto no se puede deshacer, y KIFF no puede saber si mueve dinero o renuncia a dinero, así que espera tu aprobación cada vez",
	&it: "questo non si può annullare, e KIFF non può sapere se muove denaro o rinuncia a del denaro, quindi attende la tua approvazione ogni volta",
	&pt: "isto não pode ser desfeito, e o KIFF não consegue saber se movimenta dinheiro ou abdica de dinheiro, por isso espera pela sua aprovação de cada vez",
	&nl: "dit kan niet ongedaan worden gemaakt, en KIFF kan niet zien of het geld verplaatst of afziet van geld, dus het wacht elke keer op je goedkeuring",
	&pl: "tego nie da się cofnąć, a KIFF nie potrafi stwierdzić, czy to przenosi pieniądze, czy zrzeka się pieniędzy, więc za każdym razem czeka na Twoją zgodę",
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
