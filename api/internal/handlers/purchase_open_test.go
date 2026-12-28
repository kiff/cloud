package handlers

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/api/internal/purchase"
	"github.com/kiff/cloud/contract"
	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"
)

func checkoutBody(tenant, op string, edit func(map[string]any)) map[string]any {
	b := map[string]any{"v": purchase.CheckoutLabel, "tenant": tenant, "op": op, "grant": "g_web", "site": "papeterie-lumiere.example",
		"url": "https://papeterie-lumiere.example/checkout", "ref": "c7",
		"lines": []map[string]any{{"item": "A4 paper, 80 g, 5 reams", "quantity": 2, "price": "59.80"}, {"item": "Ballpoint pens, blue, box of 50", "quantity": 1, "price": "14.90"}},
		"total": "84.20", "currency": "EUR", "shipping": "9.50",
		"merchant":       map[string]any{"name": "Papeterie Lumière", "country": "FR"},
		"delivery":       map[string]any{"name": "Acme SAS", "line1": "12 rue des Lilas", "postal_code": "69003", "city": "Lyon", "country": "FR"},
		"stripe_profile": "profile_61RkZt0hLumiere", "stripe_profile_from": "papeterie-lumiere.example",
		"read_at": time.Now().UTC().Add(-time.Minute).Format(time.RFC3339)}
	if edit != nil {
		edit(b)
	}
	return b
}

