package handlers

import (
	"context"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"
)

// K4: the gateway's class reaches every account's decision, and only a
// gateway call's; it is taken out of the recorded parameters; a money call
// always asks its owner; a call with no class is a write, never a read.
func TestTheCallsClassIsReadForEveryAccount(t *testing.T) {
	prop := kiffproposal.ActionProposal{ID: "p1", ActionName: "pay_q1", Parameters: map[string]any{
		"amount": int64(5), GatewayClassParam: "money", GatewayClassArgsParam: map[string]any{"status": "finalize", "n": 3},
	}}
	signed := withGatewaySigned(context.Background())
	c, out := takeClass(signed, domain.Spec{Domain: gatewayDomain}, prop)
	if c.class != "money" || c.args["status"] != "finalize" || len(c.args) != 1 {
		t.Fatalf("taken: %+v", c)
	}
	if _, ok := out.Parameters[GatewayClassParam]; ok || out.Parameters["amount"] != int64(5) || len(prop.Parameters) != 3 {
		t.Fatalf("parameters after: %v, before: %v", out.Parameters, prop.Parameters)
	}
	// Another domain's call: taken out, never read.
	if c, _ := takeClass(signed, domain.Spec{Domain: "billing"}, prop); c.class != "" {
		t.Errorf("another domain's class was read: %+v", c)
	}
	// A gateway-domain call whose body KIFF didn't verify as the gateway's
	// own: taken out, never read, so it's a write and never reviewed.
	forged := kiffproposal.ActionProposal{ID: "p0", ActionName: "send_q1", Parameters: map[string]any{
		GatewayClassParam: "irreversible", GatewayClassReviewedParam: true, "to": "x"}}
	if c, out := takeClass(context.Background(), domain.Spec{Domain: gatewayDomain}, forged); c.class != "" || c.reviewed || c.by != "" || c.args != nil || len(out.Parameters) != 1 {
		t.Errorf("a gateway-domain call without the verified signature had a class: %+v, %v", c, out.Parameters)
	}

	// No option names any account: every one is on K4.
	h := &ProposalsHandler{}
	ctx := withClass(context.Background(), c)
	for _, tenant := range []string{"t_k4", "t_plain", "t_new"} {
		var on mandate.Request
		h.classInto(ctx, tenant, &on)
		if !on.K4 || on.Class != "money" || on.ClassArgs["status"] != "finalize" || on.OwnerAsk != words.OwnerAskEachCall || on.OwnerAskWhy == "" || !on.OwnerAskUnlessCounted {
			t.Errorf("a money call on %s: %+v", tenant, on)
		}
	}
	var none mandate.Request
	h.classInto(context.Background(), "t_k4", &none)
	if !none.K4 || none.Class != "write" || none.OwnerAsk != "" {
		t.Errorf("no class sent: %+v", none)
	}
	// An irreversible call asks too. Only one whose class rests on review
	// (its app's reviewed table, or the platform's own tool on its control
	// host) lets the Cards answer it (a Card that opens and counts it:
	// mandate.CardsAnswer). One no one reviewed (a rule's verb or "unknown
	// is closed", such as a custom connector's send_funds) asks each time,
	// whatever a Card counts: it may move money under another verb, so it asks
	// with words.OwnerAskUnknownMoney and its hold says so. A write no review
	// proves asks with it too, and a Card's count may answer it. A money call
	// asks with each_call, as KIFF knows it moves money, until Cards that
	// bound its amount answer it (mandate.BoundedMoney). A delete is refused
	// until opened, and decided by the Card once it is.
	var fin, unreviewed, unknown, unproved, money, del mandate.Request
	h.classInto(withClass(context.Background(), callClass{class: "irreversible", reviewed: true}), "t_k4", &fin)
	h.classInto(withClass(context.Background(), callClass{class: "irreversible"}), "t_k4", &unreviewed)
	h.classInto(withClass(context.Background(), callClass{class: "irreversible", by: mandate.ClassByUnknown}), "t_k4", &unknown)
	h.classInto(withClass(context.Background(), callClass{class: "irreversible", by: mandate.ClassByUnproved}), "t_k4", &unproved)
	h.classInto(withClass(context.Background(), callClass{class: "money"}), "t_k4", &money)
	h.classInto(withClass(context.Background(), callClass{class: "delete", reviewed: true}), "t_k4", &del)
	if fin.OwnerAsk != words.OwnerAskEachCall || !fin.OwnerAskUnlessCounted || del.OwnerAsk != "" || del.OwnerAskUnlessCounted {
		t.Errorf("irreversible: %+v, delete: %+v", fin, del)
	}
	for name, r := range map[string]mandate.Request{"unreviewed": unreviewed, "unknown": unknown} {
		if r.OwnerAsk != words.OwnerAskUnknownMoney || r.OwnerAskWhy != ownerAskLine(words.OwnerAskEachCall) || r.OwnerAskUnlessCounted {
			t.Errorf("an irreversible call no one reviewed (%s): %+v", name, r)
		}
	}
	if unproved.OwnerAsk != words.OwnerAskUnknownMoney || !unproved.OwnerAskUnlessCounted {
		t.Errorf("a write no review proves: %+v", unproved)
	}
	if money.OwnerAsk != words.OwnerAskEachCall || !money.OwnerAskUnlessCounted {
		t.Errorf("a money call: %+v", money)
	}
	// The Card is the rule: a money call, reviewed or not, asks each call
	// until Cards that bound its amount answer it. What's answered is only
	// its class's ask: a count alone never is (mandate.BoundedMoney).
	for name, cc := range map[string]callClass{
		"reviewed": {class: "money", reviewed: true},
		"unproved": {class: "money", by: mandate.ClassByUnproved},
	} {
		var r mandate.Request
		h.classInto(withClass(context.Background(), cc), "t_k4", &r)
		if r.OwnerAsk != words.OwnerAskEachCall || !r.OwnerAskUnlessCounted {
			t.Errorf("a %s money call: %+v", name, r)
		}
	}
	// An ask the gateway sent for the tool is never the Cards' to answer: a
	// key KIFF holds, a link handed out, the owner's profile, a refund's case.
	for _, code := range []string{words.OwnerAskSealedMoney, words.OwnerAskEachCall, "second_refund", "no_request_id"} {
		r := mandate.Request{OwnerAsk: code}
		h.classInto(withClass(context.Background(), callClass{class: "money", reviewed: true}), "t_k4", &r)
		if r.OwnerAsk != code || r.OwnerAskUnlessCounted {
			t.Errorf("a money tool's own ask %s: %+v", code, r)
		}
	}
	// The mark is taken out with the class; only a true reads as reviewed.
	marked := kiffproposal.ActionProposal{ID: "p2", ActionName: "send_q1", Parameters: map[string]any{
		GatewayClassParam: "irreversible", GatewayClassReviewedParam: true, "to": "x"}}
	if c, out := takeClass(signed, domain.Spec{Domain: gatewayDomain}, marked); !c.reviewed || len(out.Parameters) != 1 {
		t.Errorf("the reviewed mark: %+v, %v", c, out.Parameters)
	}
	marked.Parameters[GatewayClassReviewedParam] = "true"
	if c, _ := takeClass(signed, domain.Spec{Domain: gatewayDomain}, marked); c.reviewed {
		t.Errorf("a mark that isn't true read as reviewed: %+v", c)
	}
	// A money call keeps a stronger ask it already has.
	sealed := mandate.Request{OwnerAsk: words.OwnerAskSealedFill}
	h.classInto(ctx, "t_k4", &sealed)
	if sealed.OwnerAsk != words.OwnerAskSealedFill {
		t.Errorf("an earlier ask was replaced: %+v", sealed)
	}
}

