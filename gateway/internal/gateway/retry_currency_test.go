package gateway_test

import (
	"encoding/json"
	"testing"

	"github.com/kiff/cloud/gateway/internal/gateway"
)

// Invariant: a payment sent again after its owner's yes tells KIFF the same currency as when it was held
// Category: money
// Attack: a payment held past a day's total is approved; sent again, it names no currency to KIFF, which then asks each call and
// answers the yes with "no room"
// Refused: both decisions carry the currency the call names
func TestAnApprovedPaymentSentAgainKeepsItsCurrency(t *testing.T) {
	pay := refundTool
	pay.AmountUnit = "EUR"
	pay.InputSchema = json.RawMessage(`{"type":"object","properties":{"amount_eur":{"type":"integer"},"order":{"type":"string"},"currency":{"type":"string"}},"required":["amount_eur","currency"]}`)
	r := newRig(t)
	r.gw.Catalog = catalog{pay}
	args := amount(9000, "op-yes")
	args["currency"] = "eur"
	r.call(t, "agent-key", args)
	told := func(when string) {
		t.Helper()
		if len(r.api.params) != 1 {
			t.Fatalf("%s: %d decisions", when, len(r.api.params))
		}
		for _, p := range r.api.params {
			if p[gateway.AmountCurrencyParam] != "EUR" {
				t.Errorf("%s, KIFF was told the currency %v, want EUR", when, p[gateway.AmountCurrencyParam])
			}
		}
	}
	told("held")
	if r.tool.count() != 0 {
		t.Fatal("a held payment was sent")
	}
	r.api.approveAll()
	r.call(t, "agent-key", args)
	told("sent again after the yes")
	if r.tool.count() != 1 {
		t.Fatalf("sent %d times, want once", r.tool.count())
	}
}
