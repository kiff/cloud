package pages

import (
	"strings"
	"testing"
)

// The hosted browser in the AWS row, as planque runs it: per connection, so
// in place of the person's own Chrome (a person with a paired Chrome can have
// one too), and keeping, besides a site's cookies, the checkout page it reads
// before a payment, with its delivery address, deleted with the connection.
var subprocessorsBrowserWords = map[string]struct{ instead, checkout, address, oldPaired string }{
	"en": {"for a taf instead of the person's own Chrome", "the checkout page that browser reads before a payment", "delivery address", "without a paired Chrome"},
	"de": {"für einen taf anstelle des eigenen Chrome der Person", "die Kassenseite, die dieser Browser vor einer Zahlung liest", "Lieferadresse", "ohne ein gekoppeltes Chrome"},
	"es": {"para un taf en lugar del Chrome de la propia persona", "la página de pago que ese navegador lee antes de un pago", "dirección de entrega", "sin un Chrome vinculado"},
	"fr": {"pour un taf à la place du Chrome de la personne", "la page de paiement que ce navigateur lit avant un paiement", "adresse de livraison", "sans Chrome associé"},
	"it": {"per un taf al posto del Chrome della persona", "la pagina di pagamento che quel browser legge prima di un pagamento", "indirizzo di consegna", "abbinato"},
	"nl": {"voor een taf draait in plaats van de eigen Chrome van de persoon", "de afrekenpagina die de browser vóór een betaling leest", "bezorgadres", "zonder gekoppelde Chrome"},
	"pl": {"dla tafa zamiast własnego Chrome danej osoby", "strona płatności, którą ta przeglądarka odczytuje przed płatnością", "adresem dostawy", "bez sparowanego Chrome"},
	"pt": {"para um taf em vez do Chrome da própria pessoa", "a página de pagamento que esse navegador lê antes de um pagamento", "morada de entrega", "sem um Chrome emparelhado"},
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
		if at < 0 || !strings.Contains(s[at:], w.address) {
			t.Errorf("%s: the AWS row doesn't name the checkout page and its delivery address", lang)
		}
	}
}
