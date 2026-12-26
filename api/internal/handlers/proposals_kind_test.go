package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"
)

// kindAuthorizer answers KindClass as given, and nothing else.
type kindAuthorizer struct {
	kind string
	err  error
	seen mandate.Request
}

func (k *kindAuthorizer) Authorize(context.Context, string, string, mandate.Request) (mandate.Decision, error) {
	return mandate.Decision{}, nil
}
func (k *kindAuthorizer) Covers(context.Context, string, mandate.Request) (bool, error) {
	return true, nil
}
func (k *kindAuthorizer) KindClass(_ context.Context, _ string, req mandate.Request) (string, error) {
	k.seen = req
	return k.kind, k.err
}

var _ kindReader = (*mandate.Authorizer)(nil)

// The gateway's floor is taken out of the call's parameters with its class,
// and read only on a call whose body KIFF verified as the gateway's own.
func TestTheClassFloorIsTakenWithTheClass(t *testing.T) {
	prop := kiffproposal.ActionProposal{ID: "p1", ActionName: "label_q1", Parameters: map[string]any{
		"to": "x", GatewayClassParam: "irreversible", GatewayClassFloorParam: "write"}}
	c, out := takeClass(withGatewaySigned(context.Background()), domain.Spec{Domain: gatewayDomain}, prop)
	if c.floor != "write" || len(out.Parameters) != 1 {
		t.Fatalf("taken: %+v, %v", c, out.Parameters)
	}
	forged := kiffproposal.ActionProposal{ID: "p2", ActionName: "label_q1", Parameters: map[string]any{
		"to": "x", GatewayClassFloorParam: "write"}}
	if c, out := takeClass(context.Background(), domain.Spec{Domain: gatewayDomain}, forged); c.floor != "" || len(out.Parameters) != 1 {
		t.Errorf("an unsigned floor was read: %+v, %v", c, out.Parameters)
	}
}

