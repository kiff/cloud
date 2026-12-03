package pages

import (
	"sort"
	"strings"

	"github.com/a-h/templ"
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
// (TestPricingWordsHoldNoFigures); a translation adds a language as a new value.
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
	// JapanNotice links Japan's seller notice under every Buy, which its law
	// asks a buyer to be able to read before paying. Empty: the English line.
	JapanNotice string
}

// japanNotice is w's line for Japan's seller notice, else the English one.
func (w pricingWords) japanNotice() string {
	if w.JapanNotice != "" {
		return w.JapanNotice
	}
	return pricingEN.JapanNotice
}

// JapanNoticePath is where the seller notice is served (the country
// package's notice).
const JapanNoticePath = "/legal/japan"

// pricingLangs are the pricing page's languages other than English, each
// served at /<lang>/pricing.
var pricingLangs = map[string]pricingWords{}

func init() {
	for lang, w := range map[string]*pricingWords{
		"de": &pricingDE, "fr": &pricingFR, "es": &pricingES, "it": &pricingIT,
		"nl": &pricingNL, "pl": &pricingPL, "pt": &pricingPT,
	} {
		pricingLangs[lang] = *w
	}
}

// PricingLanguages are the languages the pricing page is served in besides
// English, sorted.
func PricingLanguages() []string {
	out := make([]string, 0, len(pricingLangs))
	for lang := range pricingLangs {
		out = append(out, lang)
	}
	sort.Strings(out)
	return out
}

// PricingInLang is the pricing page in lang; false for a language it isn't
// written in.
func PricingInLang(lang string, v PricingView) (templ.Component, bool) {
	w, ok := pricingLangs[lang]
	if !ok {
		return nil, false
	}
	return PricingIn(w, v), true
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
			" a month on kiff.dev; VAT included, with " + c1 + ", " + c2 + " or " + c3 + " credits; Company " + company +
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
			{"Where do I buy?", "On kiff.dev, or in the tafs app through the App Store or Google Play. A plan is billed in one place: a plan a store bills is changed in that store. On kiff.dev, these prices apply in every country. In the app, the price depends on the country of your App Store or Google Play account, and the store shows it before you pay."},
			{"Can I get a refund?", "A pack bought on kiff.dev is refunded on request within " + refundDays + " days of its purchase, for the credits you haven't used; credits already used aren't refunded. A plan bought on kiff.dev is refunded as the Terms say. A purchase in the app through the App Store is refunded by Apple; for one through Google Play, ask Google or write to us. See Support."},
			{"How is VAT worked out?", "Solo's prices include VAT, at the rate for your billing address. Company's prices exclude VAT."},
			{"Can I change plan?", "On kiff.dev, cancel the plan you have in the billing portal, then choose the other one once it ends. In the app, change it in the store that bills it: moving up takes effect at once, and moving down at the next renewal."},
		}
	},
	Small:       "When your credits run out, your tafs stop: nothing is charged past them. The framework and kiff-guard are MIT.",
	Details:     "Pricing details",
	JapanNotice: "Japan: seller notice (特定商取引法に基づく表記)",
}

// pricingDE is the page in German.
var pricingDE = pricingWords{
	Cost: tafsCostWords{Lang: "de"},
	Meta: func(solo, plus, max, company string, c1, c2, c3 string) string {
		return "Ein KIFF-Konto für die tafs-App und deine eigenen Agenten. Solo " + solo + ", Solo Plus " + plus + " oder Solo Max " + max +
			" im Monat auf kiff.dev; inklusive MwSt., mit " + c1 + ", " + c2 + " oder " + c3 + " Credits; Company " + company +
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
			{"Wo kaufe ich?", "Auf kiff.dev oder in der tafs-App über den App Store oder Google Play. Ein Plan wird an einem Ort abgerechnet: Einen Plan, den ein Store abrechnet, änderst du in diesem Store. Auf kiff.dev gelten diese Preise in jedem Land. In der App hängt der Preis vom Land deines App-Store- oder Google-Play-Kontos ab, und der Store zeigt ihn dir vor der Zahlung an."},
			{"Bekomme ich eine Erstattung?", "Ein auf kiff.dev gekauftes Paket wird auf Anfrage innerhalb von " + refundDays + " Tagen nach dem Kauf erstattet, für die Credits, die du noch nicht genutzt hast; bereits genutzte Credits werden nicht erstattet. Ein auf kiff.dev gekaufter Plan wird erstattet, wie es die Nutzungsbedingungen sagen. Einen Kauf in der App über den App Store erstattet Apple; bei einem Kauf über Google Play frag Google oder schreib uns. Siehe Support."},
			{"Wie wird die MwSt. berechnet?", "Die Preise von Solo enthalten die MwSt., zum Satz für deine Rechnungsadresse. Die Preise von Company verstehen sich zzgl. MwSt."},
			{"Kann ich den Plan wechseln?", "Auf kiff.dev kündigst du deinen Plan im Abrechnungsportal und wählst den anderen, sobald er endet. In der App änderst du ihn in dem Store, der ihn abrechnet: Ein Upgrade gilt sofort, ein Downgrade ab der nächsten Verlängerung."},
		}
	},
	Small:       "Wenn deine Credits aufgebraucht sind, halten deine tafs an: Darüber hinaus wird nichts berechnet. Das Framework und kiff-guard stehen unter MIT-Lizenz.",
	Details:     "Preisdetails",
	JapanNotice: "Japan: Anbieterangaben (特定商取引法に基づく表記)",
}

