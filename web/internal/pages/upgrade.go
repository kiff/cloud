package pages

import (
	"time"

	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kiff/cloud/web/internal/apiclient"
	"github.com/kiff/cloud/web/internal/components"
	"github.com/kiff/cloud/web/internal/words"
)

// UpgradePath is the web's one point of sale, on the app host: a signed-in
// person chooses a plan or a pack of credits for their account and pays on
// Stripe's page.
const UpgradePath = "/upgrade"

// UpgradeBuyPath is where a Buy posts the offering id.
const UpgradeBuyPath = "/upgrade/buy"

// UpgradeChangePath is the confirm sheet for changing a Solo tier in place
// on kiff.dev (GET, ?plan=), and where it posts the change.
const UpgradeChangePath = "/upgrade/change"

// TafsAppLink is the one link that opens the tafs app on Windows from this
// page, paid or not: it brings a running tafs to the front, which reads the
// account again. It's fixed: nothing a request sends, the item or the
// payment, is ever part of it.
const TafsAppLink = "tafs://upgrade/done"

// CompanyCheckoutPath starts Company's checkout for the signed-in account,
// as Settings does.
const CompanyCheckoutPath = "/dashboard/checkout?plan=team"

// CompanyMail is the way to a person about Company when no booking link is
// configured, as on /tafs/pricing.
const CompanyMail = "mailto:gabriel@kiff.dev?subject=KIFF%20Company"

// Company's price, as /tafs/pricing states it (tafs_pricing.go): a seat a
// month (plus VAT), the credits a seat brings, and a credit past them, in
// cents.
const (
	companySeatCents   = CompanySeatCents
	companySeatCredits = CompanySeatCredits
	companyCreditCents = CompanyCreditCents / 100
)

// UpgradeParams are the only query parameters /upgrade reads; anything else
// is dropped before the page or sign-in sees the request. Plan and Pack
// preselect an item, and count only when the offering lists that id; Lang
// is one of the languages the page speaks; From is "windows" or ""; Paid is
// "plan", "pack" or "". There is no parameter that sends the browser
// anywhere.
type UpgradeParams struct {
	Plan, Pack, Lang, From, Paid string
}

// upgradeID is the shape of an offering id ("solo_plus", "credits-500").
var upgradeID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// ParseUpgradeParams keeps the allowed parameters of q, each to its allowed
// values; anything else is "".
func ParseUpgradeParams(q url.Values) UpgradeParams {
	var p UpgradeParams
	if v := q.Get("plan"); upgradeID.MatchString(v) {
		p.Plan = v
	}
	if v := q.Get("pack"); upgradeID.MatchString(v) {
		p.Pack = v
	}
	p.Lang = words.UpgradeTag(q.Get("lang"))
	if q.Get("from") == "windows" {
		p.From = "windows"
	}
	if v := q.Get("paid"); v == "plan" || v == "pack" {
		p.Paid = v
	}
	return p
}

// Encode is p as a query string, in a fixed order, without empty values.
func (p UpgradeParams) Encode() string {
	q := url.Values{}
	for k, v := range map[string]string{"plan": p.Plan, "pack": p.Pack, "lang": p.Lang, "from": p.From, "paid": p.Paid} {
		if v != "" {
			q.Set(k, v)
		}
	}
	return q.Encode()
}

// BuyURL is the Buy's address with p's language and app, and nothing else:
// a Buy posted after the session ended signs in and comes back to it, and
// its GET goes to the page with them.
func (p UpgradeParams) BuyURL() string {
	if q := (UpgradeParams{Lang: p.Lang, From: p.From}).Encode(); q != "" {
		return UpgradeBuyPath + "?" + q
	}
	return UpgradeBuyPath
}

// ChangeURL is the confirm sheet for changing to plan, with p's language
// and app.
func (p UpgradeParams) ChangeURL(plan string) string {
	q := (UpgradeParams{Lang: p.Lang, From: p.From}).Encode()
	v := "plan=" + url.QueryEscape(plan)
	if q != "" {
		v += "&" + q
	}
	return UpgradeChangePath + "?" + v
}

// URL is /upgrade with p.
func (p UpgradeParams) URL() string {
	if q := p.Encode(); q != "" {
		return UpgradePath + "?" + q
	}
	return UpgradePath
}

