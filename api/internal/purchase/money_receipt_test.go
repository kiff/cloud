package purchase

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/permit"
)

// Reconciliation's Record lines: captured as authorized, less, split, above
// (an exception), a force capture (an exception), reversed, refunded,
// lapsed.
func TestSettlementGivesTheDefinedMoneyStatus(t *testing.T) {
	ok := map[string]bool{"a1": true}
	auth := CardEvent{Kind: "authorization", Authorization: "a1", Amount: 8570}
	for name, tc := range map[string]struct {
		events    []CardEvent
		want      string
		exception bool
	}{
		"authorized":     {[]CardEvent{auth}, MoneyAuthorized, false},
		"captured":       {[]CardEvent{auth, {Kind: "capture", Authorization: "a1", Amount: 8570}}, MoneyCaptured, false},
		"captured less":  {[]CardEvent{auth, {Kind: "capture", Authorization: "a1", Amount: 7990}}, MoneyCapturedLess, false},
		"split":          {[]CardEvent{auth, {Kind: "capture", Authorization: "a1", Amount: 5000}, {Kind: "capture", Authorization: "a1", Amount: 3570}}, MoneySplit, false},
		"over capture":   {[]CardEvent{auth, {Kind: "capture", Authorization: "a1", Amount: 9170}}, MoneyOverCapture, true},
		"force capture":  {[]CardEvent{{Kind: "capture", Amount: 8420}}, MoneyForceCapture, true},
		"another's auth": {[]CardEvent{{Kind: "capture", Authorization: "a9", Amount: 100}}, MoneyForceCapture, true},
		"reversed":       {[]CardEvent{auth, {Kind: "reversal", Authorization: "a1", Amount: 8570}}, MoneyReversed, false},
		"refunded":       {[]CardEvent{auth, {Kind: "capture", Authorization: "a1", Amount: 8570}, {Kind: "refund", Amount: 8570}}, MoneyRefunded, false},
		"lapsed":         {[]CardEvent{auth, {Kind: "reversal", Authorization: "a1", Amount: 1}, {Kind: "lapse"}}, MoneyLapsed, false},
		"none":           {nil, MoneyNone, false},
	} {
		got := Settle(tc.events, ok, 8620)
		if got.Money != tc.want || got.Exception != tc.exception {
			t.Errorf("%s: %+v, want %s (exception %v)", name, got, tc.want, tc.exception)
		}
	}
}

