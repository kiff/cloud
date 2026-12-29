package mandate

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/kiff/cloud/contract"
)

// A purchase that goes by itself needs the shop's pages first: something is chosen and put in a cart. A Card whose owner lets
// it buy up to a figure may hold that beside its pay, for the pages of that pay's own connection. So it ends with the Card, and
// where the Card asks for each purchase, each of those calls asks too.

// FillsIn is the tool whose calls go under g's purchase, or "": the one that fills in and clicks on the pages of the
// connection g pays by, where g lets any purchase go without its owner.
func (g Grant) FillsIn() string {
	if !g.Purchase.DecidesAlone() {
		return ""
	}
	return contract.ActBesidePay(g.Action)
}

// FillsToBuy says whether m holds action as what its purchases need: granted beside the pay it's for, with no limit or kind of
// its own but KIFF's ceiling, and open to what can't be undone, so that what a purchase doesn't need asks and isn't refused.
func (m Mandate) FillsToBuy(action string) bool {
	if action == "" || slices.ContainsFunc(m.Aggregates, func(a Aggregate) bool { return !a.Guard() }) || !slices.ContainsFunc(m.Grants, func(g Grant) bool { return g.FillsIn() == action }) {
		return false
	}
	held := false
	for _, g := range m.Grants {
		if g.Action != action {
			continue
		}
		if held = g.OpensClass(ClassIrreversible); !held || len(g.PerAction) > 0 || g.Kind != "" || g.Purchase != nil {
			return false
		}
	}
	return held
}

// ToBuy says whether req, a call that does no more than a purchase needs and types texts, goes under a purchase's yes: every
// Card in force for it holds it so, and each text is of the delivery address that Card's owner signed. held says whether any
// of them does: there a text that isn't of it asks, whatever else would let the call go.
//
// says is for a call that sends numbers which no field of the page shows and no step types: how many, as a shop's button has
// it. Nobody reads them where nobody is asked, so it goes only where each of those Cards also has a total for its purchases,
// which the pay is held to whatever ends up in the cart.
//
// at is the site it all happens on, for a call that types such a text or sends a form with their name and address in it. Their
// address goes to a shop that each of those Cards names, inside a total, and asks anywhere else: with no site said, or no shop
// named, it asks.
func ToBuy(ms []Mandate, req Request, texts []string, says bool, at string, now time.Time) (goes, held bool) {
	theirs := at != "" || len(texts) > 0
	goes = true
	for _, m := range ms {
		if !appliesTo(m, req) || !m.Active(now) {
			continue
		}
		fills := m.FillsToBuy(req.Action)
		held = held || fills
		goes = goes && fills && (!says && at == "" || m.buysInATotal(req.Action)) && (!theirs || m.buysAt(req.Action, at)) && !slices.ContainsFunc(texts, func(t string) bool { return !m.deliversTo(t) })
	}
	return goes && held, held
}

// AddressElsewhere says whether req asks for one thing alone: it types or sends the address its Cards' owner signed, at a site that
// is no shop on them. named says whether any of them names a shop.
func AddressElsewhere(ms []Mandate, req Request, texts []string, at string, now time.Time) (elsewhere, named bool) {
	if goes, _ := ToBuy(ms, req, texts, true, at, now); at == "" || goes {
		return false, false
	}
	there := slices.Clone(ms)
	for i, m := range there {
		if !appliesTo(m, req) || !m.Active(now) {
			continue
		}
		there[i].Grants = slices.Clone(m.Grants)
		for j, g := range m.Grants {
			if g.FillsIn() == "" {
				continue
			}
			named = named || g.FillsIn() == req.Action && len(g.Purchase.Shops) > 0
			p := *g.Purchase
			p.Shops = []string{at}
			there[i].Grants[j].Purchase = &p
		}
	}
	goes, _ := ToBuy(there, req, texts, true, at, now)
	return goes, goes && named
}

// buysInATotal says whether every purchase that action's calls go under is held to a total m's owner signed.
func (m Mandate) buysInATotal(action string) bool {
	return !slices.ContainsFunc(m.Grants, func(g Grant) bool { return g.FillsIn() == action && len(g.Purchase.Totals()) == 0 })
}

// buysAt says whether site is at a shop that every purchase action's calls go under names.
func (m Mandate) buysAt(action, site string) bool {
	return !slices.ContainsFunc(m.Grants, func(g Grant) bool { return g.FillsIn() == action && !contract.OnSites(site, g.Purchase.Shops) })
}

// deliversTo says whether text is one line of an address m's purchases go to, compared whole.
func (m Mandate) deliversTo(text string) bool {
	plain := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	if text = plain(text); text == "" {
		return false
	}
	for _, g := range m.Grants {
		if g.FillsIn() == "" {
			continue
		}
		to := g.Purchase.DeliverAlso
		if g.Purchase.DeliverTo != nil {
			to = append([]DeliveryAddress{*g.Purchase.DeliverTo}, to...)
		}
		for _, a := range to {
			if slices.ContainsFunc([]string{a.Name, a.Line1, a.Line2, a.PostalCode, a.City, a.Region, a.Country}, func(s string) bool { return strings.EqualFold(plain(s), text) }) {
				return true
			}
		}
	}
	return false
}

// AddressElsewhere is AddressElsewhere over the Cards of req's subject. It words a hold and decides nothing.
func (a *Authorizer) AddressElsewhere(ctx context.Context, tenantID string, req Request, texts []string, at string) (elsewhere, named bool) {
	if a == nil {
		return false, false
	}
	ms, err := a.store.ForSubject(ctx, tenantID, req.Subject)
	if err != nil {
		return false, false
	}
	return AddressElsewhere(ms, req, texts, at, a.now())
}

// ToBuy is ToBuy over the Cards of req's subject. An error is never a yes.
func (a *Authorizer) ToBuy(ctx context.Context, tenantID string, req Request, texts []string, says bool, at string) (goes, held bool, err error) {
	if a == nil {
		return false, false, nil
	}
	ms, err := a.store.ForSubject(ctx, tenantID, req.Subject)
	if err != nil {
		return false, false, fmt.Errorf("%w: load mandates: %v", ErrUsageUnavailable, err)
	}
	goes, held = ToBuy(ms, req, texts, says, at, a.now())
	return goes, held, nil
}