// signUnder signs body as planque does, under label.
func signUnder(t *testing.T, key *ecdsa.PrivateKey, label string, body map[string]any) json.RawMessage {
	t.Helper()
	raw, _ := json.Marshal(body)
	canon, err := permit.Canonicalize(raw)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(append(append([]byte(label), 0), canon...))
	r, s, err := ecdsa.Sign(rand.Reader, key, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	out, _ := json.Marshal(map[string]any{"block": json.RawMessage(raw), "sig": base64.RawURLEncoding.EncodeToString(sig)})
	return out
}

func checkoutVerifier(k *ecdsa.PublicKey) func(string, json.RawMessage, string) bool {
	return func(label string, b json.RawMessage, s string) bool { return verifyLabel(k, label, b, s) }
}

// A checkout block counts only under planque's checkout label, as signed:
// a sealed fill's describe never passes for one, nor one for a describe,
// and a field changed after signing refuses it.
// Category: authority
// Attack: a taf passes a sealed fill's signed describe, or a checkout it edited, as the checkout a purchase is built from
func TestACheckoutBlockIsReadOnlyUnderItsOwnLabel(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	body := checkoutBody("t1", "op-pay", nil)
	if _, why := checkoutBlockOf(signUnder(t, key, planqueCheckoutLabel, body), checkoutVerifier(&key.PublicKey), false); why != "" {
		t.Fatalf("a good block: %s", why)
	}
	if _, why := checkoutBlockOf(signUnder(t, key, planqueDescribeLabel, body), checkoutVerifier(&key.PublicKey), false); why == "" {
		t.Fatal("a block signed as a describe read as a checkout")
	}
	describe := testBlock(t, key, "t1", "p-1", nil)
	if why := browserBlockRefusal(signUnder(t, key, planqueCheckoutLabel, func() map[string]any {
		var s struct{ Block map[string]any }
		_ = json.Unmarshal(describe, &s)
		return s.Block
	}()), "t1", "p-1", func(b json.RawMessage, s string) bool { return verifyWith(&key.PublicKey, b, s) }); why == "" {
		t.Fatal("a describe signed as a checkout read as a sealed fill's block")
	}
	signed := signUnder(t, key, planqueCheckoutLabel, body)
	tampered := strings.Replace(string(signed), `"84.20"`, `"8.42"`, 1)
	if _, why := checkoutBlockOf(json.RawMessage(tampered), checkoutVerifier(&key.PublicKey), false); why == "" {
		t.Fatal("a tampered block read")
	}
	extra := checkoutBody("t1", "op-pay", func(b map[string]any) { b["cap"] = 999999 })
	if _, why := checkoutBlockOf(signUnder(t, key, planqueCheckoutLabel, extra), checkoutVerifier(&key.PublicKey), false); why == "" {
		t.Fatal("a block with a field KIFF doesn't know read")
	}
}

type fakeOpener struct {
	rows     map[string]purchase.Row
	checkout map[string]json.RawMessage
	pages    map[string]purchase.PayPage
	decided  *purchase.Decision
	held     string
	// heldAgain is what Hold was told of the same bought in this run.
	heldAgain bool
	decide    error
	nonces    map[string]string
	refused   string
	alone     error
	// unsettled is an earlier pay of the same with no known end.
	unsettled *purchase.Unsettled
	// settled are the pays their owner said ordered nothing.
	settled    []contract.SettledPay
	settledErr error
}

// OverCard holds the per-purchase limit as the store does; the counts and the
// day's room are the store's own tests.
func (f *fakeOpener) OverCard(_ context.Context, c purchase.Case, l purchase.Limits) error {
	if l.PerPurchase > 0 && c.Price.Max > l.PerPurchase {
		return fmt.Errorf("%w: over the Card's per-purchase limit", purchase.ErrOverCard)
	}
	return nil
}

// Alone holds the figure a Card buys alone up to as the store does; its
// totals and counts are the store's own tests.
func (f *fakeOpener) Alone(_ context.Context, c purchase.Case, l purchase.Limits) error {
	if l.AloneUpTo > 0 && c.Price.Max > l.AloneUpTo {
		return fmt.Errorf("%w: above what the Card buys by itself", purchase.ErrOutsideLimits)
	}
	return f.alone
}
func (f *fakeOpener) Refuse(_ context.Context, _, caseID string, _ int, _ string) error {
	f.refused = caseID
	return nil
}

func (f *fakeOpener) OpenOnce(_ context.Context, c purchase.Case) (purchase.Row, error) {
	if r, ok := f.rows[c.CaseID]; ok {
		return r, nil
	}
	if err := c.Check(); err != nil {
		return purchase.Row{}, err
	}
	d, _ := c.Digest()
	r := purchase.Row{Case: c, Digest: d, State: purchase.StateHeld}
	f.rows[c.CaseID] = r
	return r, nil
}
func (f *fakeOpener) Decide(_ context.Context, _, caseID string, _ int, _ string, d purchase.Decision) error {
	if f.decide != nil {
		return f.decide
	}
	f.decided = &d
	r := f.rows[caseID]
	r.State = purchase.StateApproved
	f.rows[caseID] = r
	return nil
}
func (f *fakeOpener) Hold(_ context.Context, _, _ string, _ int, exceptionID string, again bool) error {
	f.held, f.heldAgain = exceptionID, again
	return nil
}
func (f *fakeOpener) Latest(_ context.Context, _, caseID string) (purchase.Row, error) {
	return f.rows[caseID], nil
}
func (f *fakeOpener) UnsettledBefore(context.Context, purchase.Case) (*purchase.Unsettled, error) {
	return f.unsettled, nil
}

func (f *fakeOpener) NotOrdered(context.Context, string) ([]contract.SettledPay, error) {
	return f.settled, f.settledErr
}

func (f *fakeOpener) KeepOpening(_ context.Context, _, caseID string, _ int, checkout json.RawMessage, page purchase.PayPage) error {
	if f.checkout == nil {
		f.checkout = map[string]json.RawMessage{}
	}
	if f.pages == nil {
		f.pages = map[string]purchase.PayPage{}
	}
	if _, ok := f.pages[caseID]; !ok {
		f.pages[caseID] = page
	}
	if _, ok := f.checkout[caseID]; !ok {
		f.checkout[caseID] = checkout
	}
	return nil
}

func (f *fakeOpener) TakeNonce(_ context.Context, _, nonce, op string) error {
	if f.nonces == nil {
		f.nonces = map[string]string{}
	}
	if held, ok := f.nonces[nonce]; ok && held != op {
		return purchase.ErrNonceTaken
	}
	f.nonces[nonce] = op
	return nil
}

type fakeRules struct{ rule *mandate.PurchaseRule }

// lilas is the test shop's delivery address (checkoutBody), saved on the
// test Cards that don't name their own.
var lilas = &mandate.DeliveryAddress{Name: "Acme SAS", Line1: "12 rue des Lilas", PostalCode: "69003", City: "Lyon", Country: "FR"}

func (f fakeRules) PurchaseRule(context.Context, string, string, string, string) (mandate.Mandate, int, mandate.PurchaseRule, []string, bool, error) {
	if f.rule == nil {
		return mandate.Mandate{}, 0, mandate.PurchaseRule{}, nil, false, nil
	}
	r := *f.rule
	if r.DeliverTo == nil {
		r.DeliverTo = lilas
	}
	return mandate.Mandate{ID: "card-buy", Location: "Europe/Paris"}, 3, r, nil, true, nil
}

// A pay opens one case from planque's checkout: within its Card's limits
// it's decided by KIFF, asked each time it waits for the owner; a retry of
// the same pay finds its case; a card fill outside test mode, a Card with
// no purchase rule, another pay's block or a stale read opens nothing.
func TestAPayOpensItsCaseFromTheCheckout(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	id := auth.Identity{Tenant: "t1", Subject: "agt_buy"}
	prop := kiffproposal.ActionProposal{ID: "op-pay", ActorID: "agt_buy", ActionName: "browse_pay_web"}
	within := &mandate.PurchaseRule{Ways: []string{mandate.WayCardOnPage}, Mode: mandate.PurchaseWithinLimits, Currency: "EUR", PerPurchase: 10000, PerDay: 50000, PerHour: 3, PerDayCount: 5,
		Categories: []string{"stationary_office_supplies_printing_and_writing_paper"}, PriceRule: &mandate.PurchasePriceRule{UpTo: 200, For: []string{"shipping"}}}
	ask := *within
	ask.Mode = mandate.PurchaseAskEachTime
	rig := func(rule *mandate.PurchaseRule, cardFill bool) (*ProposalsHandler, *fakeOpener) {
		f := &fakeOpener{rows: map[string]purchase.Row{}}
		return &ProposalsHandler{logger: slog.New(slog.NewTextHandler(io.Discard, nil)), tenants: noRuntime{},
			purchaseOpening: &purchaseOpening{cases: f, rules: fakeRules{rule}, cardFill: cardFill, verify: checkoutVerifier(&key.PublicKey)}}, f
	}
	block := signUnder(t, key, planqueCheckoutLabel, checkoutBody("t1", "op-pay", nil))
	// The relay's connection: planque's account t1, grant g_web.
	aud := "https://planque.example/mcp/t1/g_web"
	pay := func(aud string) *permit.Request {
		return &permit.Request{Tool: purchase.ToolBrowsePay, Audience: aud,
			Arguments: json.RawMessage(`{"url":"https://papeterie-lumiere.example/checkout","ref":"c7","planque_op":"op-pay"}`)}
	}

	h, f := rig(within, false)
	o, resp, stop := h.openPurchase(context.Background(), id, prop, pay(aud), block)
	if stop || o == nil || !o.decided || f.decided == nil || f.decided.By != purchase.ByCardLimits || f.decided.Limits.Location != "Europe/Paris" {
		t.Fatalf("within limits: %+v %+v %+v", o, resp, f.decided)
	}
	c := o.row.Case
	if c.CaseID != purchase.CaseIDFor("t1", "op-pay") || c.Path != "token" || c.Merchant.StripeProfile != "profile_61RkZt0hLumiere" || c.Price.Total != 8420 ||
		c.Card != (purchase.CardRef{ID: "card-buy", Version: 3}) || c.Reference.Request != "c7" || c.Reference.Checkout != "https://papeterie-lumiere.example/checkout" {
		t.Fatalf("case %+v", c)
	}
	// The same pay again: the same case, decided, never a second one.
	o2, _, _ := h.openPurchase(context.Background(), id, prop, pay(aud), block)
	if o2.row.Case.CaseID != c.CaseID || !o2.decided || len(f.rows) != 1 {
		t.Fatalf("a retry: %+v", o2)
	}

	h, f = rig(&ask, false)
	o, _, stop = h.openPurchase(context.Background(), id, prop, pay(aud), block)
	if stop || o.decided || f.decided != nil || ownerAskFrom(withPurchaseOpened(context.Background(), o)) == "" {
		t.Fatalf("asked each time: %+v", o)
	}
	resp = proposalResponse{Outcome: string(outcomeOwnerRequired), Exception: &exceptionHandle{ID: "exc_9"}}
	h.afterPurchase(context.Background(), "t1", o, &resp)
	if f.held != "exc_9" || resp.Purchase == nil || resp.Purchase.CaseID != o.row.Case.CaseID {
		t.Fatalf("the hold's link: %q %+v", f.held, resp.Purchase)
	}

	// Inside its figure, and the same was bought in this run already: it waits, and its hold, its taf and its case's run all say so.
	h, f = rig(within, false)
	f.alone = fmt.Errorf("%w: %w", purchase.ErrOutsideLimits, purchase.ErrAgainInRun)
	inRun := withAgentRun(context.Background(), "run_7")
	o, _, stop = h.openPurchase(inRun, id, prop, pay(aud), block)
	if stop || o.decided || f.decided != nil || ownerAskWhyFrom(withPurchaseOpened(inRun, o)) != purchaseAgainWhy || f.pages[o.row.Case.CaseID].Run != "run_7" {
		t.Fatalf("the same twice in one run: %+v %+v", o, f.pages)
	}
	resp = proposalResponse{Outcome: string(outcomeOwnerRequired), Exception: &exceptionHandle{ID: "exc_8"}}
	h.afterPurchase(context.Background(), "t1", o, &resp)
	if f.held != "exc_8" || !f.heldAgain {
		t.Fatalf("its hold: %q %v", f.held, f.heldAgain)
	}

	// Held though its Card decided it (its run asked for the hold), decided along with the Card's draw or not: joined all the
	// same, so its owner sees the order.
	for _, along := range []bool{false, true} {
		h, f = rig(within, false)
		o, _, _ = h.openPurchase(context.Background(), id, prop, pay(aud), block)
		if along {
			o.along = func(context.Context, mandate.CardTx, mandate.Decision) error { return nil }
		}
		resp = proposalResponse{Outcome: string(outcomeOwnerRequired), Exception: &exceptionHandle{ID: "exc_run"}}
		h.afterPurchase(context.Background(), "t1", o, &resp)
		if !o.decided || f.held != "exc_run" || resp.Purchase == nil {
			t.Fatalf("a decided purchase that is held (along %v): %q %+v", along, f.held, resp.Purchase)
		}
	}

	// An earlier pay for the same whose end nobody knows: this one waits for word of that, within its limits or not, and isn't a hold
	// of the order. While KIFF may still hear of it by itself, and after a yes given before it was lost, nothing is bought.
	for _, rule := range []*mandate.PurchaseRule{within, &ask} {
		h, f = rig(rule, false)
		f.unsettled = &purchase.Unsettled{Call: "tc-first", Asks: true}
		o, resp, stop := h.openPurchase(context.Background(), id, prop, pay(aud), block)
		if stop || o.decided || f.decided != nil || lostBeforeFrom(withPurchaseOpened(context.Background(), o)) != "tc-first" {
			t.Fatalf("%s, beside a lost one: %+v %+v", rule.Mode, o, resp)
		}
		resp = proposalResponse{Outcome: string(outcomeOwnerRequired), Exception: &exceptionHandle{ID: "exc_waits"}}
		if h.afterPurchase(context.Background(), "t1", o, &resp); f.held != "" {
			t.Errorf("%s: its wait is joined to the order: %q", rule.Mode, f.held)
		}
		h, f = rig(rule, false)
		f.unsettled = &purchase.Unsettled{Call: "tc-first"}
		if o, resp, stop := h.openPurchase(context.Background(), id, prop, pay(aud), block); !stop || o != nil || resp.Reasons[0] != reasonPurchaseUnsettled || f.decided != nil {
			t.Errorf("%s, beside one just made: %+v %+v", rule.Mode, o, resp)
		}
	}
	h, f = rig(within, false)
	if o, _, _ := h.openPurchase(context.Background(), id, prop, pay(aud), block); !o.decided {
		t.Fatal("not decided")
	}
	f.unsettled = &purchase.Unsettled{Call: "tc-first", Asks: true}
	if o, resp, stop := h.openPurchase(context.Background(), id, prop, pay(aud), block); !stop || o != nil || resp.Reasons[0] != reasonPurchaseUnsettled {
		t.Errorf("an earlier yes beside a lost one: %+v %+v", o, resp)
	}

	// What their owner said ordered nothing goes on the permit of a pay's describe, and of no other call; unread, none is told.
	f.settled = []contract.SettledPay{{Op: "tc-first", Outcome: contract.PayNotOrdered}}
	h.purchaseOpening.tenants = purchase.ParseTenants("t1")
	told := func(id string) int {
		ctx := h.withSettledPays(context.Background(), "t1", pay(aud), id)
		return len(permit.SettledPaysOf(ctx))
	}
	if told("op-pay:describe") != 1 || told("op-pay:describe:2") != 1 || told("op-pay") != 0 {
		t.Errorf("told: %d, %d, %d", told("op-pay:describe"), told("op-pay:describe:2"), told("op-pay"))
	}
	f.settledErr = errors.New("unread")
	if told("op-pay:describe") != 0 {
		t.Error("told what couldn't be read")
	}

	h, f = rig(within, false)
	f.decide = purchase.ErrOutsideLimits
	if o, _, _ := h.openPurchase(context.Background(), id, prop, pay(aud), block); o == nil || o.decided {
		t.Fatalf("outside the limits is the owner's: %+v", o)
	}

	// The Card is the ceiling in every mode: a pay over its per-purchase limit
	// is refused at once and its case ended, asked each time or within limits,
	// never held for an approval that couldn't let it through.
	for _, mode := range []string{mandate.PurchaseAskEachTime, mandate.PurchaseWithinLimits} {
		small := *within
		small.Mode, small.PerPurchase = mode, 5000
		h, f = rig(&small, false)
		o, resp, stop := h.openPurchase(context.Background(), id, prop, pay(aud), block)
		if !stop || o != nil || (len(resp.Reasons) != 1 || resp.Reasons[0] != reasonPurchaseOverCard) || !strings.Contains(resp.Message, "over the Card's per-purchase limit") ||
			f.refused != purchase.CaseIDFor("t1", "op-pay") || f.decided != nil {
			t.Fatalf("%s, over the Card: %+v %+v refused %q", mode, o, resp, f.refused)
		}
	}
	// Within limits, another purchase can take the Card's room between the
	// check and the decision: refused the same way.
	h, f = rig(within, false)
	f.decide = fmt.Errorf("%w: over the Card's purchases a day", purchase.ErrOverCard)
	if o, resp, stop := h.openPurchase(context.Background(), id, prop, pay(aud), block); !stop || o != nil || (len(resp.Reasons) != 1 || resp.Reasons[0] != reasonPurchaseOverCard) || f.refused == "" {
		t.Fatalf("over the Card at the decision: %+v %+v", o, resp)
	}

	// Only for a business Cards that buy are offered to: refused before any case or card, whatever its Card says,
	// in KIFF's words; a business they're offered to opens its case as before; a country KIFF can't read refuses.
	for name, c := range map[string]struct {
		a      purchase.Availability
		err    error
		reason string
		says   string
	}{
		"a business in the US":    {a: purchase.Availability{Country: "US", Why: purchase.WhyCountryNotServed}, reason: reasonPurchaseCountry, says: "Cards that buy aren't available yet for your business's country (United States); nothing was bought"},
		"a country not known yet": {a: purchase.Availability{Why: purchase.WhyCountryUnknown}, reason: reasonPurchaseCountry, says: "Cards that buy aren't available for this account yet; nothing was bought"},
		"KIFF couldn't read it":   {err: errors.New("down"), reason: reasonPurchaseCase, says: "KIFF couldn't read where this business is; nothing was bought"},
	} {
		h, f := rig(within, false)
		var asked string
		h.purchaseOpening.available = func(_ context.Context, tenant string) (purchase.Availability, error) {
			asked = tenant
			return c.a, c.err
		}
		o, resp, stop := h.openPurchase(context.Background(), id, prop, pay(aud), block)
		if !stop || o != nil || len(resp.Reasons) != 1 || resp.Reasons[0] != c.reason || resp.Message != c.says || len(f.rows) != 0 || asked != "t1" {
			t.Errorf("%s: %v %+v %d asked %q", name, stop, resp, len(f.rows), asked)
		}
	}
	h, _ = rig(within, false)
	h.purchaseOpening.available = func(context.Context, string) (purchase.Availability, error) {
		return purchase.Availability{Available: true, Country: "FR"}, nil
	}
	if o, resp, stop := h.openPurchase(context.Background(), id, prop, pay(aud), block); stop && o == nil {
		t.Fatalf("a business in France: %+v", resp)
	}

	for name, c := range map[string]struct {
		rule     *mandate.PurchaseRule
		cardFill bool
		block    json.RawMessage
		reason   string
	}{
		"a card fill outside test mode": {within, false, signUnder(t, key, planqueCheckoutLabel, checkoutBody("t1", "op-pay", func(b map[string]any) {
			delete(b, "stripe_profile")
			delete(b, "stripe_profile_from")
		})), reasonPurchaseCheckout},
		"no purchase rule":         {nil, false, block, reasonPurchaseNoRule},
		"another pay's block":      {within, false, signUnder(t, key, planqueCheckoutLabel, checkoutBody("t1", "op-other", nil)), reasonPurchaseCheckout},
		"another account's":        {within, false, signUnder(t, key, planqueCheckoutLabel, checkoutBody("t2", "op-pay", nil)), reasonPurchaseCheckout},
		"a read past 15 minutes":   {within, false, signUnder(t, key, planqueCheckoutLabel, checkoutBody("t1", "op-pay", func(b map[string]any) { b["read_at"] = time.Now().Add(-20 * time.Minute).UTC().Format(time.RFC3339) })), reasonPurchaseCheckout},
		"no block":                 {within, false, nil, reasonPurchaseCheckout},
		"totals that don't add up": {within, false, signUnder(t, key, planqueCheckoutLabel, checkoutBody("t1", "op-pay", func(b map[string]any) { b["total"] = "84.21" })), reasonPurchaseCheckout},
	} {
		h, f := rig(c.rule, c.cardFill)
		o, resp, stop := h.openPurchase(context.Background(), id, prop, pay(aud), c.block)
		if !stop || o != nil || len(resp.Reasons) != 1 || resp.Reasons[0] != c.reason || len(f.rows) != 0 {
			t.Errorf("%s: %v %+v %d", name, stop, resp, len(f.rows))
		}
	}
	// A block from another connection's describe, or a pay whose audience
	// names no relay grant, opens nothing.
	for name, c := range map[string]struct {
		aud   string
		block json.RawMessage
	}{
		"another connection's checkout": {aud, signUnder(t, key, planqueCheckoutLabel, checkoutBody("t1", "op-pay", func(b map[string]any) { b["grant"] = "g_other" }))},
		"another grant's audience":      {"https://planque.example/mcp/t1/g_other", block},
		"another account's audience":    {"https://planque.example/mcp/t2/g_web", block},
		"an audience naming no grant":   {"planque", block},
		"another page's checkout":       {aud, signUnder(t, key, planqueCheckoutLabel, checkoutBody("t1", "op-pay", func(b map[string]any) { b["url"] = "https://papeterie-lumiere.example/other" }))},
		"another control's checkout":    {aud, signUnder(t, key, planqueCheckoutLabel, checkoutBody("t1", "op-pay", func(b map[string]any) { b["ref"] = "c8" }))},
	} {
		h, f := rig(within, false)
		o, resp, stop := h.openPurchase(context.Background(), id, prop, pay(c.aud), c.block)
		if !stop || o != nil || len(resp.Reasons) != 1 || resp.Reasons[0] != reasonPurchaseCheckout || len(f.rows) != 0 {
			t.Errorf("%s: %v %+v %d", name, stop, resp, len(f.rows))
		}
	}
	// In test mode a card fill opens its case.
	h, _ = rig(within, true)
	noToken := signUnder(t, key, planqueCheckoutLabel, checkoutBody("t1", "op-pay", func(b map[string]any) {
		delete(b, "stripe_profile")
		delete(b, "stripe_profile_from")
	}))
	if o, resp, stop := h.openPurchase(context.Background(), id, prop, pay(aud), noToken); stop || o.row.Case.Path != "card_fill" {
		t.Fatalf("a card fill in test mode: %+v", resp)
	}
	// A block planque signed with the page's word on its tax is read whole (the reader is strict), and the case says
	// which KIFF read from the figures: an EU checkout with VAT included opens; a taxed one that doesn't say is refused.
	vat := func(tax string, included any) json.RawMessage {
		return signUnder(t, key, planqueCheckoutLabel, checkoutBody("t1", "op-pay", func(b map[string]any) {
			b["tax"] = tax
			if included != nil {
				b["tax_included"] = included
			}
		}))
	}
	h, _ = rig(within, false)
	if o, resp, stop := h.openPurchase(context.Background(), id, prop, pay(aud), vat("14.03", true)); stop || o == nil || !o.row.Case.Price.TaxIncluded || o.row.Case.Price.Total != 8420 {
		t.Fatalf("VAT included: %+v", resp)
	}
	for name, block := range map[string]json.RawMessage{
		"taxed, nothing said":            vat("14.03", nil),
		"said on top, adds up included":  vat("14.03", false),
		"the word as a string, not true": vat("14.03", "true"),
	} {
		h, f := rig(within, false)
		o, resp, stop := h.openPurchase(context.Background(), id, prop, pay(aud), block)
		if !stop || o != nil || len(resp.Reasons) != 1 || resp.Reasons[0] != reasonPurchaseCheckout || len(f.rows) != 0 {
			t.Errorf("%s: %v %+v", name, stop, resp)
		}
	}
}

// A describe is no pay: it opens no case. It's told by the gateway's id,
// never by an argument, whatever the relay calls its operation.
func TestADescribeIsNoPay(t *testing.T) {
	pay := &permit.Request{Tool: purchase.ToolBrowsePay, Arguments: json.RawMessage(`{"url":"https://x.example/checkout","ref":"c7","planque_op":"tc-1"}`)}
	describe := &permit.Request{Tool: purchase.ToolBrowsePay, Arguments: json.RawMessage(`{"url":"https://x.example/checkout","ref":"c7","planque_op":"tc-1:describe"}`)}
	other := &permit.Request{Tool: "browse_open", Arguments: json.RawMessage(`{}`)}
	if !isPay(pay, "tc-1") || isPay(describe, "tc-1:describe") || isPay(describe, "tc-1:describe:2") || !isPay(pay, "tc-1:describe:x") || isPay(other, "tc-1") || isPay(nil, "tc-1") {
		t.Fatal("isPay")
	}
	// A pay whose arguments name a describe is still a pay.
	if !isPay(describe, "tc-1") {
		t.Fatal("a pay passed as a describe")
	}
}

// A block is read only under the label planque signed it with, and says that label: a v1 block never passes signed as
// v2, nor a v2 block signed as v1. Once planque signs only v2, a v1 block isn't read at all.
// Category: authority
// Attack: a pay carries a v1 block re-labelled as v2 (or the reverse), or an old v1 block after v2 is required
func TestACheckoutBlockIsReadUnderTheLabelItWasSignedWith(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	verify := checkoutVerifier(&key.PublicKey)
	v1 := checkoutBody("t1", "op-pay", nil)
	exp := time.Now().UTC().Add(10 * time.Minute).Format(time.RFC3339)
	v2 := checkoutBody("t1", "op-pay", func(b map[string]any) {
		b["v"], b["total_minor"], b["scale"], b["site_domain"], b["expires"], b["nonce"] = planqueCheckoutLabelV2, 8420, 2, "papeterie-lumiere.example", exp, "AAECAwQFBgcICQoLDA0ODw"
	})
	if b, why := checkoutBlockOf(signUnder(t, key, planqueCheckoutLabelV2, v2), verify, false); why != "" || b.V != planqueCheckoutLabelV2 || b.TotalMinor == nil || *b.TotalMinor != 8420 {
		t.Fatalf("a v2 block signed as v2: %q %+v", why, b)
	}
	if b, why := checkoutBlockOf(signUnder(t, key, planqueCheckoutLabel, v1), verify, false); why != "" || b.V != planqueCheckoutLabel {
		t.Fatalf("a v1 block signed as v1: %q", why)
	}
	for name, raw := range map[string]json.RawMessage{
		"a v2 block signed as v1": signUnder(t, key, planqueCheckoutLabel, v2),
		"a v1 block signed as v2": signUnder(t, key, planqueCheckoutLabelV2, v1),
	} {
		if _, why := checkoutBlockOf(raw, verify, false); why == "" {
			t.Errorf("%s read", name)
		}
	}
	// v2 only: a v1 block isn't read, a v2 one is.
	if _, why := checkoutBlockOf(signUnder(t, key, planqueCheckoutLabel, v1), verify, true); why == "" {
		t.Error("a v1 block read once only v2 counts")
	}
	if _, why := checkoutBlockOf(signUnder(t, key, planqueCheckoutLabelV2, v2), verify, true); why != "" {
		t.Errorf("a v2 block once only v2 counts: %s", why)
	}
}

// A v2 block's nonce is taken when its pay is released, within the Card's limits or once the owner approved it, and
// never while it's held: the same pay may show it again, a block for another pay carrying the same nonce never.
// Category: authority
// Attack: a nonce planque issued for one pay comes back on another pay's block; or the owner's approval of a held pay
// is refused as a replay of its own block
func TestAV2NonceIsTakenWhenItsPayIsReleased(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	id := auth.Identity{Tenant: "t1", Subject: "agt_buy"}
	within := &mandate.PurchaseRule{Ways: []string{mandate.WayCardOnPage}, Mode: mandate.PurchaseWithinLimits, Currency: "EUR", PerPurchase: 10000, PerDay: 50000, PerHour: 3, PerDayCount: 5,
		Categories: []string{"stationary_office_supplies_printing_and_writing_paper"}}
	ask := *within
	ask.Mode = mandate.PurchaseAskEachTime
	exp := time.Now().UTC().Add(10 * time.Minute).Format(time.RFC3339)
	v2 := func(op string) json.RawMessage {
		return signUnder(t, key, planqueCheckoutLabelV2, checkoutBody("t1", op, func(b map[string]any) {
			b["v"], b["total_minor"], b["scale"], b["site_domain"], b["expires"], b["nonce"] = planqueCheckoutLabelV2, 8420, 2, "papeterie-lumiere.example", exp, "AAECAwQFBgcICQoLDA0ODw"
		}))
	}
	pay := &permit.Request{Tool: purchase.ToolBrowsePay, Audience: "https://planque.example/mcp/t1/g_web",
		Arguments: json.RawMessage(`{"url":"https://papeterie-lumiere.example/checkout","ref":"c7","planque_op":"op-pay"}`),
		Pins:      []permit.Pin{{Path: pinCheckoutTotal, Value: "8420"}, {Path: pinCheckoutCurrency, Value: "EUR"}}}
	f := &fakeOpener{rows: map[string]purchase.Row{}}
	h := &ProposalsHandler{logger: slog.New(slog.NewTextHandler(io.Discard, nil)), tenants: noRuntime{},
		purchaseOpening: &purchaseOpening{cases: f, rules: fakeRules{within}, verify: checkoutVerifier(&key.PublicKey)}}
	prop := func(op string) kiffproposal.ActionProposal {
		return kiffproposal.ActionProposal{ID: op, ActorID: "agt_buy", ActionName: "browse_pay_web"}
	}
	// Within the Card's limits: released, so the nonce is this pay's; the same pay again still is.
	if o, resp, stop := h.openPurchase(context.Background(), id, prop("op-a"), pay, v2("op-a")); stop || o == nil || !o.decided || f.nonces["AAECAwQFBgcICQoLDA0ODw"] != "op-a" {
		t.Fatalf("released within limits: %+v %+v %v", o, resp, f.nonces)
	}
	if _, resp, stop := h.openPurchase(context.Background(), id, prop("op-a"), pay, v2("op-a")); stop {
		t.Fatalf("the same pay again: %+v", resp)
	}
	// Another pay's block with the same nonce: refused, nothing bought.
	if o, resp, stop := h.openPurchase(context.Background(), id, prop("op-b"), pay, v2("op-b")); !stop || o != nil || resp.Reasons[0] != reasonPurchaseCheckout {
		t.Fatalf("a nonce on another pay: %v %+v", stop, resp)
	}

	// Asked each time: held, the nonce isn't taken; once approved, the same pay takes it.
	f = &fakeOpener{rows: map[string]purchase.Row{}}
	h.purchaseOpening = &purchaseOpening{cases: f, rules: fakeRules{&ask}, verify: checkoutVerifier(&key.PublicKey)}
	o, _, stop := h.openPurchase(context.Background(), id, prop("op-c"), pay, v2("op-c"))
	if stop || o.decided || len(f.nonces) != 0 {
		t.Fatalf("held: %+v %v", o, f.nonces)
	}
	r := f.rows[o.row.Case.CaseID]
	r.State = purchase.StateApproved
	f.rows[o.row.Case.CaseID] = r
	if o, resp, stop := h.openPurchase(context.Background(), id, prop("op-c"), pay, v2("op-c")); stop || !o.decided || f.nonces["AAECAwQFBgcICQoLDA0ODw"] != "op-c" {
		t.Fatalf("approved, then released: %+v %+v %v", o, resp, f.nonces)
	}
	// Released late: the gateway described the pay again on a fresh read, with a new nonce. The same total is
	// released and takes it; a total the page changed since the owner approved is refused, nothing bought.
	again := func(edit func(map[string]any)) json.RawMessage {
		return signUnder(t, key, planqueCheckoutLabelV2, checkoutBody("t1", "op-c", func(b map[string]any) {
			b["v"], b["total_minor"], b["scale"], b["site_domain"], b["expires"], b["nonce"] = planqueCheckoutLabelV2, 8420, 2, "papeterie-lumiere.example", exp, "BBECAwQFBgcICQoLDA0ODw"
			if edit != nil {
				edit(b)
			}
		}))
	}
	if o, resp, stop := h.openPurchase(context.Background(), id, prop("op-c"), pay, again(nil)); stop || !o.decided || f.nonces["BBECAwQFBgcICQoLDA0ODw"] != "op-c" {
		t.Fatalf("released late, the page unchanged: %+v %+v %v", o, resp, f.nonces)
	}
	moved := again(func(b map[string]any) { b["shipping"], b["total"], b["total_minor"] = "10.50", "85.20", 8520 })
	morePins := *pay
	morePins.Pins = []permit.Pin{{Path: pinCheckoutTotal, Value: "8520"}, {Path: pinCheckoutCurrency, Value: "EUR"}}
	if o, resp, stop := h.openPurchase(context.Background(), id, prop("op-c"), &morePins, moved); !stop || o != nil || resp.Reasons[0] != reasonPurchaseTotalChanged {
		t.Fatalf("released late, the total changed: %v %+v", stop, resp)
	}
}

// A v2 pay's permit carries the amount it pays, as the gateway pinned it from the block: the case's total and currency,
// exactly, each once, or nothing is bought.
// Category: authority
// Attack: a pay's permit pins another amount than the checkout's, so the relay would check the page against it
func TestAV2PayPermitPinsItsCheckoutsAmount(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	id := auth.Identity{Tenant: "t1", Subject: "agt_buy"}
	rule := &mandate.PurchaseRule{Ways: []string{mandate.WayCardOnPage}, Mode: mandate.PurchaseAskEachTime, Currency: "EUR", Categories: []string{"stationary_office_supplies_printing_and_writing_paper"}}
	exp := time.Now().UTC().Add(10 * time.Minute).Format(time.RFC3339)
	block := signUnder(t, key, planqueCheckoutLabelV2, checkoutBody("t1", "op-pay", func(b map[string]any) {
		b["v"], b["total_minor"], b["scale"], b["site_domain"], b["expires"], b["nonce"] = planqueCheckoutLabelV2, 8420, 2, "papeterie-lumiere.example", exp, "AAECAwQFBgcICQoLDA0ODw"
	}))
	prop := kiffproposal.ActionProposal{ID: "op-pay", ActorID: "agt_buy", ActionName: "browse_pay_web"}
	pay := func(pins ...permit.Pin) *permit.Request {
		return &permit.Request{Tool: purchase.ToolBrowsePay, Audience: "https://planque.example/mcp/t1/g_web",
			Arguments: json.RawMessage(`{"url":"https://papeterie-lumiere.example/checkout","ref":"c7","planque_op":"op-pay"}`), Pins: pins}
	}
	open := func(p *permit.Request) (bool, proposalResponse) {
		f := &fakeOpener{rows: map[string]purchase.Row{}}
		h := &ProposalsHandler{logger: slog.New(slog.NewTextHandler(io.Discard, nil)), tenants: noRuntime{},
			purchaseOpening: &purchaseOpening{cases: f, rules: fakeRules{rule}, verify: checkoutVerifier(&key.PublicKey)}}
		_, resp, stop := h.openPurchase(context.Background(), id, prop, p, block)
		return stop, resp
	}
	total, cur := permit.Pin{Path: pinCheckoutTotal, Value: "8420"}, permit.Pin{Path: pinCheckoutCurrency, Value: "EUR"}
	if stop, resp := open(pay(total, cur)); stop {
		t.Fatalf("the checkout's own amount pinned: %+v", resp)
	}
	for name, p := range map[string]*permit.Request{
		"no pins":              pay(),
		"another total":        pay(permit.Pin{Path: pinCheckoutTotal, Value: "842"}, cur),
		"another currency":     pay(total, permit.Pin{Path: pinCheckoutCurrency, Value: "USD"}),
		"a total not a string": pay(permit.Pin{Path: pinCheckoutTotal, Value: true}, cur),
		"no currency":          pay(total),
	} {
		if stop, resp := open(p); !stop || len(resp.Reasons) != 1 || resp.Reasons[0] != reasonPurchaseCheckout {
			t.Errorf("%s: %v %+v", name, stop, resp)
		}
	}
}

// planque's v2 vector (internal/purchase/testdata/checkout-v2.json, byte for byte planque's own): its block's signed
// bytes are KIFF's canonical form, it verifies under planque's v2 label and holds for its pay; each refused block,
// signed validly, is refused by KIFF for its own fault, and a v1 block isn't read once only v2 counts.
// Category: authority
// Attack: a block planque signed validly but with a fault of its own (a scale, an expiry, a nonce, a domain, a page, a
// decimal total) counts a browser pay
func TestPlanquesV2VectorIsReadAsPlanqueSignsIt(t *testing.T) {
	raw, err := os.ReadFile("../purchase/testdata/checkout-v2.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Label    string    `json:"label"`
		SPKI     string    `json:"spki"`
		Now      time.Time `json:"now"`
		Pay      struct{ Tenant, Op, Grant, URL, Ref string }
		Block    json.RawMessage `json:"block"`
		Sig      string          `json:"sig"`
		BytesB64 string          `json:"bytes_b64"`
		Refused  []struct {
			Name  string          `json:"name"`
			Label string          `json:"label"`
			Block json.RawMessage `json:"block"`
			Sig   string          `json:"sig"`
		} `json:"refused"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	der, _ := base64.RawURLEncoding.DecodeString(v.SPKI)
	pub, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		t.Fatal(err)
	}
	key := pub.(*ecdsa.PublicKey)
	verify := func(label string, b json.RawMessage, s string) bool { return verifyLabel(key, label, b, s) }
	canon, err := permit.Canonicalize(v.Block)
	if err != nil {
		t.Fatal(err)
	}
	signed, _ := base64.StdEncoding.DecodeString(v.BytesB64)
	if string(signed) != v.Label+"\x00"+string(canon) {
		t.Fatalf("KIFF's canonical bytes aren't planque's:\n%q\n%q", signed, v.Label+"\x00"+string(canon))
	}
	travel := func(block json.RawMessage, sig string) json.RawMessage {
		out, _ := json.Marshal(map[string]any{"block": block, "sig": sig})
		return out
	}
	args, _ := json.Marshal(map[string]string{"url": v.Pay.URL, "ref": v.Pay.Ref})
	b, why := checkoutBlockOf(travel(v.Block, v.Sig), verify, true)
	if why != "" || b.Check(v.Pay.Tenant, v.Pay.Op, v.Now) != nil || !samePage(args, b) || b.Grant != v.Pay.Grant {
		t.Fatalf("the vector's block: %q %v", why, b.Check(v.Pay.Tenant, v.Pay.Op, v.Now))
	}
	// Exactly as signed, merchant and delivery address included, it opens a case: its lines add up to its total (a
	// line's price is the line's total), and it's counted by total_minor.
	c, err := purchase.FromCheckout(purchase.Opening{Tenant: v.Pay.Tenant, Agent: "agt_vector", Checkout: b.URL, Request: b.Ref,
		Payer: purchase.Payer{Kind: "account", ID: v.Pay.Tenant}}, b.Read(), purchase.CardRule{Card: purchase.CardRef{ID: "card", Version: 1},
		Mode: "ask_each_time", Categories: []string{"stationery_stores_office_and_school_supply_stores"}})
	if err != nil || b.TotalMinor == nil || c.Price.Total != *b.TotalMinor {
		t.Fatalf("the vector's block opens no case: %v %+v", err, c.Price)
	}
	for _, r := range v.Refused {
		// Refused with v1 still read too: the label binding holds on its own, not only through v2-only.
		for _, v2Only := range []bool{true, false} {
			b, why := checkoutBlockOf(travel(r.Block, r.Sig), verify, v2Only)
			if why != "" {
				continue
			}
			if r.Name == "v1_decimal_total" && !v2Only {
				// A v1 block on Thune's path while v1 is still read: v2-only is what refuses it.
				continue
			}
			if err := b.Check(v.Pay.Tenant, v.Pay.Op, v.Now); err == nil && samePage(args, b) {
				t.Errorf("%s (v2 only %v): read and held", r.Name, v2Only)
			}
		}
		// Each is planque's valid signature under its own label: the refusal is KIFF's, never a bad signature.
		if !verify(r.Label, r.Block, r.Sig) {
			t.Errorf("%s: its signature doesn't hold under %s", r.Name, r.Label)
		}
	}
}

// Invariant: a grant's pay, served as "browse_pay_<mark>", opens its case as "browse_pay" does, and its case keeps that name for its pay's permit
// Category: authority
// Attack: a hosted browser's pay reaches KIFF under its grant's served name and is read as no pay at all, so no case opens and it's decided as a plain money call (a test purchase, 20 Dec)
// Refused: isPay reads the marked name (its describe still isn't a pay, and a name outside the pattern isn't one); the marked pay opens its case, and the case keeps the served name
func TestAGrantsMarkedPayOpensItsCase(t *testing.T) {
	args := json.RawMessage(`{"url":"https://papeterie-lumiere.example/checkout","ref":"c7","planque_op":"op-pay"}`)
	marked := &permit.Request{Tool: "browse_pay_k3x9", Audience: "https://planque.example/mcp/t1/g_web", Arguments: args}
	if !isPay(marked, "op-pay") || isPay(marked, "op-pay:describe") {
		t.Fatal("isPay on the marked pay")
	}
	for _, odd := range []string{"browse_pay_K3X9", "browse_pay_k3x9_2", "browse_payment"} {
		if isPay(&permit.Request{Tool: odd, Arguments: args}, "op-pay") {
			t.Errorf("isPay(%q)", odd)
		}
	}
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	id := auth.Identity{Tenant: "t1", Subject: "agt_buy"}
	prop := kiffproposal.ActionProposal{ID: "op-pay", ActorID: "agt_buy", ActionName: "browse_pay_k3x9"}
	rule := &mandate.PurchaseRule{Ways: []string{mandate.WayCardOnPage}, Mode: mandate.PurchaseWithinLimits, Currency: "EUR", PerPurchase: 10000, PerDay: 50000, PerHour: 3, PerDayCount: 5,
		Categories: []string{"stationary_office_supplies_printing_and_writing_paper"}, PriceRule: &mandate.PurchasePriceRule{UpTo: 200, For: []string{"shipping"}}}
	f := &fakeOpener{rows: map[string]purchase.Row{}}
	h := &ProposalsHandler{logger: slog.New(slog.NewTextHandler(io.Discard, nil)), tenants: noRuntime{},
		purchaseOpening: &purchaseOpening{cases: f, rules: fakeRules{rule}, verify: checkoutVerifier(&key.PublicKey)}}
	block := signUnder(t, key, planqueCheckoutLabel, checkoutBody("t1", "op-pay", nil))
	o, resp, stop := h.openPurchase(context.Background(), id, prop, marked, block)
	if stop || o == nil || o.row.Case.CaseID != purchase.CaseIDFor("t1", "op-pay") || o.row.Case.Price.Total != 8420 {
		t.Fatalf("the marked pay's case: %+v %+v", o, resp)
	}
	if page := f.pages[o.row.Case.CaseID]; page.Tool != "browse_pay_k3x9" || page.PayTool() != "browse_pay_k3x9" {
		t.Fatalf("the case's pay page: %+v", page)
	}
}

// Invariant: a purchase runs without its owner only up to the figure they signed, held against the most it can charge
// Category: money
// Attack: the shop shows 84.20 under a figure of 85.00, and the Card lets it charge 5.00 more; or the week's total is used;
// or the room can't be read
// Refused: the first two wait for the owner, with nothing decided and nothing refused; the last buys nothing. One past the
// ceiling they set is refused, and never asked
func TestACardBuysAloneUpToItsFigureAndAsksPastIt(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	id := auth.Identity{Tenant: "t1", Subject: "agt_buy"}
	pay := &permit.Request{Tool: purchase.ToolBrowsePay, Audience: "https://planque.example/mcp/t1/g_web",
		Arguments: json.RawMessage(`{"url":"https://papeterie-lumiere.example/checkout","ref":"c7","planque_op":"op-pay"}`)}
	for _, c := range []struct {
		name   string
		rule   func(*mandate.PurchaseRule)
		alone  error
		want   string // decided, held or refused
		reason string
	}{
		{"under the figure", func(r *mandate.PurchaseRule) { r.AloneUpTo = 8420 }, nil, "decided", ""},
		{"over the figure", func(r *mandate.PurchaseRule) { r.AloneUpTo = 8419 }, nil, "held", ""},
		{"under it as shown, over it as it may charge", func(r *mandate.PurchaseRule) {
			r.AloneUpTo, r.PriceRule = 8500, &mandate.PurchasePriceRule{UpTo: 500, For: []string{"shipping"}}
		}, nil, "held", ""},
		{"past its total", func(r *mandate.PurchaseRule) { r.AloneUpTo = 9000 }, purchase.ErrOutsideLimits, "held", ""},
		{"its room unread", func(r *mandate.PurchaseRule) { r.AloneUpTo = 9000 }, errors.New("away"), "refused", reasonPurchaseCase},
		{"inside a total alone", func(r *mandate.PurchaseRule) { r.AloneUpTo, r.PerWeek = 9000, 9000 }, nil, "decided", ""},
		{"over a total alone", func(r *mandate.PurchaseRule) { r.AloneUpTo, r.PerWeek = 8000, 8000 }, nil, "held", ""},
		{"past the ceiling they set", func(r *mandate.PurchaseRule) { r.AloneUpTo, r.PerPurchase = 3000, 8000 }, nil, "refused", reasonPurchaseOverCard},
	} {
		rule := &mandate.PurchaseRule{Ways: []string{mandate.WayCardOnPage}, Mode: mandate.PurchaseAsksAbove, Currency: "EUR", PerWeek: 50000,
			Categories: []string{"stationary_office_supplies_printing_and_writing_paper"}}
		c.rule(rule)
		f := &fakeOpener{rows: map[string]purchase.Row{}, alone: c.alone}
		h := &ProposalsHandler{logger: slog.New(slog.NewTextHandler(io.Discard, nil)), tenants: noRuntime{},
			purchaseOpening: &purchaseOpening{cases: f, rules: fakeRules{rule}, verify: checkoutVerifier(&key.PublicKey)}}
		o, resp, stop := h.openPurchase(context.Background(), id, kiffproposal.ActionProposal{ID: "op-pay", ActorID: "agt_buy", ActionName: "browse_pay_web"},
			pay, signUnder(t, key, planqueCheckoutLabel, checkoutBody("t1", "op-pay", nil)))
		got := "held"
		switch {
		case stop:
			got = "refused"
		case o.decided:
			got = "decided"
		}
		if got != c.want || (f.decided != nil) != (c.want == "decided") {
			t.Errorf("%s: %s, want %s (%+v)", c.name, got, c.want, resp)
		}
		if c.reason != "" && (len(resp.Reasons) != 1 || resp.Reasons[0] != c.reason) {
			t.Errorf("%s: refused for %v, want %s", c.name, resp.Reasons, c.reason)
		}
	}
}

// Invariant: a purchase whose price KIFF can't read never goes by itself, however much is left of its total
// Category: money
// Attack: "up to €500 a week, by yourself", and a checkout that shows no total, one that isn't its lines' sum, or none in money
// Refused: each opens no case, so nothing is decided, held or counted
func TestAPurchaseWithNoPriceReadNeverGoesByItself(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	id := auth.Identity{Tenant: "t1", Subject: "agt_buy"}
	pay := &permit.Request{Tool: purchase.ToolBrowsePay, Audience: "https://planque.example/mcp/t1/g_web",
		Arguments: json.RawMessage(`{"url":"https://papeterie-lumiere.example/checkout","ref":"c7","planque_op":"op-pay"}`)}
	for name, edit := range map[string]func(map[string]any){
		"no total":                    func(b map[string]any) { delete(b, "total") },
		"a total of nothing":          func(b map[string]any) { b["total"] = 0 },
		"one that isn't its lines'":   func(b map[string]any) { b["total"] = 100 },
		"one below nothing":           func(b map[string]any) { b["total"] = -8420 },
		"no line that says its price": func(b map[string]any) { b["lines"] = []any{} },
	} {
		rule := &mandate.PurchaseRule{Ways: []string{mandate.WayCardOnPage}, Mode: mandate.PurchaseAsksAbove, Currency: "EUR", AloneUpTo: 50000, PerWeek: 50000,
			Categories: []string{"stationary_office_supplies_printing_and_writing_paper"}}
		f := &fakeOpener{rows: map[string]purchase.Row{}}
		h := &ProposalsHandler{logger: slog.New(slog.NewTextHandler(io.Discard, nil)), tenants: noRuntime{},
			purchaseOpening: &purchaseOpening{cases: f, rules: fakeRules{rule}, verify: checkoutVerifier(&key.PublicKey)}}
		_, resp, stop := h.openPurchase(context.Background(), id, kiffproposal.ActionProposal{ID: "op-pay", ActorID: "agt_buy", ActionName: "browse_pay_web"},
			pay, signUnder(t, key, planqueCheckoutLabel, checkoutBody("t1", "op-pay", edit)))
		if !stop || f.decided != nil || len(f.rows) != 0 || len(resp.Reasons) != 1 || resp.Reasons[0] != reasonPurchaseCheckout {
			t.Errorf("%s: stopped %v, decided %+v, %d cases: %+v", name, stop, f.decided, len(f.rows), resp)
		}
	}
}
