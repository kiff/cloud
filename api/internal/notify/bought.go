package notify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/kiff/cloud/api/internal/words"
)

// Bought is a purchase a Card decided, as its account is told of it.
type Bought struct {
	// Key names the purchase: an email tried again under it is sent once.
	Key string
	// Agent, Amount and Shop are as a line writes them.
	Agent, Amount, Shop string
	// Test: on test money.
	Test bool
	// StopURL is the page where its owner has it ask every time.
	StopURL string
	Lang    words.Lang
}

// BoughtByCard tells to of a purchase its Card decided.
func (r *ResendNotifier) BoughtByCard(ctx context.Context, to string, b Bought) error {
	e, lang := words.BoughtEmailFor(b.Lang)
	said := func(line string) string { return e.Said(line, b.Agent, b.Amount, b.Shop) }
	lead, paras := said(e.Body), []string{}
	if b.Test {
		paras = append(paras, e.Test)
	}
	paras = append(paras, e.Stop)
	text := lead
	for _, p := range paras {
		text += "\n\n" + p
	}
	text += "\n" + b.StopURL + "\n\n" + e.Start
	h := sha256.Sum256([]byte(to))
	return r.sendMail(ctx, to, said(e.Subject), text, "bought/"+b.Key+"/"+hex.EncodeToString(h[:16]),
		mail{Lang: lang, Lead: lead, Paras: paras, Buttons: []mailButton{{Label: e.StopButton, URL: b.StopURL}}, Small: []string{e.Start}})
}

// Charged is money taken for a purchase that was over with nothing bought, or on a card that no purchase is tied to.
type Charged struct {
	// Key is the charge's own id: one mail of it goes to each person.
	Key string
	// Amount is written as its reader's language has it, and Shop is "" where the shop has no name to read.
	Amount, Shop string
	// NoPurchase is that no purchase is tied to it: every taf asks since, and not only one.
	NoPurchase, Test bool
	Lang             words.Lang
}

// ChargedLate tells to of such a charge.
func (r *ResendNotifier) ChargedLate(ctx context.Context, to string, c Charged) error {
	w, lang := words.LateChargeFor(c.Lang)
	shop := c.Shop
	if shop == "" {
		shop = w.Shop
	}
	said := func(line string) string { return w.Said(line, c.Amount, shop) }
	subject, lead, paused := said(w.Title), said(w.Title)+".", w.Paused
	if c.NoPurchase {
		subject, lead, paused = strings.TrimRight(said(w.NoPurchase), "."), said(w.NoPurchase), w.PausedAll
	}
	var paras []string
	if c.Test {
		e, _ := words.BoughtEmailFor(c.Lang)
		paras = append(paras, e.Test)
	}
	paras = append(paras, paused, w.AskSaid(c.Amount, shop), w.Open)
	text := lead
	for _, p := range paras {
		text += "\n\n" + p
	}
	h := sha256.Sum256([]byte(to))
	return r.sendMail(ctx, to, subject, text, "charged/"+c.Key+"/"+hex.EncodeToString(h[:16]), mail{Lang: lang, Lead: lead, Paras: paras})
}
