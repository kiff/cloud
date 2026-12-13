package pages

import (
	"strings"

	"github.com/a-h/templ"

	"github.com/kiff/cloud/web/internal/components"
	"github.com/kiff/cloud/web/internal/words"
)

// The pricing figures, each from one place: Solo's tiers and the packs from
// tafs_cost.go (the same the Terms and /tafs state), Company's here. A price
// changes there, once, for every language, /tafs/pricing and /upgrade alike;
// the words hold none.
const (
	// CompanySeatCents is Company's price a seat a month, VAT excluded, and
	// CompanySeatCredits the credits each seat adds to the pool.
	CompanySeatCents   = 1050
	CompanySeatCredits = 500
	// CompanyCreditCents is a credit past Company's pool, in hundredths of a
	// cent (100 is €0.01), up to the limit the company sets.
	CompanyCreditCents = 100
	// CoachJobs is about how many new jobs Coach sets up a month, included.
	CoachJobs = 4
)

// tafs' limits as the page states them, the same on every plan, each from
// tafs cloud's own settings: how often a scheduled taf can wake, how long a
// run works at a stretch (waits for an approval aside), what a message can
// carry, how big a file a taf makes can be, how long runs and chats are kept,
// and how long a message waits while credits are out.
const (
	TafsWakeMinutes  = 15
	TafsRunMinutes   = 15
	TafsAttachments  = 5
	TafsImageMB      = 10
	TafsPDFMB        = 25
	TafsDocMB        = 2
	TafsFileOutMB    = 10
	TafsKeptDays     = 30
	TafsOutWaitHours = 48
)

// A call with a taf, as KIFF's meter counts it (api/internal/meter/voice.go,
// the owner's 10, 30 and 120 of 6 Dec): each Solo tier's included minutes a
// month, not carried over, and the credits a minute past them, counted by the
// second. Company includes none. TestTafsPricingVoiceMatchesTheMeter reads the
// meter's own figures, so the page can't drift from what a call uses.
const (
	VoiceSoloMinutes      = 10
	VoiceSoloPlusMinutes  = 30
	VoiceSoloMaxMinutes   = 120
	VoiceCreditsPerMinute = 20
)

// What a working taf's run uses, from customers' runs over 30 days: the
// lowest and highest of the working jobs' median credits a run, and the
// figure 9 runs in 10 stay under. They change when the measure does.
const (
	JobMedianLowCredits  = 4
	JobMedianHighCredits = 22
	JobP90Credits        = 60
)

// JapanNoticePath is where Japan's seller notice is served (the country
// package's notice).
const JapanNoticePath = "/legal/japan"

// pricingDetailsPath is the docs' section on what a credit pays for, in
// English.
const pricingDetailsPath = "/docs/tafs-credits#pricing-details"

// pricingTier is one of Solo's tiers as the page shows it.
type pricingTier struct {
	// Plan is the id KIFF's offering and checkout know it by ("solo",
	// "solo_plus", "solo_max"), and Name how the page calls it.
	Plan, Name string
	Cents      int
	Credits    int
}

// pricingTiers are Solo, Solo Plus and Solo Max, smallest first.
func pricingTiers() []pricingTier {
	return []pricingTier{
		{Plan: "solo", Name: "Solo", Cents: TafsSoloCents, Credits: TafsSoloCredits},
		{Plan: "solo_plus", Name: "Solo Plus", Cents: TafsSoloPlusCents, Credits: TafsSoloPlusCredits},
		{Plan: "solo_max", Name: "Solo Max", Cents: TafsSoloMaxCents, Credits: TafsSoloMaxCredits},
	}
}

// pricingFeatured is the tier the page draws outlined, as /upgrade opens on
// it.
const pricingFeatured = "solo_plus"

// pricingPack is one pack of credits, by the id KIFF's offering and checkout
// know it by.
type pricingPack struct {
	ID      string
	Credits int
	Cents   int
}

// pricingPacks are the packs of credits, smallest first, from TafsPackCents.
func pricingPacks() []pricingPack {
	return []pricingPack{
		{ID: "credits-500", Credits: 500, Cents: TafsPackCents[500]},
		{ID: "credits-1000", Credits: 1000, Cents: TafsPackCents[1000]},
		{ID: "credits-1500", Credits: 1500, Cents: TafsPackCents[1500]},
		{ID: "credits-3000", Credits: 3000, Cents: TafsPackCents[3000]},
		{ID: "credits-12000", Credits: 12000, Cents: TafsPackCents[12000]},
	}
}

