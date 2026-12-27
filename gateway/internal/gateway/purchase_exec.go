package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/url"
	"path"
	"time"

	"github.com/kiff/cloud/contract"
	"github.com/kiff/cloud/gateway/internal/invocation"
	"github.com/kiff/cloud/gateway/internal/kiffapi"
	"github.com/kiff/cloud/gateway/internal/mcp"
)

// A decided purchase's execution (Thune, planque-pay). An allowed pay that
// opened a case is never sent as it is: the gateway leases the case under
// the pay's own call, has planque make the case's single-use card with the
// permit KIFF minted from the case, records it, and sends the pay KIFF
// minted from the case, {url, ref, planque_op, purchase}, under its permit,
// which names the owner's approval. planque answers it submitted; the
// gateway records the assignment and pulls planque's answer later, with the
// case's own holder, for KIFF to judge against Stripe's money. Nothing is
// retried or re-sent.

// PurchaseAPI is the KIFF client a purchase's execution uses.
type PurchaseAPI interface {
	PurchaseLease(ctx context.Context, key, caseID string, version int, holder string) (kiffapi.PurchaseLease, error)
	PurchaseCardPermit(ctx context.Context, key, caseID string, version int, holder string) (kiffapi.PurchaseCall, error)
	PurchaseCard(ctx context.Context, key, caseID string, version int, holder, card string) error
	PurchasePay(ctx context.Context, key, caseID string, version int, holder string) (kiffapi.PurchaseCall, error)
	PurchaseSubmitted(ctx context.Context, key, caseID string, version int, holder, grant, assignment string) error
	PurchaseRefused(ctx context.Context, key, caseID string, version int, holder string, refusal json.RawMessage) error
	PurchasePulled(ctx context.Context, key string, s kiffapi.PurchaseSubmission, p kiffapi.PurchasePulled) (string, error)
}

// RelayCaller calls a relay's own methods (mcp.Client.CallMethod).
type RelayCaller interface {
	CallMethod(ctx context.Context, url, bearer, method string, params any) (json.RawMessage, error)
}

// DefaultPurchasePulls are when, after a pay is submitted, the gateway pulls
// planque's answer: once a shop that's quick has its order, so its person
// hears of it within the minute; past the claim window (not_started); and
// past the task's life (its report, or unknown). A look before either of
// these settles only what the task reported. KIFF asks the owner only later.
var DefaultPurchasePulls = []time.Duration{45 * time.Second, 3 * time.Minute, 12 * time.Minute}

func (a *agent) executePurchase(ctx context.Context, t Tool, in invocation.Invocation, from []invocation.State, c kiffapi.PurchaseRef) (json.RawMessage, error) {
	notSent := func(msg string, cause error) (json.RawMessage, error) {
		return a.finish(ctx, in.Key, from, invocation.StateFailed, invocation.Update{
			Message: "Not paid: " + msg + ". Nothing was sent to the shop; ask again with a new " + OperationArg + ".",
			Reasons: []string{ReasonPurchaseNotExecuted}}, cause)
	}
	pa, ok := a.g.API.(PurchaseAPI)
	rc, ok2 := a.g.Forward.(RelayCaller)
	if !ok || !ok2 {
		return notSent("this gateway can't execute purchases", nil)
	}
	holder := in.Key
	if _, err := pa.PurchaseLease(ctx, a.key, c.CaseID, c.Version, holder); err != nil {
		return notSent("KIFF didn't lease this purchase to this call", err)
	}
	credential := ""
	if a.g.Credentials != nil {
		cr, err := a.g.Credentials.Credential(ctx, a.me.TenantID, t.Name)
		if err != nil {
			return notSent("the connection's credential couldn't be read", err)
		}
		credential = cr
	}
	card, err := pa.PurchaseCardPermit(ctx, a.key, c.CaseID, c.Version, holder)
	if err != nil {
		return notSent("KIFF made no card permit for this purchase", err)
	}
	res, err := rc.CallMethod(mcp.WithCallHeader(ctx, PermitHeader, card.Permit), t.UpstreamURL, credential, "planque/issue_card", card.Arguments)
	var made struct {
		CardID string `json:"card_id"`
	}
	if err != nil || json.Unmarshal(res, &made) != nil || made.CardID == "" {
		if err == nil {
			err = errors.New("no card id")
		}
		return notSent("planque made no card for this purchase", err)
	}
	if err := pa.PurchaseCard(ctx, a.key, c.CaseID, c.Version, holder, made.CardID); err != nil {
		return notSent("KIFF didn't record the purchase's card", err)
	}
	pay, err := pa.PurchasePay(ctx, a.key, c.CaseID, c.Version, holder)
	if err != nil {
		return notSent("KIFF made no pay permit for this purchase", err)
	}
	out, err := a.forward(ctx, t, in, from, pay.Arguments, kiffapi.Decision{Outcome: "allowed", Permit: pay.Permit})
	if err != nil {
		return out, err
	}
	assignment := submittedAssignment(out)
	if assignment == "" {
		a.payRefused(ctx, pa, rc, t, credential, c, holder)
		return out, nil
	}
	grant := relayGrantOf(t.UpstreamURL)
	if err := pa.PurchaseSubmitted(ctx, a.key, c.CaseID, c.Version, holder, grant, assignment); err != nil && a.g.Logger != nil {
		// KIFF's own loop still asks the owner once the pay is past its wait.
		a.g.Logger.WarnContext(ctx, "gateway: a submitted pay wasn't recorded", slog.String("case", c.CaseID), slog.String("assignment", assignment))
	}
	sub := kiffapi.PurchaseSubmission{CaseID: c.CaseID, Version: c.Version, Holder: holder, Grant: grant, Assignment: assignment}
	go a.pullLater(context.WithoutCancel(ctx), pa, rc, t, credential, sub)
	return out, nil
}

