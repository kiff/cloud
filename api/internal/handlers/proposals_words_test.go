package handlers_test

import (
	"encoding/json"
	"testing"

	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/contract/gatewaysig"
)

// wordsCall is the gateway's refundCall with the class the person's own
// words lowered (GatewayClassWordsParam) and the run grant it carried.
func (r sentTrialRig) wordsCall(t *testing.T, call string, words bool, grant string) []byte {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(r.refundCall(t, gatewayKey("refund-agent", ""), call, "write"), &body); err != nil {
		t.Fatal(err)
	}
	if words {
		body["parameters"].(map[string]any)[handlers.GatewayClassWordsParam] = true
	}
	if grant != "" {
		body["run_grant"] = grant
	}
	b, _ := json.Marshal(body)
	return b
}

// Invariant: a call carrying a run grant KIFF can't check (no permit key, so none was minted here) is refused, whatever it asks; and a call whose class the person's own words lowered is decided only on a run grant KIFF checked, so with no grant it is refused too; a call with neither is decided as before
// Category: authority
// Attack: a caller marks its own typed value as the person's words and adds any grant string, or none, on an API whose grant check is off, so a value goes through a site's search box with no ask
// Refused: run_grant for an unchecked grant, run_grant_unchecked for a lowered class with no grant; no permit, nothing drawn
func TestAClassThePersonsWordsLoweredNeedsAGrantKIFFChecked(t *testing.T) {
	t.Parallel()
	account := tenant.NewID()
	r := newSentTrialRigFor(t, account, handlers.WithProposalsPermits(gatewayIssuer(t)), handlers.WithProposalsLocker(&memLocker{}))
	h := r.serve(gatewayKey("refund-agent", ""))
	decide := func(body []byte) (int, decideResult) {
		rec := post(h, "/v1/proposals/decide", body, signed(gatewaysig.RouteDecide, body))
		var d decideResult
		_ = json.Unmarshal(rec.Body.Bytes(), &d)
		return rec.Code, d
	}
	for _, c := range []struct {
		name, call, grant, reason string
		words                     bool
	}{
		{"lowered on the words, with a grant KIFF can't check", "tc-words-grant", "krg_any", "run_grant", true},
		{"lowered on the words, with no grant", "tc-words-none", "", "run_grant_unchecked", true},
		{"a plain write, with a grant KIFF can't check", "tc-plain-grant", "krg_any", "run_grant", false},
	} {
		code, d := decide(r.wordsCall(t, c.call, c.words, c.grant))
		if d.Outcome != "invalid" || len(d.Reasons) != 1 || d.Reasons[0] != c.reason || d.Permit != "" {
			t.Fatalf("%s: %d %+v, want %s", c.name, code, d, c.reason)
		}
	}
	if used := r.used(t, "card-refunds"); used != 0 {
		t.Fatalf("a refused call drew %d", used)
	}
	// A write with no grant, not lowered on anyone's words, is decided as before.
	if code, d := decide(r.wordsCall(t, "tc-plain", false, "")); d.Outcome != "allowed" || d.Permit == "" {
		t.Fatalf("a write with no grant the words didn't lower: %d %+v", code, d)
	}
}
