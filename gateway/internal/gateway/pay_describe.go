package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"time"

	"github.com/kiff/cloud/contract"
	"github.com/kiff/cloud/gateway/internal/invocation"
	"github.com/kiff/cloud/gateway/internal/kiffapi"
	"github.com/kiff/cloud/gateway/internal/mcp"
	"github.com/kiff/cloud/gateway/internal/secret"
)

// A pay's describe (Thune). KIFF opens a purchase's case from planque's
// signed read of its checkout, never from the taf's words, so before a
// relay's browse_pay is decided the gateway asks planque for that read: the
// same tool, with {url, ref, checkout_describe} and the gateway's own header
// CheckoutDescribeHeader naming the pay's operation (a taf can't set it),
// decided by KIFF on its own as "<call>:describe" and sent under its own
// permit. planque answers from the
// checkout it kept at browse_checkout, signed as planque/checkout/v1,
// starting no browser and sending nothing to the site; the pay's decision
// carries the block (kiffapi.Proposal.BrowserBlock). Only with purchases on
// (Gateway.Purchases).

// CheckoutDescribeHeader asks planque's browse_pay to describe the checkout
// of the pay it names (the pay's operation) instead of paying.
const CheckoutDescribeHeader = "KIFF-Checkout-Describe"

// CheckoutDescribeArg carries the pay's operation in the describe's own
// arguments, under its permit. Only the gateway sets it; tafs never see it.
const CheckoutDescribeArg = "checkout_describe"

// isPay says t is planque's call that pays a checkout, by its upstream name
// as the connection server serves it for a grant ("browse_pay", or with the
// grant's mark): contract.IsBrowsePay, the one test KIFF's API reads a pay by.
func isPay(t Tool) bool { return contract.IsBrowsePay(t.UpstreamTool) }

// PurchaseArg is a pay's purchase argument, {lease, checkout, delivery,
// card_id}: built by the gateway from the case KIFF leased, never taken from
// a taf.
const PurchaseArg = "purchase"

// ReasonPayNotDescribed: a pay whose checkout couldn't be read back from
// planque, so it was refused, never decided.
const ReasonPayNotDescribed = "pay_not_described"

// ReasonPayNotRelayed: with purchases on, a pay on a connection that takes
// no permit (sealed): it can't be a purchase case, so it's refused.
const ReasonPayNotRelayed = "pay_not_relayed"

// ReasonPurchasesOff: a pay on an account purchases aren't on for, refused
// before it's decided: with no case and no describe, no amount is read and
// planque pays nothing (a test purchase, 20 Dec: such a pay was held with
// no amount, approved, and refused only by planque).
const ReasonPurchasesOff = "purchases_off"

// ReasonPayNameUnread: a connection whose upstream name looks like the
// browser's pay (contract.LooksBrowsePay) but isn't one KIFF reads as a pay:
// refused before it's decided, never held as a plain money call.
const ReasonPayNameUnread = "pay_name_unread"

// ReasonPayNoCase: a described pay KIFF allowed with no purchase case, never
// sent: a pay is a purchase case or nothing.
const ReasonPayNoCase = "pay_no_case"

// ReasonPurchaseNotExecuted: an approved purchase whose execution stopped
// before its pay was sent (no lease, card or pay permit): nothing was paid.
const ReasonPurchaseNotExecuted = "purchase_not_executed"

// purchases says purchases are on for the calling account: Purchases, and
// the account among PurchaseTenants when that's set.
func (a *agent) purchases() bool {
	return a.g.Purchases && (len(a.g.PurchaseTenants) == 0 || a.g.PurchaseTenants[a.me.TenantID])
}

// describesPay says t's call is a relay's pay the gateway describes first:
// purchases are on for the calling account.
func (a *agent) describesPay(t Tool) bool {
	return a.purchases() && isPay(t) && t.needsPermit()
}

// readLater are planque's codes for a checkout it couldn't read just now: its browser is at work, or away. Nothing was read, so
// nothing is known of the checkout, and the same read can go through a moment later.
var readLater = []string{"browser_busy", "browser_unavailable"}

