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

// Invariant: a call whose class the person's own words lowered is decided only on a run grant KIFF checked; on an API that can't check grants (no permit key for them), it is refused with nothing sent, whatever grant it carries, while a call the words didn't lower is decided as before
// Category: authority
// Attack: a caller marks its own typed value as the person's words and adds any grant string, on an API whose grant check is off, so a value goes through a site's search box with no ask
// Refused: run_grant_unchecked, no permit, nothing drawn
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
		name, call, grant string
	}{
		{"with a grant KIFF can't check", "tc-words-grant", "krg_any"},
		{"with no grant", "tc-words-none", ""},
	} {
		code, d := decide(r.wordsCall(t, c.call, true, c.grant))
		if d.Outcome != "invalid" || len(d.Reasons) != 1 || d.Reasons[0] != "run_grant_unchecked" || d.Permit != "" {
			t.Fatalf("lowered on the person's words, %s: %d %+v", c.name, code, d)
		}
	}
	if used := r.used(t, "card-refunds"); used != 0 {
		t.Fatalf("a refused call drew %d", used)
	}
	// The same write, not lowered on anyone's words, is decided as before.
	if code, d := decide(r.wordsCall(t, "tc-plain", false, "krg_any")); d.Outcome != "allowed" || d.Permit == "" {
		t.Fatalf("a write the words didn't lower: %d %+v", code, d)
	}
}
