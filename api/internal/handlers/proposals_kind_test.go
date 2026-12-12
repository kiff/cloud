package handlers

import (
	"context"
	"errors"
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
	raised := run(&kindAuthorizer{kind: "irreversible"}, callClass{class: "write", floor: "write"})
	if raised.Class != "irreversible" || raised.OwnerAsk != words.OwnerAskEachCall || !raised.OwnerAskUnlessCounted {
		t.Errorf("raised: %s, ask %q, unless counted %v", raised.Class, raised.OwnerAsk, raised.OwnerAskUnlessCounted)
	}
	unread := run(&kindAuthorizer{err: errors.New("store down")}, callClass{class: "write", floor: "write"})
	if unread.Class != "irreversible" || unread.OwnerAsk != words.OwnerAskEachCall || unread.OwnerAskUnlessCounted {
		t.Errorf("unread: %s, ask %q, unless counted %v", unread.Class, unread.OwnerAsk, unread.OwnerAskUnlessCounted)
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
