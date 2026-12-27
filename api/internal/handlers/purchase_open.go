package handlers

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/api/internal/purchase"
	"github.com/kiff/cloud/api/internal/switches"
	"github.com/kiff/cloud/api/internal/words"
	"github.com/kiff/cloud/contract"
	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"
)

// A purchase's case, from its pay (Thune). Deciding a relay's browse_pay
// opens the purchase's case from planque's signed checkout block, which the
// gateway asks planque for (a describe) and carries on the decision: never
// from the taf's words. The Card's purchase rule then decides it: within
// its limits, KIFF decides it now, reserving its room in the same
// transaction; otherwise the call is held, and the owner's answer, signed on
// the phone over the case's purchase line, decides it. The answer carries
// the case (purchase: {case_id, version, digest}), so the card and the token
// planque then asks for bind that exact case.

// planqueCheckoutLabel is what planque signs a checkout block under, and
// planqueCheckoutLabelV2 the block that carries its own amount in minor
// units, its expiry and a nonce.
const (
	planqueCheckoutLabel   = purchase.CheckoutLabel
	planqueCheckoutLabelV2 = purchase.CheckoutLabelV2
)

// PurchaseOpener is the purchase store as a pay's decision uses it.
type PurchaseOpener interface {
	OpenOnce(ctx context.Context, c purchase.Case) (purchase.Row, error)
	Decide(ctx context.Context, tenant, caseID string, version int, digest string, d purchase.Decision) error
	Hold(ctx context.Context, tenant, caseID string, version int, exceptionID string, again bool) error
	Latest(ctx context.Context, tenant, caseID string) (purchase.Row, error)
	// OverCard says whether a case is over its Card's own limits
	// (purchase.ErrOverCard), and Refuse ends it then: no decision would let
	// it through, so it is never held for one.
	OverCard(ctx context.Context, c purchase.Case, l purchase.Limits) error
	Refuse(ctx context.Context, tenant, caseID string, version int, digest string) error
	// Alone says whether the Card would decide a case by itself: past what it
	// decides (purchase.ErrOutsideLimits) the case waits for its owner.
	Alone(ctx context.Context, c purchase.Case, l purchase.Limits) error
	KeepOpening(ctx context.Context, tenant, caseID string, version int, checkout json.RawMessage, page purchase.PayPage) error
	// UnsettledBefore is a pay with no known end for the same things at the
	// same shop, or nil.
	UnsettledBefore(ctx context.Context, c purchase.Case) (*purchase.Unsettled, error)
	// NotOrdered are the pays whose person said that they ordered nothing.
	NotOrdered(ctx context.Context, tenant string) ([]contract.SettledPay, error)
	// TakeNonce takes a v2 block's nonce for the pay op at its release;
	// another op's is purchase.ErrNonceTaken.
	TakeNonce(ctx context.Context, tenant, nonce, op string) error
}

// PurchaseRules finds the Card a pay buys under: the Card in force that
// grants agent the action with a purchase rule in currency, and its
// revision.
type PurchaseRules interface {
	PurchaseRule(ctx context.Context, tenant, agent, action, currency string) (card mandate.Mandate, revision int, rule mandate.PurchaseRule, before []string, ok bool, err error)
}

// purchaseOpening is the purchase side of a pay's decision.
type purchaseOpening struct {
	cases PurchaseOpener
	rules PurchaseRules
	// cardFill lets a case pay by card fill: only while the issuer is in
	// test mode, since a card number then reaches a worker's browser.
	cardFill bool
	// verify reports whether sig is planque's signature over block under
	// label.
	verify func(label string, block json.RawMessage, sig string) bool
	// v2Only refuses a v1 block: once planque signs v2, a pay is counted only
	// by a block that carries its own amount, expiry and nonce.
	v2Only bool
	// switches is the kill switches: with purchases switched off, no purchase
	// starts. Nil: no switches (tests, no database).
	switches *switches.Reader
	// available says whether the account may have Cards that buy (its
	// business's country, as the issuer verified it). Nil: not checked.
	available PurchaseAvailability
	// tenants are the accounts purchases are on for (purchase.Scope);
	// any other account's pay is decided as with purchases off.
	tenants purchase.Tenants
	// shops are KIFF's rows for the shops it can name the seller of
	// (purchase.ShopRows): a case's seller is its shop's row, never the page's.
	shops purchase.ShopRows
}

// WithProposalsPurchaseTenants narrows purchases to tenants (a test phase on
// one test account): every other account's pay is decided as with purchases
// off. Empty changes nothing.
func WithProposalsPurchaseTenants(tenants purchase.Tenants) ProposalsOption {
	return func(h *ProposalsHandler) {
		if h.purchaseOpening != nil {
			h.purchaseOpening.tenants = tenants
		}
	}
}

