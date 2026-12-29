package handlers

import (
	"maps"
	"time"

	"context"
	"encoding/json"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"

	"github.com/kiff/cloud/contract"
)

// GatewayClassParam is the parameter the gateway tells KIFF a call's class in
// (K4, gateway.ClassParam): read, write, irreversible, delete or money. The
// gateway sets it from the tool, over anything the agent sent, and only the
// gateway's domain reads it; it is taken out before the call is recorded,
// as the owner ask is. GatewayClassArgsParam carries the call's values for
// the arguments an opening can name.
//
// GatewayClassByParam says "unknown" when only the universal classes'
// "unknown is closed" made the call irreversible (gateway.ClassByParam): it
// keeps that class unless the gateway's floor is a read, and a lower kind
// the person signed never runs it free (classInto). A Card opens it by name,
// as any class: nothing is carried over.
//
// GatewayClassReviewedParam is true when an irreversible call's class rests
// on review (gateway.ClassReviewedParam): its app's reviewed table, or the
// platform's own tools on its control host. Only then may a Card's count
// answer it; any other irreversible call (a rule's verb, or "unknown is
// closed", on a route no one reviewed) may be money moved under another
// verb, and asks its owner each time.
const (
	GatewayClassParam         = contract.ParamClass
	GatewayClassArgsParam     = contract.ParamClassArgs
	GatewayClassByParam       = contract.ParamClassBy
	GatewayClassReviewedParam = contract.ParamClassReviewed
	// GatewayClassFloorParam is the lowest class a Card's signed kind may
	// give the call, as the gateway read its tables for it
	// (gateway.ClassFloorParam).
	GatewayClassFloorParam = contract.ParamClassFloor
	// GatewayCaseReadParam is true on a refund case's own read
	// (gateway.CaseReadParam): KIFF reads the charge for a refund it then
	// decides, and the answer never reaches the agent. Read only from a call
	// whose body KIFF verified as the gateway's own, like the class: an
	// agent sending it on its own key is never decided as one
	// (mandate.Request.CaseRead).
	GatewayCaseReadParam = contract.ParamCaseRead
	// GatewayClassWordsParam is true when the agents runtime's marks that a
	// typed value is the person's own words alone lowered the call's class
	// (gateway.ClassWordsParam). Such a call is decided only on a run grant
	// KIFF checked (evaluate): with none, or one KIFF can't check, it is
	// refused.
	GatewayClassWordsParam = contract.ParamClassWords
	// GatewayEachCallWhyParam says why a call that asks every call asks
	// (gateway.EachCallWhyParam): a read whose answer hands out access, or
	// a browser call carrying a value from the person's records. It words
	// the owner's hold and the agent's line (withEachCallWhy) and takes no
	// part in the decision or in what a yes binds.
	GatewayEachCallWhyParam = contract.ParamEachCallWhy
	// GatewayAmountArgParam names the argument the call carries its money
	// amount under (gateway.AmountArgParam): a money call's sums bound it
	// only on that argument (mandate.Request.AmountArg).
	GatewayAmountArgParam = contract.ParamAmountArg
	// GatewayAmountCurrencyParam is the currency that amount is in.
	GatewayAmountCurrencyParam = contract.ParamAmountCurrency
	// GatewayRecipientCheckedParam and GatewayRecipientWroteAtParam are the
	// gateway's read of who a send reaches (mandate.Request.RecipientChecked),
	// taken only from a call whose body KIFF verified as the gateway's own.
	GatewayRecipientCheckedParam = contract.ParamRecipientChecked
	GatewayRecipientWroteAtParam = contract.ParamRecipientWroteAt
	// GatewayReachesUnboundParam marks a call that can reach
	// someone with nothing binding who (mandate.Request.ReachesUnbound).
	GatewayReachesUnboundParam = contract.ParamReachesUnbound
	GatewayReachesByParam      = contract.ParamReachesBy
	// GatewaySaidOfParam is there where the owner's own word may decide the call: the digest of the tool it has to be of.
	GatewaySaidOfParam = contract.ParamSaidOf
	// GatewayClassWasParam are the classes the call's tool had before (contract.ClassSpan).
	GatewayClassWasParam = contract.ParamClassWas
	// GatewayPlainSinceParam is since when KIFF can tell the call is a plain change (contract.ParamPlainSince).
	GatewayPlainSinceParam = contract.ParamPlainSince
	// GatewayReachesOnlyParam is who a mail goes to where its connection fixes it (mandate.Request.ReachesOnly).
	GatewayReachesOnlyParam = contract.ParamReachesOnly
	// GatewayOwnListParam marks a call on the calling taf's own list, which
	// needs no Card (ownListCall).
	GatewayOwnListParam = contract.ParamOwnList

	// GatewayToBuyParam marks a browser's call that does no more than a
	// purchase needs, with each text it types (callClass.toBuy).
	GatewayToBuyParam = contract.ParamToBuy
	// GatewayToBuySaysParam is in its place where the call also sends numbers that its form's mark alone says
	// (callClass.says).
	GatewayToBuySaysParam = contract.ParamToBuySays
	// GatewayToBuyAtParam is beside either where the call types or sends something of its person's: the site it happens on
	// (contract.ParamToBuyAt).
	GatewayToBuyAtParam = contract.ParamToBuyAt
	// GatewayFormToParam and GatewayFormFromParam are the site a page's form is sent to and the page's own, where they
	// differ: they word the hold (mandate.Request.FormTo) and take no part in the decision.
	GatewayFormToParam   = contract.ParamFormTo
	GatewayFormFromParam = contract.ParamFormFrom
	// GatewayFigureArgParam and GatewayFigureCurrencyParam are the argument of the call that's money, on a call no Card counts by
	// it, and its currency: they word the hold (mandate.Request.FigureArg) and take no part in the decision.
	GatewayFigureArgParam      = contract.ParamFigureArg
	GatewayFigureCurrencyParam = contract.ParamFigureCurrency
	GatewayFigurePlacesParam   = contract.ParamFigurePlaces
)