// describePay gets planque's signed checkout block for the pay in, or why it
// can't be had: then the pay is refused, and nothing is decided or bought.
// later says the read itself didn't go through, so nothing is known against
// the pay: one its owner was asked about waits on (heldPayBlock).
func (a *agent) describePay(ctx context.Context, t Tool, in invocation.Invocation, n int) (block json.RawMessage, why string, later bool) {
	var args struct {
		URL string `json:"url"`
		Ref string `json:"ref"`
	}
	if json.Unmarshal(in.Arguments, &args) != nil || args.URL == "" || args.Ref == "" {
		return nil, "a pay names its checkout's page and the control it clicks", false
	}
	// The describe is a call to planque like the pay's own forward: it carries the relay's transport credential, read
	// the same way (none in verify mode), or planque refuses it at its door and no pay can ever be described.
	credential := ""
	if a.g.Credentials != nil && t.Mode != ModeVerify {
		c, err := a.g.Credentials.Credential(ctx, a.me.TenantID, t.Name)
		if err != nil {
			return nil, whyCredentialUnreadable, false
		}
		credential = c
	}
	id := contract.DescribeID(in.Key, n)
	// checkout_describe binds the describe in its permit: planque's describe
	// requires it equal to the header, and a planque without one refuses it
	// as an argument it doesn't know, so a describe is never run as a pay.
	ask := map[string]any{"url": args.URL, "ref": args.Ref, CheckoutDescribeArg: in.Key}
	if t.IdempotencyArg != "" {
		ask[t.IdempotencyArg] = id
	}
	body, _ := json.Marshal(ask)
	params, err := t.params(map[string]any{"url": args.URL, "ref": args.Ref})
	if err != nil {
		return nil, "the checkout couldn't be asked for", false
	}
	// A read of planque's kept checkout: it acts on nothing, so it's decided
	// as a read, never as the pay's money (which would ask the owner for a
	// call that buys nothing). Safe only because the argument above makes a
	// planque that can't describe refuse it.
	params[ClassParam] = string(ClassRead)
	delete(params, ClassArgsParam)
	delete(params, OwnerAskParam)
	if err := a.g.API.RequestToolCall(ctx, a.key, Domain, id, a.me.AgentID, a.g.now()); err != nil {
		return nil, "KIFF couldn't record the read of the checkout", true
	}
	p := kiffapi.Proposal{ID: id, Domain: Domain, EntityID: id, EntityType: "ToolCall", ActionName: t.Name, ActorID: a.me.AgentID,
		Parameters: params, TrialDraft: a.trialDraft, RunGrant: a.runGrant, AgentRun: a.agentRun,
		Permit: &kiffapi.PermitRequest{Audience: t.Audience, Tool: t.UpstreamTool, Arguments: body}}
	d, err := a.g.API.Decide(ctx, a.key, p)
	if err != nil {
		return nil, "KIFF couldn't decide the read of the checkout", true
	}
	if d.Outcome != "allowed" || d.Permit == "" {
		return nil, "the read of the checkout isn't allowed now (" + d.Outcome + ")", false
	}
	timeout := a.g.ForwardTimeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	fctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	fctx = mcp.WithCallHeader(fctx, PermitHeader, d.Permit)
	fctx = mcp.WithCallHeader(fctx, CheckoutDescribeHeader, in.Key)
	res, err := a.g.Forward.CallTool(forControl(fctx, t), t.UpstreamURL, credential, t.UpstreamTool, body)
	if err != nil {
		if a.g.Logger != nil {
			// The error may echo what was sent: logged, like the forward's, with the credential redacted.
			a.g.Logger.WarnContext(ctx, "gateway: a pay's checkout wasn't read back", slog.String("invocation", in.Key), slog.String("err", firstLine(secret.Redact(err.Error(), credential, a.g.ControlTransport))))
		}
		return nil, "planque couldn't give the checkout it read", true
	}
	var out struct {
		IsError    bool `json:"isError"`
		Structured struct {
			Block json.RawMessage `json:"browser_block"`
			Code  string          `json:"code"`
		} `json:"structuredContent"`
	}
	if json.Unmarshal(res, &out) != nil || out.IsError || len(out.Structured.Block) == 0 || len(out.Structured.Block) > maxBrowserBlock {
		why := "planque couldn't give the checkout it read"
		if out.Structured.Code != "" && codeShape(out.Structured.Code) {
			why += " (" + out.Structured.Code + ")"
		}
		return nil, why, slices.Contains(readLater, out.Structured.Code)
	}
	return out.Structured.Block, "", false
}

// payNotDescribed refuses a pay whose checkout couldn't be read back.
func (a *agent) payNotDescribed(ctx context.Context, in invocation.Invocation, from []invocation.State, why string) (json.RawMessage, error) {
	if why == whyCredentialUnreadable {
		// As the forward says it: the owner tests the connection, and the taf can't fix it by reading again.
		return a.finish(ctx, in.Key, from, invocation.StateFailed, invocation.Update{
			Message: "The tool's stored credential could not be read, so the call was not sent. The account owner should test the connection.",
			Reasons: []string{ReasonCredentialUnreadable},
		}, nil)
	}
	return a.finish(ctx, in.Key, from, invocation.StateRefused, invocation.Update{
		Message: "Not sent: KIFF buys only what planque read at the checkout, and " + why + ". Nothing was bought; read the checkout again (browse_checkout), then pay.",
		Reasons: []string{ReasonPayNotDescribed},
	}, nil)
}

// whyCredentialUnreadable is describePay's answer when the relay's credential can't be read: the pay ends as a
// forward does then, never as a checkout to read again.
const whyCredentialUnreadable = "the tool's stored credential could not be read"

// The pins a pay described by a v2 checkout block carries in its permit:
// the block's total in minor units, as a decimal string, and its currency.
// apps/api opens the purchase only when they are its case's, and the relay
// pays only when the page shows them, so the amount paid is the amount
// released, never the relay's own later read.
const (
	PinCheckoutTotal    = "checkout_total_minor"
	PinCheckoutCurrency = "checkout_currency"
)