func receiptKey(t *testing.T) permit.Key {
	t.Helper()
	seed := make([]byte, 32)
	for i := range seed {
		seed[i] = byte(i + 7)
	}
	k, err := permit.ParseKey("kiff-receipts-1:" + base64.RawURLEncoding.EncodeToString(seed))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// The receipt verifies with KIFF's key, and any changed field fails it.
func TestTheReceiptIsSignedOverEveryField(t *testing.T) {
	c, digest := contractCase(t)
	k := receiptKey(t)
	r, err := SignReceipt(k, Receipt{ReceiptID: "rc_1", CaseID: c.CaseID, Version: c.Version, Digest: digest, Path: c.Path, DecidedBy: ByOwner,
		Approver: Approver{Role: "owner", Self: true, Method: "device_biometric"},
		Merchant: ReceiptMerchant{Case: NameCategory{Name: c.Merchant.Name, Category: c.Merchant.Category, StripeProfile: c.Merchant.StripeProfile}, Issuer: NameCategory{Name: "PAPETERIE LUMIERE LYON", Category: "5943"}},
		Amounts:  Amounts{ApprovedMax: c.Price.Max, Authorized: 8570, Captured: 8570, Currency: c.Currency},
		States:   States{Case: StateDone, Money: MoneyCaptured, Order: "confirmed"}, Verification: "exempted",
		Words: map[string]string{"state": "Bought"}}, time.Date(2026, 11, 28, 9, 16, 52, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyReceipt(k.Public(), r); err != nil {
		t.Fatal(err)
	}
	r.Amounts.Captured++
	if VerifyReceipt(k.Public(), r) == nil {
		t.Fatal("a changed amount verified")
	}
}

// A purchase the Card's limits decided never says the owner approved it.
func TestAReceiptSaysWhoAllowedTheExtra(t *testing.T) {
	c, digest := contractCase(t)
	r := Row{Case: c, Digest: digest, State: StateDone}
	rc := Receipt{Amounts: Amounts{Captured: c.Price.Total + 150, ApprovedMax: c.Price.Max}}
	if w := receiptWords(c, r, rc, Decision{By: ByOwner}); !strings.HasSuffix(w["line"], "inside what you approved)") {
		t.Fatalf("the owner's: %q", w["line"])
	}
	w := receiptWords(c, r, rc, Decision{By: ByCardLimits})
	if !strings.HasSuffix(w["line"], "inside what your Card allowed)") || strings.Contains(w["line"]+w["allowed"], "you approved") {
		t.Fatalf("the Card's: %q / %q", w["line"], w["allowed"])
	}
}

// The contract's receipt is KIFF's receipt field for field, and what it says
// was shown is the contract's case as its approval drew it: the seller and
// its site, each item, the checkout's figures with the Card's margin, the
// maximum, the currency, and when the owner decided.
func TestTheContractsReceiptShowsWhatItsCaseShowed(t *testing.T) {
	raw, err := os.ReadFile("testdata/purchase.json")
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		Receipt struct {
			Value json.RawMessage `json:"value"`
		} `json:"receipt"`
		Decision struct {
			ByOwner struct {
				At string `json:"at"`
			} `json:"by_owner"`
		} `json:"decision"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	var rc Receipt
	dec := json.NewDecoder(bytes.NewReader(d.Receipt.Value))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&rc); err != nil {
		t.Fatalf("the contract's receipt isn't KIFF's: %v", err)
	}
	c, _ := contractCase(t)
	at, err := time.Parse(time.RFC3339, d.Decision.ByOwner.At)
	if err != nil {
		t.Fatal(err)
	}
	if want := shownOf(c, &at); !reflect.DeepEqual(rc.Shown, want) {
		t.Fatalf("the contract's receipt shows %+v, its case %+v", rc.Shown, want)
	}
	if rc.Shown.Price.Margin == nil || rc.Shown.DecidedAt == "" || len(rc.Shown.Lines) == 0 || rc.Shown.Merchant.Site == "" {
		t.Fatalf("shown %+v", rc.Shown)
	}
	if none := shownOf(Case{}, nil); none.Price.Margin != nil || none.DecidedAt != "" {
		t.Fatalf("a case with no margin, never decided: %+v", none)
	}
	// A case whose VAT was in its total says so; one on top, or with no tax, says nothing.
	vat := c
	vat.Price.Tax, vat.Price.TaxIncluded = 1403, true
	if got := shownOf(vat, &at); !got.Price.TaxIncluded || got.Price.Tax != 1403 {
		t.Fatalf("VAT included: %+v", got.Price)
	}
	if b, _ := json.Marshal(shownOf(c, &at).Price); strings.Contains(string(b), "tax_included") {
		t.Fatalf("no tax said included: %s", b)
	}
}

// A purchase with nothing bought says "nothing was charged" only where nothing was: otherwise what was taken, and whether it came back.
func TestAReceiptOfNothingBoughtSaysWhatWasTaken(t *testing.T) {
	c := Case{Merchant: Merchant{Name: "Test Pens"}, Currency: "EUR", Price: Price{Total: 1500, Max: 1500}}
	for name, w := range map[string]struct {
		captured, refunded int64
		want               string
	}{
		"nothing":    {0, 0, "Not bought: Test Pens · €15.00. Nothing was charged."},
		"a charge":   {1200, 0, "Not bought: Test Pens · €15.00. €12.00 was charged after it was over."},
		"part back":  {1200, 200, "Not bought: Test Pens · €15.00. €10.00 was charged after it was over."},
		"given back": {1200, 1200, "Not bought: Test Pens · €15.00. €12.00 was charged after it was over, and given back."},
	} {
		rc := Receipt{}
		rc.Amounts.Captured, rc.Amounts.Refunded = w.captured, w.refunded
		if got := receiptWords(c, Row{State: StateNotBought}, rc, Decision{})["line"]; got != w.want {
			t.Errorf("%s: %q, want %q", name, got, w.want)
		}
	}
}