// pricingFR is the page in French.
var pricingFR = pricingWords{
	Cost: tafsCostWords{Lang: "fr"},
	Meta: func(solo, plus, max, company string, c1, c2, c3 string) string {
		return "Un seul compte KIFF pour l'app tafs et vos propres agents. Solo " + solo + ", Solo Plus " + plus + " ou Solo Max " + max +
			" par mois sur kiff.dev ; TVA incluse, avec " + c1 + ", " + c2 + " ou " + c3 + " crédits ; Company " + company +
			" par siège et par mois, HT. Pas d'offre gratuite, pas d'essai."
	},
	Title:         "Tarifs",
	Sub:           "Un seul compte couvre l'app tafs et vos propres agents. Un crédit paie l'IA qu'une exécution utilise. Pas d'offre gratuite, pas d'essai.",
	TabIndividual: "Particulier",
	TabCompany:    "Entreprise",
	AMonthVAT:     "par mois, TVA incluse",
	CreditsAMonth: func(credits string) string { return credits + " crédits par mois" },
	BuyWeb:        "Acheter sur kiff.dev",
	OrApp:         "ou dans l'app tafs",
	IncludedTitle: "Inclus",
	TierFor: map[string]string{
		"solo":      "Pour une personne qui débute : quelques tafs qui s'exécutent de temps en temps.",
		"solo_plus": "Pour une personne dont les tafs s'exécutent chaque jour.",
		"solo_max":  "Pour une personne avec de nombreux tafs qui s'exécutent toute la journée.",
	},
	Included: func(credits, coachJobs string) []string {
		return []string{
			credits + " crédits par mois pour les exécutions de vos tafs",
			"Coach, pour mettre en place environ " + coachJobs + " nouvelles tâches par mois",
			"Une exécution qui échoue de notre côté, et l'essai d'une nouvelle version, n'utilisent aucun crédit",
			"Des packs de crédits en plus, quand les crédits du mois sont épuisés",
		}
	},
	PacksTitle:  "Packs de crédits",
	PacksSub:    "Pour quand les crédits du mois sont épuisés, avec n'importe quelle offre Solo. Les packs n'expirent jamais ; les crédits mensuels non utilisés prennent fin avec le mois.",
	PackLine:    func(credits string) string { return credits + " crédits" },
	PerThousand: func(price string) string { return price + " les 1 000 crédits" },
	CompanyName: "Company",
	CompanySeat: "par siège et par mois, HT",
	CompanyPool: func(credits, creditPrice string) string {
		return credits + " crédits par siège, mis en commun, puis " + creditPrice + " par crédit jusqu'à une limite que vous fixez. Sur kiff.dev."
	},
	LargerName:                   "Plus grand",
	Larger:                       "Un volume engagé sur bon de commande. Nous pouvons aussi mettre en service votre première action d'agent avec vous : nous l'observons sur votre trafic réel, puis vous émettez sa Card.",
	CompareTitle:                 "Comparer",
	CompareHead:                  [3]string{"Offre", "Par mois", "Les 1 000 crédits inclus"},
	ComparePerThousandCompanyVAT: "HT",
	FAQTitle:                     "Questions",
	FAQ: func(refundDays string) [][2]string {
		return [][2]string{
			{"Qu'est-ce qu'un crédit ?", "Un crédit paie l'IA qu'utilise l'exécution d'un taf. Une vérification sans suite n'en utilise aucun."},
			{"Où acheter ?", "Sur kiff.dev, ou dans l'app tafs via l'App Store ou Google Play. Une offre est facturée à un seul endroit : une offre facturée par un store se modifie dans ce store. Sur kiff.dev, ces prix s'appliquent dans tous les pays. Dans l'app, le prix dépend du pays de votre compte App Store ou Google Play, et le store vous l'indique avant le paiement."},
			{"Puis-je être remboursé ?", "Un pack acheté sur kiff.dev est remboursé sur demande dans les " + refundDays + " jours suivant son achat, pour les crédits que vous n'avez pas utilisés ; les crédits déjà utilisés ne sont pas remboursés. Une offre achetée sur kiff.dev est remboursée comme le prévoient les Conditions. Un achat dans l'app via l'App Store est remboursé par Apple ; pour un achat via Google Play, adressez-vous à Google ou écrivez-nous. Voir le Support."},
			{"Comment la TVA est-elle calculée ?", "Les prix de Solo incluent la TVA, au taux de votre adresse de facturation. Les prix de Company s'entendent HT."},
			{"Puis-je changer d'offre ?", "Sur kiff.dev, résiliez votre offre dans le portail de facturation, puis choisissez l'autre une fois qu'elle a pris fin. Dans l'app, changez-la dans le store qui la facture : passer à une offre supérieure prend effet immédiatement, passer à une offre inférieure au prochain renouvellement."},
		}
	},
	Small:       "Quand vos crédits sont épuisés, vos tafs s'arrêtent : rien n'est facturé au-delà. Le framework et kiff-guard sont sous licence MIT.",
	Details:     "Détails des tarifs",
	JapanNotice: "Japon : mentions légales du vendeur (特定商取引法に基づく表記)",
}