// checkoutPins reads the two pins from a signed v2 block as it travels
// ({block, sig}); none from a v1 block, or one that isn't readable. apps/api
// checks the signature and that they match: these are only carried here.
func checkoutPins(signed json.RawMessage) []VendorPin {
	var s struct {
		Block struct {
			V          string `json:"v"`
			TotalMinor *int64 `json:"total_minor"`
			Currency   string `json:"currency"`
		} `json:"block"`
	}
	if json.Unmarshal(signed, &s) != nil || s.Block.V != "planque/checkout/v2" || s.Block.TotalMinor == nil || s.Block.Currency == "" {
		return nil
	}
	return []VendorPin{{Path: PinCheckoutTotal, Value: strconv.FormatInt(*s.Block.TotalMinor, 10)}, {Path: PinCheckoutCurrency, Value: s.Block.Currency}}
}

// heldPayAnswered answers a held pay's retry, its checkout's read run out, from its hold alone, where that is all there is to
// say: its owner said no, which
// ends it in the no's words, or hasn't answered yet, so it waits on. Neither needs the checkout, and a read of it that fails would
// end a pay its owner is still being asked about, or tell a no as a read that went wrong. done is false for a yes, for a hold
// that ended another way, and where KIFF's answer can't be read: the pay is then decided again, as any held call.
func (a *agent) heldPayAnswered(ctx context.Context, in invocation.Invocation) (out json.RawMessage, done bool, err error) {
	if in.ExceptionID == "" {
		return nil, false, nil
	}
	holds, err := a.g.API.Holds(ctx, a.key, []string{in.ExceptionID})
	if err != nil || len(holds) != 1 || holds[0].ExceptionID != in.ExceptionID {
		return nil, false, nil
	}
	switch h := holds[0]; h.Status {
	case "held":
		return a.heldResult(ctx, in), true, nil
	case "rejected-":
		msg := "the card's owner rejected this action; nothing was authorized"
		if h.NextStep != "" {
			msg += "; the owner chose the next step " + h.NextStep
		}
		if h.Note != "" {
			msg += "; the owner's note: " + strconv.Quote(h.Note)
		}
		reasons := []string{reasonOwnerRejected}
		out, err = a.finish(ctx, in.Key, []invocation.State{invocation.StateHeld}, invocation.StateRefused, invocation.Update{
			Message: refusalMessage("blocked", reasons, msg), Reasons: reasons}, nil)
		return out, true, err
	}
	return nil, false, nil
}

// reasonOwnerRejected is apps/api's reason for a call its owner refused.
const reasonOwnerRejected = "mandate_owner_rejected"

// heldPayBlock is the checkout block a held pay is decided again with: the
// one kept on the call while it holds, else a fresh describe, kept in its
// place; or why there's none.
func (a *agent) heldPayBlock(ctx context.Context, t Tool, in invocation.Invocation) (block json.RawMessage, why string, later bool) {
	now := a.g.now()
	if len(in.CheckoutBlock) > 0 && !blockExpired(in.CheckoutBlock, now) {
		return in.CheckoutBlock, "", false
	}
	n, err := a.g.Store.NextDescribe(ctx, in.Key)
	if errors.Is(err, invocation.ErrDescribesSpent) {
		return nil, "the checkout was read back for this pay as many times as it can be", false
	}
	if err != nil {
		return nil, "KIFF couldn't count the read of the checkout for this pay", true
	}
	if block, why, later = a.describePay(ctx, t, in, n); why != "" {
		return nil, why, later
	}
	if err := a.g.Store.KeepCheckoutBlock(ctx, in.Key, block); err != nil {
		return nil, "KIFF couldn't keep the checkout's read for this pay", true
	}
	return block, "", false
}

// payReadLater answers a held pay whose checkout couldn't be read just now: it stays held, with its owner's yes unused.
func payReadLater(in invocation.Invocation, why string) json.RawMessage {
	return kiffResult("Not sent yet: "+why+" just now. Nothing was bought, and what the owner answered still stands, so never ask them again. "+
		"Retry the same call in a few minutes (same "+OperationArg+").", callOf(in))
}

// blockExpired says a signed block ({block, sig}) no longer holds at now: past
// its expires (v2), or 15 minutes after its read (v1). One that can't be read
// has expired.
func blockExpired(signed json.RawMessage, now time.Time) bool {
	var s struct {
		Block struct {
			ReadAt  time.Time  `json:"read_at"`
			Expires *time.Time `json:"expires"`
		} `json:"block"`
	}
	if json.Unmarshal(signed, &s) != nil || s.Block.ReadAt.IsZero() {
		return true
	}
	until := s.Block.ReadAt.Add(15 * time.Minute)
	if s.Block.Expires != nil {
		until = *s.Block.Expires
	}
	return !now.Before(until)
}
