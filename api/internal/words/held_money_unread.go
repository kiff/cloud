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
}

// HeldMoneyAmountUnread is w's line for a held money call with no amount
// read, or "" when w has none yet.
func (w *Words) HeldMoneyAmountUnread() string {
	return moneyAmountUnread[w]
}