// pricingES is the page in Spanish.
var pricingES = pricingWords{
	Cost: tafsCostWords{Lang: "es"},
	Meta: func(solo, plus, max, company string, c1, c2, c3 string) string {
		return "Una sola cuenta de KIFF para la app tafs y tus propios agentes. Solo " + solo + ", Solo Plus " + plus + " o Solo Max " + max +
			" al mes en kiff.dev; IVA incluido, con " + c1 + ", " + c2 + " o " + c3 + " créditos; Company " + company +
			" por puesto al mes, más IVA. Sin plan gratuito ni prueba."
	},
	Title:         "Precios",
	Sub:           "Una sola cuenta cubre la app tafs y tus propios agentes. Un crédito paga la IA que usa una ejecución. Sin plan gratuito ni prueba.",
	TabIndividual: "Particular",
	TabCompany:    "Empresa",
	AMonthVAT:     "al mes, IVA incluido",
	CreditsAMonth: func(credits string) string { return credits + " créditos al mes" },
	BuyWeb:        "Comprar en kiff.dev",
	OrApp:         "o en la app tafs",
	IncludedTitle: "Incluido",
	TierFor: map[string]string{
		"solo":      "Para una persona que empieza: unos pocos tafs que se ejecutan de vez en cuando.",
		"solo_plus": "Para una persona cuyos tafs se ejecutan cada día.",
		"solo_max":  "Para una persona con muchos tafs que se ejecutan todo el día.",
	},
	Included: func(credits, coachJobs string) []string {
		return []string{
			credits + " créditos al mes para las ejecuciones de tus tafs",
			"Coach, para configurar unas " + coachJobs + " tareas nuevas al mes",
			"Una ejecución que falla por nuestra parte, y la prueba de una versión nueva, no usan créditos",
			"Paquetes de créditos adicionales, cuando se agota un mes",
		}
	},
	PacksTitle:  "Paquetes de créditos",
	PacksSub:    "Para cuando se agota un mes, con cualquier plan Solo. Los paquetes nunca caducan; los créditos mensuales no usados terminan con el mes.",
	PackLine:    func(credits string) string { return credits + " créditos" },
	PerThousand: func(price string) string { return price + " por cada 1.000 créditos" },
	CompanyName: "Company",
	CompanySeat: "por puesto al mes, más IVA",
	CompanyPool: func(credits, creditPrice string) string {
		return credits + " créditos por puesto, compartidos, y después " + creditPrice + " por crédito hasta el límite que fijes. En kiff.dev."
	},
	LargerName:                   "Más grande",
	Larger:                       "Volumen comprometido en una hoja de pedido. También podemos poner en marcha contigo tu primera acción de agente: la observamos en tu tráfico real y después emites su Card.",
	CompareTitle:                 "Comparar",
	CompareHead:                  [3]string{"Plan", "Al mes", "Por cada 1.000 créditos incluidos"},
	ComparePerThousandCompanyVAT: "más IVA",
	FAQTitle:                     "Preguntas",
	FAQ: func(refundDays string) [][2]string {
		return [][2]string{
			{"¿Qué es un crédito?", "Un crédito paga la IA que usa la ejecución de un taf. Una comprobación sin novedades no usa ninguno."},
			{"¿Dónde compro?", "En kiff.dev, o en la app tafs a través del App Store o Google Play. Un plan se factura en un solo sitio: un plan que factura una tienda se cambia en esa tienda. En kiff.dev, estos precios se aplican en todos los países. En la app, el precio depende del país de tu cuenta del App Store o de Google Play, y la tienda te lo muestra antes de pagar."},
			{"¿Puedo obtener un reembolso?", "Un paquete comprado en kiff.dev se reembolsa si lo pides en los " + refundDays + " días siguientes a su compra, por los créditos que no hayas usado; los créditos ya usados no se reembolsan. Un plan comprado en kiff.dev se reembolsa según dicen las Condiciones. Una compra en la app a través del App Store la reembolsa Apple; para una a través de Google Play, pídeselo a Google o escríbenos. Consulta Soporte."},
			{"¿Cómo se calcula el IVA?", "Los precios de Solo incluyen el IVA, al tipo de tu dirección de facturación. Los precios de Company no incluyen el IVA."},
			{"¿Puedo cambiar de plan?", "En kiff.dev, cancela tu plan en el portal de facturación y elige el otro cuando termine. En la app, cámbialo en la tienda que lo factura: subir de plan se aplica de inmediato, y bajar, en la próxima renovación."},
		}
	},
	Small:       "Cuando se te acaban los créditos, tus tafs se detienen: no se cobra nada más allá. El framework y kiff-guard tienen licencia MIT.",
	Details:     "Detalles de precios",
	JapanNotice: "Japón: información del vendedor (特定商取引法に基づく表記)",
}

