package pages

import (
	"encoding/json"
	"fmt"
	"strings"
)

// TafsAppDescription is tafs's official description, used the same way
// everywhere: the site's structured data, llms.txt and the stores'
// listings.
const TafsAppDescription = "tafs is an AI agent app for businesses, made by KIFF. Its agents do routine work in the apps you already use, such as email, customer replies, lead follow-up and scheduling, each within limits you set on its Card, and anything outside those limits waits for your yes or is refused, as the Card says."

// tafsAppWords are the app's structured data words in each language /tafs
// speaks: its description, and each plan offer's line ({credits} takes the
// plan's credits, written as the language writes numbers).
var tafsAppWords = map[string][2]string{
	"en": {TafsAppDescription, "A month, VAT included, with {credits} credits a month."},
	"de": {"tafs ist eine KI-Agenten-App für Unternehmen, entwickelt von KIFF. Ihre Agenten erledigen Routinearbeit in den Apps, die du schon nutzt, etwa E-Mail, Kundenantworten, das Nachfassen von Leads und Terminplanung, jeweils innerhalb der Grenzen, die du auf ihrer Card festlegst, und alles außerhalb dieser Grenzen wartet auf dein Ja oder wird abgelehnt, wie die Card es sagt.", "Pro Monat, inkl. MwSt., mit {credits} Credits im Monat."},
	"fr": {"tafs est une app d'agents IA pour les entreprises, conçue par KIFF. Ses agents font le travail routinier dans les apps que vous utilisez déjà, comme l'e-mail, les réponses aux clients, le suivi des prospects et la planification, chacun dans les limites que vous fixez sur sa Card, et tout ce qui dépasse ces limites attend votre accord ou est refusé, selon ce que dit la Card.", "Par mois, TVA comprise, avec {credits} crédits par mois."},
	"es": {"tafs es una app de agentes de IA para empresas, creada por KIFF. Sus agentes hacen el trabajo rutinario en las apps que ya usas, como el correo, las respuestas a clientes, el seguimiento de clientes potenciales y la agenda, cada uno dentro de los límites que fijas en su Card, y todo lo que queda fuera de esos límites espera tu sí o se rechaza, según diga la Card.", "Al mes, IVA incluido, con {credits} créditos al mes."},
	"it": {"tafs è un'app di agenti IA per le aziende, creata da KIFF. I suoi agenti svolgono il lavoro di routine nelle app che usi già, come email, risposte ai clienti, follow-up dei lead e pianificazione, ciascuno entro i limiti che imposti sulla sua Card, e tutto ciò che va oltre quei limiti aspetta il tuo sì o viene rifiutato, come dice la Card.", "Al mese, IVA inclusa, con {credits} crediti al mese."},
	"pt": {"O tafs é uma app de agentes de IA para empresas, feita pela KIFF. Os seus agentes fazem o trabalho de rotina nas apps que já usa, como email, respostas a clientes, seguimento de leads e agendamento, cada um dentro dos limites que define no seu Card, e tudo o que fica fora desses limites espera pelo seu sim ou é recusado, como diz o Card.", "Por mês, com IVA incluído, com {credits} créditos por mês."},
	"nl": {"tafs is een app met AI-agents voor bedrijven, gemaakt door KIFF. De agents doen routinewerk in de apps die je al gebruikt, zoals e-mail, antwoorden aan klanten, opvolging van leads en planning, elk binnen de grenzen die je op zijn Card instelt, en alles buiten die grenzen wacht op jouw ja of wordt geweigerd, zoals de Card zegt.", "Per maand, inclusief btw, met {credits} credits per maand."},
	"pl": {"tafs to aplikacja z agentami AI dla firm, stworzona przez KIFF. Jej agenci wykonują rutynową pracę w aplikacjach, których już używasz, takich jak poczta, odpowiedzi dla klientów, kontakt z leadami i planowanie, każdy w granicach ustawionych na jego Card, a wszystko poza tymi granicami czeka na Twoje „tak” albo zostaje odrzucone, jak mówi Card.", "Miesięcznie, z VAT, z {credits} kredytami miesięcznie."},
}

// TafsAppJSONLD is the tafs app's structured data (schema.org
// SoftwareApplication) in lang, for the head of /tafs, /tafs/download and
// /tafs/pricing, beside the site's KIFF Organization, which publishes it. Its
// offers are today's plans from the prices above, VAT included; its sameAs are
// the store listings that are live (Google Play, and the App Store once
// appStoreLive). Nothing in it is a rating, a review or a claim the pages
// don't make.
func TafsAppJSONLD(lang, playURL string, appStoreLive bool) string {
	words, ok := tafsAppWords[lang]
	if !ok {
		lang, words = "en", tafsAppWords["en"]
	}
	c := tafsCostWords{Lang: lang}
	offer := func(name string, cents, credits int) map[string]any {
		return map[string]any{
			"@type":         "Offer",
			"name":          name,
			"price":         fmt.Sprintf("%d.%02d", cents/100, cents%100),
			"priceCurrency": "EUR",
			"description":   strings.ReplaceAll(words[1], "{credits}", c.number(credits)),
			"url":           "https://kiff.dev/tafs/pricing",
		}
	}
	var sameAs []string
	if playURL != "" {
		sameAs = append(sameAs, playURL)
	}
	if appStoreLive {
		sameAs = append(sameAs, AppStoreURL)
	}
	app := map[string]any{
		"@context":            "https://schema.org",
		"@type":               "SoftwareApplication",
		"@id":                 "https://kiff.dev/tafs#app",
		"name":                "tafs",
		"applicationCategory": "BusinessApplication",
		"operatingSystem":     "iOS, iPadOS, Android, macOS, Windows, Linux",
		"url":                 "https://kiff.dev/tafs",
		"downloadUrl":         "https://kiff.dev/tafs/download",
		"description":         words[0],
		"inLanguage":          lang,
		"publisher":           map[string]any{"@type": "Organization", "@id": "https://kiff.dev/#org", "name": "KIFF"},
		"offers": []any{
			offer("Solo", TafsSoloCents, TafsSoloCredits),
			offer("Solo Plus", TafsSoloPlusCents, TafsSoloPlusCredits),
			offer("Solo Max", TafsSoloMaxCents, TafsSoloMaxCredits),
		},
	}
	if len(sameAs) > 0 {
		app["sameAs"] = sameAs
	}
	b, _ := json.Marshal(app)
	return string(b)
}

// TafsAskJSONLD is /tafs's questions (tafs_ask.go) as schema.org FAQPage
// structured data, in lang: the same five questions and answers the page
// shows, word for word.
func TafsAskJSONLD(lang string) string {
	if _, ok := tafsAsks[lang]; !ok {
		return ""
	}
	a := tafsAskIn(lang)
	qs := make([]map[string]any, 0, len(a.QA))
	for _, qa := range a.QA {
		qs = append(qs, map[string]any{
			"@type":          "Question",
			"name":           qa[0],
			"acceptedAnswer": map[string]any{"@type": "Answer", "text": qa[1]},
		})
	}
	b, err := json.Marshal(map[string]any{
		"@context":   "https://schema.org",
		"@type":      "FAQPage",
		"@id":        "https://kiff.dev/tafs#questions",
		"inLanguage": lang,
		"mainEntity": qs,
	})
	if err != nil {
		return ""
	}
	return string(b)
}