// The values of GatewayEachCallWhyParam KIFF words; any other reads as none.
const (
	eachCallWhyHandsOutRead = "hands_out_read"
	eachCallWhyHandOver     = "hand_over"
	eachCallWhyRecords      = "records"
	// eachCallWhyHandsOut: its answer hands out access, and whether the call only
	// looks isn't known. It words nothing: only the permit's does reads it.
	eachCallWhyHandsOut = "hands_out"
	// eachCallWhyPlain: a change that reaches nobody by what it sends, which
	// doesn't ask for what comes back. It words nothing: the permit's does reads it.
	eachCallWhyPlain = "plain"
)

// callClass is a call's class as the gateway sent it.
type callClass struct {
	class    string
	args     map[string]string
	by       string
	reviewed bool
	floor    string
	// caseRead: a refund case's own read (GatewayCaseReadParam).
	caseRead bool
	// words: the person's own words lowered the class
	// (GatewayClassWordsParam).
	words bool
	// eachCallWhy: why the call asks every call (GatewayEachCallWhyParam),
	// one of its three values, or "".
	eachCallWhy string
	// amountArg: the argument the call's amount is under
	// (GatewayAmountArgParam), or "".
	amountArg string
	// recipientChecked and recipientWroteAt: the gateway's recipient read.
	recipientChecked bool
	recipientWroteAt time.Time
	reachesUnbound   bool
	reachesBy        string
	// saidOf: the digest the owner's word has to be of (GatewaySaidOfParam), or "".
	saidOf string
	// was: the classes its tool had before (GatewayClassWasParam), or none.
	was []contract.ClassSpan
	// plainSince: since when KIFF can tell the call is a plain change (GatewayPlainSinceParam); zero where it always could.
	plainSince time.Time
	// reachesOnly: the addresses the call reaches alone (GatewayReachesOnlyParam), or none.
	reachesOnly []string
	// amountUnit is the currency the call's amount is in
	// (GatewayAmountCurrencyParam), or "".
	amountUnit string
	ownList    bool
	// toBuy: the call does no more than a purchase needs, and types texts
	// (GatewayToBuyParam): the Card that buys says whether it goes under its yes.
	toBuy bool
	texts []string
	// says: it also sends numbers that no field shows and no step types (GatewayToBuySaysParam).
	says bool
	// buyAt: the site where it types or sends something of its person's (GatewayToBuyAtParam); "" where it does neither.
	buyAt string
	// formTo and formFrom: the site a page's form is sent to and the page's
	// own (GatewayFormToParam), or both "".
	formTo, formFrom string
	// figureArg and figureCurrency: the argument that's money, and its
	// currency (GatewayFigureArgParam), or both "".
	figureArg, figureCurrency, figurePlaces string
}