// The owner's signed kind decides the call's class and its ask: a guessed
// tool lowered to a write runs on the Card with no ask; a tool raised to
// irreversible asks unless the Card opened it and counts it; a kind that
// can't be read makes the call at least irreversible, asked each time.
// Category: authority
// Attack: a Card's kind is skipped, or a store error drops a raised kind so the call runs as a plain write
// Refused: the call is decided by the strictest signed kind; unread, it asks each time and no count answers it
func TestTheSignedKindDecidesTheCallsClass(t *testing.T) {
	run := func(kr *kindAuthorizer, c callClass) mandate.Request {
		h := &ProposalsHandler{mandates: kr}
		r := mandate.Request{Action: "label_q1"}
		h.classInto(withClass(context.Background(), c), "t_k4", &r)
		return r
	}
	kr := &kindAuthorizer{kind: "write"}
	lowered := run(kr, callClass{class: "irreversible", by: mandate.ClassByUnproved, floor: "write"})
	if kr.seen.ClassFloor != "write" || kr.seen.Class != "irreversible" {
		t.Errorf("the kind read saw %+v", kr.seen)
	}
	if lowered.Class != "write" || lowered.OwnerAsk != "" {
		t.Errorf("lowered: %s, ask %q", lowered.Class, lowered.OwnerAsk)
	}
	// The person said what it does, and no one said who sees it. A write by its own class, or one signed stricter, isn't that.
	if !lowered.ReachUnsaid {
		t.Error("lowered to a write by the person alone, and not marked so")
	}
	for name, r := range map[string]mandate.Request{
		"a write by its class":                       run(&kindAuthorizer{kind: "write"}, callClass{class: "write", floor: "write"}),
		"a write signed as one that can't be undone": run(&kindAuthorizer{kind: "irreversible"}, callClass{class: "write", floor: "write"}),
	} {
		if r.ReachUnsaid {
			t.Errorf("%s: marked as lowered", name)
		}
	}
	// Who the call reaches stays on it, whatever kind the person signed.
	for _, kind := range []string{"write", "read"} {
		r := run(&kindAuthorizer{kind: kind}, callClass{class: "irreversible", by: mandate.ClassByUnproved, floor: "write", reachesUnbound: true, reachesBy: "attendees"})
		if r.Class != kind || !r.ReachesUnbound || r.ReachesBy != "attendees" {
			t.Errorf("signed as a %s: %s, reaches %v by %q, want the reach kept", kind, r.Class, r.ReachesUnbound, r.ReachesBy)
		}
	}
	raised := run(&kindAuthorizer{kind: "irreversible"}, callClass{class: "write", floor: "write"})
	if raised.Class != "irreversible" || raised.OwnerAsk != words.OwnerAskEachCall || !raised.OwnerAskUnlessCounted {
		t.Errorf("raised: %s, ask %q, unless counted %v", raised.Class, raised.OwnerAsk, raised.OwnerAskUnlessCounted)
	}
	unread := run(&kindAuthorizer{err: errors.New("store down")}, callClass{class: "write", floor: "write"})
	if unread.Class != "irreversible" || unread.OwnerAsk != words.OwnerAskEachCall || unread.OwnerAskUnlessCounted {
		t.Errorf("unread: %s, ask %q, unless counted %v", unread.Class, unread.OwnerAsk, unread.OwnerAskUnlessCounted)
	}
	// Money whose kind can't be read keeps its ask: no Card's bounds answer it.
	unreadMoney := run(&kindAuthorizer{err: errors.New("store down")}, callClass{class: "money", floor: "money"})
	if unreadMoney.Class != "money" || unreadMoney.OwnerAsk != words.OwnerAskEachCall || unreadMoney.OwnerAskUnlessCounted {
		t.Errorf("unread money: %s, ask %q, unless counted %v", unreadMoney.Class, unreadMoney.OwnerAsk, unreadMoney.OwnerAskUnlessCounted)
	}
	same := run(&kindAuthorizer{kind: "irreversible"}, callClass{class: "irreversible", floor: "write"})
	if same.OwnerAsk != words.OwnerAskUnknownMoney || same.OwnerAskUnlessCounted {
		t.Errorf("no kind change, unreviewed: ask %q, unless counted %v", same.OwnerAsk, same.OwnerAskUnlessCounted)
	}
}

// A Card signed at write, opened and counting, meets a tool whose row became
// irreversible with hands_out after signing: the gateway's floor raises the
// call, and the tool's own ask, set before any kind is read, still asks every
// call, which no count answers.
// Category: authority
// Attack: a Card signed low before a tool's row gained hands_out lets its link-handing calls run on the Card's count
// Refused: decided as irreversible, and asked every call
func TestALaterHandsOutRowAsksEveryCallOnALowerCard(t *testing.T) {
	m := mandate.Mandate{ID: "c1", TenantID: "t_k4", Subject: "agent://taf", Domain: gatewayDomain,
		Grants:    []mandate.Grant{{Action: "CAL_FETCH_ALL_BOOKINGS", Kind: "write", Opens: []mandate.Opening{{Class: "irreversible"}}}},
		ValidFrom: time.Unix(0, 0), ValidUntil: time.Now().Add(time.Hour)}
	r := mandate.Request{Subject: "agent://taf", Domain: gatewayDomain, Action: "CAL_FETCH_ALL_BOOKINGS",
		OwnerAsk: words.OwnerAskEachCall}
	kr := &kindAuthorizer{}
	h := &ProposalsHandler{mandates: kr}
	ctx := withClass(context.Background(), callClass{class: "irreversible", reviewed: true, floor: "irreversible"})
	r.Class, r.ClassFloor = "irreversible", "irreversible"
	kr.kind = mandate.KindClass([]mandate.Mandate{m}, r, time.Now())
	// The Card covers the call: before the row, its write did decide it.
	before := r
	before.ClassFloor = "write"
	if k := mandate.KindClass([]mandate.Mandate{m}, before, time.Now()); k != "write" {
		t.Fatalf("the Card doesn't cover the call: %s", k)
	}
	r.Class, r.ClassFloor = "", ""
	h.classInto(ctx, "t_k4", &r)
	if r.Class != "irreversible" || r.OwnerAsk != words.OwnerAskEachCall || r.OwnerAskUnlessCounted {
		t.Errorf("a later hands_out row on a Card signed at write: %s, ask %q, unless counted %v", r.Class, r.OwnerAsk, r.OwnerAskUnlessCounted)
	}
}

