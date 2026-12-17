package words

// A money call held with no amount KIFF read in a currency (the class is
// money, but its amount argument or lookup gave none): it moves money, and
// KIFF couldn't read how much, so the owner checks what it acts on before
// saying yes. As a held reason it starts with a capital, as EachCallAsks
// does. It names no tool and no amount. Kept apart from Cards, whose lines a
// language must have whole: a language adds its line here, and one without it
// says EachCallAsks, never English in its place.
var moneyAmountUnread = map[*Words]string{
	&en: "This moves money, and KIFF couldn't read how much, so check what it acts on before you approve it",
	&de: "Damit wird Geld bewegt, und KIFF konnte nicht lesen, wie viel. Prüfe also, worauf es wirkt, bevor du es genehmigst",
	&es: "Esto mueve dinero y KIFF no pudo leer cuánto, así que comprueba sobre qué actúa antes de aprobarlo",
	&fr: "Ceci déplace de l'argent et KIFF n'a pas pu lire combien, alors vérifiez sur quoi il agit avant de l'approuver",
	&it: "Questo sposta denaro e KIFF non è riuscito a leggere quanto, quindi controlla su cosa agisce prima di approvarlo",
	&nl: "Dit verplaatst geld en KIFF kon niet lezen hoeveel, dus controleer waarop het werkt voordat je het goedkeurt",
	&pl: "To przenosi pieniądze, a KIFF nie odczytał kwoty, więc sprawdź, na co działa, zanim to zatwierdzisz",
	&pt: "Isto movimenta dinheiro e a KIFF não conseguiu ler quanto, por isso verifique sobre o que atua antes de o aprovar",
}

// HeldMoneyAmountUnread is w's line for a held money call with no amount
// read, or "" when w has none yet.
func (w *Words) HeldMoneyAmountUnread() string {
	return heldLine(moneyAmountUnread, moneyAmountUnreadVariant, w)
}

// moneyAmountUnreadVariant is the line in a regional variant's own words.
var moneyAmountUnreadVariant = map[Lang]string{
	"pt-BR": "Isso movimenta dinheiro e o KIFF não conseguiu ler quanto, então confira sobre o que atua antes de aprovar",
}
