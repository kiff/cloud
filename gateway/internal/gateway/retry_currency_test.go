package gateway_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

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

// Invariant: a refund sent again after its owner's yes tells KIFF its charge's currency, as when it was held
// Category: money
// Attack: a refund held past a day's total is approved; sent again, KIFF isn't told the currency that its case read
// Refused: both decisions carry it, and the refund is made once
func TestAnApprovedRefundSentAgainKeepsItsCurrency(t *testing.T) {
	r := newRefundRig(t)
	refund := governedRefund
	refund.AmountUnit = "EUR"
	r.gw.Catalog = catalog{refund, readTool("get_account"), readTool("get_charge"), readTool("list_refunds")}
	r.proc.charges["ch_1"] = 500000
	told := func(when string) {
		t.Helper()
		seen := 0
		for _, p := range r.api.params {
			if p["amount_eur"] == nil {
				continue // the case's own reads
			}
			seen++
			if p[gateway.AmountCurrencyParam] != "EUR" {
				t.Errorf("%s, KIFF was told the currency %v, want EUR", when, p[gateway.AmountCurrencyParam])
			}
		}
		if seen != 1 {
			t.Fatalf("%s: %d refunds decided", when, seen)
		}
	}
	r.call(t, "agent-key", caseCall(5000, "ticket-7", "op-1"))
	told("held")
	r.api.approveAll()
	r.call(t, "agent-key", caseCall(5000, "ticket-7", "op-1"))
	told("sent again after the yes")
	if r.proc.refundWrites() != 1 {
		t.Fatalf("%d writes, want one", r.proc.refundWrites())
	}
}

// Invariant: a held call is held to its Card's currency each time it's sent again, and a currency that can't be read costs its
// owner's yes nothing
// Category: money
// Attack: a refund is approved in euros; as it's sent again the read of its order fails, or says dollars
// Refused: with the read failing it stays held, nothing is decided or sent, and it goes on the same yes once the read is back; in
// dollars it's refused, and nothing is sent
func TestAnApprovedCallIsHeldToItsCurrencyWhenSentAgain(t *testing.T) {
	held := func(t *testing.T) *rig {
		t.Helper()
		r := newRig(t)
		r.gw.Catalog = catalog{lookupRefund, orderDetails}
		r.tool.currency = map[string]string{"o-1": "eur"}
		if got := r.call(t, "agent-key", orderCall(9000, "o-1", "op-1")); got.call["state"] != "held" {
			t.Fatalf("held: %+v", got)
		}
		r.api.approveAll()
		*r.now = r.now.Add(25 * time.Hour) // what was read at the hold isn't kept this long
		return r
	}
	t.Run("the read fails", func(t *testing.T) {
		r := held(t)
		r.tool.currency = map[string]string{}
		got := r.call(t, "agent-key", orderCall(9000, "o-1", "op-1"))
		if got.call["state"] != "held" || writes(r) != 0 || !strings.Contains(got.text, "answer, if there is one, is kept") {
			t.Fatalf("unread: %+v, writes %d", got, writes(r))
		}
		r.tool.currency = map[string]string{"o-1": "eur"}
		if got := r.call(t, "agent-key", orderCall(9000, "o-1", "op-1")); got.call["state"] != "forwarded" || writes(r) != 1 {
			t.Fatalf("read again: %+v, writes %d", got, writes(r))
		}
	})
	t.Run("another currency", func(t *testing.T) {
		r := held(t)
		r.tool.currency = map[string]string{"o-1": "usd"}
		got := r.call(t, "agent-key", orderCall(9000, "o-1", "op-1"))
		if got.call["state"] != "refused" || writes(r) != 0 || !strings.Contains(got.text, "This call is in USD") {
			t.Fatalf("in dollars: %+v, writes %d", got, writes(r))
		}
	})
}