// UpgradeView is what /upgrade draws.
type UpgradeView struct {
	Lang string
	W    words.Upgrade
	// Params are the request's allowed parameters, Lang filled with the
	// page's language.
	Params UpgradeParams

	// The account that pays: its name and the signed-in person's email.
	// KnowsAccount is false when they couldn't be read; then nothing can
	// be bought from the page.
	KnowsAccount bool
	AccountName  string
	Email        string
	// ManagesBilling: the person holds billing.manage on the account, so
	// the page offers Buy. The API refuses anyone else's checkout anyway.
	ManagesBilling bool

	Offering *apiclient.Offering
	// LoadError says the offering couldn't be read.
	LoadError string
	// Flash is a checkout that didn't open, or a change that didn't go
	// through; Notice is a change made (a downgrade's date, from KIFF).
	Flash, Notice string

	// Change is the confirm sheet for changing the account's Solo tier in
	// place, drawn instead of the plans.
	Change *UpgradeChange

	// AccountID is the account the page shows, which each Buy posts: the
	// Buy buys nothing unless it is still the request's selected account.
	AccountID string

	// PaidItem is the item this browser last went to pay for, as the fresh
	// offering lists it: which item the paid page waits for, never proof
	// that it was bought.
	PaidItem *apiclient.OfferingItem

	// TalkURL is Company's way to a person.
	TalkURL string
}

// UpgradeChange is the confirm sheet: the plan chosen as the offering lists
// it, what KIFF says the change would do, the key that makes the change
// once, and what went wrong last time, if anything.
type UpgradeChange struct {
	Item    apiclient.OfferingItem
	Preview *apiclient.TierPreview
	Key     string
	Error   string
}

// current is the plan the sheet was drawn on, which it posts back.
func (c UpgradeChange) current() string {
	if c.Preview == nil {
		return ""
	}
	return c.Preview.Current
}

// pricedAt is the time the sheet's charge is priced at, which it posts back;
// "" for a change that invoices nothing now.
func (c UpgradeChange) pricedAt() string {
	if c.Preview == nil || c.Preview.PricedAt == nil {
		return ""
	}
	return c.Preview.PricedAt.UTC().Format(time.RFC3339)
}

// charge is what an upgrade invoices today, as the sheet says it; "" for a
// change that invoices nothing now.
func (c UpgradeChange) charge() string {
	if c.Preview == nil || c.Preview.Change != "now" || c.Preview.Charge == nil {
		return ""
	}
	return c.Preview.Charge.Text
}

// CanBuy says Buy buttons are drawn: the paying account is known and the
// person manages its billing.
func (v UpgradeView) CanBuy() bool { return v.KnowsAccount && v.ManagesBilling && v.AccountID != "" }

// Windows says the page was opened from the Windows app.
func (v UpgradeView) Windows() bool { return v.Params.From == "windows" }

// selectedPlan is the plan the page opens on: the one ?plan= names, when
// the offering lists it; else the featured plan; else the first.
func (v UpgradeView) selectedPlan() string {
	plans := v.Offering.Plans()
	for _, p := range plans {
		if p.ID == v.Params.Plan {
			return p.ID
		}
	}
	for _, p := range plans {
		if p.Featured {
			return p.ID
		}
	}
	if len(plans) > 0 {
		return plans[0].ID
	}
	return ""
}

// focused says the request named this item (?plan= or ?pack=) and it is
// listed: its Buy takes the focus, so the browser scrolls to it. Nothing
// is bought until the person presses it.
func (v UpgradeView) focused(it apiclient.OfferingItem) bool {
	if it.Kind == "plan" {
		return it.ID == v.Params.Plan
	}
	return it.ID == v.Params.Pack
}

// with is the page's own URL with p changed by f, keeping the rest.
func (v UpgradeView) with(f func(*UpgradeParams)) string {
	p := v.Params
	f(&p)
	return p.URL()
}

// langURL is this page in lang.
func (v UpgradeView) langURL(lang string) string {
	return v.with(func(p *UpgradeParams) { p.Lang = lang })
}

// plansURL is the plans, after paying: the language and the app kept.
func (v UpgradeView) plansURL() string {
	return UpgradeParams{Lang: v.Params.Lang, From: v.Params.From}.URL()
}

// languageName is lang's name in itself.
func languageName(lang string) string {
	if n := components.LanguageName(strings.ToLower(lang)); n != "" {
		return n
	}
	return lang
}

// htmlLang and rtl mark the document's language and direction.
func (v UpgradeView) htmlLang() string { return components.LangTag(strings.ToLower(v.Lang)) }
func (v UpgradeView) rtl() bool        { return components.IsRightToLeft(strings.ToLower(v.Lang)) }

// signedInLine is "Signed in as …", with the role when it manages billing.
func (v UpgradeView) signedInLine() string {
	s := v.W.SignedIn(v.Email)
	if v.ManagesBilling {
		s += " · " + v.W.ManagesBilling
	}
	return s
}

