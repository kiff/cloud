package words

import "strings"

// The irreversible opening on a tool the person said only reads
// (OpensSaidRead) in KIFF's Card languages, {0} the Card's own count phrase
// ("50 calls a day"). It comes right after "You said … only reads" and
// says, in this order: the count, that it rests on the person's word alone,
// that KIFF can't check it only reads, and that anything more it does may
// not be undone. It names no tool and no app, and keeps each language's
// register for the Card's other lines. "runs on its own" is the read's line
// above (KindRunsOnItsOwn), so it isn't said again.
func init() {
	en.OpensSaidRead = withCount("{0}, on your word only: KIFF can't check that it only reads, and anything more it does may not be undone")
	de.OpensSaidRead = withCount("{0}, nur auf dein Wort: KIFF kann nicht prüfen, ob es nur liest, und was es darüber hinaus tut, lässt sich vielleicht nicht rückgängig machen")
	fr.OpensSaidRead = withCount("{0}, sur votre seule parole : KIFF ne peut pas vérifier qu'il ne fait que lire, et ce qu'il fait de plus ne pourra peut-être pas être annulé")
	es.OpensSaidRead = withCount("{0}, solo por tu palabra: KIFF no puede comprobar que solo lee, y lo que haga de más quizá no se pueda deshacer")
	it.OpensSaidRead = withCount("{0}, solo sulla tua parola: KIFF non può verificare che legga soltanto, e ciò che fa in più potrebbe non essere annullabile")
	nl.OpensSaidRead = withCount("{0}, alleen op jouw woord: KIFF kan niet controleren of hij alleen leest, en wat hij meer doet, kan misschien niet ongedaan worden gemaakt")
	pl.OpensSaidRead = withCount("{0}, tylko na twoje słowo: KIFF nie może sprawdzić, czy tylko odczytuje, a tego, co zrobi ponad to, może nie dać się cofnąć")
	pt.OpensSaidRead = withCount("{0}, apenas pela sua palavra: o KIFF não pode verificar que só lê, e o que fizer além disso pode não poder ser desfeito")
}

// withCount is a line with {0} as the count phrase it takes.
func withCount(line string) func(string) string {
	return func(count string) string { return strings.Replace(line, "{0}", count, 1) }
}