// pickerBand is one of the plan picker's choices: the emails or tickets a
// week from From to To (To 0: no top), and the tier that fits them.
type pickerBand struct {
	From, To int
	Plan     string
}

// weeksAYear and monthsAYear turn a tier's credits a month into jobs a week.
const weeksAYear, monthsAYear = 52, 12

// jobsAWeek is how many jobs a week credits a month cover at
// JobMedianHighCredits a job, rounded down: 500 is 5.
func jobsAWeek(credits int) int {
	return credits * monthsAYear / (weeksAYear * JobMedianHighCredits)
}

// pickerBands are the plan picker's choices, smallest first, worked out from
// each tier's credits and the measured job, never typed: one per tier, each
// starting where the one before ends, then one past the largest tier's, which
// Solo Max fits with packs.
func pickerBands() []pickerBand {
	tiers := pricingTiers()
	out := make([]pickerBand, 0, len(tiers)+1)
	from := 0
	for _, t := range tiers {
		to := jobsAWeek(t.Credits)
		out = append(out, pickerBand{From: from, To: to, Plan: t.Plan})
		from = to + 1
	}
	return append(out, pickerBand{From: from, Plan: tiers[len(tiers)-1].Plan})
}

// perThousand is the price of 1,000 credits at cents for credits, to the
// nearest cent: 1170 for 500 is 2340 (€23.40).
func perThousand(cents, credits int) int {
	return (cents*1000 + credits/2) / credits
}

// barPercent is credits' share of the largest tier's, for a bar drawn to
// scale; never below 4, so the smallest still shows. home.css draws each
// width a tier has (TestPricingBarsAreDrawn).
func barPercent(credits int) int {
	return max(credits*100/TafsSoloMaxCredits, 4)
}

// tafsPricingWords are /tafs/pricing's own lines in one language
// (tafs_pricing_words.go). An F at the end of a name marks a line with
// placeholders: {n}, {jobs} and the limits' ({min}, {run}, {img}, {pdf},
// {doc}, {out}, {days}, {hours}) and the job's ({lo}, {hi}, {p90}) are numbers, {price} a price, each written as
// the language writes it. The picker's {from} and {to} are numbers too, and {plan} a tier's name.
type tafsPricingWords struct {
	Lang string
	// Title names the page; Heading and Lead open it.
	Title, Heading, Lead string
	// AMonth follows a tier's price and CreditsNF's line ("500 credits a
	// month"). PerThousandShortF is a pack's price per 1,000.
	AMonth, CreditsNF, PerThousandShortF string
	// Who is each tier's line, by plan; BadgeNew and BadgeBestValue mark Solo
	// Plus and Solo Max.
	Who                      map[string]string
	BadgeNew, BadgeBestValue string
	// What each tier gets: Solo's four lines, then Solo Plus's and Solo
	// Max's, each after EverythingSolo.
	GetSolo1F, GetSolo2F, GetSolo3, GetSolo4 string
	EverythingSolo                           string
	GetPlus2, GetPlus3, GetPlus4             string
	GetMax2, GetMax3, GetMax4                string
	// What every plan includes, past each tier's own lines.
	IncludesTitle, Inc1, Inc2, Inc3, IncWaitF string
	// The limits, the same on every plan.
	LimitsTitle, LimitWakeF, LimitRunF, LimitFilesF, LimitKeptF, LimitVoiceF string
	// No surprise charges, and who makes tafs.
	NoSurpriseTitle, NoSurpriseBody, EUTitle, EUBody string
	// What a job costs, measured, and that it's no promise.
	JobTitle, JobBodyF, JobNote string
	// What a credit is, and the three ways they come.
	CreditTitle, CreditBody, FreeTitle, FreeBodyF string
	MonthlyTitle, MonthlyBody, PacksTitle         string
	PacksBody, PacksHeading, PacksNote            string
	// Where to buy.
	WhereTitle, WhereWebTitle, WhereWebBody, WherePay, WhereStoreTitle, WhereStoreBody string
	// Company's roles, groups and Record, under its price.
	CompanyRoles, CompanyGroups, CompanyRecord string
	// The plan picker: its question, a band's choice (up to, from–to, more
	// than), the tier that fits it (past the largest tier, with packs or
	// Company), the badge on the tier picked, and how the bands are worked out.
	PickQ, PickUpToF, PickRangeF, PickOverF        string
	PickPlanF, PickOverPlanF, PickBadge, PickNoteF string
	// The questions.
	Questions, QFree, AFree, QOut, AOutF, QChange, AChange string
	QInvoice, AInvoice, QApps, AApps                       string
	// More questions: what a taf is, what uses credits ({jobs}), caps and
	// top-ups, expiry, paying, packs on a plan change, cancelling and what's
	// kept ({days}), a pack's refund, and which apps.
	QTaf, ATaf, QUse, AUseF, QCap, ACap, QExpire, AExpire string
	QPay, APay, QPlanPacks, APlanPacks, QCancel, ACancelF string
	QRefund, ARefund, QWhich, AWhich                      string
}