// yourPlan is the "Your plan" chip: the plan the offering marks current,
// none yet when the account has no plan, and nothing to say when its plan
// isn't one listed here (Company, say).
func (v UpgradeView) yourPlan() (string, bool) {
	if p, ok := v.Offering.CurrentPlan(); ok {
		return p.Name, true
	}
	if v.Offering != nil && v.Offering.BilledBy == "" {
		return v.W.NoneYet, true
	}
	return "", false
}

// perMonth follows a plan's price: the offering's words, "a month" with or
// without VAT as the channel and country decide.
func (v UpgradeView) perMonth() string {
	if v.Offering == nil {
		return ""
	}
	return v.Offering.Words.PerMonth
}

// barValue is a plan's credits bar, at least 4 so the smallest shows.
func barValue(it apiclient.OfferingItem) string {
	return strconv.Itoa(int(max(min(it.BarPct, 100), 4)))
}

func priceText(it apiclient.OfferingItem) string {
	if it.Price == nil {
		return ""
	}
	return it.Price.Text
}

func offerPerThousand(it apiclient.OfferingItem) string {
	if it.Price == nil {
		return ""
	}
	return it.Price.PerThousand
}

// appLink is the link that opens the tafs app from this page.
func (v UpgradeView) appLink() string { return TafsAppLink }

// paidPlan is the plan the paid page may say the account is on: the plan
// this browser went to buy, once KIFF's fresh offering marks it current.
// Coming back from Stripe proves nothing (a cancel, a typed ?paid=plan, a
// payment whose event hasn't landed yet), so until KIFF shows the plan the
// page says it is confirming the purchase, and a reload asks KIFF again. KIFF's API has no read of one pack's grant, so a pack is never
// confirmed here.
func (v UpgradeView) paidPlan() (apiclient.OfferingItem, bool) {
	if v.Params.Paid != "plan" || v.PaidItem == nil || v.PaidItem.Kind != "plan" || !v.PaidItem.Current {
		return apiclient.OfferingItem{}, false
	}
	return *v.PaidItem, true
}

// companyPrices are Company's seat and credit prices written as the
// offering writes its own euro prices in the page's language ("12,49 €"
// gives "10,50 €"); English's way when no price shows it.
func (v UpgradeView) companyPrices() (seat, credit string) {
	seat, credit = moneyEN(companySeatCents), moneyEN(companyCreditCents)
	if v.Offering == nil {
		return seat, credit
	}
	for _, it := range v.Offering.Items {
		p := it.Price
		if p == nil || !strings.EqualFold(p.Currency, "EUR") || p.Cents < 100 || p.Cents%100 == 0 {
			continue
		}
		major, minor := strconv.FormatInt(p.Cents/100, 10), twoDigits(p.Cents%100)
		i := strings.Index(p.Text, major)
		if i < 0 {
			continue
		}
		rest := p.Text[i+len(major):]
		sep, size := utf8.DecodeRuneInString(rest)
		if sep == utf8.RuneError || unicode.IsDigit(sep) || !strings.HasPrefix(rest[size:], minor) {
			continue
		}
		prefix, suffix := p.Text[:i], rest[size+len(minor):]
		if strings.IndexFunc(prefix+suffix, unicode.IsDigit) >= 0 {
			continue
		}
		write := func(cents int64) string {
			return prefix + strconv.FormatInt(cents/100, 10) + string(sep) + twoDigits(cents%100) + suffix
		}
		return write(companySeatCents), write(companyCreditCents)
	}
	return seat, credit
}

func moneyEN(cents int64) string {
	return "€" + strconv.FormatInt(cents/100, 10) + "." + twoDigits(cents%100)
}

func twoDigits(n int64) string {
	s := strconv.FormatInt(n, 10)
	if len(s) < 2 {
		s = "0" + s
	}
	return s
}

// companyLine is Company's price line.
func (v UpgradeView) companyLine() string {
	seat, credit := v.companyPrices()
	return v.W.CompanyPrice(seat, companySeatCredits, credit)
}

// termsURL is KIFF's terms in the page's language where they're translated.
func (v UpgradeView) termsURL() string {
	l := strings.ToLower(v.Lang)
	if !components.IsPageLanguage(l) {
		l = "en"
	}
	return components.SiteBaseURL + components.LangPath(l, "/terms")
}

// japanNoticeURL is Japan's seller notice, in Japanese on a Japanese page.
func (v UpgradeView) japanNoticeURL() string {
	if v.Lang == "ja" {
		return components.SiteBaseURL + "/legal/japan/ja"
	}
	return components.SiteBaseURL + "/legal/japan"
}

func pricingDetailsURL() string {
	return components.SiteBaseURL + "/docs/tafs-credits#pricing-details"
}