// takeClass takes the class parameters out of a gateway call's parameters,
// leaving the caller's map as it was, and says the call's class: only in
// the gateway's domain, and only for a call whose body KIFF verified as the
// gateway's own (withGatewaySigned). Anywhere else they're taken out and
// read as nothing, so a call is never counted as reviewed on a path that
// skipped the gateway's signature.
//
// It's the last to take any, so a name of the gateway's that's still there is
// one this api doesn't know yet: a deploy changes the gateway first, and a way
// back the api first. That one is set aside too, and the call is decided as it
// was before the gateway said it. Left in, it would be a parameter that no
// permit signs and no tool has, and every call that carries it is refused.
func takeClass(ctx context.Context, spec domain.Spec, prop kiffproposal.ActionProposal) (callClass, kiffproposal.ActionProposal) {
	c, okClass := prop.Parameters[GatewayClassParam]
	a, okArgs := prop.Parameters[GatewayClassArgsParam]
	by, okBy := prop.Parameters[GatewayClassByParam]
	reviewed, okReviewed := prop.Parameters[GatewayClassReviewedParam]
	floor, okFloor := prop.Parameters[GatewayClassFloorParam]
	caseRead, okCaseRead := prop.Parameters[GatewayCaseReadParam]
	words, okWords := prop.Parameters[GatewayClassWordsParam]
	why, okWhy := prop.Parameters[GatewayEachCallWhyParam]
	amountArg, okAmount := prop.Parameters[GatewayAmountArgParam]
	amountUnit, okUnit := prop.Parameters[GatewayAmountCurrencyParam]
	recipientChecked, okRecipient := prop.Parameters[GatewayRecipientCheckedParam]
	wroteAt, okWrote := prop.Parameters[GatewayRecipientWroteAtParam]
	reaches, okReaches := prop.Parameters[GatewayReachesUnboundParam]
	reachesBy, okBy2 := prop.Parameters[GatewayReachesByParam]
	saidOf, okSaid := prop.Parameters[GatewaySaidOfParam]
	was, okWas := prop.Parameters[GatewayClassWasParam]
	plainSince, okPlain := prop.Parameters[GatewayPlainSinceParam]
	reachesOnly, okOnly := prop.Parameters[GatewayReachesOnlyParam]
	ownList, okOwn := prop.Parameters[GatewayOwnListParam]
	toBuy, okBuy := prop.Parameters[GatewayToBuyParam]
	toBuySays, okSays := prop.Parameters[GatewayToBuySaysParam]
	toBuyAt, okAt := prop.Parameters[GatewayToBuyAtParam]
	formTo, okTo := prop.Parameters[GatewayFormToParam]
	formFrom, okFrom := prop.Parameters[GatewayFormFromParam]
	figureArg, okFigure := prop.Parameters[GatewayFigureArgParam]
	figureCurrency, okFigureIn := prop.Parameters[GatewayFigureCurrencyParam]
	figurePlaces, okPlaces := prop.Parameters[GatewayFigurePlacesParam]
	if !okClass && !okArgs && !okBy && !okReviewed && !okFloor && !okCaseRead && !okWords && !okWhy && !okAmount && !okRecipient && !okWrote && !okReaches && !okBy2 && !okOnly && !okSaid && !okWas && !okPlain && !okOwn && !okUnit && !okBuy && !okSays && !okAt && !okTo && !okFrom && !okFigure && !okFigureIn && !okPlaces && !newer(ctx, spec, prop.Parameters) {
		return callClass{}, prop
	}
	params := make(map[string]any, len(prop.Parameters))
	for k, p := range prop.Parameters {
		if k != GatewayClassParam && k != GatewayClassArgsParam && k != GatewayClassByParam && k != GatewayClassReviewedParam && k != GatewayClassFloorParam && k != GatewayCaseReadParam && k != GatewayClassWordsParam &&
			k != GatewayEachCallWhyParam && k != GatewayAmountArgParam && k != GatewayRecipientCheckedParam && k != GatewayRecipientWroteAtParam && k != GatewayReachesUnboundParam && k != GatewayReachesByParam && k != GatewayReachesOnlyParam && k != GatewayOwnListParam && k != GatewayAmountCurrencyParam && k != GatewayToBuyParam && k != GatewayToBuySaysParam && k != GatewayToBuyAtParam &&
			k != GatewaySaidOfParam && k != GatewayClassWasParam && k != GatewayPlainSinceParam && k != GatewayFormToParam && k != GatewayFormFromParam && k != GatewayFigureArgParam && k != GatewayFigureCurrencyParam && k != GatewayFigurePlacesParam {
			params[k] = p
		}
	}
	prop.Parameters = params
	if spec.Domain != gatewayDomain || !gatewaySignedFrom(ctx) {
		return callClass{}, prop
	}
	maps.DeleteFunc(params, func(name string, _ any) bool { return contract.ReservedArg(name) })
	out := callClass{}
	out.class, _ = c.(string)
	out.by, _ = by.(string)
	out.reviewed, _ = reviewed.(bool)
	out.floor, _ = floor.(string)
	out.caseRead, _ = caseRead.(bool)
	out.words, _ = words.(bool)
	out.amountArg, _ = amountArg.(string)
	out.recipientChecked, _ = recipientChecked.(bool)
	out.reachesUnbound, _ = reaches.(bool)
	out.reachesBy, _ = reachesBy.(string)
	out.saidOf, _ = saidOf.(string)
	out.was = spansOf(was)
	if only, ok := textsOf(reachesOnly); ok && contract.ReachesFault(only) == "" {
		out.reachesOnly = only
	}
	out.amountUnit, _ = amountUnit.(string)
	out.ownList, _ = ownList.(bool)
	if out.texts, out.toBuy = textsOf(toBuy); okSays {
		out.texts, out.toBuy = textsOf(toBuySays)
		out.says = true
	}
	if okPlain {
		// A date that can't be read is one nobody signed after: the call asks on every Card.
		at, _ := plainSince.(string)
		if out.plainSince, _ = time.Parse(time.RFC3339Nano, at); out.plainSince.IsZero() {
			out.plainSince = time.Unix(1<<40, 0)
		}
	}
	out.buyAt, _ = toBuyAt.(string)
	out.formTo, _ = formTo.(string)
	out.formFrom, _ = formFrom.(string)
	out.figureArg, _ = figureArg.(string)
	out.figureCurrency, _ = figureCurrency.(string)
	out.figurePlaces, _ = figurePlaces.(string)
	if w, _ := wroteAt.(string); out.recipientChecked && w != "" {
		// An answer KIFF can't read is "never wrote in".
		out.recipientWroteAt, _ = time.Parse(time.RFC3339, w)
	}
	if w, _ := why.(string); w == eachCallWhyHandsOutRead || w == eachCallWhyRecords || w == eachCallWhyHandsOut || w == eachCallWhyHandOver || w == eachCallWhyPlain {
		out.eachCallWhy = w
	}
	if m, ok := a.(map[string]any); ok {
		out.args = map[string]string{}
		for k, v := range m {
			if s, ok := v.(string); ok {
				out.args[k] = s
			}
		}
	}
	return out, prop
}