// pricingIT is the page in Italian.
var pricingIT = pricingWords{
	Cost: tafsCostWords{Lang: "it"},
	Meta: func(solo, plus, max, company string, c1, c2, c3 string) string {
		return "Un solo account KIFF per l'app tafs e i tuoi agenti. Solo " + solo + ", Solo Plus " + plus + " o Solo Max " + max +
			" al mese su kiff.dev; IVA inclusa, con " + c1 + ", " + c2 + " o " + c3 + " crediti; Company " + company +
			" a postazione al mese, più IVA. Nessun piano gratuito, nessuna prova."
	},
	Title:         "Prezzi",
	Sub:           "Un solo account copre l'app tafs e i tuoi agenti. Un credito paga l'IA che un'esecuzione usa. Nessun piano gratuito, nessuna prova.",
	TabIndividual: "Privato",
	TabCompany:    "Azienda",
	AMonthVAT:     "al mese, IVA inclusa",
	CreditsAMonth: func(credits string) string { return credits + " crediti al mese" },
	BuyWeb:        "Acquista su kiff.dev",
	OrApp:         "o nell'app tafs",
	IncludedTitle: "Incluso",
	TierFor: map[string]string{
		"solo":      "Per una persona che inizia: pochi tafs che vengono eseguiti ogni tanto.",
		"solo_plus": "Per una persona i cui tafs vengono eseguiti ogni giorno.",
		"solo_max":  "Per una persona con molti tafs che vengono eseguiti tutto il giorno.",
	},
	Included: func(credits, coachJobs string) []string {
		return []string{
			credits + " crediti al mese per le esecuzioni dei tuoi tafs",
			"Coach, per impostare circa " + coachJobs + " nuovi lavori al mese",
			"Un'esecuzione che fallisce per causa nostra, e la prova di una nuova versione, non usano crediti",
			"Pacchetti di crediti in più, quando un mese è esaurito",
		}
	},
	PacksTitle:  "Pacchetti di crediti",
	PacksSub:    "Per quando un mese è esaurito, con qualsiasi piano Solo. I pacchetti non scadono mai; i crediti mensili non usati finiscono con il mese.",
	PackLine:    func(credits string) string { return credits + " crediti" },
	PerThousand: func(price string) string { return price + " ogni 1.000 crediti" },
	CompanyName: "Company",
	CompanySeat: "a postazione al mese, più IVA",
	CompanyPool: func(credits, creditPrice string) string {
		return credits + " crediti a postazione, condivisi, poi " + creditPrice + " a credito fino a un limite che fissi tu. Su kiff.dev."
	},
	LargerName:                   "Più grande",
	Larger:                       "Volume impegnato su un modulo d'ordine. Possiamo anche mettere in funzione con te la tua prima azione d'agente: la osserviamo sul tuo traffico reale, poi emetti la sua Card.",
	CompareTitle:                 "Confronta",
	CompareHead:                  [3]string{"Piano", "Al mese", "Ogni 1.000 crediti inclusi"},
	ComparePerThousandCompanyVAT: "più IVA",
	FAQTitle:                     "Domande",
	FAQ: func(refundDays string) [][2]string {
		return [][2]string{
			{"Che cos'è un credito?", "Un credito paga l'IA che usa l'esecuzione di un taf. Un controllo senza novità non ne usa."},
			{"Dove acquisto?", "Su kiff.dev, o nell'app tafs tramite l'App Store o Google Play. Un piano è fatturato in un solo posto: un piano fatturato da uno store si cambia in quello store. Su kiff.dev, questi prezzi valgono in ogni paese. Nell'app, il prezzo dipende dal paese del tuo account App Store o Google Play, e lo store te lo mostra prima del pagamento."},
			{"Posso avere un rimborso?", "Un pacchetto acquistato su kiff.dev è rimborsato su richiesta entro " + refundDays + " giorni dall'acquisto, per i crediti che non hai usato; i crediti già usati non sono rimborsati. Un piano acquistato su kiff.dev è rimborsato come dicono le Condizioni. Un acquisto nell'app tramite l'App Store è rimborsato da Apple; per uno tramite Google Play, chiedi a Google o scrivici. Vedi Supporto."},
			{"Come si calcola l'IVA?", "I prezzi di Solo includono l'IVA, all'aliquota del tuo indirizzo di fatturazione. I prezzi di Company sono IVA esclusa."},
			{"Posso cambiare piano?", "Su kiff.dev, annulla il tuo piano nel portale di fatturazione, poi scegli l'altro quando termina. Nell'app, cambialo nello store che lo fattura: passare a un piano superiore ha effetto subito, passare a uno inferiore dal rinnovo successivo."},
		}
	},
	Small:       "Quando i crediti finiscono, i tuoi tafs si fermano: oltre non viene addebitato nulla. Il framework e kiff-guard sono sotto licenza MIT.",
	Details:     "Dettagli dei prezzi",
	JapanNotice: "Giappone: informazioni sul venditore (特定商取引法に基づく表記)",
}

