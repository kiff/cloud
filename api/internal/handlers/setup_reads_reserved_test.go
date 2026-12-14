package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
)

// Setup's read Card is KIFF's own: only POST /v1/me/setup-reads writes it, on
// the owner's approve, so its revisions say what that approve was. Every other
// route that writes, moves or changes a Card refuses its id, whoever signs: a
// draft (made by an agent or by the owner), the general issue route, extra
// room, a move, a change of holders and a held call's change-card. A Card
// under any other id is untouched.
// Category: authority
// Attack: Setup's read Card re-issued, with the same reads, by a route that takes the device key or a window tap, so its newest revision looks like the owner's re-ask approve
func TestSetupsReadCardIsWrittenOnlyByTheSetupReadsRoute(t *testing.T) {
	r := newDraftRig(t)
	reserved := SetupReadsCardID("grt_1")
	refused := func(what string, code int, body []byte) {
		t.Helper()
		var out map[string]any
		_ = json.Unmarshal(body, &out)
		if msg, _ := out["error"].(string); code != http.StatusForbidden || !strings.HasSuffix(msg, errSetupReadsReserved) {
			t.Errorf("%s: %d %s, want 403 %q", what, code, body, errSetupReadsReserved)
		}
	}

	// A draft, from an agent's key or the owner's session.
	for name, id := range map[string]auth.Identity{"an agent's draft": agentKey("setup-agent", ""), "the owner's draft": admin()} {
		code, out := r.submit(id, map[string]any{"agent_id": "rae", "cards": []any{card(reserved, "rae")}})
		raw, _ := json.Marshal(out)
		refused(name, code, raw)
	}
	if code, out := r.submit(admin(), map[string]any{"agent_id": "rae", "cards": []any{card("rae-refund", "rae")}}); code != http.StatusCreated {
		t.Fatalf("a draft under another id: %d %v", code, out)
	}

	// The general issue route, signed or not.
	rec := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates", card(reserved, "rae"))
	refused("POST /v1/me/mandates", rec.Code, rec.Body.Bytes())

	// A move, a change of holders and extra room on it.
	for what, req := range map[string]struct {
		method, path string
		body         any
	}{
		"a move":              {http.MethodPost, "/v1/me/mandates/" + reserved + "/move", map[string]any{"subject": "rae"}},
		"a change of holders": {http.MethodPut, "/v1/me/mandates/" + reserved + "/holders", map[string]any{"subjects": []string{"rae", "bo"}, "expected": []string{"rae"}}},
		"extra room":          {http.MethodPost, "/v1/me/mandates/" + reserved + "/extra-room", map[string]any{"quantity": "sum(amount_cents)", "amount": 100}},
	} {
		rec := doApproved(t, r.mux, admin(), req.method, req.path, req.body)
		refused(what, rec.Code, rec.Body.Bytes())
	}

	// "Allow this from now on" on a call held outside it: refused before any
	// revision, and the hold stays held, to be approved once or refused. The
	// same answer on a Card under another id writes its revision.
	ctx := context.Background()
	held := r.holdOn
	revisions := func(cardID string) int {
		t.Helper()
		revs, err := r.store.Revisions(ctx, "t1", cardID)
		if err != nil {
			t.Fatal(err)
		}
		return len(revs)
	}
	ex, before := held(reserved, "agent://setup")
	rec = doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/card-exceptions/"+ex+"/change-card", nil)
	refused("change-card on a call held outside it", rec.Code, rec.Body.Bytes())
	if after := revisions(reserved); after != before {
		t.Errorf("change-card refused, but Setup's read Card has %d revisions, was %d", after, before)
	}
	if e, err := r.store.Exception(ctx, "t1", ex); err != nil || e.Status != mandate.ExceptionHeld || e.ResolvedAt != nil {
		t.Errorf("change-card refused, but the hold is %+v %v, want still held", e, err)
	}
	if rec := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/card-exceptions/"+ex+"/approve-once", nil); rec.Code != http.StatusOK {
		t.Errorf("approve-once on the same hold: %d %s, want 200", rec.Code, rec.Body.String())
	}
	// A hold that breached Setup's read Card and another Card is refused too,
	// whichever the hold names first, and neither Card changes.
	if err := r.store.Issue(ctx, mandate.Mandate{ID: "a-both", TenantID: "t1", Subject: "agent://both", OnExceed: mandate.OnExceedOwner,
		Grants: []mandate.Grant{{Action: "LIST_ACCOUNTS", PerAction: []mandate.PerActionLimit{{
			Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "count"}, Max: 10}}}}}, "alice"); err != nil {
		t.Fatal(err)
	}
	both, bothBefore := held(SetupReadsCardID("grt_2"), "agent://both")
	if e, _ := r.store.Exception(ctx, "t1", both); len(e.Breaches) != 2 {
		t.Fatalf("the hold on two Cards breached %+v, want both", e.Breaches)
	}
	rec = doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/card-exceptions/"+both+"/change-card", nil)
	refused("change-card on a hold on two Cards", rec.Code, rec.Body.Bytes())
	if a, s := revisions("a-both"), revisions(SetupReadsCardID("grt_2")); a != 1 || s != bothBefore {
		t.Errorf("change-card refused, but the Cards have %d and %d revisions, want 1 and %d", a, s, bothBefore)
	}
	other, otherBefore := held("rae-reads", "agent://rae")
	if rec := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/card-exceptions/"+other+"/change-card", nil); rec.Code != http.StatusOK {
		t.Fatalf("change-card on a Card under another id: %d %s, want 200", rec.Code, rec.Body.String())
	}
	if after := revisions("rae-reads"); after != otherBefore+1 {
		t.Errorf("change-card on a Card under another id: %d revisions, want %d", after, otherBefore+1)
	}
}