// tafsPricingView is /tafs/pricing in one language: its own lines, the lines
// it shares with /upgrade (U) and /tafs/download (Get), and money and numbers
// as the language writes them.
type tafsPricingView struct {
	W     tafsPricingWords
	U     words.Upgrade
	Cost  tafsCostWords
	Get   string
	Offer OfferLinks
}

// tafsPricingIn is /tafs/pricing in lang.
func tafsPricingIn(lang string, o OfferLinks) templ.Component {
	return TafsPricing(tafsPricingViewIn(lang, o))
}

// tafsPricingViewIn is /tafs/pricing's view in lang, one of the site
// languages.
func tafsPricingViewIn(lang string, o OfferLinks) tafsPricingView {
	w, ok := tafsPricingByLang[lang]
	if !ok {
		panic("pages: /tafs/pricing has no words in " + lang)
	}
	return tafsPricingView{
		W:     w,
		U:     words.UpgradeIn(lang),
		Cost:  tafsCostWords{Lang: lang},
		Get:   downloadByLang[lang].Head,
		Offer: o,
	}
}

// TafsPricingEN is /tafs/pricing in English.
func TafsPricingEN(o OfferLinks) templ.Component { return tafsPricingIn("en", o) }

// price writes cents as the language does, without the cents when there are
// none ("€49", "€12.49").
func (v tafsPricingView) price(cents int) string {
	s := v.Cost.money(cents)
	if cents%100 == 0 {
		s = strings.Replace(strings.Replace(s, ".00", "", 1), ",00", "", 1)
	}
	return s
}

// number writes n as /upgrade and KIFF's plan lines do in the language.
func (v tafsPricingView) number(n int) string { return v.U.Number(int64(n)) }

func (v tafsPricingView) fill(line string, n int) string {
	return strings.NewReplacer(
		"{n}", v.number(n), "{jobs}", v.number(CoachJobs),
		"{min}", v.number(TafsWakeMinutes), "{run}", v.number(TafsRunMinutes),
		"{img}", v.number(TafsImageMB), "{pdf}", v.number(TafsPDFMB),
		"{doc}", v.number(TafsDocMB), "{out}", v.number(TafsFileOutMB),
		"{days}", v.number(TafsKeptDays), "{hours}", v.number(TafsOutWaitHours),
		"{lo}", v.number(JobMedianLowCredits), "{hi}", v.number(JobMedianHighCredits), "{p90}", v.number(JobP90Credits),
		"{vsolo}", v.number(VoiceSoloMinutes), "{vplus}", v.number(VoiceSoloPlusMinutes),
		"{vmax}", v.number(VoiceSoloMaxMinutes), "{vrate}", v.number(VoiceCreditsPerMinute),
	).Replace(line)
}

// pickWeek is a band's choice: "Up to 5 a week", "6 to 31 a week", "More
// than 125 a week".
func (v tafsPricingView) pickWeek(b pickerBand) string {
	switch {
	case b.To == 0:
		return v.fill(v.W.PickOverF, b.From-1)
	case b.From == 0:
		return v.fill(v.W.PickUpToF, b.To)
	}
	return strings.NewReplacer("{from}", v.number(b.From), "{to}", v.number(b.To)).Replace(v.W.PickRangeF)
}

// pickPlan names the tier that fits a band, with its price; past the largest
// tier, the largest with packs, or Company for several people.
func (v tafsPricingView) pickPlan(b pickerBand) string {
	for _, t := range pricingTiers() {
		if t.Plan != b.Plan {
			continue
		}
		if b.To == 0 {
			return strings.ReplaceAll(v.W.PickOverPlanF, "{plan}", t.Name)
		}
		return strings.NewReplacer("{plan}", t.Name, "{price}", v.price(t.Cents)).Replace(v.W.PickPlanF)
	}
	panic("pages: the picker names no tier " + b.Plan)
}

// pickNote is how the picker's bands are worked out, the measured job filled
// in.
func (v tafsPricingView) pickNote() string { return v.fill(v.W.PickNoteF, 0) }

