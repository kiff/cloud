package words

// What a taf that buys does on the shop's pages, said in two: what it does by itself, which only says how it buys, and what asks
// first there, which its person decides by. A language with no lines here says both in one sentence, FillsInToBuy, and that one
// never stands under Details.
type fillsIn struct{ byItself, asks string }

var fillsInApart = map[*Words]fillsIn{
	&en: {"to buy, it fills in and clicks on the shop's pages by itself", "if a shop's form wants your details, it asks you first"},
	&de: {"zum Kaufen füllt er auf den Seiten des Shops selbst Felder aus und klickt", "will ein Formular des Shops deine Daten, fragt er dich zuerst"},
	&es: {"para comprar, rellena y hace clic en las páginas de la tienda por sí solo", "si un formulario de la tienda quiere tus datos, te pregunta antes"},
	&fr: {"pour acheter, il remplit et clique lui-même sur les pages de la boutique", "si un formulaire de la boutique veut vos informations, il vous demande d'abord"},
	&it: {"per acquistare compila e fa clic da solo sulle pagine del negozio", "se un modulo del negozio vuole i tuoi dati, prima lo chiede a te"},
	&nl: {"om te kopen vult hij zelf velden in en klikt hij op de pagina's van de winkel", "wil een formulier van de winkel je gegevens, dan vraagt hij het je eerst"},
	&pl: {"aby kupić, sam wypełnia i klika na stronach sklepu", "jeśli formularz sklepu chce Twoich danych, najpierw pyta Ciebie"},
	&pt: {"para comprar, preenche e clica sozinho nas páginas da loja", "se um formulário da loja quiser os seus dados, pergunta-lhe primeiro"},
}

var fillsInApartVariant = map[Lang]fillsIn{}

// FillsInApart is what it does by itself on the shop's pages, and what asks first there; both "" where w says them in one.
func (w *Words) FillsInApart() (byItself, asks string) {
	one := func(of func(fillsIn) string) string {
		lines, variants := map[*Words]string{}, map[Lang]string{}
		for k, v := range fillsInApart {
			lines[k] = of(v)
		}
		for k, v := range fillsInApartVariant {
			variants[k] = of(v)
		}
		return heldLine(lines, variants, w)
	}
	return one(func(f fillsIn) string { return f.byItself }), one(func(f fillsIn) string { return f.asks })
}
