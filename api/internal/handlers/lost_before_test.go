package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/contract"
)

// The question of a change no amount was counted for says what comes of the second one, never of a Card's room; the answer ends
// that one's wait; and the second itself is no question of its own, and takes no yes.
func TestAChangeThatWaitsOnALostOneIsOneQuestion(t *testing.T) {
	ctx := context.Background()
	for _, happened := range []bool{true, false} {
		store := mandate.NewMemoryStore()
		r := newHappenedRigOn(t, store)
		r.fake.calls[0].Amount, r.fake.calls[0].Unit, r.fake.calls[0].Uncounted, r.fake.calls[0].WaitsBy = 0, "", true, "agent-a"
		m := mandate.Mandate{ID: "card", TenantID: r.tnt, Subject: "agent-a", Domain: gatewayDomain, OnExceed: mandate.OnExceedOwner,
			Grants: []mandate.Grant{{Action: "refund"}}, Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 10, Window: mandate.WindowCalendarDay}},
			ValidFrom: r.now.Add(-time.Hour), ValidUntil: r.now.Add(24 * time.Hour * 30)}
		if err := store.Issue(ctx, m, "owner"); err != nil {
			t.Fatal(err)
		}
		a := mandate.NewAuthorizer(store, nil, func() time.Time { return r.now })
		d, err := a.Authorize(ctx, r.tnt, "p2", mandate.Request{Subject: "agent-a", Domain: gatewayDomain, Action: "refund", LostBefore: "p1"})
		if err != nil || d.Outcome != mandate.OutcomeOwnerRequired {
			t.Fatalf("the second doesn't wait: %+v %v", d, err)
		}

		c := r.calls(t, "")[0]
		words, status := c["words"].(string), c["status_words"].(string)
		if words != "Refund a payment." || c["amount_words"] != "" || !strings.HasPrefix(status, "Refunds 4 is about to do this again.") || strings.Contains(status+words, "Card") {
			t.Errorf("the question: %q %q %v", words, status, c["amount_words"])
		}
		for i, want := range []string{"The second isn't sent. Refunds 4 is told the first was done.", "The second goes, once, as its Card allows. Nothing is undone at Stripe.", "Coach reads Stripe's records with you. If nobody answers in time, the second isn't sent."} {
			if got := c["answers"].([]any)[i].(map[string]any)["detail"]; got != want {
				t.Errorf("answer %d: %q", i, got)
			}
		}
		if code, out := r.do(t, admin(), http.MethodGet, "/v1/me/card-exceptions?status=held", "", ""); code != http.StatusOK || len(out["exceptions"].([]any)) != 0 {
			t.Errorf("a second question: %d %v", code, out)
		}
		for _, yes := range []string{"approve-once", "change-card"} {
			if code, out := r.do(t, admin(), http.MethodPost, "/v1/me/card-exceptions/"+d.ExceptionID+"/"+yes, "{}", ""); code != http.StatusConflict || out["error"] != "waits_on_lost_call" || out["proposal"] != "p1" {
				t.Errorf("%s: %d %v", yes, code, out)
			}
		}

		body := `{"answer":"no"}`
		if happened {
			body = `{"answer":"yes"}`
		}
		code, out := r.do(t, admin(), http.MethodPost, "/v1/me/did-this-happen/p1", body, "")
		if code != http.StatusOK || !happened && !strings.HasPrefix(out["words"].(string), "The second goes, once, as its Card allows.") {
			t.Fatalf("the answer: %d %v", code, out)
		}
		e, err := store.Exception(ctx, r.tnt, d.ExceptionID)
		if err != nil || happened && (e.Status != mandate.ExceptionRejected || e.Refusal == nil || e.Refusal.Note != mandate.NoteDoneBefore) || !happened && e.Status != mandate.ExceptionChanged {
			t.Errorf("answered %v: %+v %v", happened, e, err)
		}
	}
}

// Money keeps its own words, also while a second one waits.
func TestMoneysQuestionKeepsItsWordsWhileASecondWaits(t *testing.T) {
	r := newHappenedRig(t)
	before := r.calls(t, "")[0]
	r.fake.calls[0].WaitsBy = "agent-a"
	after := r.calls(t, "")[0]
	for _, k := range []string{"words", "amount_words", "status_words", "why"} {
		if before[k] != after[k] || before[k] == "" {
			t.Errorf("%s: %v, then %v", k, before[k], after[k])
		}
	}
}

// A removed taf's question goes with it, but not while another's change waits for the answer.
func TestARemovedTafsLostCallIsStillAskedForAnother(t *testing.T) {
	r := newHappenedRig(t)
	if err := r.agents.Archive(context.Background(), r.tnt, "agent-a", r.now); err != nil {
		t.Fatal(err)
	}
	if calls := r.calls(t, ""); len(calls) != 0 {
		t.Fatalf("a removed taf's: %v", calls)
	}
	r.fake.calls[0].WaitsBy = "agent-b"
	if calls := r.calls(t, ""); len(calls) != 1 {
		t.Fatalf("another's change waits, and nobody is asked: %v", calls)
	}
}

type lostFake struct {
	still string
	err   error
}

func (l lostFake) StillLost(context.Context, string, []string) (string, error) { return l.still, l.err }

// What the gateway names holds a call while nobody has spoken of it, and while that can't be read; from anywhere else, nothing.
func TestWhichLostCallHoldsAnother(t *testing.T) {
	keys := []string{"new", "old"}
	for name, c := range map[string]struct {
		lost LostCalls
		want string
	}{"one still isn't known": {lostFake{still: "old"}, "old"}, "each is known": {lostFake{}, ""}, "it can't be read": {lostFake{err: errors.New("down")}, "new"}, "nothing is bound": {nil, "new"}} {
		h := &ProposalsHandler{lostCalls: c.lost, logger: slog.New(slog.DiscardHandler)}
		if got := lostBeforeFrom(h.withLostBefore(context.Background(), "t1", keys)); got != c.want {
			t.Errorf("%s: %q", name, got)
		}
	}
	_ = tooloutcome.Unknown
}

// Only KIFF's own gateway says that a call like this one was lost. Whoever else sends the word loses it, and it never reaches
// what's kept or decided.
func TestOnlyTheGatewayNamesALostCall(t *testing.T) {
	sent := map[string]any{contract.ParamLostBefore: []any{"tc-1", "", "own"}, "amount": 5}
	for _, in := range []bool{true, false} {
		keys, prop := takeLostBefore(in, kiffproposal.ActionProposal{ID: "own", Parameters: sent})
		if (len(keys) == 1 && keys[0] == "tc-1") != in || len(keys) > 1 {
			t.Errorf("from the gateway %v: %v", in, keys)
		}
		if _, left := prop.Parameters[contract.ParamLostBefore]; left || prop.Parameters["amount"] != 5 || len(sent) != 2 {
			t.Errorf("from the gateway %v: %v, and the caller's %v", in, prop.Parameters, sent)
		}
	}
}