// creditsN is "500 credits".
func (v tafsPricingView) creditsN(n int) string { return v.fill(v.W.CreditsNF, n) }

// tierPerThousand is a tier's price per 1,000 credits, as /upgrade's cards say
// it.
func (v tafsPricingView) tierPerThousand(t pricingTier) string {
	return v.U.PerThousand(v.Cost.money(perThousand(t.Cents, t.Credits)))
}

// packPerThousand is a pack's price per 1,000 credits, the short way.
func (v tafsPricingView) packPerThousand(p pricingPack) string {
	return strings.NewReplacer("{price}", v.Cost.money(perThousand(p.Cents, p.Credits)), "{n}", v.number(1000)).Replace(v.W.PerThousandShortF)
}

// badge is a tier's badge, or "".
func (v tafsPricingView) badge(plan string) string {
	switch plan {
	case "solo_plus":
		return v.W.BadgeNew
	case "solo_max":
		return v.W.BadgeBestValue
	}
	return ""
}

// gets is what a tier gets.
func (v tafsPricingView) gets(plan string) []string {
	switch plan {
	case "solo_plus":
		return []string{v.W.EverythingSolo, v.W.GetPlus2, v.W.GetPlus3, v.W.GetPlus4}
	case "solo_max":
		return []string{v.W.EverythingSolo, v.W.GetMax2, v.W.GetMax3, v.W.GetMax4}
	}
	return []string{v.fill(v.W.GetSolo1F, TafsSoloCredits), v.fill(v.W.GetSolo2F, 0), v.W.GetSolo3, v.W.GetSolo4}
}

// includes is what every plan includes: Coach, every device, no limit on tafs
// or apps, the Card's check, the Record, and how long messages wait.
func (v tafsPricingView) includes() []string {
	return []string{v.W.Inc1, v.W.Inc2, v.W.Inc3, v.W.GetSolo3, v.W.GetSolo4, v.fill(v.W.IncWaitF, 0)}
}

// limits are the limits, figures filled in.
func (v tafsPricingView) limits() []string {
	return []string{v.fill(v.W.LimitWakeF, 0), v.fill(v.W.LimitRunF, 0), v.fill(v.W.LimitFilesF, TafsAttachments), v.fill(v.W.LimitKeptF, 0), v.fill(v.W.LimitVoiceF, 0)}
}

// jobBody is what a job costs, figures filled in.
func (v tafsPricingView) jobBody() string { return v.fill(v.W.JobBodyF, 0) }

// aOut is what happens when credits run out, the wait filled in.
func (v tafsPricingView) aOut() string { return v.fill(v.W.AOutF, 0) }

// aUse is what uses more credits and fewer, Coach's jobs filled in.
func (v tafsPricingView) aUse() string { return v.fill(v.W.AUseF, 0) }

// aCancel is what cancelling does and what's kept, the days filled in.
func (v tafsPricingView) aCancel() string { return v.fill(v.W.ACancelF, 0) }

// freeBody is what's free on every plan, Coach's jobs filled in.
func (v tafsPricingView) freeBody() string { return v.fill(v.W.FreeBodyF, 0) }

// buyURL is /upgrade, the web's point of sale on the app host, opened on
// item in the page's language. It is relative, as every kiff.dev link into
// the app is: the app's paths are served on the app host only, so kiff.dev
// sends it there (handlers.CanonicalAppHost). Nothing in it comes from a
// request.
func (v tafsPricingView) buyURL(plan, pack string) templ.SafeURL {
	return templ.SafeURL(UpgradeParams{Plan: plan, Pack: pack, Lang: v.W.Lang}.URL())
}

// path is a page's path in the page's language, where it has one.
func (v tafsPricingView) path(p string) templ.SafeURL {
	return templ.SafeURL(components.LangPath(v.W.Lang, p))
}

// inEnglish marks a link to a page in English, on a page that isn't.
func (v tafsPricingView) inEnglish() string {
	if v.W.Lang == "en" {
		return ""
	}
	return " " + components.InEnglish(v.W.Lang)
}

// companyLine is Company's price line: a seat, its credits, and a credit past
// them.
func (v tafsPricingView) companyLine() string {
	return v.U.CompanyPrice(v.price(CompanySeatCents), CompanySeatCredits, v.Cost.money(CompanyCreditCents/100))
}

// talkURL is Company's way to a person: the booking link when one is
// configured, else a mail.
func (v tafsPricingView) talkURL() templ.SafeURL {
	if v.Offer.TalkURL != "" {
		return templ.SafeURL(v.Offer.TalkURL)
	}
	return templ.SafeURL(CompanyMail)
}