// holdOn issues cardID to subject with a per-call max of 10 and holds a call
// for 50 on it: the hold's id, and the Card's revisions then.
func (r *draftRig) holdOn(cardID, subject string) (string, int) {
	r.t.Helper()
	ctx := context.Background()
	m := mandate.Mandate{ID: cardID, TenantID: "t1", Subject: subject, OnExceed: mandate.OnExceedOwner,
		Grants: []mandate.Grant{{Action: "LIST_ACCOUNTS", PerAction: []mandate.PerActionLimit{{
			Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "count"}, Max: 10}}}}}
	if err := r.store.Issue(ctx, m, "planque, on the approval of alice"); err != nil {
		r.t.Fatal(err)
	}
	d, err := mandate.NewAuthorizer(r.store, nil, func() time.Time { return r.now }).Authorize(ctx, "t1", "p-"+cardID,
		mandate.Request{Subject: subject, Action: "LIST_ACCOUNTS", Parameters: map[string]int64{"count": 50}})
	if err != nil || d.Outcome != mandate.OutcomeOwnerRequired {
		r.t.Fatalf("hold on %s: %+v %v", cardID, d, err)
	}
	revs, err := r.store.Revisions(ctx, "t1", cardID)
	if err != nil {
		r.t.Fatal(err)
	}
	return d.ExceptionID, len(revs)
}

// failsFirstRead is the store with its first read of a hold failing, as a
// store that is briefly down: every later read and every write is the store's.
type failsFirstRead struct {
	*mandate.MemoryStore
	failed bool
}

func (s *failsFirstRead) Exception(ctx context.Context, tenant, id string) (mandate.Exception, error) {
	if !s.failed {
		s.failed = true
		return mandate.Exception{}, errors.New("store unavailable")
	}
	return s.MemoryStore.Exception(ctx, tenant, id)
}

// The change-card check reads the hold to see which Cards it breached. When
// that read fails, change-card is refused (500) and nothing is written: the
// reads after it (the device signature's, then ChangeCard's own) could
// succeed and write a revision of Setup's read Card. Once the store answers,
// the same call is refused as reserved, and the hold is still held.
// Category: authority
// Attack: change-card sent while the store fails one read, so the reserved check is passed by and a later read lets the revision of Setup's read Card be written
func TestChangeCardOnSetupsReadCardFailsClosedWhenTheHoldCantBeRead(t *testing.T) {
	r := newDraftRig(t)
	reserved := SetupReadsCardID("grt_1")
	ex, before := r.holdOn(reserved, "agent://setup")
	h := NewMandatesHandler(&failsFirstRead{MemoryStore: r.store}, stubDomainSource{yaml: refundCentsYAML},
		WithMandatesClock(func() time.Time { return r.now }), WithMandatesMemberships(r.members),
		WithMandatesAgentDrafts(r.drafts, r.keys))
	mux := http.NewServeMux()
	h.Register(mux)
	ctx := context.Background()
	still := func(what string) {
		t.Helper()
		if revs, err := r.store.Revisions(ctx, "t1", reserved); err != nil || len(revs) != before {
			t.Errorf("%s: Setup's read Card has %d revisions (%v), was %d", what, len(revs), err, before)
		}
		if e, err := r.store.Exception(ctx, "t1", ex); err != nil || e.Status != mandate.ExceptionHeld || e.ResolvedAt != nil {
			t.Errorf("%s: the hold is %s, resolved at %v (%v), want still held", what, e.Status, e.ResolvedAt, err)
		}
	}
	rec := doApproved(t, mux, admin(), http.MethodPost, "/v1/me/card-exceptions/"+ex+"/change-card", nil)
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("change-card with the hold's read failing: %d %s, want 500", rec.Code, rec.Body.String())
	}
	still("the read failed")
	rec = doApproved(t, mux, admin(), http.MethodPost, "/v1/me/card-exceptions/"+ex+"/change-card", nil)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), errSetupReadsReserved) {
		t.Errorf("change-card once the store answers: %d %s, want 403 %q", rec.Code, rec.Body.String(), errSetupReadsReserved)
	}
	still("the store answers")
}
