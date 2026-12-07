package pages

import (
	"strings"
	"testing"
)

// The hosted browser in the AWS row, as planque runs it: per connection, so
// in place of the person's own Chrome (a person with a paired Chrome can have
// one too), and keeping, besides a site's cookies, the checkout page a taf
// reads before a payment, in that browser or in the person's own Chrome, with
// its delivery address, deleted with the connection.
var subprocessorsBrowserWords = map[string]struct{ instead, checkout, ownChrome, address, oldPaired string }{
	"en": {"for a taf instead of the person's own Chrome", "the checkout page a taf reads before a payment", "in the person's own Chrome", "delivery address", "without a paired Chrome"},
	"de": {"für einen taf anstelle des eigenen Chrome der Person", "die Kassenseite, die ein taf vor einer Zahlung liest", "im eigenen Chrome der Person", "Lieferadresse", "ohne ein gekoppeltes Chrome"},
	"es": {"para un taf en lugar del Chrome de la propia persona", "la página de pago que un taf lee antes de un pago", "en el Chrome de la propia persona", "dirección de entrega", "sin un Chrome vinculado"},
	"fr": {"pour un taf à la place du Chrome de la personne", "la page de paiement qu'un taf lit avant un paiement", "dans le Chrome de la personne", "adresse de livraison", "sans Chrome associé"},
	"it": {"per un taf al posto del Chrome della persona", "la pagina di pagamento che un taf legge prima di un pagamento", "nel Chrome della persona", "indirizzo di consegna", "abbinato"},
	"nl": {"voor een taf draait in plaats van de eigen Chrome van de persoon", "de afrekenpagina die een taf vóór een betaling leest", "in de eigen Chrome van de persoon", "bezorgadres", "zonder gekoppelde Chrome"},
	"pl": {"dla tafa zamiast własnego Chrome danej osoby", "strona płatności, którą taf odczytuje przed płatnością", "we własnym Chrome danej osoby", "adresem dostawy", "bez sparowanego Chrome"},
	"pt": {"para um taf em vez do Chrome da própria pessoa", "a página de pagamento que um taf lê antes de um pagamento", "no Chrome da própria pessoa", "morada de entrega", "sem um Chrome emparelhado"},
}

func TestSubprocessorsNamesTheHostedBrowserAsPlanqueRunsIt(t *testing.T) {
	for lang := range subprocessorsLists {
		w, ok := subprocessorsBrowserWords[lang]
		if !ok {
			t.Errorf("%s: no hosted-browser words to check", lang)
			continue
		}
		s := renderSubprocessorsList(t, lang)
		if !strings.Contains(s, w.instead) {
			t.Errorf("%s: the AWS row doesn't say the browser runs in place of the person's own Chrome", lang)
		}
		if strings.Contains(s, w.oldPaired) {
			t.Errorf("%s: the AWS row still says %q", lang, w.oldPaired)
		}
		at := strings.Index(s, w.checkout)
		if at < 0 {
			t.Errorf("%s: the AWS row doesn't name the checkout page a taf reads", lang)
			continue
		}
		// planque keeps the checkout read in the person's own Chrome too (browse_checkout is offered with the
		// extension driver), so the row names both browsers before the delivery address.
		chrome := strings.Index(s[at:], w.ownChrome)
		if chrome < 0 {
			t.Errorf("%s: the checkout page isn't said to be kept from the person's own Chrome too", lang)
		} else if !strings.Contains(s[at+chrome:], w.address) {
			t.Errorf("%s: the checkout page's delivery address isn't named", lang)
		}
	}
}
