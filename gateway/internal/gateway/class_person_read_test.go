package gateway

import "testing"

// The person may say a tool only reads where its vendor marks it read-only and
// no rule knows its verb ("unknown is closed" alone made it irreversible): its
// floor is then a read, so the setup approval may offer it. Anywhere else the
// floor stays where it was: a tool its vendor marks as a write, a reviewed
// row, a money mark, a name that hands out access, an unproved write.
// Category: authority
// Attack: a tool the vendor marks as a write, or one review or a mark knows, is signed down to a read by the person
// Refused: only a vendor-read-only tool no rule knows gets a read floor; every other keeps its class
func TestOnlyAVendorReadOnlyUnknownToolMaySayRead(t *testing.T) {
	details := realTool{"stripe", "stripe_api_details", ""}.managed()
	details.ReadOnly = true
	c, by := details.ClassBy()
	if c != ClassIrreversible || by != ClassByUnknown {
		t.Fatalf("stripe_api_details: %s by %q, want irreversible by unknown", c, by)
	}
	if !details.PersonMaySayRead(c, by) || details.ClassFloor(c, by) != ClassRead {
		t.Fatalf("a vendor-read-only tool no rule knows: may say read %v, floor %s", details.PersonMaySayRead(c, by), details.ClassFloor(c, by))
	}

	// The same name, with no read-only mark from its vendor: a write keeps its floor.
	write := realTool{"stripe", "stripe_api_details", ""}.managed()
	if c, by := write.ClassBy(); write.PersonMaySayRead(c, by) || write.ClassFloor(c, by) != c {
		t.Errorf("a tool its vendor marks as a write: may say read %v, floor %s", write.PersonMaySayRead(c, by), write.ClassFloor(c, by))
	}

	destructive := details
	destructive.DestructiveHint = true
	money := details
	money.Money = true
	unproved := realTool{"acmecrm", "ACMECRM_ADD_LABEL", ""}.managed()
	unproved.ReadOnly = true
	access := realTool{"acmecrm", "ACMECRM_GET_SHARE_LINK", ""}.managed()
	access.ReadOnly = true
	reviewed := realTool{"zendesk", "ZENDESK_GET_ATTACHMENT", ""}.managed()
	reviewed.ReadOnly = true
	// A reviewed row whose class still comes out irreversible by "unknown"
	// when the vendor marks it read-only: review knows it, so the person
	// can't sign it down.
	untrash := realTool{"gmail", "GMAIL_UNTRASH_MESSAGE", ""}.managed()
	untrash.ReadOnly = true
	if c, by := untrash.ClassBy(); c != ClassIrreversible || by != ClassByUnknown || !untrash.known() {
		t.Fatalf("GMAIL_UNTRASH_MESSAGE read-only: %s by %q, known %v; want irreversible by unknown, known", c, by, untrash.known())
	}
	for name, tool := range map[string]Tool{"destructive": destructive, "money": money, "unproved write": unproved,
		"access named": access, "reviewed hands_out row": reviewed, "reviewed row, unknown verb": untrash} {
		c, by := tool.ClassBy()
		if tool.PersonMaySayRead(c, by) {
			t.Errorf("%s (%s by %q): the person may say read", name, c, by)
		}
		if f := tool.ClassFloor(c, by); f == ClassRead {
			t.Errorf("%s (%s by %q): floor read", name, c, by)
		}
	}
}

// A call to a tool the person may say only reads that names an amount or a
// currency, at any depth, is money: it asks each call, whatever the person
// signed. One that names neither keeps its class and its read floor.
// Category: money
// Attack: a person-signed read carries a charge's amount or currency through a tool no rule knows
// Refused: the call is classed money, with a floor of money, so it asks each call
func TestACallNamingMoneyOnAPersonReadToolIsMoney(t *testing.T) {
	details := realTool{"stripe", "stripe_api_details", ""}.managed()
	details.ReadOnly = true
	for _, args := range []map[string]any{
		{"path": "/v1/charges", "amount": 500},
		{"path": "/v1/charges", "Currency": "eur"},
		{"params": map[string]any{"unit_amount": "500"}},
		{"items": []any{map[string]any{"amount_due": 1}}},
		{"price": 500}, {"total": "50.00"}, {"cost": 1}, {"fee": 2}, {"cents": 500}, {"sum": 3}, {"amt": 4},
		{"totalPrice": 9}, {"line_items": []any{map[string]any{"price": 500}}},
		{"montant": 5}, {"importe": 6}, {"betrag": 7},
		{"value": "€50"}, {"note": "50.00 EUR"}, {"q": "USD 12"},
		// "amount" and "currency" anywhere in a name, a lowercase compound
		// included, as before the parts rule.
		{"totalamount": 1}, {"currencycode": "eur"}, {"amountdue": 1}, {"netamount": 1}, {"baseamount": 1}, {"amountcents": 1},
		{"TotalAmt": 1}, {"x": "50 €"}, {"y": "1,000.00 usd"},
	} {
		p, err := details.params(args)
		if err != nil {
			t.Fatal(err)
		}
		if p[ClassParam] != string(ClassMoney) || p[ClassFloorParam] != string(ClassMoney) {
			t.Errorf("%v: class %v floor %v, want money and money", args, p[ClassParam], p[ClassFloorParam])
		}
	}
	// No money word as a whole part of a name, and no text written as money:
	// the call keeps its class and its read floor.
	for _, args := range []map[string]any{
		{"path": "/v1/customers", "amount": ""},
		{"note": "summary"}, {"summary": "monthly"}, {"feedback": "ok"}, {"costume": "x"}, {"totality": "x"},
		{"customer": "cus_1", "limit": 10}, {"q": "invoices from 2026"},
	} {
		p, err := details.params(args)
		if err != nil {
			t.Fatal(err)
		}
		if p[ClassParam] != string(ClassIrreversible) || p[ClassFloorParam] != string(ClassRead) || p[ClassByParam] != ClassByUnknown {
			t.Errorf("%v: class %v floor %v by %v, want irreversible, read, unknown", args, p[ClassParam], p[ClassFloorParam], p[ClassByParam])
		}
	}
}
