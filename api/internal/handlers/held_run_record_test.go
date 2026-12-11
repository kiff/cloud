package handlers

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// A call its run asked KIFF to hold (the gateway's KIFF-Hold, run_record)
// says why it waits: another call in the same task didn't go through, or
// KIFF doesn't know its outcome. In every language KIFF writes a hold's
// reason in, with an amount read or not, on a Card that asks each call or
// one that doesn't. The run's code wins over an unreviewed call's.
func TestARunsHoldSaysAnotherCallDidntGoThrough(t *testing.T) {
	e := mandate.Exception{Request: mandate.Request{OwnerAsk: words.OwnerAskRunRecord}, Breaches: []mandate.Breach{{Outcome: mandate.OutcomeLimitReached}}}
	en := wordsIn(langEN)
	for _, lang := range []string{"en", "de", "fr", "es", "it", "pt", "nl", "pl", "ko", "ar", "sl", "zh", "ka", "el"} {
		w := wordsIn(lang)
		line := w.HeldRunRecord
		if line == "" || !strings.Contains(line, "KIFF") || line == w.EachCallAsks || line == w.HeldUnknownMoney || (lang != "en" && line == en.HeldRunRecord) {
			t.Errorf("%s: the line is %q", lang, line)
			continue
		}
		if got := heldReason(mandate.Exception{Breaches: e.Breaches}, []map[string]any{askBreach(words.OwnerAskRunRecord)}, heldMoney{}, false, w); got != line {
			t.Errorf("%s: the breach's code: %q", lang, got)
		}
		own := askBreach("")
		delete(own, "owner_ask")
		if got := heldReason(e, []map[string]any{own}, heldMoney{}, false, w); got != line {
			t.Errorf("%s: a Card's own ask, the request's code: %q", lang, got)
		}
		if got := heldReason(e, []map[string]any{askBreach(words.OwnerAskRunRecord)}, heldMoney{minor: 500, unit: "EUR", scale: 2}, true, w); got != line {
			t.Errorf("%s: with an amount read: %q", lang, got)
		}
	}
}

// Through classInto and the authorizer, as a gateway call is decided: an
// unreviewed irreversible call the run asked KIFF to hold keeps run_record,
// never unknown_money; the agent's English says only that the call waits;
// a Card set to refuse refuses it and holds nothing, as it would without the
// hold (the call's own ask stands: the hold only adds an ask), and one that
// comes home holds it.
func TestARunsHoldKeepsItsCodeAndTheCardsSetting(t *testing.T) {
	at := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	count := mandate.Quantity{Kind: mandate.KindCount}
	opens := []mandate.Opening{{Class: mandate.ClassIrreversible}}
	ctx := withOwnerAsk(withClass(context.Background(), callClass{class: "irreversible"}), words.OwnerAskRunRecord)
	if why := ownerAskWhyFrom(ctx); why != runRecordWhy || strings.Contains(why, "KIFF") {
		t.Fatalf("the agent's English: %q", why)
	}
	for _, c := range []struct {
		onExceed string
		held     bool
	}{{mandate.OnExceedOwner, true}, {mandate.OnExceedRefuse, false}} {
		store := mandate.NewMemoryStore()
		store.SetClock(func() time.Time { return at })
		if err := store.Issue(context.Background(), mandate.Mandate{ID: "card", TenantID: "t1", Subject: "claude", OnExceed: c.onExceed,
			Grants:     []mandate.Grant{{Action: "send_note", Opens: opens}},
			Aggregates: []mandate.Aggregate{{Quantity: count, Limit: 10, Window: mandate.WindowCalendarDay}}}, "owner"); err != nil {
			t.Fatal(err)
		}
		req := mandate.Request{Subject: "claude", Action: "send_note", Domain: "notes", Parameters: map[string]int64{},
			OwnerAsk: ownerAskFrom(ctx), OwnerAskWhy: ownerAskWhyFrom(ctx)}
		(&ProposalsHandler{}).classInto(ctx, "t1", &req)
		if req.OwnerAsk != words.OwnerAskRunRecord || req.OwnerAskWhy != runRecordWhy {
			t.Fatalf("%s: classInto changed the run's ask: %q %q", c.onExceed, req.OwnerAsk, req.OwnerAskWhy)
		}
		d, err := mandate.NewAuthorizer(store, nil, func() time.Time { return at }).Authorize(context.Background(), "t1", "p1", req)
		if err != nil {
			t.Fatal(err)
		}
		_, found, _ := store.GetException(context.Background(), "t1", "p1")
		raw, _ := json.Marshal(d)
		switch {
		case c.held && (d.Outcome != mandate.OutcomeOwnerRequired || !found):
			t.Errorf("%s: not held: %s", c.onExceed, raw)
		case !c.held && (d.Allowed() || d.Outcome == mandate.OutcomeOwnerRequired || found):
			t.Errorf("%s: not refused: %s (held %v)", c.onExceed, raw, found)
		case strings.Contains(string(raw), "didn't go through"):
			t.Errorf("%s: the agent's English carries the owner's line: %s", c.onExceed, raw)
		}
	}
}
