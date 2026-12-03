package components

import (
	"context"

	"github.com/a-h/templ"
)

// chromeWords are the site's own navigation and footer in one language:
// the skip link, the nav, its call to action, the footer's tagline and
// its column titles and links. Nav labels stay lowercase as in English,
// except German nouns. kiff.dev, Guard SDK, Framework, llms.txt, the mail
// address and SLA read the same in every language and aren't here.
type chromeWords struct {
	Skip, Menu, Primary                        string
	Proof, Download, Pricing, Docs, CTA        string
	Tagline                                    string
	Product, ProofCol, PricingCol, Whitepaper  string
	Build, DocsCol                             string
	Trust, Support, Security, Privacy, Terms   string
	AcceptableUse, DPA, Subprocessors, Cookies string
	Status, AIAct                              string
}

// siteChrome holds the chrome's words in English and in each site language.
// The Trust labels follow each translated page's own heading (de AVV, nl
// Verwerkersovereenkomst).
var siteChrome = map[string]chromeWords{
	"en": {
		Skip: "Skip to content", Menu: "Navigation menu", Primary: "Primary",
		Proof: "proof", Download: "download", Pricing: "pricing", Docs: "docs", CTA: "see how a card works →",
		Tagline: "Limits for AI agents, set by people.",
		Product: "Product", ProofCol: "Proof", PricingCol: "Pricing", Whitepaper: "Whitepaper",
		Build: "Build", DocsCol: "Docs",
		Trust: "Trust", Support: "Support", Security: "Security", Privacy: "Privacy", Terms: "Terms",
		AcceptableUse: "Acceptable use", DPA: "DPA", Subprocessors: "Subprocessors", Cookies: "Cookies",
		Status: "Status", AIAct: "EU AI Act",
	},
	"de": {
		Skip: "Zum Inhalt springen", Menu: "Navigationsmenü", Primary: "Hauptnavigation",
		Proof: "Nachweis", Download: "Download", Pricing: "Preise", Docs: "Doku", CTA: "So funktioniert eine Card →",
		Tagline: "Grenzen für KI-Agenten, von Menschen gesetzt.",
		Product: "Produkt", ProofCol: "Nachweis", PricingCol: "Preise", Whitepaper: "Whitepaper",
		Build: "Entwickeln", DocsCol: "Doku",
		Trust: "Vertrauen", Support: "Support", Security: "Sicherheit", Privacy: "Datenschutz", Terms: "Nutzungsbedingungen",
		AcceptableUse: "Zulässige Nutzung", DPA: "AVV", Subprocessors: "Unterauftragsverarbeiter", Cookies: "Cookies",
		Status: "Status", AIAct: "EU-KI-Verordnung",
	},
	"es": {
		Skip: "Saltar al contenido", Menu: "Menú de navegación", Primary: "Principal",
		Proof: "pruebas", Download: "descargar", Pricing: "precios", Docs: "docs", CTA: "mira cómo funciona una Card →",
		Tagline: "Límites para agentes de IA, fijados por personas.",
		Product: "Producto", ProofCol: "Pruebas", PricingCol: "Precios", Whitepaper: "Whitepaper",
		Build: "Desarrollar", DocsCol: "Docs",
		Trust: "Confianza", Support: "Soporte", Security: "Seguridad", Privacy: "Privacidad", Terms: "Condiciones",
		AcceptableUse: "Uso aceptable", DPA: "DPA", Subprocessors: "Subencargados", Cookies: "Cookies",
		Status: "Estado", AIAct: "Ley de IA de la UE",
	},
	"fr": {
		Skip: "Aller au contenu", Menu: "Menu de navigation", Primary: "Principale",
		Proof: "preuves", Download: "télécharger", Pricing: "tarifs", Docs: "docs", CTA: "voir comment fonctionne une Card →",
		Tagline: "Des limites pour les agents IA, fixées par des humains.",
		Product: "Produit", ProofCol: "Preuves", PricingCol: "Tarifs", Whitepaper: "Livre blanc",
		Build: "Développer", DocsCol: "Docs",
		Trust: "Confiance", Support: "Assistance", Security: "Sécurité", Privacy: "Confidentialité", Terms: "Conditions d'utilisation",
		AcceptableUse: "Utilisation acceptable", DPA: "Accord de traitement des données", Subprocessors: "Sous-traitants ultérieurs", Cookies: "Cookies",
		Status: "État", AIAct: "Règlement européen sur l'IA",
	},
	"it": {
		Skip: "Vai al contenuto", Menu: "Menu di navigazione", Primary: "Principale",
		Proof: "prove", Download: "scarica", Pricing: "prezzi", Docs: "docs", CTA: "guarda come funziona una Card →",
		Tagline: "Limiti per gli agenti IA, decisi dalle persone.",
		Product: "Prodotto", ProofCol: "Prove", PricingCol: "Prezzi", Whitepaper: "Whitepaper",
		Build: "Sviluppare", DocsCol: "Docs",
		Trust: "Fiducia", Support: "Assistenza", Security: "Sicurezza", Privacy: "Privacy", Terms: "Condizioni",
		AcceptableUse: "Utilizzo accettabile", DPA: "DPA", Subprocessors: "Sub-responsabili", Cookies: "Cookie",
		Status: "Stato", AIAct: "AI Act dell'UE",
	},
	"nl": {
		Skip: "Naar de inhoud", Menu: "Navigatiemenu", Primary: "Hoofdnavigatie",
		Proof: "bewijs", Download: "downloaden", Pricing: "prijzen", Docs: "docs", CTA: "zie hoe een Card werkt →",
		Tagline: "Grenzen voor AI-agents, gesteld door mensen.",
		Product: "Product", ProofCol: "Bewijs", PricingCol: "Prijzen", Whitepaper: "Whitepaper",
		Build: "Bouwen", DocsCol: "Docs",
		Trust: "Vertrouwen", Support: "Support", Security: "Beveiliging", Privacy: "Privacy", Terms: "Voorwaarden",
		AcceptableUse: "Aanvaardbaar gebruik", DPA: "Verwerkersovereenkomst", Subprocessors: "Subverwerkers", Cookies: "Cookies",
		Status: "Status", AIAct: "EU AI-verordening",
	},
	"pl": {
		Skip: "Przejdź do treści", Menu: "Menu nawigacji", Primary: "Główna",
		Proof: "dowody", Download: "pobierz", Pricing: "cennik", Docs: "dokumentacja", CTA: "zobacz, jak działa Card →",
		Tagline: "Limity dla agentów AI, ustalane przez ludzi.",
		Product: "Produkt", ProofCol: "Dowody", PricingCol: "Cennik", Whitepaper: "Whitepaper",
		Build: "Tworzenie", DocsCol: "Dokumentacja",
		Trust: "Zaufanie", Support: "Wsparcie", Security: "Bezpieczeństwo", Privacy: "Prywatność", Terms: "Warunki",
		AcceptableUse: "Dopuszczalne użytkowanie", DPA: "DPA", Subprocessors: "Podmioty podprzetwarzające", Cookies: "Pliki cookie",
		Status: "Status", AIAct: "Akt UE o AI",
	},
	"pt": {
		Skip: "Saltar para o conteúdo", Menu: "Menu de navegação", Primary: "Principal",
		Proof: "provas", Download: "transferir", Pricing: "preços", Docs: "docs", CTA: "veja como funciona um Card →",
		Tagline: "Limites para agentes de IA, definidos por pessoas.",
		Product: "Produto", ProofCol: "Provas", PricingCol: "Preços", Whitepaper: "Whitepaper",
		Build: "Desenvolver", DocsCol: "Docs",
		Trust: "Confiança", Support: "Suporte", Security: "Segurança", Privacy: "Privacidade", Terms: "Termos",
		AcceptableUse: "Utilização aceitável", DPA: "Acordo de tratamento de dados", Subprocessors: "Subcontratantes ulteriores", Cookies: "Cookies",
		Status: "Estado", AIAct: "Regulamento da IA da UE",
	},
}

