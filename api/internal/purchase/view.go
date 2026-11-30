package purchase

import (
	"fmt"
	"strings"

	"github.com/kiff/cloud/api/internal/words"
)

// Approval is a held purchase as the apps draw it (contracts/purchase.json
// approval.value): the case version, its digest, and every line in KIFF's
// words, in the reader's language (words.PurchaseHold). The shop's and the
// items' names, the amounts and the address are never translated.
type Approval struct {
	CaseID  string        `json:"case_id"`
	Version int           `json:"version"`
	Digest  string        `json:"digest"`
	Words   ApprovalWords `json:"words"`
}

// ApprovalWords are the lines the apps draw, none composed by the apps.
type ApprovalWords struct {
	Title     string `json:"title"`
	Subtitle  string `json:"subtitle"`
	Total     string `json:"total"`
	TotalNote string `json:"total_note"`
	Delivery  string `json:"delivery"`
	ShowMore  string `json:"show_more"`
	// ShowLess is the toggle's words while the lines are open.
	ShowLess     string      `json:"show_less"`
	Lines        []WordsLine `json:"lines"`
	Charges      []WordsLine `json:"charges"`
	PriceRule    string      `json:"price_rule,omitempty"`
	Grant        string      `json:"grant"`
	BuysNow      string      `json:"buys_now"`
	NothingUntil string      `json:"nothing_until"`
	Reason       string      `json:"reason"`
	Prompt       string      `json:"prompt"`
	// BoughtFor, Card and Statement are needs-from-kiff item 15's lines:
	// who sells it and who buys it, the Card it's bought under (its name,
	// when it has one), and what the owner's statement will show, said as
	// not known yet on a first purchase at the shop, never guessed.
	BoughtFor string `json:"bought_for"`
	Card      string `json:"card,omitempty"`
	Statement string `json:"statement"`
}

// ApprovalExtra is what the held case's words need beyond the case: its
// Card's name, the statement name KIFF learned for its shop ("" before a
// first settled order there), and the reader's language ("" is English).
type ApprovalExtra struct {
	CardName  string
	Statement string
	Lang      words.Lang
}

// WordsLine is one line of the open list.
type WordsLine struct {
	Name     string `json:"name"`
	Quantity string `json:"quantity,omitempty"`
	Amount   string `json:"amount"`
}

// ApprovalOf is the held case version as the apps draw it, with nothing
// known beyond the case.
func ApprovalOf(r Row) Approval { return ApprovalWith(r, ApprovalExtra{}) }

// ApprovalWith is the held case version as the apps draw it, with its Card's
// name and its shop's statement name when KIFF has them.
func ApprovalWith(r Row, x ApprovalExtra) Approval {
	c := r.Case
	h := words.Of(x.Lang)
	money := func(v int64) string { return Money(v, c.Currency) }
	w := ApprovalWords{
		Title:        h.HoldBuyFrom(c.Merchant.Name),
		Subtitle:     c.Merchant.Site,
		Total:        money(c.Price.Total),
		TotalNote:    h.HoldTotalNote,
		Delivery:     addressLine(c.Delivery),
		ShowMore:     h.HoldShowMore,
		ShowLess:     h.HoldShowLess,
		Grant:        h.HoldGrant(money(c.Price.Max)),
		BuysNow:      h.HoldBuysNow,
		NothingUntil: h.HoldNothingUntil,
		Reason:       reasonFor(c.Mode, h),
		Prompt:       h.HoldPrompt(c.Merchant.Name, money(c.Price.Total)),
		BoughtFor:    h.HoldBoughtFor(c.Merchant.Name),
		Statement:    h.HoldStatementUnknown,
	}
	if n := strings.TrimSpace(x.CardName); n != "" {
		w.Card = h.HoldUnderCard(n)
	}
	if d := strings.TrimSpace(x.Statement); d != "" {
		w.Statement = h.HoldStatement(d)
	}
	for _, l := range c.Lines {
		w.Lines = append(w.Lines, WordsLine{Name: l.Name, Quantity: fmt.Sprintf("× %d", l.Quantity), Amount: money(l.Amount)})
	}
	if c.Price.Shipping > 0 {
		w.Charges = append(w.Charges, WordsLine{Name: h.HoldShipping, Amount: money(c.Price.Shipping)})
	}
	// Which one KIFF read from the figures, never the page's word alone: VAT in
	// the total is shown, not added; VAT on top is added.
	if c.Price.Tax > 0 && c.Price.TaxIncluded {
		w.Charges = append(w.Charges, WordsLine{Name: h.HoldVATIncluded, Amount: money(c.Price.Tax)})
	} else if c.Price.Tax > 0 {
		w.Charges = append(w.Charges, WordsLine{Name: h.HoldVATOnTop, Amount: money(c.Price.Tax)})
	}
	if p := c.Price.Rule; p != nil {
		w.PriceRule = h.HoldPriceRule(money(p.UpTo), priceReasons(p.For, h))
	}
	return Approval{CaseID: c.CaseID, Version: c.Version, Digest: r.Digest, Words: w}
}

// priceReasons are a price rule's reasons in the reader's words (the Card's
// PriceReasons), joined by the language's "and"; a reason KIFF has no word
// for is kept as the rule says it.
func priceReasons(reasons []string, h *words.Words) string {
	out := make([]string, 0, len(reasons))
	for _, r := range reasons {
		if w, ok := h.PriceReasons[r]; ok && w != "" {
			out = append(out, w)
			continue
		}
		out = append(out, r)
	}
	return strings.Join(out, h.HoldAnd)
}

func reasonFor(mode string, h *words.Words) string {
	if mode == "within_limits" {
		return h.HoldReasonOutsideLimits
	}
	return h.HoldReasonAsksEachTime
}

// Money writes minor units in a currency, as the apps show amounts: the
// symbol for the euro, the pound and the dollar, else the code.
func Money(v int64, currency string) string {
	sign := ""
	if v < 0 {
		sign, v = "-", -v
	}
	n := fmt.Sprintf("%d.%02d", v/100, v%100)
	switch currency {
	case "EUR":
		return sign + "€" + n
	case "GBP":
		return sign + "£" + n
	case "USD":
		return sign + "$" + n
	}
	return sign + n + " " + currency
}

func addressLine(a Address) string {
	parts := []string{}
	for _, p := range []string{a.Name, a.Line1, a.Line2, strings.TrimSpace(a.PostalCode + " " + a.City), a.Region, a.Country} {
		if strings.TrimSpace(p) != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, ", ")
}