// A floor below the class is never read for money, a reviewed call, or one
// no verb known made irreversible: a gateway bug or a mis-sent floor can't
// lower any of them.
// Category: authority
// Attack: a floor of read arrives beside a money or reviewed call, and a Card that signed write lowers it
// Refused: KIFF floors those at their own class whatever floor was sent
func TestAForgedLowFloorLowersNoMoneyOrReviewedCall(t *testing.T) {
	for _, c := range []callClass{
		{class: "money", floor: "read"},
		{class: "irreversible", reviewed: true, floor: "write"},
		{class: "irreversible", by: mandate.ClassByUnknown, floor: "write"},
	} {
		kr := &kindAuthorizer{kind: "irreversible"}
		h := &ProposalsHandler{mandates: kr}
		r := mandate.Request{Action: "x"}
		h.classInto(withClass(context.Background(), c), "t_k4", &r)
		if kr.seen.ClassFloor != c.class {
			t.Errorf("%+v: the kind read saw floor %q", c, kr.seen.ClassFloor)
		}
	}
	// A name-guessed call keeps the gateway's floor.
	kr := &kindAuthorizer{kind: "write"}
	h := &ProposalsHandler{mandates: kr}
	r := mandate.Request{Action: "x"}
	h.classInto(withClass(context.Background(), callClass{class: "irreversible", by: mandate.ClassByUnproved, floor: "write"}), "t_k4", &r)
	if kr.seen.ClassFloor != "write" {
		t.Errorf("a guessed call's floor: %q", kr.seen.ClassFloor)
	}
}

// An agent's draft that only lowers a tool's kind isn't routine: it waits for
// the owner's fingerprint, and the Card in force keeps its kind until then.
// Raising a kind is routine.
// Category: authority
// Attack: an agent drafts its own Card again with a tool's kind lowered, so calls that asked run on the Card
// Refused: the draft waits for the approval key; the Card in force is unchanged
func TestADraftThatOnlyLowersAKindWaitsForTheApprovalKey(t *testing.T) {
	t.Parallel()
	// A tool stored as a write: every kind here is at its class or stricter,
	// so only the Card in force's kind is lowered (a kind needs a stored class).
	r := newDraftRig(t, WithMandatesToolTitles(classedTools{"refund": {Class: "write", Floor: "write"}}))
	kinded := func(kind string) map[string]any {
		c := card("rae-refund", "rae")
		c["grants"].([]map[string]any)[0]["kind"] = kind
		return c
	}
	if code, d := r.submit(admin(), map[string]any{"agent_id": "rae", "cards": []any{kinded("irreversible")}}); code != http.StatusCreated || d["status"] != "confirmed" {
		t.Fatalf("start rae at irreversible: %d %v", code, d)
	}
	rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts", map[string]any{"agent_id": "rae", "cards": []any{kinded("write")}})
	var d map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &d)
	if rr.Code != http.StatusCreated || d["status"] != "draft" || r.cardTerms("rae-refund").Grants[0].Kind != "irreversible" {
		t.Fatalf("a draft that only lowers a kind, with no device: %d %v, kind %q", rr.Code, d, r.cardTerms("rae-refund").Grants[0].Kind)
	}
	rr = do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts", map[string]any{"agent_id": "rae", "cards": []any{kinded("delete")}})
	_ = json.Unmarshal(rr.Body.Bytes(), &d)
	if rr.Code != http.StatusCreated || d["status"] != "confirmed" || r.cardTerms("rae-refund").Grants[0].Kind != "delete" {
		t.Fatalf("a draft that raises a kind: %d %v, kind %q", rr.Code, d, r.cardTerms("rae-refund").Grants[0].Kind)
	}
}
