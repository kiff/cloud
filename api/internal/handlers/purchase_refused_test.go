package handlers

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/kiff/cloud/api/internal/purchase"
	"github.com/kiff/cloud/contract"
)

func (f *fakeExec) PayRefused(_ context.Context, _, _ string, _ int, holder, digest, code string) error {
	if f.row.State != purchase.StateExecuting || f.row.LeaseHolder != holder || f.row.Digest != digest || f.sub != nil {
		return purchase.ErrNotExecuting
	}
	f.row.Refused = code
	return nil
}

// Invariant: KIFF takes a refused pay's word from the connection server's signature alone, for the one pay it names
// Category: money
// Attack: a taf's own key says that its pay sent nothing, or brings the word of another pay, another account or another version,
// one changed after it was signed, one signed as something else, or one of a pay that may have been made
// Refused: each of them, with nothing kept; the signed word of this pay is kept as it was given
func TestARefusedPaysWordIsTheConnectionServersOwn(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	word := func(with map[string]any) map[string]any {
		w := map[string]any{"v": contract.PayRefusedLabel, "tenant": execTenant, "case": purchase.CaseIDFor(execTenant, execHolder), "version": 1,
			"holder": execHolder, "digest": "sha256:x", "code": "checkout_changed"}
		for k, v := range with {
			w[k] = v
		}
		return w
	}
	bring := func(refusal json.RawMessage, before func(*fakeExec)) (int, string) {
		t.Helper()
		store, call := execRigSettled(t, "exc_1", nil, &fakeSettle{}, func(h *PurchaseExec) { h.Verify = checkoutVerifier(&key.PublicKey) })
		if code, body := call(execAgent, "POST", "/lease", holderBody); code != http.StatusOK {
			t.Fatalf("lease: %d %s", code, body)
		}
		if before != nil {
			before(store)
		}
		body, _ := json.Marshal(map[string]any{"version": 1, "holder": execHolder, "refusal": refusal})
		code, _ := call(execAgent, "POST", "/refused", string(body))
		return code, store.row.Refused
	}
	if code, kept := bring(signUnder(t, key, contract.PayRefusedLabel, word(nil)), nil); code != http.StatusNoContent || kept != "checkout_changed" {
		t.Fatalf("this pay's own: %d, kept %q", code, kept)
	}
	changed := signUnder(t, key, contract.PayRefusedLabel, word(map[string]any{"code": "outcome_unknown"}))
	var s struct {
		Block map[string]any `json:"block"`
		Sig   string         `json:"sig"`
	}
	if err := json.Unmarshal(changed, &s); err != nil {
		t.Fatal(err)
	}
	s.Block["code"] = "checkout_changed"
	changed, _ = json.Marshal(s)
	for name, refusal := range map[string]json.RawMessage{
		"unsigned":                      json.RawMessage(`{"block":{"code":"checkout_changed"},"sig":""}`),
		"none":                          nil,
		"another key's":                 signUnder(t, other, contract.PayRefusedLabel, word(nil)),
		"signed as a checkout":          signUnder(t, key, planqueCheckoutLabelV2, word(nil)),
		"changed since":                 changed,
		"another pay's":                 signUnder(t, key, contract.PayRefusedLabel, word(map[string]any{"holder": "pay_call_2"})),
		"another case's":                signUnder(t, key, contract.PayRefusedLabel, word(map[string]any{"case": "pc_other"})),
		"another account's":             signUnder(t, key, contract.PayRefusedLabel, word(map[string]any{"tenant": "t_other"})),
		"another version's":             signUnder(t, key, contract.PayRefusedLabel, word(map[string]any{"version": 2})),
		"with a field nobody knows":     signUnder(t, key, contract.PayRefusedLabel, word(map[string]any{"note": "x"})),
		"of a pay whose end is unknown": signUnder(t, key, contract.PayRefusedLabel, word(map[string]any{"code": "outcome_unknown"})),
	} {
		if code, kept := bring(refusal, nil); code != http.StatusBadRequest || kept != "" {
			t.Errorf("%s: %d, kept %q", name, code, kept)
		}
	}
	mine := signUnder(t, key, contract.PayRefusedLabel, word(nil))
	for name, before := range map[string]func(*fakeExec){
		"a pay that was handed over": func(f *fakeExec) { f.sub = &purchase.Submission{Assignment: "as_1"} },
		"a case that's over":         func(f *fakeExec) { f.row.State = purchase.StateUnknown },
		"other terms":                func(f *fakeExec) { f.row.Digest = "sha256:y" },
	} {
		if code, kept := bring(mine, before); code != http.StatusConflict || kept != "" {
			t.Errorf("%s: %d, kept %q", name, code, kept)
		}
	}
}
