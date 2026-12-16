package purchase

import (
	"encoding/json"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/words"
)

// The apps' lines add up to the total, and every line is KIFF's.
func TestTheApprovalIsDrawnInKIFFsWords(t *testing.T) {
	c, digest := contractCase(t)
	a := ApprovalOf(Row{Case: c, Digest: digest})
	if a.CaseID != c.CaseID || a.Version != c.Version || a.Digest != digest {
		t.Fatalf("ids %+v", a)
	}
	w := a.Words
	if w.Total != "€84.20" || w.Title != "Order and pay" || w.Prompt != "Order and pay €84.20" || w.Grant != "A card for this purchase: up to €86.20, at this shop, used once." ||
		w.PriceRule != "It can go up to €2.00 more for shipping." || len(w.Lines) != 2 || len(w.Charges) != 1 || w.Charges[0].Amount != "€9.50" {
		t.Fatalf("words %+v", w)
	}
	if w.ShowMore != "Show more" || w.ShowLess != "Show less" {
		t.Fatalf("the toggle: %q %q", w.ShowMore, w.ShowLess)
	}
	if w.Delivery != "Acme SAS, 12 rue des Lilas, 69003 Lyon, FR" {
		t.Fatalf("delivery %q", w.Delivery)
	}
	if Money(5, "CHF") != "0.05 CHF" || Money(-150, "EUR") != "-€1.50" {
		t.Fatal("money")
	}
}