// WithProposalsPurchaseOpening turns on opening a purchase case from each
// browse_pay a relay sends (KIFF_PURCHASES). Off, a pay is decided as any
// call is.
func WithProposalsPurchaseOpening(cases PurchaseOpener, rules PurchaseRules, cardFill bool) ProposalsOption {
	return func(h *ProposalsHandler) {
		if cases != nil && rules != nil {
			h.purchaseOpening = &purchaseOpening{cases: cases, rules: rules, cardFill: cardFill, verify: verifyPlanqueCheckout, shops: purchase.DefaultShopRows()}
		}
	}
}

// WithProposalsSwitches gives purchase opening the kill switches: with
// purchases switched off (or unread), no purchase starts.
func WithProposalsSwitches(r *switches.Reader) ProposalsOption {
	return func(h *ProposalsHandler) {
		h.switches = r
		if h.purchaseOpening != nil {
			h.purchaseOpening.switches = r
		}
	}
}

// purchasesPaused says purchases are switched off, or the switches unread:
// no case's card is made and no pay is sent while they are.
func (h *ProposalsHandler) purchasesPaused(ctx context.Context) bool {
	return h.switches != nil && !h.switches.On(ctx, switches.Purchases)
}

// PurchaseAvailability says whether an account may have Cards that buy:
// purchases on for it, and its business's country one they're offered in
// (purchase.Store.Availability).
type PurchaseAvailability func(ctx context.Context, tenant string) (purchase.Availability, error)

// WithProposalsPurchaseCountry refuses a pay's purchase, before its case is
// opened, for an account Cards that buy aren't available to.
func WithProposalsPurchaseCountry(available PurchaseAvailability) ProposalsOption {
	return func(h *ProposalsHandler) {
		if h.purchaseOpening != nil {
			h.purchaseOpening.available = available
		}
	}
}

// WithProposalsCheckoutV2Only refuses a checkout block planque signed as
// v1 (KIFF_CHECKOUT_V2_ONLY): on once planque answers every describe with
// v2. Before WithProposalsPurchaseOpening, it does nothing.
func WithProposalsCheckoutV2Only(on bool) ProposalsOption {
	return func(h *ProposalsHandler) {
		if h.purchaseOpening != nil {
			h.purchaseOpening.v2Only = on
		}
	}
}

// openedCase is a pay's case as its decision goes on with it.
type openedCase struct {
	row     purchase.Row
	decided bool
	// along approves the case in the Card's own transaction, after its draw
	// (mandate.Request.Along), where the purchase terms are read: the case
	// and the Card's ledger commit together. approved says it did.
	along    func(ctx context.Context, tx mandate.CardTx, d mandate.Decision) error
	approved bool
	// lost is the call of an earlier pay for the same things whose end nobody
	// knows: this one waits, unsent, until its owner has said what became of
	// that (mandate.Request.LostBefore).
	lost string
	// again says its Card doesn't decide it because the same was bought in
	// this run already (purchase.ErrAgainInRun).
	again bool
}

// purchaseCardTx decides a case in its Card's transaction
// (purchase.Store.CardAlong).
type purchaseCardTx interface {
	CardAlong(c purchase.Case, digest string, limits purchase.Limits, approved func()) func(context.Context, mandate.CardTx, mandate.Decision) error
}

// purchaseTermsReader is an authorizer that says whether it reads a buying
// grant's rule as its Card's terms (mandate.Authorizer.ReadsPurchaseTerms).
type purchaseTermsReader interface{ PurchaseTermsRead() bool }

// purchaseRef is the case an allowed or held pay names.
type purchaseRef struct {
	CaseID  string `json:"case_id"`
	Version int    `json:"version"`
	Digest  string `json:"digest"`
}