// payRefused asks the connection server for its signed word on a pay it answered with no assignment, and brings it to KIFF as it
// is. It has one only where it refused the pay before anything left and cancelled its card: with none, or where either can't
// be reached, the case stays as it is, and its person is asked whether it happened.
func (a *agent) payRefused(ctx context.Context, pa PurchaseAPI, rc RelayCaller, t Tool, credential string, c kiffapi.PurchaseRef, holder string) {
	ctx = context.WithoutCancel(ctx)
	said, err := rc.CallMethod(ctx, t.UpstreamURL, credential, contract.MethodPayRefused, map[string]any{"case": c.CaseID, "version": c.Version, "holder": holder})
	if err == nil {
		err = pa.PurchaseRefused(ctx, a.key, c.CaseID, c.Version, holder, said)
	}
	if a.g.Logger != nil {
		a.g.Logger.InfoContext(ctx, "gateway: a pay with no assignment", slog.String("case", c.CaseID), slog.Bool("refused_with_nothing_sent", err == nil))
	}
}

// submittedAssignment is the assignment planque answered a pay with, from
// its structured answer ({submitted: true, assignment}); "" otherwise.
func submittedAssignment(out json.RawMessage) string {
	var r struct {
		Structured struct {
			Submitted  bool   `json:"submitted"`
			Assignment string `json:"assignment"`
		} `json:"structuredContent"`
	}
	if json.Unmarshal(out, &r) != nil || !r.Structured.Submitted {
		return ""
	}
	return r.Structured.Assignment
}

// relayGrantOf is the grant a relay URL names: its last path segment.
func relayGrantOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return path.Base(u.Path)
}

// pullLater pulls planque's answer for sub at each of the gateway's pull
// times, with the case's own holder, and reports it to KIFF; it stops once
// KIFF settles the case. It logs a case, an assignment and an outcome only.
func (a *agent) pullLater(ctx context.Context, pa PurchaseAPI, rc RelayCaller, t Tool, credential string, sub kiffapi.PurchaseSubmission) {
	pulls := a.g.PurchasePulls
	if pulls == nil {
		pulls = DefaultPurchasePulls
	}
	start := a.g.now()
	for _, at := range pulls {
		if wait := time.Until(start.Add(at)); wait > 0 {
			time.Sleep(wait)
		}
		res, err := rc.CallMethod(ctx, t.UpstreamURL, credential, "planque/purchase_result", map[string]string{"assignment": sub.Assignment, "holder": sub.Holder})
		var p kiffapi.PurchasePulled
		if err != nil || json.Unmarshal(res, &p) != nil {
			continue
		}
		p.Ended = pulledEnded(ctx, a.g.Logger, p)
		verdict, err := pa.PurchasePulled(ctx, a.key, sub, p)
		if a.g.Logger != nil {
			a.g.Logger.InfoContext(ctx, "gateway: pay pulled", slog.String("case", sub.CaseID), slog.String("assignment", sub.Assignment),
				slog.String("outcome", p.Outcome), slog.String("ended", p.Ended), slog.String("verdict", verdict))
		}
		if err != nil || (verdict != "" && verdict != "wait") {
			return
		}
	}
}

// pulledEnded is the step planque named for a not_ordered pay, when it's one
// on contract's list; anything else, or a step on any other outcome, is "",
// never passed on. A value dropped is logged as ":x", never as it came.
func pulledEnded(ctx context.Context, log *slog.Logger, p kiffapi.PurchasePulled) string {
	if p.Ended == "" {
		return ""
	}
	if p.Outcome == "not_ordered" {
		if step := contract.PayEndedStep(p.Ended); step != "" {
			return step
		}
	}
	if log != nil {
		log.WarnContext(ctx, "gateway: a pull's ended isn't a step on the list, dropped", slog.String("outcome", p.Outcome), slog.String("ended", ":x"))
	}
	return ""
}
