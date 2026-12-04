package words

import (
	"strconv"
	"strings"
)

// Upgrade is the lines of app.kiff.dev/upgrade, where a signed-in person buys
// a plan or a pack of credits on the web: the plan cards, the packs, the
// Company strip, and the page after paying. A field ending in F is a
// template, filled through the methods below. The plans' and packs' own
// lines (who a plan is for, its badge, what's included, the price and the
// renewal line) are KIFF's, in the offering (GET /v1/offering); these are
// the lines around them.
type Upgrade struct {
	PageTitle, Back string
	// SignedInF: {name}, the signed-in person.
	SignedInF, ManagesBilling string
	Heading, Lead             string
	YourPlan, NoneYet         string
	// ChooseF: {plan}, a plan's name.
	ChooseF string
	// BillingOnly is drawn under the plans; to someone who can't manage the
	// account's billing, it stands where Buy would.
	BillingOnly, Buy string
	// CompanyPriceF: {price} a seat, {credits} a seat, {credit_price} a
	// credit past them.
	CompanyTitle, CompanyPriceF, CompanySetup, TalkToUs string
	StripeLine, JapanNotice, PricingDetails             string
	// PaidTitleF: {plan}. PaidBodyF: {credits} and {date}, the next renewal.
	// PackPaidF: {credits}.
	PaidTitleF, PaidBodyF, PaidApp, PackPaidF string
	OpenTafs, GoBackApp, BackToPlans, Receipt string

	// The tafs apps' own lines for the account, the language menu and the
	// terms (settings.your_account, settings.language_title, settings.terms).
	YourAccount, LanguageTitle, Terms string
	// The labels the apps' plan screens draw beside the offering's lines:
	// PerThousandF is a price per 1,000 credits ({price}, and {n} the
	// number 1,000), WhatYouGet heads a plan's included list, CurrentPlan
	// marks the account's plan.
	PerThousandF, WhatYouGet, CurrentPlan string
	// CheckoutFailed is said when a checkout didn't open, LoadFailed when
	// the offering couldn't be read, and Confirming heads the paid page
	// until KIFF shows what was bought: it claims no payment, since coming
	// back from Stripe proves none.
	CheckoutFailed, LoadFailed, Confirming string
	// A Solo tier changed in place on kiff.dev (tier_changes_web): the confirm
	// sheet's line for what an upgrade invoices today (ChangeChargeF:
	// {amount}, formatted), its button, and what's said when the card was
	// declined, a change already waits, or the change didn't go through.
	ChangeChargeF, ConfirmChange, ChangeDeclined, ChangeWaiting, ChangeFailed string

	numbers numberFormat
}

// numberFormat writes a whole number as KIFF's plan lines do in a language
// (api/internal/words): a separator every three digits from minGroup digits
// on, in the language's own digits where it doesn't write 0-9.
type numberFormat struct {
	sep      string
	minGroup int
	digits   string
}

func (f numberFormat) write(n int64) string {
	s := strconv.FormatInt(n, 10)
	if f.minGroup > 0 && len(strings.TrimPrefix(s, "-")) >= f.minGroup {
		start := 0
		if s[0] == '-' {
			start = 1
		}
		for i := len(s) - 3; i > start; i -= 3 {
			s = s[:i] + f.sep + s[i:]
		}
	}
	if f.digits == "" {
		return s
	}
	ds := []rune(f.digits)
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(ds[r-'0'])
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Number is n written in the page's language.
func (u Upgrade) Number(n int64) string { return u.numbers.write(n) }

func (u Upgrade) SignedIn(name string) string { return strings.ReplaceAll(u.SignedInF, "{name}", name) }
func (u Upgrade) Choose(plan string) string   { return strings.ReplaceAll(u.ChooseF, "{plan}", plan) }
func (u Upgrade) PaidTitle(plan string) string {
	return strings.ReplaceAll(u.PaidTitleF, "{plan}", plan)
}

// ChangeCharge is what an upgrade invoices today, amount already formatted.
func (u Upgrade) ChangeCharge(amount string) string {
	return strings.ReplaceAll(u.ChangeChargeF, "{amount}", amount)
}

// PackPaid says a pack of credits was added.
func (u Upgrade) PackPaid(credits int64) string {
	return strings.ReplaceAll(u.PackPaidF, "{credits}", u.Number(credits))
}

// CompanyPrice is Company's line: price a seat, credits a seat, and
// creditPrice a credit past them. The prices come formatted.
func (u Upgrade) CompanyPrice(price string, credits int64, creditPrice string) string {
	return strings.NewReplacer("{price}", price, "{credits}", u.Number(credits), "{credit_price}", creditPrice).Replace(u.CompanyPriceF)
}

// PerThousand is price, the price of 1,000 credits, as the plan cards say it.
func (u Upgrade) PerThousand(price string) string {
	return strings.NewReplacer("{price}", price, "{n}", u.Number(1000)).Replace(u.PerThousandF)
}

// UpgradeIn is /upgrade's lines in lang (a tag UpgradeTag gave), English's
// for any other.
func UpgradeIn(lang string) Upgrade {
	if u, ok := upgrade[lang]; ok {
		return u
	}
	return upgrade["en"]
}

// UpgradeTag is tag as one of UpgradeLanguages, or "" when it is none. Case
// doesn't matter, and the apps' own spellings of three are read too:
// "zh-Hant" is "zh", "sr-Latn" is "sr", and "pt-BR" (or "pt_BR") is itself.
func UpgradeTag(tag string) string {
	t := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(tag), "_", "-"))
	switch t {
	case "zh-hant":
		return "zh"
	case "sr-latn":
		return "sr"
	case "pt-br":
		return "pt-BR"
	}
	if _, ok := upgrade[t]; ok && t != "" {
		return t
	}
	return ""
}

// UpgradeFromHeader is /upgrade's language for an Accept-Language header: the
// tag with the highest q it speaks, the earlier on a tie, English when none.
// A regional tag counts as its language ("de-AT" is "de"), except Brazilian
// Portuguese, which is its own; Chinese counts only in Traditional script
// (zh-Hant, or zh-TW, zh-HK, zh-MO), and Serbian only in Latin script or
// unmarked. q=0 is refused.
func UpgradeFromHeader(header string) string {
	best, bestQ := "en", 0.0
	for i, part := range strings.Split(header, ",") {
		if i >= 20 {
			break
		}
		tag, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		q := 1.0
		if v, ok := strings.CutPrefix(strings.TrimSpace(params), "q="); ok {
			f, err := strconv.ParseFloat(v, 64)
			if err != nil || f > 1 {
				continue
			}
			q = f
		}
		if l := headerTag(tag); l != "" && q > bestQ {
			best, bestQ = l, q
		}
	}
	return best
}

func headerTag(tag string) string {
	t := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(tag), "_", "-"))
	primary, rest, _ := strings.Cut(t, "-")
	switch primary {
	case "pt":
		if rest == "br" || strings.HasPrefix(rest, "br-") {
			return "pt-BR"
		}
	case "zh":
		for _, ok := range []string{"hant", "tw", "hk", "mo"} {
			if rest == ok || strings.HasPrefix(rest, ok+"-") {
				return "zh"
			}
		}
		return ""
	case "sr":
		if rest == "" || rest == "latn" || strings.HasPrefix(rest, "latn-") {
			return "sr"
		}
		return ""
	}
	return UpgradeTag(primary)
}
