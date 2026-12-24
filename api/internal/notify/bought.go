package notify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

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