const (
	reasonPurchaseCheckout = "purchase_checkout"
	// reasonPurchaseTotalChanged: the checkout's total isn't the one its
	// case was opened (and approved) with, so nothing is bought; a client
	// shows the new total by this code, never by the words.
	reasonPurchaseTotalChanged = "purchase_total_changed"
	reasonPurchaseNoRule       = "purchase_no_rule"
	// reasonPurchaseCountry: Cards that buy aren't available to the
	// business (purchase.Availability): its country, or none known yet.
	reasonPurchaseCountry = "purchase_country"
	// reasonPurchaseDelivery: the page's shipping address isn't the Card's
	// saved one, or its fields disagree; nothing was bought.
	reasonPurchaseDelivery = "purchase_delivery"
	// reasonPurchaseDeliveryUnread: no whole address read from the page's
	// shipping fields (text only, or none); nothing was bought.
	reasonPurchaseDeliveryUnread = "purchase_delivery_unread"
	// reasonPurchaseDeliveryUnset: the Card that buys has no delivery
	// address, so it buys nothing that ships.
	reasonPurchaseDeliveryUnset = "purchase_delivery_unset"
	// reasonPurchasesPaused: an operator switched purchases off (a kill
	// switch, no deploy); nothing was bought.
	reasonPurchasesPaused = "purchases_paused"
	reasonPurchaseCase    = "purchase_case"
	// reasonPurchaseOverCard: over a limit of the Card itself, so nothing is
	// bought and nothing is held: the owner widens the Card to allow it.
	reasonPurchaseOverCard = "purchase_over_card"
	// reasonPurchaseUnsettled: the same things may have been bought at this
	// shop already, and nobody knows yet, so nothing is bought.
	reasonPurchaseUnsettled = "purchase_unsettled"
	// reasonPurchaseNeedsWay: the Card's ways to pay don't include this one,
	// so nothing is bought and no card is made: the taf asks the owner which
	// way, offering the ways that fit (WaysThatFit), and never steps to one
	// the owner didn't allow (tafs's contracts/payment-ways.json).
	reasonPurchaseNeedsWay = "purchase_needs_way"
)

// payWayHere is the way a pay through the hosted browser takes: a card made
// just for this order, on the shop's page, as a token or filled in. Both are
// one way, since it's the same card and the same payee.
const payWayHere = mandate.WayCardOnPage

// waysThatFit are the ways that fit a checkout KIFF read in the hosted
// browser: this one, and the shop's page, which always fits. The owner's
// paired Chrome is the taf's to add, since KIFF doesn't know it.
var waysThatFit = []string{mandate.WayCardOnPage, mandate.WayShopPage}

// isPay says the permit request is a relay's pay (browse_pay), not its
// describe. The gateway sends a describe as a proposal of its own name
// (contract.DescribeID), a late answer's describe again among them
// (planque answers it from the checkout it kept, under its
// KIFF-Checkout-Describe header, and acts on nothing). A call's own id is
// the gateway's "tc-<hex>", so a taf can't name a pay as a describe; no
// argument is read, since each relay names its operation argument its way.
func isPay(req *permit.Request, proposalID string) bool {
	if req == nil || !contract.IsBrowsePay(req.Tool) || contract.IsDescribeID(proposalID) {
		return false
	}
	// A pay that carries a purchase executes a case already decided: its
	// permit is checked against that case (permitGate), never opened anew.
	_, executes := purchaseArgOf(req.Arguments)
	return !executes
}

// withSettledPays is ctx for the describe of a pay, whose permit tells the
// connection server which earlier pays its person said ordered nothing. Where
// they can't be read none is told, and what it holds back stays held.
func (h *ProposalsHandler) withSettledPays(ctx context.Context, tenant string, req *permit.Request, proposalID string) context.Context {
	po := h.purchaseOpening
	if po == nil || !po.tenants.Allows(tenant) || req == nil || !contract.IsBrowsePay(req.Tool) || !contract.IsDescribeID(proposalID) {
		return ctx
	}
	return settledPaysInto(ctx, po.cases, h.logger, tenant)
}

// settledPaysInto is ctx with the pays their person said ordered nothing, as
// store knows them.
func settledPaysInto(ctx context.Context, store any, logger *slog.Logger, tenant string) context.Context {
	s, ok := store.(interface {
		NotOrdered(ctx context.Context, tenant string) ([]contract.SettledPay, error)
	})
	if !ok {
		return ctx
	}
	pays, err := s.NotOrdered(ctx, tenant)
	if err != nil {
		logger.WarnContext(ctx, "purchase: pays their owner spoke of not read", slog.String("tenant", tenant), slog.String("err", err.Error()))
		return ctx
	}
	if len(pays) == 0 {
		return ctx
	}
	return permit.WithSettledPays(ctx, pays)
}

