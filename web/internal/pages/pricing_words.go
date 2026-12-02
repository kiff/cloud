package pages

import (
	"strings"
)

// The pricing page's figures, each from one place: Solo's tiers and the packs
// from tafs_cost.go (the same the Terms and /tafs state), Company's here. A
// price changes there, once, for every language; the words below hold none.
const (
	// CompanySeatCents is Company's price a seat a month, VAT excluded, and
	// CompanySeatCredits the credits each seat adds to the pool.
	CompanySeatCents   = 1050
	CompanySeatCredits = 500
	// CompanyCreditCents is a credit past Company's pool, in hundredths of a
	// cent (100 is €0.01), up to the limit the company sets.
	CompanyCreditCents = 100
	// RefundDays is how long a pack bought on kiff.dev may be refunded, for
	// its credits not yet used (the owner's decision, 2 December 2026).
	RefundDays = 14
	// CoachJobs is about how many new jobs Coach sets up a month, included.
	CoachJobs = 4
)

// pricingTier is one of Solo's tiers as the page shows it.
type pricingTier struct {
	// Plan is what kiff.dev's checkout sells it as ("solo", "solo_plus",
	// "solo_max"), and Name how the page calls it.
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

// pricingPack is one pack of credits kiff.dev sells, by the id its checkout
// takes.
type pricingPack struct {
	ID      string
	Credits int
	Cents   int
}

// pricingPacks are the packs of credits, smallest first, from TafsPackCents.
func pricingPacks() []pricingPack {
	return []pricingPack{
		{ID: "credits-500", Credits: 500, Cents: TafsPackCents[500]},
		{ID: "credits-1500", Credits: 1500, Cents: TafsPackCents[1500]},
		{ID: "credits-5000", Credits: 5000, Cents: TafsPackCents[5000]},
	}
}

// perThousand is the price of 1,000 credits at cents for credits, to the
// nearest cent: 1149 for 500 is 2298 (€22.98).
func perThousand(cents, credits int) int {
	return (cents*1000 + credits/2) / credits
}

// barPercent is credits' share of the largest tier's, for a bar drawn to
// scale; never below 2, so the smallest still shows.
func barPercent(credits int) int {
	largest := TafsSoloMaxCredits
	p := credits * 100 / largest
	if p < 2 {
		p = 2
	}
	return p
}

// pricingWords are the pricing page's words in one language. Every figure is
// passed in, never written here, so a price changes in one place
// (TestPricingWordsHoldNoFigures); legal-i18n adds a language as a new value.
type pricingWords struct {
	// Cost writes money and numbers as the language does.
	Cost tafsCostWords

	// Meta is the page's description for search and link previews, from the
	// four plans' prices and Solo's three credit counts.
	Meta                         func(solo, plus, max, company string, c1, c2, c3 string) string
	Title, Sub                   string
	TabIndividual, TabCompany    string
	AMonthVAT                    string // after Solo's price: "a month, VAT included"
	CreditsAMonth                func(credits string) string
	BuyWeb, OrApp                string
	IncludedTitle                string
	TierFor                      map[string]string // by plan
	Included                     func(credits, coachJobs string) []string
	PacksTitle, PacksSub         string
	PackLine                     func(credits string) string
	PerThousand                  func(price string) string
	CompanyName                  string
	CompanySeat                  string // after the seat price: "a seat a month, plus VAT"
	CompanyPool                  func(credits, creditPrice string) string
	LargerName, Larger           string
	CompareTitle                 string
	CompareHead                  [3]string // plan, price, per 1,000 included credits
	ComparePerThousandCompanyVAT string    // after Company's figure: "plus VAT"
	FAQTitle                     string
	FAQ                          func(refundDays string) [][2]string
	Small                        string
	Details                      string
}

// price writes cents as the language does, without the cents when there are
// none ("€49", "€12.49").
func (w pricingWords) price(cents int) string {
	s := w.Cost.money(cents)
	if cents%100 == 0 {
		s = strings.Replace(strings.Replace(s, ".00", "", 1), ",00", "", 1)
	}
	return s
}

// creditPrice writes CompanyCreditCents (hundredths of a cent) as money:
// "€0.01".
func (w pricingWords) creditPrice() string { return w.Cost.money(CompanyCreditCents / 100) }

// pricingEN is the page in English.
var pricingEN = pricingWords{
	Cost: tafsCostWords{Lang: "en"},
	Meta: func(solo, plus, max, company string, c1, c2, c3 string) string {
		return "One KIFF account for the tafs app and your own agents. Solo " + solo + ", Solo Plus " + plus + " or Solo Max " + max +
			" a month, in the app or on kiff.dev; VAT included, with " + c1 + ", " + c2 + " or " + c3 + " credits; Company " + company +
			" a seat a month, plus VAT. No free plan, no trial."
	},
	Title:         "Pricing",
	Sub:           "One account covers the tafs app and your own agents. A credit pays for the AI a run uses. No free plan, no trial.",
	TabIndividual: "Individual",
	TabCompany:    "Company",
	AMonthVAT:     "a month, VAT included",
	CreditsAMonth: func(credits string) string { return credits + " credits a month" },
	BuyWeb:        "Buy on kiff.dev",
	OrApp:         "or in the tafs app",
	IncludedTitle: "Included",
	TierFor: map[string]string{
		"solo":      "For one person getting started: a few tafs that run now and then.",
		"solo_plus": "For one person whose tafs run every day.",
		"solo_max":  "For one person with many tafs that run all day.",
	},
	Included: func(credits, coachJobs string) []string {
		return []string{
			credits + " credits a month for your tafs' runs",
			"Coach, to set up about " + coachJobs + " new jobs a month",
			"A run that fails on our side, and a trial of a new version, use no credits",
			"Packs of credits on top, when a month runs out",
		}
	},
	PacksTitle:  "Packs of credits",
	PacksSub:    "For when a month runs out, on any Solo plan. Packs never expire; unused monthly credits end with the month.",
	PackLine:    func(credits string) string { return credits + " credits" },
	PerThousand: func(price string) string { return price + " per 1,000 credits" },
	CompanyName: "Company",
	CompanySeat: "a seat a month, plus VAT",
	CompanyPool: func(credits, creditPrice string) string {
		return credits + " credits a seat, pooled, then " + creditPrice + " a credit up to a limit you set. On kiff.dev."
	},
	LargerName:                   "Larger",
	Larger:                       "Committed volume on an order form. We can also get your first agent action live with you: we observe it on your real traffic, then you issue its Card.",
	CompareTitle:                 "Compare",
	CompareHead:                  [3]string{"Plan", "A month", "Per 1,000 included credits"},
	ComparePerThousandCompanyVAT: "plus VAT",
	FAQTitle:                     "Questions",
	FAQ: func(refundDays string) [][2]string {
		return [][2]string{
			{"What is a credit?", "A credit pays for the AI a taf's run uses. A quiet check uses none."},
			{"Where do I buy?", "On kiff.dev, or in the tafs app through the App Store or Google Play. A plan is billed in one place: a plan a store bills is changed in that store."},
			{"Can I get a refund?", "A pack bought on kiff.dev is refunded on request within " + refundDays + " days of its purchase, for the credits you haven't used; credits already used aren't refunded. A plan bought on kiff.dev is refunded as the Terms say. A purchase in the app is refunded by Apple or Google, under their terms. See Support."},
			{"How is VAT worked out?", "Solo's prices include VAT, at the rate for your billing address. Company's prices exclude VAT."},
			{"Can I change plan?", "On kiff.dev, cancel the plan you have in the billing portal, then choose the other one once it ends. In the app, change it in the store that bills it: moving up takes effect at once, and moving down at the next renewal."},
		}
	},
	Small:   "When your credits run out, your tafs stop: nothing is charged past them. The framework and kiff-guard are MIT.",
	Details: "Pricing details",
}

// pricingDE is the page in German.
var pricingDE = pricingWords{
	Cost: tafsCostWords{Lang: "de"},
	Meta: func(solo, plus, max, company string, c1, c2, c3 string) string {
		return "Ein KIFF-Konto für die tafs-App und deine eigenen Agenten. Solo " + solo + ", Solo Plus " + plus + " oder Solo Max " + max +
			" im Monat, in der App oder auf kiff.dev; inklusive MwSt., mit " + c1 + ", " + c2 + " oder " + c3 + " Credits; Company " + company +
			" pro Platz und Monat, zzgl. MwSt. Kein Gratis-Plan, keine Testphase."
	},
	Title:         "Preise",
	Sub:           "Ein Konto deckt die tafs-App und deine eigenen Agenten ab. Ein Credit bezahlt die KI, die ein Lauf nutzt. Kein Gratis-Plan, keine Testphase.",
	TabIndividual: "Einzelperson",
	TabCompany:    "Unternehmen",
	AMonthVAT:     "im Monat, inkl. MwSt.",
	CreditsAMonth: func(credits string) string { return credits + " Credits im Monat" },
	BuyWeb:        "Auf kiff.dev kaufen",
	OrApp:         "oder in der tafs-App",
	IncludedTitle: "Enthalten",
	TierFor: map[string]string{
		"solo":      "Für eine Person zum Einstieg: ein paar tafs, die ab und zu laufen.",
		"solo_plus": "Für eine Person, deren tafs jeden Tag laufen.",
		"solo_max":  "Für eine Person mit vielen tafs, die den ganzen Tag laufen.",
	},
	Included: func(credits, coachJobs string) []string {
		return []string{
			credits + " Credits im Monat für die Läufe deiner tafs",
			"Coach, um etwa " + coachJobs + " neue Aufgaben im Monat einzurichten",
			"Ein Lauf, der auf unserer Seite fehlschlägt, und der Test einer neuen Version verbrauchen keine Credits",
			"Credit-Pakete obendrauf, wenn ein Monat aufgebraucht ist",
		}
	},
	PacksTitle:  "Credit-Pakete",
	PacksSub:    "Für den Fall, dass ein Monat aufgebraucht ist, mit jedem Solo-Plan. Pakete verfallen nie; nicht genutzte Monats-Credits enden mit dem Monat.",
	PackLine:    func(credits string) string { return credits + " Credits" },
	PerThousand: func(price string) string { return price + " je 1.000 Credits" },
	CompanyName: "Company",
	CompanySeat: "pro Platz und Monat, zzgl. MwSt.",
	CompanyPool: func(credits, creditPrice string) string {
		return credits + " Credits pro Platz, gemeinsam genutzt, danach " + creditPrice + " pro Credit bis zu einem Limit, das du festlegst. Auf kiff.dev."
	},
	LargerName:                   "Größer",
	Larger:                       "Festes Volumen per Bestellformular. Wir können deine erste Agenten-Aktion auch gemeinsam mit dir live bringen: Wir beobachten sie in deinem echten Traffic, dann stellst du ihre Card aus.",
	CompareTitle:                 "Vergleich",
	CompareHead:                  [3]string{"Plan", "Im Monat", "Je 1.000 enthaltene Credits"},
	ComparePerThousandCompanyVAT: "zzgl. MwSt.",
	FAQTitle:                     "Fragen",
	FAQ: func(refundDays string) [][2]string {
		return [][2]string{
			{"Was ist ein Credit?", "Ein Credit bezahlt die KI, die der Lauf eines taf nutzt. Eine ruhige Prüfung verbraucht keine."},
			{"Wo kaufe ich?", "Auf kiff.dev oder in der tafs-App über den App Store oder Google Play. Ein Plan wird an einem Ort abgerechnet: Einen Plan, den ein Store abrechnet, änderst du in diesem Store."},
			{"Bekomme ich eine Erstattung?", "Ein auf kiff.dev gekauftes Paket wird auf Anfrage innerhalb von " + refundDays + " Tagen nach dem Kauf erstattet, für die Credits, die du noch nicht genutzt hast; bereits genutzte Credits werden nicht erstattet. Ein auf kiff.dev gekaufter Plan wird erstattet, wie es die Nutzungsbedingungen sagen. Ein Kauf in der App wird von Apple oder Google nach deren Bedingungen erstattet. Siehe Support."},
			{"Wie wird die MwSt. berechnet?", "Die Preise von Solo enthalten die MwSt., zum Satz für deine Rechnungsadresse. Die Preise von Company verstehen sich zzgl. MwSt."},
			{"Kann ich den Plan wechseln?", "Auf kiff.dev kündigst du deinen Plan im Abrechnungsportal und wählst den anderen, sobald er endet. In der App änderst du ihn in dem Store, der ihn abrechnet: Ein Upgrade gilt sofort, ein Downgrade ab der nächsten Verlängerung."},
		}
	},
	Small:   "Wenn deine Credits aufgebraucht sind, halten deine tafs an: Darüber hinaus wird nichts berechnet. Das Framework und kiff-guard stehen unter MIT-Lizenz.",
	Details: "Preisdetails",
}