// newer says whether params hold a name of the gateway's own that nobody here took: only in the gateway's domain, on a call whose body
// KIFF verified as the gateway's.
func newer(ctx context.Context, spec domain.Spec, params map[string]any) bool {
	if spec.Domain != gatewayDomain || !gatewaySignedFrom(ctx) {
		return false
	}
	for name := range params {
		if contract.ReservedArg(name) {
			return true
		}
	}
	return false
}

// spansOf is v, as it came in a call's JSON, as a tool's earlier classes: none where it can't be read as that, whole.
func spansOf(v any) []contract.ClassSpan {
	if v == nil {
		return nil
	}
	var out []contract.ClassSpan
	if b, err := json.Marshal(v); err != nil || json.Unmarshal(b, &out) != nil {
		return nil
	}
	return contract.ReadClassSpans(out)
}

// textsOf is v as a list of texts, and whether it's one: a value of another shape, or with anything else in it, isn't.
func textsOf(v any) ([]string, bool) {
	list, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(list))
	for _, x := range list {
		s, ok := x.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

// buyReader reads whether a call goes under a purchase its Card's owner signed (mandate.Authorizer.ToBuy).
type buyReader interface {
	ToBuy(ctx context.Context, tenantID string, req mandate.Request, texts []string, says bool, at string) (goes, held bool, err error)
}

// elsewhereReader reads whether a call asks for the address alone (mandate.Authorizer.AddressElsewhere).
type elsewhereReader interface {
	AddressElsewhere(ctx context.Context, tenantID string, req mandate.Request, texts []string, at string) (elsewhere, named bool)
}

// stepReader reads whether a step on a page goes, or asks, on a Card that opens the search alone (mandate.Authorizer.PageStep).
type stepReader interface {
	PageStep(ctx context.Context, tenantID string, req mandate.Request) (goes, held bool, err error)
}

// kindReader reads the owner's signed kinds over the Cards covering a call
// (mandate.Authorizer.KindClass).
type kindReader interface {
	KindClass(ctx context.Context, tenantID string, req mandate.Request) (string, error)
}

type classKey struct{}

type purchaseDecidedKey struct{}

// withPurchaseDecided marks a call as a purchase's card whose case KIFF
// approved and is executing (permitGate checked it).
func withPurchaseDecided(ctx context.Context) context.Context {
	return context.WithValue(ctx, purchaseDecidedKey{}, true)
}

func purchaseDecided(ctx context.Context) bool {
	v, _ := ctx.Value(purchaseDecidedKey{}).(bool)
	return v
}

// does is what the call does, for its permit. A read connected to hand its links
// over (eachCallWhyHandOver) says so: each of its calls asks, in words that say
// the links go to the agent, so a permit for it is its person's yes to that. KIFF
// decides two kinds of look as strictly as a change, and they still only look: a
// read whose answer hands out access (eachCallWhyHandsOutRead), and a tool nobody
// reviewed that its vendor marks read-only (gateway.Tool.PersonMaySayRead). ""
// where KIFF doesn't know: a call the gateway didn't class, a tool nobody
// reviewed and nothing marks, whose name proves nothing either way, or one that
// hands out access and isn't marked a read. A write the gateway says reaches nobody
// by what it sends (eachCallWhyPlain) says so, and its answer is then held as a
// look's is.
func (c callClass) does() string {
	switch {
	case c.class == "":
		return ""
	case c.eachCallWhy == eachCallWhyHandOver:
		return contract.DoesHandOver
	case c.class == mandate.ClassWrite && c.eachCallWhy == eachCallWhyPlain:
		return contract.DoesPlain
	case c.class == mandate.ClassRead, c.eachCallWhy == eachCallWhyHandsOutRead,
		c.by == mandate.ClassByUnknown && !c.reviewed && c.floor == mandate.ClassRead,
		c.by == mandate.ClassByName && !c.reviewed:
		return contract.DoesLook
	case c.by == mandate.ClassByUnproved, c.by == mandate.ClassByUnknown, c.eachCallWhy == eachCallWhyHandsOut:
		return ""
	}
	return contract.DoesChange
}

func withClass(ctx context.Context, c callClass) context.Context {
	return context.WithValue(ctx, classKey{}, c)
}

func classFrom(ctx context.Context) callClass {
	c, _ := ctx.Value(classKey{}).(callClass)
	return c
}

// classInto sets K4 on req, for every account: the call's class and its
// argument values. The Card is the rule. A money call asks its owner unless
// every covering Card opened money and bounds it, a per-action limit on its
// amount and a total: then it runs within them, as the owner signed, and
// outside them it is held or refused as the Card says (mandate.BoundedMoney).
// An irreversible call (a send, a finalised document) asks too, unless its
// class rests on review (GatewayClassReviewedParam) and every covering Card
// opened it and holds a count: then it runs within that count, as the owner
// chose (mandate.CardsAnswer). So does a write no review proves, raised to
// irreversible so a Card must open it by its tool (mandate.ClassByUnproved).
// Any other irreversible call no one reviewed always asks: it may move money
// under a verb no rule knows. A kind that can't be read keeps every ask. An
// ask the gateway sent for the tool (a key KIFF holds, a link it hands out,
// the owner's profile, a refund's own case) is never the Cards' to answer. Every irreversible call no review classed asks
// with words.OwnerAskUnknownMoney, so its hold can say so; money and a
// reviewed call ask with words.OwnerAskEachCall. A call the gateway sent no
// class for is a write: never a read by default.
func (h *ProposalsHandler) classInto(ctx context.Context, tenant string, req *mandate.Request) {
	c := classFrom(ctx)
	req.K4, req.Class, req.ClassArgs, req.AmountArg, req.AmountUnit = true, c.class, c.args, c.amountArg, c.amountUnit
	req.RecipientChecked, req.RecipientWroteAt = c.recipientChecked, c.recipientWroteAt
	req.ReachesUnbound, req.ReachesBy = c.reachesUnbound, c.reachesBy
	req.ClassWas, req.PlainSince = c.was, c.plainSince
	if req.Class == "" {
		req.Class = "write"
	}
	// The gateway's floor, never below the class for money or a reviewed
	// call: those are never the person's to lower, whatever floor arrived.
	// One no verb known made irreversible keeps its class too, unless the
	// gateway's floor is a read (gateway.Tool.PersonMaySayRead): its vendor
	// marks it read-only, so the person may say it only reads.
	req.ClassFloor = c.floor
	if req.Class == mandate.ClassMoney || c.reviewed || (c.by == mandate.ClassByUnknown && c.floor != mandate.ClassRead) {
		req.ClassFloor = req.Class
	}
	req.RecordLeaves = req.Class == mandate.ClassIrreversible && !c.reviewed && c.by == mandate.ClassByRecord
	// Their whole word on the tool counts where nothing but its name held it, and never for money or where review spoke.
	// So does a look by its app's own mark that a word in its name held.
	if req.Class == mandate.ClassIrreversible && !c.reviewed && (c.by == mandate.ClassByUnknown || c.by == mandate.ClassByUnproved || c.by == mandate.ClassByName) {
		req.SaidOf = c.saidOf
	}
	// The owner's signed kinds (Grant.Kind): the strictest over the Cards
	// covering the call, each floored at what the gateway read now. A kind
	// that can't be read is never a lower class: the call is decided as at
	// least irreversible, asked each time.
	byKind, unread := false, false
	if kr, ok := h.mandates.(kindReader); ok {
		k, err := kr.KindClass(ctx, tenant, *req)
		switch {
		case err != nil:
			unread = true
			if mandate.ClassRank(req.Class) < mandate.ClassRank(mandate.ClassIrreversible) {
				req.Class, byKind = mandate.ClassIrreversible, true
			}
		case c.by == mandate.ClassByUnknown && req.SaidOf == "" && mandate.ClassRank(k) < mandate.ClassRank(req.Class):
			// The person said it only reads (or signed any kind below): it
			// stays irreversible, and only every covering Card that opened it
			// and holds a count answers it, within that count. With no count
			// it asks each call: never a read that runs free and unlimited.
			byKind = true
		case k != req.Class:
			// Lowered to a write by the person alone: what it does is said, and
			// who sees it isn't (mandate.Request.ReachUnsaid).
			req.ReachUnsaid = k == mandate.ClassWrite && mandate.ClassRank(k) < mandate.ClassRank(req.Class)
			req.Class, byKind = k, true
		}
	}
	// What a purchase needs on the shop's pages goes under the yes to the purchase: a change like any other, that asks nobody
	// again. A text it types that isn't of the signed address asks, the job's own words included: a page's next submit could
	// send them. An ask its own tool makes stays (Request.OwnerAsk), but for one: a value out of the person's records asks since
	// it leaves them, and here each text typed is a line of the address they signed for this purchase, or a quantity. Where the
	// Cards can't be read it isn't a yes.
	records := req.OwnerAsk == words.OwnerAskEachCall && c.eachCallWhy == eachCallWhyRecords
	if br, ok := h.mandates.(buyReader); ok && c.toBuy && !unread && (req.Class == mandate.ClassIrreversible || len(c.texts) > 0) {
		goes, held, err := br.ToBuy(ctx, tenant, *req, c.texts, c.says, c.buyAt)
		recordToBuy(ctx, err == nil && goes)
		switch {
		case err == nil && goes:
			req.Class, req.ClassFloor = mandate.ClassWrite, mandate.ClassWrite
			req.ReachesUnbound, req.ReachesBy = false, ""
			if records {
				req.OwnerAsk, req.OwnerAskWhy = "", ""
			}
		case err != nil || held:
			if er, ok := h.mandates.(elsewhereReader); ok && err == nil && c.buyAt != "" {
				if elsewhere, named := er.AddressElsewhere(ctx, tenant, *req, c.texts, c.buyAt); elsewhere {
					req.AddressTo, req.AddressNamed = c.buyAt, named
				}
			}
			req.Class, req.ClassFloor = mandate.ClassIrreversible, mandate.ClassIrreversible
			c.by, c.reviewed, byKind = mandate.ClassByUnknown, false, false // no count answers it
		}
	}
	// On a Card that lets a search on a page go by itself, a search and a scroll go, and every other step asks, one that sends
	// nothing among them: that's what its owner read. KIFF knows no class of a page tool, so the step's says it. An ask its own
	// tool makes stays (Request.OwnerAsk). Where the Cards can't be read, it asks.
	if sr, ok := h.mandates.(stepReader); ok {
		goes, held, err := sr.PageStep(ctx, tenant, *req)
		switch {
		case err == nil && goes && !unread:
			req.Class, req.ClassFloor = mandate.ClassWrite, mandate.ClassWrite
			req.ReachesUnbound, req.ReachesBy = false, ""
		case err != nil || held:
			req.Class, req.ClassFloor = mandate.ClassIrreversible, mandate.ClassIrreversible
			c.by, c.reviewed, byKind = mandate.ClassByUnknown, false, false // no count answers it
		}
	}
	// A purchase's card was decided with its case (the owner's fingerprint,
	// or KIFF within the Card's limits), who it pays included: never asked a
	// second time.
	if purchaseDecided(ctx) {
		req.ReachesUnbound, req.ReachesBy = false, ""
	}
	if (req.Class == mandate.ClassMoney || req.Class == mandate.ClassIrreversible) && req.OwnerAsk == "" && !purchaseDecided(ctx) {
		code := words.OwnerAskEachCall
		if req.Class == mandate.ClassIrreversible && !c.reviewed && !byKind {
			code = words.OwnerAskUnknownMoney
		}
		req.OwnerAsk = code
		// KIFF's English line, for the agent and a trial's words: each_call's,
		// whatever the code. Whether an amount was read isn't known here, and
		// with one, "KIFF can't tell whether it moves money" isn't true; the
		// hold says it to its owner only with none (heldReason).
		req.OwnerAskWhy = ownerAskLine(words.OwnerAskEachCall)
		// A write no review proves is closed until a Card opens it for its
		// tool, which its owner signs once at setup: such a Card's count
		// answers it, as a reviewed irreversible call's does. Money is
		// answered by the amounts its Cards bound (mandate.BoundedMoney).
		req.OwnerAskUnlessCounted = cardsMayAnswer(req.Class, c, byKind, unread)
	}
	// Beside a run's hold, the call's own ask stays (Request.OwnAsks): the
	// one its tool, refund or invoice asked with, which no count answers, or
	// else its class's, as above. On a Card set to stop it's refused as it
	// would be without the hold: the hold only ever adds an ask.
	if req.OwnerAsk == words.OwnerAskRunRecord {
		if toolOwnerAskFrom(ctx) != "" {
			*req = mandate.WithOwnAsk(*req, false)
		} else if (req.Class == mandate.ClassMoney || req.Class == mandate.ClassIrreversible) && !purchaseDecided(ctx) {
			*req = mandate.WithOwnAsk(*req, cardsMayAnswer(req.Class, c, byKind, unread))
		}
	}
}

// cardsMayAnswer says whether a call of class asks its owner only until its
// Cards answer it (mandate.Request.OwnerAskUnlessCounted): money, whose
// Cards bound its amount; or an irreversible call whose class rests on
// review, on a write no review proves, or on the owner's signed kind. Never
// when the kind couldn't be read.
func cardsMayAnswer(class string, c callClass, byKind, unread bool) bool {
	if unread {
		return false
	}
	switch class {
	case mandate.ClassMoney:
		return true
	case mandate.ClassIrreversible:
		return c.reviewed || c.by == mandate.ClassByUnproved || byKind
	}
	return false
}

// The agent's English for a call that asks every call, by why
// (GatewayEachCallWhyParam), in place of each_call's "every call of this
// tool": a call of the same tool that hands nothing out, or carries no
// record, may not wait.
const (
	handsOutReadWhy = "this read's answer holds a link or a key that opens without signing in, so it waits for approval each time"
	handOverWhy     = "this read gives you the links and codes in its answer, so it waits for approval each time"
	recordsOutWhy   = "this call carries a value from the person's records to a site, so it waits for approval"
)

// withEachCallWhy puts why on req (Request.EachCallWhy, which words the
// owner's hold), and, where the call asks every call as each_call, the
// agent's line for it. A run's hold keeps its own line.
func withEachCallWhy(req *mandate.Request, why string) {
	if why == eachCallWhyPlain {
		return // why it doesn't ask: a hold of it is another rule's, in its words
	}
	req.EachCallWhy = why
	if req.OwnerAsk != words.OwnerAskEachCall {
		return
	}
	switch why {
	case eachCallWhyHandsOutRead:
		req.OwnerAskWhy = handsOutReadWhy
	case eachCallWhyHandOver:
		req.OwnerAskWhy = handOverWhy
	case eachCallWhyRecords:
		req.OwnerAskWhy = recordsOutWhy
	}
}