// pricingNL is the page in Dutch.
var pricingNL = pricingWords{
	Cost: tafsCostWords{Lang: "nl"},
	Meta: func(solo, plus, max, company string, c1, c2, c3 string) string {
		return "Eén KIFF-account voor de tafs-app en je eigen agents. Solo " + solo + ", Solo Plus " + plus + " of Solo Max " + max +
			" per maand op kiff.dev; inclusief btw, met " + c1 + ", " + c2 + " of " + c3 + " credits; Company " + company +
			" per plek per maand, exclusief btw. Geen gratis abonnement, geen proefperiode."
	},
	Title:         "Prijzen",
	Sub:           "Eén account dekt de tafs-app en je eigen agents. Een credit betaalt de AI die een run gebruikt. Geen gratis abonnement, geen proefperiode.",
	TabIndividual: "Particulier",
	TabCompany:    "Bedrijf",
	AMonthVAT:     "per maand, inclusief btw",
	CreditsAMonth: func(credits string) string { return credits + " credits per maand" },
	BuyWeb:        "Kopen op kiff.dev",
	OrApp:         "of in de tafs-app",
	IncludedTitle: "Inbegrepen",
	TierFor: map[string]string{
		"solo":      "Voor één persoon die begint: een paar tafs die af en toe draaien.",
		"solo_plus": "Voor één persoon van wie de tafs elke dag draaien.",
		"solo_max":  "Voor één persoon met veel tafs die de hele dag draaien.",
	},
	Included: func(credits, coachJobs string) []string {
		return []string{
			credits + " credits per maand voor de runs van je tafs",
			"Coach, om ongeveer " + coachJobs + " nieuwe taken per maand in te stellen",
			"Een run die aan onze kant mislukt, en het proberen van een nieuwe versie, gebruiken geen credits",
			"Creditpakketten erbij, als een maand op is",
		}
	},
	PacksTitle:  "Creditpakketten",
	PacksSub:    "Voor als een maand op is, bij elk Solo-abonnement. Pakketten verlopen nooit; ongebruikte maandcredits vervallen aan het eind van de maand.",
	PackLine:    func(credits string) string { return credits + " credits" },
	PerThousand: func(price string) string { return price + " per 1.000 credits" },
	CompanyName: "Company",
	CompanySeat: "per plek per maand, exclusief btw",
	CompanyPool: func(credits, creditPrice string) string {
		return credits + " credits per plek, gedeeld, daarna " + creditPrice + " per credit tot een limiet die je zelf instelt. Op kiff.dev."
	},
	LargerName:                   "Groter",
	Larger:                       "Vastgelegd volume op een bestelformulier. We kunnen ook je eerste agentactie samen met je live zetten: we bekijken haar op je echte verkeer, daarna geef je haar Card uit.",
	CompareTitle:                 "Vergelijken",
	CompareHead:                  [3]string{"Abonnement", "Per maand", "Per 1.000 inbegrepen credits"},
	ComparePerThousandCompanyVAT: "exclusief btw",
	FAQTitle:                     "Vragen",
	FAQ: func(refundDays string) [][2]string {
		return [][2]string{
			{"Wat is een credit?", "Een credit betaalt de AI die de run van een taf gebruikt. Een rustige controle gebruikt er geen."},
			{"Waar koop ik?", "Op kiff.dev, of in de tafs-app via de App Store of Google Play. Een abonnement wordt op één plek gefactureerd: een abonnement dat een store factureert, wijzig je in die store. Op kiff.dev gelden deze prijzen in elk land. In de app hangt de prijs af van het land van je App Store- of Google Play-account, en de store toont hem voordat je betaalt."},
			{"Kan ik mijn geld terugkrijgen?", "Een pakket dat je op kiff.dev koopt, wordt op verzoek binnen " + refundDays + " dagen na aankoop terugbetaald, voor de credits die je nog niet hebt gebruikt; gebruikte credits worden niet terugbetaald. Een abonnement dat je op kiff.dev koopt, wordt terugbetaald zoals de Gebruiksvoorwaarden zeggen. Een aankoop in de app via de App Store wordt terugbetaald door Apple; voor een aankoop via Google Play vraag je het aan Google of schrijf je ons. Zie Support."},
			{"Hoe wordt de btw berekend?", "De prijzen van Solo zijn inclusief btw, tegen het tarief van je factuuradres. De prijzen van Company zijn exclusief btw."},
			{"Kan ik van abonnement wisselen?", "Op kiff.dev zeg je je abonnement op in het factuurportaal en kies je het andere zodra het afloopt. In de app wijzig je het in de store die het factureert: omhoog gaan geldt meteen, omlaag gaan vanaf de volgende verlenging."},
		}
	},
	Small:       "Als je credits op zijn, stoppen je tafs: daarboven wordt niets in rekening gebracht. Het framework en kiff-guard vallen onder de MIT-licentie.",
	Details:     "Prijsdetails",
	JapanNotice: "Japan: verkopersinformatie (特定商取引法に基づく表記)",
}

