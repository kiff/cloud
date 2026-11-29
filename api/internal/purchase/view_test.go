package purchase

import (
	"encoding/json"
	"os"
	"reflect"
	"sort"
	"testing"
)

// The apps' lines add up to the total, and every line is KIFF's.
func TestTheApprovalIsDrawnInKIFFsWords(t *testing.T) {
	c, digest := contractCase(t)
	a := ApprovalOf(Row{Case: c, Digest: digest})
	if a.CaseID != c.CaseID || a.Version != c.Version || a.Digest != digest {
		t.Fatalf("ids %+v", a)
	}
	w := a.Words
	if w.Total != "€84.20" || w.Prompt != "Buy from Papeterie Lumière · €84.20" || w.Grant != "A card for this purchase: up to €86.20, at this shop, used once." ||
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
		first.Statement != "The name on your statement isn't known yet: this is the first purchase KIFF makes at this shop." {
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
