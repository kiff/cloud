package pages

import (
	"strings"
	"testing"
)

// The questions' plans answer takes every price from the price table, in each
// language's money with a no-break space, and no placeholder is ever left on
// the page.
func TestTheQuestionsPricesComeFromThePriceTable(t *testing.T) {
	for lang := range tafsAsks {
		a := tafsAskIn(lang)
		c := tafsCostWords{Lang: lang}
		for i, qa := range a.QA {
			if strings.ContainsAny(qa[0]+qa[1], "{}") {
				t.Errorf("%s: question %d still has a placeholder: %q", lang, i+1, qa[1])
			}
		}
		plans := a.QA[4][1]
		for name, cents := range map[string]int{"Solo": TafsSoloCents, "Solo Plus": TafsSoloPlusCents, "Solo Max": TafsSoloMaxCents, "Company's seat": CompanySeatCents} {
			want := strings.ReplaceAll(c.money(cents), " ", " ")
			if !strings.Contains(plans, want) {
				t.Errorf("%s: the plans answer doesn't carry %s's price %q: %q", lang, name, want, plans)
			}
		}
	}
}

// The buying answer says where a taf can buy today, and that at a shop with a
// cart it pays nothing, in every language the questions speak: an answer that
// only says what keeps it safe reads as "yes, anywhere".
func TestTheBuyingAnswerSaysWhereATafCanBuyToday(t *testing.T) {
	where := map[string][]string{
		"en": {"a link to its payment page", "with a cart it stops and pays nothing"},
		"de": {"einen Link zu seiner Bezahlseite", "mit Warenkorb hält er an und bezahlt nichts"},
		"es": {"un enlace a su página de pago", "con carrito se detiene y no paga nada"},
		"fr": {"un lien vers sa page de paiement", "avec un panier, il s'arrête et ne paie rien"},
		"it": {"un link alla sua pagina di pagamento", "con il carrello si ferma e non paga nulla"},
		"nl": {"een link naar zijn betaalpagina", "met een winkelwagen stopt het en betaalt het niets"},
		"pl": {"link do swojej strony płatności", "z koszykiem zatrzymuje się i niczego nie płaci"},
		"pt": {"um link para a sua página de pagamento", "com carrinho, para e não paga nada"},
	}
	for lang := range tafsAsks {
		want, ok := where[lang]
		if !ok {
			t.Errorf("%s: the questions speak it, and nothing says where a taf can buy in it", lang)
			continue
		}
		buying := tafsAskIn(lang).QA[1][1]
		for _, w := range want {
			if !strings.Contains(buying, w) {
				t.Errorf("%s: the buying answer doesn't say %q: %q", lang, w, buying)
			}
		}
	}
}