// pricingPL is the page in Polish.
var pricingPL = pricingWords{
	Cost: tafsCostWords{Lang: "pl"},
	Meta: func(solo, plus, max, company string, c1, c2, c3 string) string {
		return "Jedno konto KIFF dla aplikacji tafs i Twoich własnych agentów. Solo " + solo + ", Solo Plus " + plus + " lub Solo Max " + max +
			" miesięcznie na kiff.dev; z VAT, z " + c1 + ", " + c2 + " lub " + c3 + " kredytami; Company " + company +
			" za stanowisko miesięcznie, plus VAT. Bez darmowego planu, bez okresu próbnego."
	},
	Title:         "Cennik",
	Sub:           "Jedno konto obejmuje aplikację tafs i Twoich własnych agentów. Kredyt płaci za AI, którego używa uruchomienie. Bez darmowego planu, bez okresu próbnego.",
	TabIndividual: "Osoba prywatna",
	TabCompany:    "Firma",
	AMonthVAT:     "miesięcznie, z VAT",
	CreditsAMonth: func(credits string) string { return "Kredyty miesięcznie: " + credits },
	BuyWeb:        "Kup na kiff.dev",
	OrApp:         "lub w aplikacji tafs",
	IncludedTitle: "W cenie",
	TierFor: map[string]string{
		"solo":      "Dla jednej osoby na start: kilka tafs, które uruchamiają się od czasu do czasu.",
		"solo_plus": "Dla jednej osoby, której tafs uruchamiają się codziennie.",
		"solo_max":  "Dla jednej osoby z wieloma tafs, które działają cały dzień.",
	},
	Included: func(credits, coachJobs string) []string {
		return []string{
			"Kredyty miesięcznie na uruchomienia Twoich tafs: " + credits,
			"Coach, aby skonfigurować około " + coachJobs + " nowych zadań miesięcznie",
			"Uruchomienie, które nie powiedzie się z naszej winy, i próba nowej wersji nie zużywają kredytów",
			"Dodatkowe pakiety kredytów, gdy miesiąc się wyczerpie",
		}
	},
	PacksTitle:  "Pakiety kredytów",
	PacksSub:    "Na wypadek, gdy miesiąc się wyczerpie, przy każdym planie Solo. Pakiety nigdy nie wygasają; niewykorzystane kredyty miesięczne kończą się wraz z miesiącem.",
	PackLine:    func(credits string) string { return "Kredyty: " + credits },
	PerThousand: func(price string) string { return price + " za 1000 kredytów" },
	CompanyName: "Company",
	CompanySeat: "za stanowisko miesięcznie, plus VAT",
	CompanyPool: func(credits, creditPrice string) string {
		return "Kredyty na stanowisko: " + credits + ", wspólna pula, potem " + creditPrice + " za kredyt, do ustalonego przez Ciebie limitu. Na kiff.dev."
	},
	LargerName:                   "Większe",
	Larger:                       "Zadeklarowany wolumen na formularzu zamówienia. Możemy też razem z Tobą uruchomić Twoją pierwszą akcję agenta: obserwujemy ją na Twoim prawdziwym ruchu, a potem wydajesz jej Card.",
	CompareTitle:                 "Porównanie",
	CompareHead:                  [3]string{"Plan", "Miesięcznie", "Za 1000 kredytów w cenie"},
	ComparePerThousandCompanyVAT: "plus VAT",
	FAQTitle:                     "Pytania",
	FAQ: func(refundDays string) [][2]string {
		return [][2]string{
			{"Czym jest kredyt?", "Kredyt płaci za AI, którego używa uruchomienie tafa. Spokojne sprawdzenie nie zużywa żadnego."},
			{"Gdzie kupić?", "Na kiff.dev lub w aplikacji tafs przez App Store lub Google Play. Plan jest rozliczany w jednym miejscu: plan rozliczany przez sklep zmienia się w tym sklepie. Na kiff.dev te ceny obowiązują w każdym kraju. W aplikacji cena zależy od kraju Twojego konta App Store lub Google Play, a sklep pokazuje ją przed zapłatą."},
			{"Czy mogę dostać zwrot?", "Pakiet kupiony na kiff.dev jest zwracany na żądanie w ciągu " + refundDays + " dni od zakupu, za kredyty, których nie wykorzystano; kredyty już wykorzystane nie są zwracane. Plan kupiony na kiff.dev jest zwracany zgodnie z Warunkami korzystania. Za zakup w aplikacji przez App Store pieniądze zwraca Apple; w przypadku zakupu przez Google Play poproś Google albo napisz do nas. Zobacz Pomoc."},
			{"Jak liczony jest VAT?", "Ceny Solo zawierają VAT według stawki dla Twojego adresu rozliczeniowego. Ceny Company nie zawierają VAT."},
			{"Czy mogę zmienić plan?", "Na kiff.dev anuluj swój plan w portalu rozliczeń, a potem wybierz inny, gdy się zakończy. W aplikacji zmień go w sklepie, który go rozlicza: przejście na wyższy plan działa od razu, a na niższy od następnego odnowienia."},
		}
	},
	Small:       "Gdy kredyty się skończą, Twoje tafs się zatrzymują: nic więcej nie jest naliczane. Framework i kiff-guard są na licencji MIT.",
	Details:     "Szczegóły cennika",
	JapanNotice: "Japonia: informacje o sprzedawcy (特定商取引法に基づく表記)",
}