// Item 15's lines: who sells it and who buys it, the Card's name when it has one, and the statement name, said as not
// known yet before KIFF learned it, never guessed. The words carry exactly the contract's keys.
func TestTheApprovalSaysWhoSellsTheCardAndTheStatement(t *testing.T) {
	c, digest := contractCase(t)
	first := ApprovalOf(Row{Case: c, Digest: digest}).Words
	if first.BoughtFor != "Sold by Papeterie Lumière, bought for you by tafs." || first.Card != "" ||
		first.Statement != "The name on your statement isn't known yet." {
		t.Fatalf("a first purchase: %+v", first)
	}
	known := ApprovalWith(Row{Case: c, Digest: digest}, ApprovalExtra{CardName: "Office supplies", Statement: "PAPETERIE LUMIERE LYON"}).Words
	if known.Card != "Under your Card \"Office supplies\"." || known.Statement != "Your statement will show \"PAPETERIE LUMIERE LYON\"." {
		t.Fatalf("a known shop: %+v", known)
	}
	raw, err := os.ReadFile("testdata/purchase.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Approval struct {
			Value struct {
				Words map[string]json.RawMessage `json:"words"`
			} `json:"value"`
		} `json:"approval"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	ours, _ := json.Marshal(first)
	var got map[string]json.RawMessage
	_ = json.Unmarshal(ours, &got)
	keys := func(m map[string]json.RawMessage) []string {
		var k []string
		for x := range m {
			k = append(k, x)
		}
		sort.Strings(k)
		return k
	}
	if !reflect.DeepEqual(keys(got), keys(doc.Approval.Value.Words)) {
		t.Fatalf("the words' keys: %v, the contract's %v", keys(got), keys(doc.Approval.Value.Words))
	}
	for _, k := range []string{"bought_for", "statement"} {
		if string(got[k]) != string(doc.Approval.Value.Words[k]) {
			t.Errorf("%s: %s, the contract's %s", k, got[k], doc.Approval.Value.Words[k])
		}
	}
}

// The sheet is in the reader's language, every line of it, while the shop's
// and the items' names, the amounts and the address stay as they are.
func TestTheApprovalIsInTheReadersLanguage(t *testing.T) {
	c, digest := contractCase(t)
	en := ApprovalOf(Row{Case: c, Digest: digest}).Words
	fr := ApprovalWith(Row{Case: c, Digest: digest}, ApprovalExtra{Lang: "fr", CardName: "Fournitures", Statement: "PAPETERIE LUMIERE LYON"}).Words
	if fr.Title != "Commander et payer" || fr.Prompt != "Commander et payer €84.20" ||
		fr.Grant != "Une carte pour cet achat : jusqu'à €86.20, dans cette boutique, utilisée une seule fois." ||
		fr.PriceRule != "Le prix peut augmenter de €2.00 au plus pour la livraison." ||
		fr.Card != "Avec votre Card « Fournitures »." || fr.Statement != "Votre relevé affichera « PAPETERIE LUMIERE LYON »." ||
		fr.Charges[0].Name != "Livraison" || fr.NothingUntil != "Rien n'est acheté tant que vous n'approuvez pas." {
		t.Fatalf("French: %+v", fr)
	}
	if fr.Total != en.Total || fr.Delivery != en.Delivery || fr.Subtitle != en.Subtitle || !reflect.DeepEqual(fr.Lines, en.Lines) {
		t.Fatalf("names, amounts or the address changed with the language: %+v vs %+v", fr, en)
	}
	// Every worded line differs from English in each of the other seven, so none is left untranslated.
	for _, lang := range []string{"de", "fr", "es", "it", "pt", "nl", "pl"} {
		w := ApprovalWith(Row{Case: c, Digest: digest}, ApprovalExtra{Lang: words.Lang(lang), CardName: "X", Statement: "Y"}).Words
		for name, pair := range map[string][2]string{
			"title": {w.Title, en.Title}, "total note": {w.TotalNote, en.TotalNote}, "grant": {w.Grant, en.Grant},
			"buys now": {w.BuysNow, en.BuysNow}, "nothing until": {w.NothingUntil, en.NothingUntil}, "reason": {w.Reason, en.Reason},
			"bought for": {w.BoughtFor, en.BoughtFor}, "show more": {w.ShowMore, en.ShowMore}, "shipping": {w.Charges[0].Name, en.Charges[0].Name},
		} {
			if pair[0] == pair[1] {
				t.Errorf("%s: %s is still in English: %q", lang, name, pair[0])
			}
		}
	}
	// A VAT line is in the reader's language too, included or on top.
	vat := c
	vat.Price.Tax, vat.Price.TaxIncluded = 42, true
	if got := ApprovalWith(Row{Case: vat, Digest: digest}, ApprovalExtra{Lang: "de"}).Words.Charges; got[len(got)-1].Name != "inkl. MwSt." {
		t.Fatalf("German VAT included: %+v", got)
	}
	vat.Price.TaxIncluded = false
	if got := ApprovalWith(Row{Case: vat, Digest: digest}, ApprovalExtra{Lang: "pl"}).Words.Charges; got[len(got)-1].Name != "+ podatek VAT" {
		t.Fatalf("Polish VAT on top: %+v", got)
	}
}

// A phone in one of the EU languages beyond the eight gets the whole sheet in it, chosen from its Accept-Language as
// the held call's reply is, with the shop's name, the amounts and the address as they are.
func TestTheApprovalIsInTheEULanguagesBeyondTheEight(t *testing.T) {
	c, digest := contractCase(t)
	en := ApprovalOf(Row{Case: c, Digest: digest}).Words
	lang := words.LinesFromHeader("cs-CZ,cs;q=0.9,en;q=0.5")
	cs := ApprovalWith(Row{Case: c, Digest: digest}, ApprovalExtra{Lang: lang, CardName: "Kancelář"}).Words
	if lang != "cs" || cs.Title == en.Title || !strings.Contains(cs.Prompt, "€84.20") || cs.Prompt == en.Prompt ||
		cs.NothingUntil != "Nic se nekoupí, dokud neklepnete na Schválit." || cs.Card != "V rámci vaší Card „Kancelář“." ||
		cs.Charges[0].Name != "Doprava" || cs.PriceRule != "Může se zvýšit nejvýš o €2.00 (doprava)." {
		t.Fatalf("Czech (%s): %+v", lang, cs)
	}
	if cs.Total != en.Total || cs.Delivery != en.Delivery || cs.Subtitle != en.Subtitle || !reflect.DeepEqual(cs.Lines, en.Lines) {
		t.Fatalf("names, amounts or the address changed with the language: %+v vs %+v", cs, en)
	}
	for _, l := range []string{"bg", "ca", "el", "et", "hr", "hu", "lt", "lv", "ro", "sk", "sl"} {
		w := ApprovalWith(Row{Case: c, Digest: digest}, ApprovalExtra{Lang: words.LinesFromHeader(l), CardName: "X", Statement: "Y"}).Words
		for name, pair := range map[string][2]string{
			"title": {w.Title, en.Title}, "prompt": {w.Prompt, en.Prompt}, "grant": {w.Grant, en.Grant}, "buys now": {w.BuysNow, en.BuysNow},
			"nothing until": {w.NothingUntil, en.NothingUntil}, "reason": {w.Reason, en.Reason}, "bought for": {w.BoughtFor, en.BoughtFor},
			"statement": {w.Statement, en.Statement}, "shipping": {w.Charges[0].Name, en.Charges[0].Name},
		} {
			if pair[0] == pair[1] {
				t.Errorf("%s: %s is still in English: %q", l, name, pair[0])
			}
		}
		// The title is the order button's words; the shop is named in who sells it.
		if !strings.Contains(w.BoughtFor, "Papeterie Lumière") || !strings.Contains(w.Prompt, "€84.20") {
			t.Errorf("%s: the shop or the total is lost: %q, %q", l, w.BoughtFor, w.Prompt)
		}
	}
}