// chromeLanguage is the language the site's chrome speaks on this page: the
// page's, or its base's for a regional variant (pt-br reads pt), or English
// for a language the chrome has no words in.
func chromeLanguage(ctx context.Context) string {
	lang := PageLanguage(ctx)
	if base, ok := VariantBase(lang); ok {
		lang = base
	}
	if _, ok := siteChrome[lang]; !ok {
		return "en"
	}
	return lang
}

// chrome is the chrome's words on this page.
func chrome(ctx context.Context) chromeWords { return siteChrome[chromeLanguage(ctx)] }

// chromeLang marks the site's navigation and footer with their language
// when it isn't the page's: English around a page the chrome has no words
// for, a base language around its regional variant.
func chromeLang(ctx context.Context) templ.Attributes {
	if l := chromeLanguage(ctx); l != PageLanguage(ctx) {
		return templ.Attributes{"lang": LangTag(l)}
	}
	return templ.Attributes{}
}

// chromeHref is where a chrome link goes on this page: the page's own
// language version of a translated page that's served in it, else the
// English page.
func chromeHref(ctx context.Context, path string) templ.SafeURL {
	lang := PageLanguage(ctx)
	href := LangPath(lang, path)
	if href != path {
		served := lang
		if base, ok := VariantBase(lang); ok && !HasPage(lang, path) {
			served = base
		}
		if !TranslationServed(served, path) {
			href = path
		}
	}
	return templ.SafeURL(href)
}

// chromeEnglish marks a chrome link to an English-only page as English
// when the chrome speaks another language, so the link says where it goes.
func chromeEnglish(ctx context.Context) templ.Attributes {
	if chromeLanguage(ctx) == "en" {
		return templ.Attributes{}
	}
	return templ.Attributes{"hreflang": "en"}
}