// pricingPT is the page in European Portuguese.
var pricingPT = pricingWords{
	Cost: tafsCostWords{Lang: "pt"},
	Meta: func(solo, plus, max, company string, c1, c2, c3 string) string {
		return "Uma só conta KIFF para a app tafs e os seus próprios agentes. Solo " + solo + ", Solo Plus " + plus + " ou Solo Max " + max +
			" por mês em kiff.dev; IVA incluído, com " + c1 + ", " + c2 + " ou " + c3 + " créditos; Company " + company +
			" por lugar por mês, mais IVA. Sem plano gratuito, sem período experimental."
	},
	Title:         "Preços",
	Sub:           "Uma só conta cobre a app tafs e os seus próprios agentes. Um crédito paga a IA que uma execução usa. Sem plano gratuito, sem período experimental.",
	TabIndividual: "Particular",
	TabCompany:    "Empresa",
	AMonthVAT:     "por mês, IVA incluído",
	CreditsAMonth: func(credits string) string { return credits + " créditos por mês" },
	BuyWeb:        "Comprar em kiff.dev",
	OrApp:         "ou na app tafs",
	IncludedTitle: "Incluído",
	TierFor: map[string]string{
		"solo":      "Para uma pessoa a começar: alguns tafs que correm de vez em quando.",
		"solo_plus": "Para uma pessoa cujos tafs correm todos os dias.",
		"solo_max":  "Para uma pessoa com muitos tafs que correm o dia todo.",
	},
	Included: func(credits, coachJobs string) []string {
		return []string{
			credits + " créditos por mês para as execuções dos seus tafs",
			"Coach, para configurar cerca de " + coachJobs + " novas tarefas por mês",
			"Uma execução que falha do nosso lado, e o teste de uma nova versão, não usam créditos",
			"Pacotes de créditos extra, quando um mês se esgota",
		}
	},
	PacksTitle:  "Pacotes de créditos",
	PacksSub:    "Para quando um mês se esgota, com qualquer plano Solo. Os pacotes nunca expiram; os créditos mensais não usados terminam com o mês.",
	PackLine:    func(credits string) string { return credits + " créditos" },
	PerThousand: func(price string) string { return price + " por 1000 créditos" },
	CompanyName: "Company",
	CompanySeat: "por lugar por mês, mais IVA",
	CompanyPool: func(credits, creditPrice string) string {
		return credits + " créditos por lugar, partilhados, depois " + creditPrice + " por crédito até um limite que define. Em kiff.dev."
	},
	LargerName:                   "Maior",
	Larger:                       "Volume comprometido numa nota de encomenda. Também podemos pôr a sua primeira ação de agente a funcionar consigo: observamo-la no seu tráfego real e depois emite o seu Card.",
	CompareTitle:                 "Comparar",
	CompareHead:                  [3]string{"Plano", "Por mês", "Por 1000 créditos incluídos"},
	ComparePerThousandCompanyVAT: "mais IVA",
	FAQTitle:                     "Perguntas",
	FAQ: func(refundDays string) [][2]string {
		return [][2]string{
			{"O que é um crédito?", "Um crédito paga a IA que a execução de um taf usa. Uma verificação sem novidades não usa nenhum."},
			{"Onde compro?", "Em kiff.dev, ou na app tafs através da App Store ou do Google Play. Um plano é faturado num só sítio: um plano faturado por uma loja altera-se nessa loja. Em kiff.dev, estes preços aplicam-se em todos os países. Na app, o preço depende do país da sua conta da App Store ou do Google Play, e a loja mostra-o antes de pagar."},
			{"Posso ser reembolsado?", "Um pacote comprado em kiff.dev é reembolsado a pedido no prazo de " + refundDays + " dias após a compra, pelos créditos que não usou; os créditos já usados não são reembolsados. Um plano comprado em kiff.dev é reembolsado como dizem os Termos. Uma compra na app através da App Store é reembolsada pela Apple; para uma através do Google Play, peça à Google ou escreva-nos. Consulte o Suporte."},
			{"Como é calculado o IVA?", "Os preços do Solo incluem IVA, à taxa do seu endereço de faturação. Os preços do Company não incluem IVA."},
			{"Posso mudar de plano?", "Em kiff.dev, cancele o seu plano no portal de faturação e escolha o outro quando ele terminar. Na app, mude-o na loja que o fatura: subir de plano tem efeito imediato, e descer, na renovação seguinte."},
		}
	},
	Small:       "Quando os créditos acabam, os seus tafs param: nada é cobrado para além disso. O framework e o kiff-guard estão sob licença MIT.",
	Details:     "Detalhes dos preços",
	JapanNotice: "Japão: informações do vendedor (特定商取引法に基づく表記)",
}
