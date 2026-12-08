package words

import (
	"reflect"
	"strings"
	"testing"
)

// holdLangs are the EU languages the app speaks beyond the eight, where a held purchase's sheet is the legal order
// page and is written in the person's language before any purchase on a real shop is offered in it.
var holdLangs = []string{"bg", "ca", "cs", "el", "et", "hr", "hu", "lt", "lv", "ro", "sk", "sl"}

// Every field of PurchaseHold is a line of "hold", so a line added to the sheet can't be forgotten for these languages.
func TestEveryPurchaseHoldFieldIsAHoldLine(t *testing.T) {
	st := reflect.TypeOf(PurchaseHold{})
	for i := 0; i < st.NumField(); i++ {
		if g := lineGroup(st.Field(i).Name); g != groupHold {
			t.Errorf("PurchaseHold.%s is in group %q, want %q", st.Field(i).Name, g, groupHold)
		}
	}
}

// TestTheSheetIsInEachEULanguage: each of holdLangs has the whole sheet, with no problem, every line differs from
// English, and the shop's name, the total and the address come through as given.
func TestTheSheetIsInEachEULanguage(t *testing.T) {
	en := Of(EN)
	for _, l := range holdLangs {
		if !EmailGroupComplete(Lang(l), groupHold) {
			t.Errorf("%s: the sheet's lines aren't whole", l)
			continue
		}
		for _, p := range EmailLinesProblems(EmailMore[l]) {
			if lineGroup(strings.Fields(p)[0]) == groupHold {
				t.Errorf("%s: %s", l, p)
			}
		}
		w := Of(Lang(l))
		lines := map[string][2]string{
			"HoldBuyFrom":           {w.HoldBuyFrom("Shop A"), en.HoldBuyFrom("Shop A")},
			"HoldPrompt":            {w.HoldPrompt("Shop A", "€84.20"), en.HoldPrompt("Shop A", "€84.20")},
			"HoldGrant":             {w.HoldGrant("€86.20"), en.HoldGrant("€86.20")},
			"HoldBoughtFor":         {w.HoldBoughtFor("Shop A"), en.HoldBoughtFor("Shop A")},
			"HoldUnderCard":         {w.HoldUnderCard("Office"), en.HoldUnderCard("Office")},
			"HoldStatement":         {w.HoldStatement("SHOP A PARIS"), en.HoldStatement("SHOP A PARIS")},
			"HoldPriceRule":         {w.HoldPriceRule("€2.00", "x"), en.HoldPriceRule("€2.00", "x")},
			"HoldDeliversTo":        {w.HoldDeliversTo("1 Rue X"), en.HoldDeliversTo("1 Rue X")},
			"HoldShopFormSays":      {w.HoldShopFormSays("1 Rue X"), en.HoldShopFormSays("1 Rue X")},
			"PurchasesNotInCountry": {w.PurchasesNotInCountry("ZZ"), en.PurchasesNotInCountry("ZZ")},
		}
		for _, n := range []string{"HoldTotalNote", "HoldShowMore", "HoldShowLess", "HoldBuysNow", "HoldNothingUntil",
			"HoldReasonOutsideLimits", "HoldReasonAsksEachTime", "HoldStatementUnknown", "HoldShipping", "HoldVATIncluded",
			"HoldVATOnTop", "HoldAnd", "DeliveryElsewhere", "DeliveryUnread", "DeliveryNoAddress", "PurchasesNotForAccount"} {
			lines[n] = [2]string{reflect.ValueOf(*w).FieldByName(n).String(), reflect.ValueOf(*en).FieldByName(n).String()}
		}
		for n, pair := range lines {
			if pair[0] == pair[1] || strings.TrimSpace(pair[0]) == "" || strings.ContainsAny(pair[0], "{}") {
				t.Errorf("%s: %s reads %q", l, n, pair[0])
			}
		}
		for n, part := range map[string]string{"HoldBuyFrom": "Shop A", "HoldGrant": "€86.20", "HoldStatement": "SHOP A PARIS",
			"HoldDeliversTo": "1 Rue X", "PurchasesNotInCountry": "ZZ"} {
			if !strings.Contains(lines[n][0], part) {
				t.Errorf("%s: %s lost %q: %q", l, n, part, lines[n][0])
			}
		}
		if p := lines["HoldPrompt"][0]; !strings.Contains(p, "Shop A") || !strings.Contains(p, "€84.20") {
			t.Errorf("%s: the prompt lost the shop or the total: %q", l, p)
		}
	}
}

// A language with no sheet lines reads the whole sheet in English, never half of it, and English is unchanged.
func TestASheetIsWholeOrEnglish(t *testing.T) {
	en := Of(EN)
	for l := range EmailMore {
		if EmailGroupComplete(Lang(l), groupHold) {
			continue
		}
		w := Of(Lang(l))
		if w.HoldBuyFrom("S") != en.HoldBuyFrom("S") || w.HoldNothingUntil != en.HoldNothingUntil || w.DeliveryNoAddress != en.DeliveryNoAddress {
			t.Errorf("%s has no whole sheet but reads part of one: %q", l, w.HoldBuyFrom("S"))
		}
	}
	if en.HoldBuyFrom("S") != "Buy from S" || en.HoldPrompt("S", "€1.00") != "Buy from S · €1.00" {
		t.Error("English is unchanged")
	}
}