// K4's universal classes: kiff_class_by is taken out with the class, and it
// reaches the decision only for an account with a switch time, and only as
// "unknown". An account with none (one made after the switch, or one never
// given a time) is still on K4 and carries nothing over.
func TestTheUniversalCarryOverReachesTheDecisionOnlyForItsAccounts(t *testing.T) {
	prop := kiffproposal.ActionProposal{ID: "p1", ActionName: "quote_q1", Parameters: map[string]any{
		"amount": int64(5), GatewayClassParam: "irreversible", GatewayClassByParam: "unknown",
	}}
	c, out := takeClass(withGatewaySigned(context.Background()), domain.Spec{Domain: gatewayDomain}, prop)
	if c.class != "irreversible" || c.by != "unknown" {
		t.Fatalf("taken: %+v", c)
	}
	if _, ok := out.Parameters[GatewayClassByParam]; ok || len(out.Parameters) != 1 {
		t.Fatalf("parameters after: %v", out.Parameters)
	}
	if c, out := takeClass(withGatewaySigned(context.Background()), domain.Spec{Domain: "billing"}, prop); c.by != "" || len(out.Parameters) != 1 {
		t.Errorf("another domain: %+v %v", c, out.Parameters)
	}
	h := &ProposalsHandler{}
	WithProposalsK4Universal(" t_u@2026-11-28T16:00:00Z ", "t_notime", "t_bad@yesterday", "@2026-11-28T16:00:00Z")(h)
	if len(h.k4Universal) != 1 || !h.k4Universal["t_u"].Equal(time.Date(2026, 11, 28, 16, 0, 0, 0, time.UTC)) {
		t.Fatalf("switch times: %v", h.k4Universal)
	}
	ctx := withClass(context.Background(), c)
	var on, off mandate.Request
	h.classInto(ctx, "t_u", &on)
	h.classInto(ctx, "t_k4", &off)
	if on.ClassBy != mandate.ClassByUnknown || on.UniversalSince.IsZero() || on.OwnerAsk != words.OwnerAskUnknownMoney {
		t.Errorf("on the universal classes: %+v", on)
	}
	if !off.K4 || off.ClassBy != "" || !off.UniversalSince.IsZero() || off.OwnerAsk != words.OwnerAskUnknownMoney {
		t.Errorf("an account with no switch time: %+v", off)
	}
	// Any other word is never carried into the decision.
	var other mandate.Request
	h.classInto(withClass(context.Background(), callClass{class: "irreversible", by: "anything"}), "t_u", &other)
	if other.ClassBy != "" {
		t.Errorf("another word: %+v", other)
	}
}
