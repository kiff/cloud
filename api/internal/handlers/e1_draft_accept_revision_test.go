package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

// E1, the link "KIFF accepting a draft", table C: a change made from a Card
// as it was read (expected_revision, cloud#838). Each row is the Card's
// history, the revision the change says it was made from, and out: the
// exact status, refusal and code. KIFF issues the change only if, under the
// Card's lock, the Card is still that revision and still changeable.
func TestE1DraftAcceptRevision(t *testing.T) {
	const changed = "the card changed since it was read; read it again and make the change from its current terms"
	const negative = "expected_revision is the Card's revision as it was read: 0 for a new Card, else its latest revision"
	rev := func(v int64) *int64 { return &v }
	for _, row := range []struct {
		id, why  string
		existing int    // revisions of the Card before the change (0: no Card)
		revoked  bool   // the Card was revoked before the change
		expected *int64 // nil: no expected_revision sent
		code     int
		error    string
		errCode  string // the 412's code
	}{
		{"C1 no expected_revision, a new Card", "the field is optional: issued as before", 0, false, nil, http.StatusCreated, "", ""},
		{"C1 no expected_revision, an existing Card", "issued as before, whatever moved", 2, false, nil, http.StatusCreated, "", ""},
		{"C2 0 for a new Card", "0 is a new Card", 0, false, rev(0), http.StatusCreated, "", ""},
		{"C2 the latest revision", "made from the Card as it is", 2, false, rev(2), http.StatusCreated, "", ""},
		{"C3 a stale revision", "the Card moved after it was read", 2, false, rev(1), http.StatusPreconditionFailed, changed, "card_revised"},
		{"C4 0 for a Card that exists", "made as new, but the Card is there", 1, false, rev(0), http.StatusPreconditionFailed, changed, "card_revised"},
		{"C5 a revoked Card at its latest revision", "a revoked Card isn't changeable", 1, true, rev(1), http.StatusPreconditionFailed, changed, "card_not_changeable"},
		{"C6 a negative revision", "no Card was ever read at -1", 1, false, rev(-1), http.StatusBadRequest, negative, ""},
	} {
		t.Run(row.id, func(t *testing.T) {
			r := newDraftRig(t)
			for i := 0; i < row.existing; i++ {
				if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates", cardMax("e1-rev", "rae", 10000+i)); rr.Code != http.StatusCreated {
					t.Fatalf("revision %d: %d %s", i+1, rr.Code, rr.Body.String())
				}
			}
			if row.revoked {
				if err := r.store.Revoke(context.Background(), "t1", "e1-rev", r.now); err != nil {
					t.Fatal(err)
				}
			}
			body := cardMax("e1-rev", "rae", 20000)
			if row.expected != nil {
				body["expected_revision"] = *row.expected
			}
			rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates", body)
			var out map[string]any
			_ = json.Unmarshal(rr.Body.Bytes(), &out)
			got, _ := out["error"].(string)
			gotCode, _ := out["code"].(string)
			if rr.Code != row.code || got != row.error || gotCode != row.errCode {
				t.Fatalf("%s (%s)\n got %d %q %q\nwant %d %q %q", row.id, row.why, rr.Code, got, gotCode, row.code, row.error, row.errCode)
			}
			if row.code != http.StatusCreated && r.perActionMax("e1-rev") == 20000 {
				t.Fatalf("%s: refused, yet the change was issued", row.id)
			}
		})
	}
}