// relayGrant is the planque account and grant a relay's audience names:
// "<planque base>/mcp/<tenant>/<grant>". A checkout block is for the grant
// its describe reached, so a block from one connection's describe can't be
// carried with another connection's pay.
func relayGrant(audience string) (tenant, grant string) {
	u, err := url.Parse(audience)
	if err != nil {
		return "", ""
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 3 || parts[len(parts)-3] != "mcp" || parts[len(parts)-2] == "" || parts[len(parts)-1] == "" {
		return "", ""
	}
	return parts[len(parts)-2], parts[len(parts)-1]
}

// The pins a v2 pay's permit carries: the case's total in minor units, as a
// decimal string, and its currency.
const (
	pinCheckoutTotal    = "checkout_total_minor"
	pinCheckoutCurrency = "checkout_currency"
)

// pinsAmount says pins carry exactly total and currency, each once.
func pinsAmount(pins []permit.Pin, total int64, currency string) bool {
	got := map[string]string{}
	for _, p := range pins {
		if p.Path != pinCheckoutTotal && p.Path != pinCheckoutCurrency {
			continue
		}
		v, ok := p.Value.(string)
		if _, twice := got[p.Path]; twice || !ok || p.Marker {
			return false
		}
		got[p.Path] = v
	}
	return got[pinCheckoutTotal] == strconv.FormatInt(total, 10) && got[pinCheckoutCurrency] == currency
}

// samePage says the pay's own url and ref are the block's: the case binds
// the exact pay, not only its op.
func samePage(args json.RawMessage, b purchase.CheckoutBlock) bool {
	var a struct {
		URL string `json:"url"`
		Ref string `json:"ref"`
	}
	return json.Unmarshal(args, &a) == nil && a.URL != "" && a.URL == b.URL && a.Ref == b.Ref
}

// openPurchase opens the pay's case, or says why it's refused: the response
// to send, and true. Within its Card's limits it's decided here; otherwise
// it waits for the owner (the call is held with the purchase ask).
func (h *ProposalsHandler) openPurchase(ctx context.Context, id auth.Identity, prop kiffproposal.ActionProposal, pay *permit.Request, block json.RawMessage) (*openedCase, proposalResponse, bool) {
	po := h.purchaseOpening
	refuse := func(reason, msg string) (*openedCase, proposalResponse, bool) {
		h.recordRejection(ctx, id, prop, outcomeBlocked, []string{reason})
		return nil, proposalResponse{ProposalID: prop.ID, Outcome: string(outcomeBlocked), Reasons: []string{reason}, Message: msg}, true
	}
	// Purchases switched off, or the switches unread: none starts. Off is the
	// safe side.
	if po.switches != nil && !po.switches.On(ctx, switches.Purchases) {
		return refuse(reasonPurchasesPaused, "purchases are paused right now; nothing was bought")
	}
	b, why := checkoutBlockOf(block, po.verify, po.v2Only)
	if why == "" {
		if err := b.Check(id.Tenant, prop.ID, time.Now()); err != nil {
			why = err.Error()
		} else if tenant, grant := relayGrant(pay.Audience); grant == "" || b.Grant != grant || b.Tenant != tenant {
			why = "it's another connection's checkout"
		} else if !samePage(pay.Arguments, b) {
			why = "it's another page's, or another control's"
		}
	}
	if why != "" {
		return refuse(reasonPurchaseCheckout, "KIFF opens a purchase only from planque's signed read of its checkout, and this one doesn't hold ("+why+"); nothing was bought")
	}
	read := b.Read()
	if read.Path == "card_fill" && !po.cardFill {
		return refuse(reasonPurchaseCheckout, "this shop takes no token, and paying by card fill is for test mode only; nothing was bought")
	}
	// Only for a business Cards that buy are offered to (its country, as the
	// issuer verified it): before any case or card, whatever the Card says.
	if po.available != nil {
		a, err := po.available(ctx, id.Tenant)
		if err != nil {
			return refuse(reasonPurchaseCase, "KIFF couldn't read where this business is; nothing was bought")
		}
		if !a.Available {
			return refuse(reasonPurchaseCountry, strings.TrimSuffix(purchase.AvailabilityWords(a, "en"), ".")+"; nothing was bought")
		}
	}
	card, revision, rule, before, ok, err := po.rules.PurchaseRule(ctx, id.Tenant, prop.ActorID, prop.ActionName, read.Currency)
	if err != nil {
		return refuse(reasonPurchaseCase, "KIFF couldn't read the Card this purchase is under; nothing was bought")
	}
	if !ok {
		return refuse(reasonPurchaseNoRule, "no Card in force lets this agent buy in "+read.Currency+"; nothing was bought")
	}
	// The ways the owner allows to pay, in their order, signed on the Card: a
	// Card that doesn't name this way (or names none) buys nothing here. The
	// purchase waits for the owner's way; no case and no card are made.
	if !slices.Contains(rule.Ways, payWayHere) {
		// Each way in KIFF's own words, never its id: the agent says this to
		// the owner as it reads it. The ways' words have commas of their own,
		// so a semicolon parts them. The ids are in WaysThatFit.
		en := words.Of(words.EN).Cards.PayWays
		said := make([]string, 0, len(waysThatFit))
		for _, way := range waysThatFit {
			said = append(said, en[way])
		}
		o, resp, stop := refuse(reasonPurchaseNeedsWay, "this Card doesn't let this agent pay with a payment card made just for this order on the shop's page: ask the owner which way to pay: "+strings.Join(said, "; or ")+"; nothing was bought")
		resp.WaysThatFit = waysThatFit
		return o, resp, stop
	}
	// Where the goods go is the owner's, signed on the Card: the page's
	// shipping fields must be that address, and the case carries the Card's,
	// never the page's (design/delivery-address.md).
	if rule.DeliverTo == nil {
		return refuse(reasonPurchaseDeliveryUnset, "This Card has no delivery address: add one to the Card; nothing was bought")
	}
	switch {
	case read.DeliveryConflict:
		return refuse(reasonPurchaseDelivery, "The shop wants to deliver somewhere other than your saved address; nothing was bought")
	case !purchase.DeliveryRead(read.Delivery):
		return refuse(reasonPurchaseDeliveryUnread, "tafs can't confirm the delivery address on this page; nothing was bought")
	}
	// Any one of the Card's addresses, each signed; the case carries the one
	// the page matched, as the Card has it.
	var saved *purchase.Address
	for _, a := range rule.Addresses() {
		at := purchase.Address{Name: a.Name, Line1: a.Line1, Line2: a.Line2, PostalCode: a.PostalCode, City: a.City, Region: a.Region, Country: a.Country}
		if purchase.SameDelivery(at, read.Delivery) {
			saved = &at
			break
		}
	}
	if saved == nil {
		return refuse(reasonPurchaseDelivery, "The shop wants to deliver somewhere other than your saved address; nothing was bought")
	}
	read.Delivery = *saved
	cr := purchase.CardRule{Card: purchase.CardRef{ID: card.ID, Version: revision}, Mode: rule.Mode, Categories: rule.Categories}
	// Whom it's bought as is the Card's, a business named by its invoice
	// (design/purchase-companion-eu.md §0); who sells is KIFF's row for the
	// checkout's shop. The order screen's EU lines are drawn from these alone.
	invoiceName := ""
	if rule.Invoice != nil {
		invoiceName = rule.Invoice.Name
	}
	cr.Buyer = purchase.BuyerOf(rule.As, invoiceName)
	if rule.PriceRule != nil {
		cr.PriceRule = &purchase.PriceRule{UpTo: rule.PriceRule.UpTo, For: rule.PriceRule.For}
	}
	c, err := purchase.FromCheckout(purchase.Opening{Tenant: id.Tenant, Agent: prop.ActorID, Checkout: b.URL, Request: b.Ref, Payer: purchase.Payer{Kind: "account", ID: id.Tenant},
		Seller: po.shops.For(read.Site, read.Country)}, read, cr)
	if err != nil {
		return refuse(reasonPurchaseCheckout, "the checkout can't be a purchase ("+err.Error()+"); nothing was bought")
	}
	c.CaseID = purchase.CaseIDFor(id.Tenant, prop.ID)
	row, err := po.cases.OpenOnce(ctx, c)
	if err != nil {
		if errors.Is(err, purchase.ErrCase) {
			return refuse(reasonPurchaseCheckout, "the checkout can't be a purchase ("+err.Error()+"); nothing was bought")
		}
		h.logger.ErrorContext(ctx, "proposals: purchase case not opened", slog.String("tenant", id.Tenant), slog.String("err", err.Error()))
		return refuse(reasonPurchaseCase, "KIFF couldn't open this purchase's case; nothing was bought")
	}
	// A v2 pay's permit carries the amount it pays, signed with it, so the
	// relay checks the page against the amount KIFF releases, never against
	// its own latest read: the gateway pins it from the block, and it must be
	// the case's, as opened. A later read of a case already opened must show
	// that same total: a price that moved since is no release.
	if b.V == planqueCheckoutLabelV2 {
		if c.Price.Total != row.Case.Price.Total || c.Currency != row.Case.Currency {
			return refuse(reasonPurchaseTotalChanged, "the checkout's total isn't the one this purchase was opened with; nothing was bought")
		}
		if !pinsAmount(pay.Pins, row.Case.Price.Total, row.Case.Currency) {
			return refuse(reasonPurchaseCheckout, "a pay's permit carries the checkout's total and currency, and this one doesn't, or not this checkout's; nothing was bought")
		}
	}
	// The checkout planque signed, the relay it came through and the pay's
	// page are kept with the case: the case's pay is minted from them alone
	// (purchase.PayCall), never from a call.
	checkout, err := purchase.CheckoutOf(b)
	if err == nil {
		err = po.cases.KeepOpening(ctx, id.Tenant, row.Case.CaseID, row.Case.Version, checkout,
			purchase.PayPage{Audience: pay.Audience, URL: b.URL, Ref: b.Ref, Tool: pay.Tool, Run: agentRunOf(ctx)})
	}
	if err != nil {
		h.logger.ErrorContext(ctx, "proposals: purchase checkout not kept", slog.String("tenant", id.Tenant), slog.String("err", err.Error()))
		return refuse(reasonPurchaseCase, "KIFF couldn't open this purchase's case; nothing was bought")
	}
	o := &openedCase{row: row}
	// A v2 block's nonce is taken when its pay is released, never when it's
	// held, so the owner's own approval is no replay: this pay may show it
	// again, another pay never.
	released := func() (*openedCase, proposalResponse, bool) {
		if b.V != planqueCheckoutLabelV2 {
			return nil, proposalResponse{}, false
		}
		switch err := po.cases.TakeNonce(ctx, id.Tenant, b.Nonce, prop.ID); {
		case errors.Is(err, purchase.ErrNonceTaken):
			return refuse(reasonPurchaseCheckout, "KIFF opens a purchase only from planque's signed read of its checkout, and another pay already used this one; nothing was bought")
		case err != nil:
			h.logger.ErrorContext(ctx, "proposals: checkout nonce not taken", slog.String("tenant", id.Tenant), slog.String("err", err.Error()))
			return refuse(reasonPurchaseCase, "KIFF couldn't check this checkout's read was used once; nothing was bought")
		}
		return nil, proposalResponse{}, false
	}
	// The same things at the same shop, while nobody knows whether they were
	// bought already.
	earlier, err := po.cases.UnsettledBefore(ctx, row.Case)
	if err != nil {
		h.logger.ErrorContext(ctx, "proposals: earlier purchases not read", slog.String("tenant", id.Tenant), slog.String("err", err.Error()))
		return refuse(reasonPurchaseCase, "KIFF couldn't look whether the same was bought already; nothing was bought")
	}
	switch row.State {
	case purchase.StateApproved, purchase.StateExecuting:
		// Decided already: a retry of the same pay. A yes given before the
		// earlier one's end was lost isn't a yes to buying twice: it runs
		// out unused, and a new checkout asks.
		if earlier != nil && row.State == purchase.StateApproved {
			return refuse(reasonPurchaseUnsettled, "an earlier purchase of the same things at this shop has no known end, so nothing was bought. "+
				"Its owner says whether that one happened; then a new checkout is a new purchase")
		}
		if out, refusal, stop := released(); stop {
			return out, refusal, stop
		}
		o.decided = true
		return o, proposalResponse{}, false
	case purchase.StateHeld:
	default:
		return refuse(reasonPurchaseCase, "this purchase's case has ended ("+row.State+"); a new checkout is a new purchase")
	}
	// The Card is the ceiling in every mode: a purchase over one of its own
	// limits is refused now and its case ended, never held for an approval
	// that couldn't let it through.
	limits := purchase.LimitsFrom(rule).In(card.Location).After(before)
	overCard := func(err error) (*openedCase, proposalResponse, bool) {
		if rerr := po.cases.Refuse(ctx, id.Tenant, row.Case.CaseID, row.Case.Version, row.Digest); rerr != nil && !errors.Is(rerr, purchase.ErrNotHeld) {
			h.logger.ErrorContext(ctx, "proposals: purchase over its Card not ended", slog.String("tenant", id.Tenant), slog.String("err", rerr.Error()))
		}
		return refuse(reasonPurchaseOverCard, strings.TrimPrefix(err.Error(), purchase.ErrOverCard.Error()+": ")+
			"; nothing was bought. Tell the owner: only widening the Card allows it, and an approval can't.")
	}
	switch err := po.cases.OverCard(ctx, row.Case, limits); {
	case errors.Is(err, purchase.ErrOverCard):
		return overCard(err)
	case err != nil:
		h.logger.ErrorContext(ctx, "proposals: purchase not checked against its Card", slog.String("tenant", id.Tenant), slog.String("err", err.Error()))
		return refuse(reasonPurchaseCase, "KIFF couldn't check this purchase against its Card; nothing was bought")
	}
	// Whatever the Card lets go by itself, and whatever its owner would say
	// of this one alone, what became of the earlier one comes first.
	switch {
	case earlier != nil && !earlier.Asks:
		if rerr := po.cases.Refuse(ctx, id.Tenant, row.Case.CaseID, row.Case.Version, row.Digest); rerr != nil && !errors.Is(rerr, purchase.ErrNotHeld) {
			h.logger.ErrorContext(ctx, "proposals: purchase beside an unsettled one not ended", slog.String("tenant", id.Tenant), slog.String("err", rerr.Error()))
		}
		return refuse(reasonPurchaseUnsettled, "a purchase of the same things at this shop was just made, and its answer isn't in yet, so nothing was bought. "+
			"Look again in 15 minutes: by then it's known, or its owner is asked")
	case earlier != nil:
		o.lost = earlier.Call
		return o, proposalResponse{}, false
	}
	if rule.DecidesAlone() {
		switch err := po.cases.Alone(ctx, row.Case, limits); {
		case errors.Is(err, purchase.ErrOutsideLimits):
			o.again = errors.Is(err, purchase.ErrAgainInRun)
			return o, proposalResponse{}, false // the owner's
		case err != nil:
			h.logger.ErrorContext(ctx, "proposals: purchase not checked against what its Card decides", slog.String("tenant", id.Tenant), slog.String("err", err.Error()))
			return refuse(reasonPurchaseCase, "KIFF couldn't check this purchase against its Card; nothing was bought")
		}
		if out, refusal, stop := released(); stop {
			return out, refusal, stop
		}
		if dt, ok := po.cases.(purchaseCardTx); ok && h.readsPurchaseTerms() {
			// The purchase terms are read: the case is approved in the
			// Card's own transaction, after its draw, so the two commit
			// together or not at all, and two purchases at the Card's edge
			// can't both be approved while its ledger refuses one.
			o.decided = true
			o.along = dt.CardAlong(row.Case, row.Digest, limits, func() { o.approved = true })
			return o, proposalResponse{}, false
		}
		err := po.cases.Decide(ctx, id.Tenant, row.Case.CaseID, row.Case.Version, row.Digest,
			purchase.Decision{By: purchase.ByCardLimits, Card: row.Case.Card, Limits: limits})
		switch {
		case err == nil:
			o.decided = true
			if r, lerr := po.cases.Latest(ctx, id.Tenant, row.Case.CaseID); lerr == nil {
				o.row = r
			}
		case errors.Is(err, purchase.ErrOverCard):
			// Another purchase took the Card's room or count since the check.
			return overCard(err)
		case errors.Is(err, purchase.ErrOutsideLimits), errors.Is(err, purchase.ErrRoomTaken):
			// A paused Card or a category it doesn't open, or the room just
			// taken: the owner's.
			o.again = errors.Is(err, purchase.ErrAgainInRun)
		default:
			h.logger.ErrorContext(ctx, "proposals: purchase not decided within limits", slog.String("tenant", id.Tenant), slog.String("err", err.Error()))
			return refuse(reasonPurchaseCase, "KIFF couldn't decide this purchase; nothing was bought")
		}
	}
	return o, proposalResponse{}, false
}

type purchaseCaseKey struct{}

// purchaseCase is what a pay's decision reads of its case: the most it can
// charge and its currency (mandate.Request.PurchaseAmount, Currency).
type purchaseCase struct {
	most     int64
	currency string
	along    func(ctx context.Context, tx mandate.CardTx, d mandate.Decision) error
	// mode is its Card's rule: whether it asks before each purchase.
	mode string
	// again says the same was bought in this run already.
	again bool
}

// purchaseCaseInto marks req as a purchase drawn at its case's most, in its
// case's currency, where ctx carries an opened case; a call without one is
// as it came.
func purchaseCaseInto(ctx context.Context, req *mandate.Request) {
	if c, ok := ctx.Value(purchaseCaseKey{}).(purchaseCase); ok {
		req.Purchase, req.PurchaseAmount, req.PurchaseCurrency, req.Along = true, c.most, c.currency, c.along
	}
}

// withPurchaseOpened is ctx for a pay's decision: one decided with its case
// moves money as that case allows; one that isn't waits for the owner.
// Either is drawn at the case's most (purchaseCaseInto).
func withPurchaseOpened(ctx context.Context, o *openedCase) context.Context {
	c := o.row.Case
	ctx = context.WithValue(ctx, purchaseCaseKey{}, purchaseCase{most: c.Price.Max, currency: c.Currency, along: o.along, mode: c.Mode, again: o.again})
	if o.decided {
		return withPurchaseDecided(ctx)
	}
	if o.lost != "" {
		ctx = context.WithValue(ctx, lostBeforeKey{}, o.lost)
	}
	return withOwnerAsk(ctx, words.OwnerAskPurchase)
}

// purchaseAsks is what a pay with an opened case asks its owner with: its Card's rule alone says whether it asks. ownerAsk and
// toolAsk are the codes the gateway sent, the call's own and, beside a run's hold, its tool's. A pay's registration asks each
// call, which is true of a pay with no Card that buys: here the Card decided the purchase, and it isn't asked again, or it
// didn't, and the case's own ask stands (withPurchaseOpened). A call with no case keeps both codes, and so does every other
// reason to ask: a run's hold, a value from the person's records, an answer that hands out access (why), a sealed fill.
func purchaseAsks(ctx context.Context, ownerAsk, toolAsk, why string) (string, string) {
	if _, ok := ctx.Value(purchaseCaseKey{}).(purchaseCase); !ok || why != "" {
		return ownerAsk, toolAsk
	}
	if ownerAsk == words.OwnerAskEachCall {
		ownerAsk = ""
	}
	if toolAsk == words.OwnerAskEachCall {
		toolAsk = ownerAskFrom(ctx)
	}
	return ownerAsk, toolAsk
}

// afterPurchase links a held pay's hold to its case, whoever asked for the
// hold, so its owner sees the order and their answer decides that case, and
// names the case on the answer. A hold that can't be linked is an error.
func (h *ProposalsHandler) afterPurchase(ctx context.Context, tenant string, o *openedCase, resp *proposalResponse) {
	if o.along != nil {
		// Approved in the Card's transaction, or nothing is bought: an
		// allowed pay whose case wasn't approved with its draw is refused.
		if !o.approved {
			if resp.Outcome == string(outcomeAllowed) {
				*resp = proposalResponse{ProposalID: resp.ProposalID, Outcome: string(outcomeBlocked), Reasons: []string{reasonPurchaseCase},
					Message: "KIFF couldn't approve this purchase with its Card's draw; nothing was bought"}
			}
			if resp.Outcome != string(outcomeOwnerRequired) {
				return
			}
		} else if r, err := h.purchaseOpening.cases.Latest(ctx, tenant, o.row.Case.CaseID); err == nil {
			o.row = r
		}
	}
	c := o.row.Case
	// One that waits for word of an earlier purchase isn't a hold of this order: nobody approves the order on it. Once that word is
	// in, the order is asked about on a hold of its own.
	if resp.Outcome == string(outcomeOwnerRequired) && resp.Exception != nil && o.lost == "" {
		if err := h.purchaseOpening.cases.Hold(ctx, tenant, c.CaseID, c.Version, resp.Exception.ID, o.again); err != nil {
			h.logger.ErrorContext(ctx, "proposals: purchase hold not linked", slog.String("tenant", tenant), slog.String("err", err.Error()))
		}
	}
	if resp.Outcome == string(outcomeAllowed) || resp.Outcome == string(outcomeOwnerRequired) {
		resp.Purchase = &purchaseRef{CaseID: c.CaseID, Version: c.Version, Digest: o.row.Digest}
	}
}

// checkoutBlockOf reads a signed checkout block: {block, sig}, planque's
// signature over it under its checkout label, and its fields, each once.
func checkoutBlockOf(raw json.RawMessage, verify func(string, json.RawMessage, string) bool, v2Only bool) (purchase.CheckoutBlock, string) {
	if len(raw) == 0 || len(raw) > maxBrowserBlock {
		return purchase.CheckoutBlock{}, "no block, or one over 8 KiB"
	}
	if !plainKeys(raw) {
		return purchase.CheckoutBlock{}, "a block's keys are each written once, in one case"
	}
	var s signedBrowserBlock
	if strictDecode(raw, &s) != nil || len(s.Block) == 0 || s.Sig == "" {
		return purchase.CheckoutBlock{}, "a block travels as {block, sig}"
	}
	// The signature first: no field is read from a block planque didn't sign.
	// v2 or, until planque signs only v2, v1: the block then says the label
	// it was signed under, so neither passes for the other.
	label := ""
	for _, l := range []string{planqueCheckoutLabelV2, planqueCheckoutLabel} {
		if l == planqueCheckoutLabel && v2Only {
			continue
		}
		if verify(l, s.Block, s.Sig) {
			label = l
			break
		}
	}
	if label == "" {
		return purchase.CheckoutBlock{}, "the block isn't signed by planque as a checkout"
	}
	if !plainKeys(s.Block) {
		return purchase.CheckoutBlock{}, "a block's keys are each written once, in one case"
	}
	var b purchase.CheckoutBlock
	dec := json.NewDecoder(bytes.NewReader(s.Block))
	dec.DisallowUnknownFields()
	if dec.Decode(&b) != nil || b.V != label {
		return purchase.CheckoutBlock{}, "the block isn't " + label
	}
	return b, ""
}

// verifyPlanqueCheckout reports whether sig is planque's step key's
// signature over JCS(block) under its checkout label.
func verifyPlanqueCheckout(label string, block json.RawMessage, sig string) bool {
	der, err := base64.RawURLEncoding.DecodeString(planqueStepKey)
	if err != nil {
		return false
	}
	pub, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return false
	}
	k, ok := pub.(*ecdsa.PublicKey)
	if !ok || k.Curve.Params().Name != "P-256" {
		return false
	}
	return verifyLabel(k, label, block, sig)
}
