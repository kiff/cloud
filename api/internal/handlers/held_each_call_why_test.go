package handlers

import (
	"context"
	"testing"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"
)

// Invariant: why a call asks every call (kiff_each_call_why) is read only from a call whose body KIFF verified as the gateway's own, only as one of its two values, and always taken out of the proposal's parameters, so it is never part of what a yes binds
// Category: words
// Attack: an agent sends kiff_each_call_why on its own key to have its hold read as "only reads", or the mark stays in the parameters and changes the call's fingerprint
// Refused: unsigned, another domain or an unknown value reads as none; the mark is always taken out
func TestWhyACallAsksIsReadOnlyFromTheGatewaysSignedCall(t *testing.T) {
	prop := func(v any) kiffproposal.ActionProposal {
		return kiffproposal.ActionProposal{ID: "p1", ActionName: "stripe_charge", ActorID: "agt_1",
			Parameters: map[string]any{GatewayEachCallWhyParam: v, GatewayClassParam: "money", "charge": "ch_1"}}
	}
	signed := withGatewaySigned(context.Background())
	for name, c := range map[string]struct {
		ctx  context.Context
		spec domain.Spec
		v    any
		want string
	}{
		"a read that hands out, signed":     {signed, domain.Spec{Domain: gatewayDomain}, "hands_out_read", eachCallWhyHandsOutRead},
		"a records value, signed":           {signed, domain.Spec{Domain: gatewayDomain}, "records", eachCallWhyRecords},
		"a value KIFF doesn't know, signed": {signed, domain.Spec{Domain: gatewayDomain}, "only_reads", ""},
		"not text, signed":                  {signed, domain.Spec{Domain: gatewayDomain}, true, ""},
		"the gateway's domain, unsigned":    {context.Background(), domain.Spec{Domain: gatewayDomain}, "hands_out_read", ""},
		"another domain, signed":            {signed, domain.Spec{Domain: "billing"}, "hands_out_read", ""},
	} {
		got, out := takeClass(c.ctx, c.spec, prop(c.v))
		if got.eachCallWhy != c.want {
			t.Errorf("%s: why %q, want %q", name, got.eachCallWhy, c.want)
		}
		if _, left := out.Parameters[GatewayEachCallWhyParam]; left {
			t.Errorf("%s: the mark stayed in the proposal's parameters", name)
		}
		if out.Parameters["charge"] != "ch_1" {
			t.Errorf("%s: the call's own parameters changed: %v", name, out.Parameters)
		}
	}
}

// Invariant: a held call that asks every call because its answer hands out access, or because it carries a value from the person's records, says that to its owner, never "This moves money": a money-class read's hold reads the hand-out line, a records call's the records line, and a language without the line says EachCallAsks, never English; with no why, a money call with no amount read keeps its line
// Category: words
// Attack: the owner reads "This moves money, and KIFF couldn't read how much" on a charge lookup, or "every call of this tool" on one records fill, and decides on a line that isn't true
// Refused: with EachCallWhy set, heldMoneyAmountUnread is never the reason; without it, nothing changes
func TestAHeldCallSaysWhyItAsksEveryCall(t *testing.T) {
	en := wordsIn(langEN)
	ask := []map[string]any{askBreach(words.OwnerAskEachCall)}
	read := mandate.Exception{Breaches: []mandate.Breach{{Outcome: mandate.OutcomeLimitReached}}}
	read.Request.Class, read.Request.EachCallWhy = mandate.ClassMoney, eachCallWhyHandsOutRead
	if got := heldReason(read, ask, heldMoney{}, false, en); got != en.HeldHandsOutRead() || got == "" {
		t.Errorf("a money-class read that hands out: %q, want %q", got, en.HeldHandsOutRead())
	}
	rec := read
	rec.Request.Class, rec.Request.EachCallWhy = mandate.ClassIrreversible, eachCallWhyRecords
	if got := heldReason(rec, ask, heldMoney{}, false, en); got != en.HeldRecordsOut() || got == "" {
		t.Errorf("a records call: %q, want %q", got, en.HeldRecordsOut())
	}
	// No why: as before.
	plain := read
	plain.Request.EachCallWhy = ""
	if got := heldReason(plain, ask, heldMoney{}, false, en); got != en.HeldMoneyAmountUnread() {
		t.Errorf("a money call with no why: %q, want the money line", got)
	}
	// A run's hold still says its own line first.
	run := read
	run.Request.OwnerAsk = words.OwnerAskRunRecord
	if got := heldReason(run, ask, heldMoney{}, false, en); got != en.HeldRunRecord {
		t.Errorf("a run's hold: %q, want the run's line", got)
	}
	for _, lang := range []string{"de", "fr", "es", "it", "pt", "nl", "pl", "ko", "ar", "sl", "zh", "ka", "el"} {
		w := wordsIn(lang)
		for _, c := range []struct {
			e    mandate.Exception
			line string
			en   string
		}{{read, w.HeldHandsOutRead(), en.HeldHandsOutRead()}, {rec, w.HeldRecordsOut(), en.HeldRecordsOut()}} {
			got := heldReason(c.e, ask, heldMoney{}, false, w)
			switch {
			case c.line == "" && got != w.EachCallAsks:
				t.Errorf("%s without its line: %q, want each_call's", lang, got)
			case c.line != "" && c.line == c.en:
				t.Errorf("%s: its line is English", lang)
			case c.line != "" && got != c.line:
				t.Errorf("%s: %q, want %q", lang, got, c.line)
			}
			if got == w.HeldMoneyAmountUnread() && got != "" {
				t.Errorf("%s: a hold with a why reads as moving money", lang)
			}
		}
	}
}

// Invariant: the agent reads why its call waits as KIFF knows it: a read that hands out access, or a call carrying a value from the person's records, never "every call of this tool"
// Category: words
// Attack: a taf is told every call of browse_act waits, and stops using it for searches that go ahead
// Refused: each why has its own English line; with none, each_call's
func TestTheAgentReadsWhyItsCallWaits(t *testing.T) {
	for why, want := range map[string]string{eachCallWhyHandsOutRead: handsOutReadWhy, eachCallWhyRecords: recordsOutWhy, "": ownerAskLine(words.OwnerAskEachCall)} {
		req := mandate.Request{OwnerAsk: words.OwnerAskEachCall, OwnerAskWhy: ownerAskLine(words.OwnerAskEachCall)}
		withEachCallWhy(&req, why)
		if req.OwnerAskWhy != want || req.EachCallWhy != why {
			t.Errorf("why %q: the agent reads %q, want %q", why, req.OwnerAskWhy, want)
		}
	}
	// Under a run's hold the run's line stays.
	req := mandate.Request{OwnerAsk: words.OwnerAskRunRecord, OwnerAskWhy: runRecordWhy}
	withEachCallWhy(&req, eachCallWhyRecords)
	if req.OwnerAskWhy != runRecordWhy {
		t.Errorf("under a run's hold: %q", req.OwnerAskWhy)
	}
}
