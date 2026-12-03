package handlers

import (
	"html"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPricing(t *testing.T) {
	t.Parallel()

	req := httptest.NewRequest(http.MethodGet, "/pricing", nil)
	rec := httptest.NewRecorder()

	Pricing(PricingLinks{}).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d, want %d", rec.Code, http.StatusOK)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("content-type: got %q, want text/html", ct)
	}

	body := rec.Body.String()

	mustContain := []string{
		// Shared chrome + the homepage design system.
		`class="site-nav"`,
		`class="site-footer"`,
		`href="/static/css/home.css"`,
		`class="k-home"`,
		// Option C (one offering everywhere): the tabs, Solo's three tiers as
		// cards, the packs, Company, the comparison and the questions.
		`id="plans"`, `href="#individual"`, `href="#company"`, `id="individual"`, `id="packs"`, `id="company"`, `id="compare"`, `id="faq"`,
		"One account covers the tafs app and your own agents. A credit pays for the AI a run uses. No free plan, no trial.",
		"Solo", "Solo Plus", "Solo Max", "€12.49", "€49", "€149", "a month, VAT included",
		"500 credits a month", "3,000 credits a month", "12,000 credits a month",
		// The bars, drawn to scale against Solo Max.
		`k-bar-fill k-bar-4`, `k-bar-fill k-bar-25`, `k-bar-fill k-bar-100`,
		// Each bought on kiff.dev through the checkout, or in the app.
		`href="/dashboard/checkout?plan=solo"`, `href="/dashboard/checkout?plan=solo_plus"`, `href="/dashboard/checkout?plan=solo_max"`,
		`href="/dashboard/checkout?plan=team"`, "Buy on kiff.dev", "or in the tafs app",
		// The packs, each with its price per 1,000 credits.
		`href="/dashboard/checkout?pack=credits-500"`, `href="/dashboard/checkout?pack=credits-1500"`, `href="/dashboard/checkout?pack=credits-5000"`,
		"€11.49", "€29.99", "€84.99", "€22.98 per 1,000 credits", "€19.99 per 1,000 credits", "€17.00 per 1,000 credits",
		// Company and the larger option.
		"Company", "€10.50", "a seat a month, plus VAT", "500 credits a seat, pooled, then €0.01 a credit up to a limit you set. On kiff.dev.",
		"Committed volume on an order form.", "Talk to Gabriel",
		"We can also get your first agent action live with you: we observe it on your real traffic, then you issue its Card.",
		// The comparison: € per 1,000 included credits.
		"€24.98", "€16.33", "€12.42", "€21.00 plus VAT",
		// The refund the owner decided, and VAT.
		"A pack bought on kiff.dev is refunded on request within 14 days of its purchase, for the credits you haven't used; credits already used aren't refunded.",
		"Solo's prices include VAT, at the rate for your billing address.",
		// A plan on kiff.dev changes once the cancelled one ends: the checkout refuses a second plan meanwhile.
		"then choose the other one once it ends",
		"When your credits run out, your tafs stop: nothing is charged past them.", "The framework and kiff-guard are MIT.",
		// The detail lives in the docs.
		`href="/docs/tafs-credits#pricing-details"`,
	}
	text := html.UnescapeString(body)
	for _, want := range mustContain {
		if !strings.Contains(body, want) && !strings.Contains(text, want) {
			t.Errorf("body missing %q", want)
		}
	}
	// Each fact once.
	page := body[strings.Index(body, "</head>"):]
	for _, once := range []string{"No free plan, no trial", "Per 1,000 included credits"} {
		if n := strings.Count(page, once); n != 1 {
			t.Errorf("%q is said %d times, want once", once, n)
		}
	}
	// No inline style: the bars are classes, each in the stylesheet.
	if strings.Contains(page, ` style="`) {
		t.Error("an inline style on the page")
	}
	mustNotContain := []string{
		// Not built, or not the rule.
		"SSO", "limit_exceeded", "Becomes Solo", "billed monthly to your company", "bill your company",
		// The v1 offer replaces the beta and "every checked call counts".
		"free during the beta", "Free during the beta", "open beta",
		"1,000 checked calls", "whatever the answer",
		"$500",
		// A credit is €0.01 only past Company's plan, not for everyone.
		"1 credit is €0.01",
		// Test-mode calls count like any other.
		"test mode", "Testing is free",
		// History and people aren't by plan.
		"days of history", "A year of history", "Several approvers",
		// Team is per person (owner): no flat €29, approvers are seats.
		"€29 ", "€29<", "€29,", "€29/", "14.50",
		// Tasks, task packs and the trial gave way to credits (pricing
		// phase 2); no checkout is linked while credits have none live.
		"7-day trial", "free week", "tafs task", "task pack", "Pico", "Vonk", "€4.99", "12 months",
		"Team", "half the plan's monthly price", "ceiling_reached",
		"Pay when something gets done", "Buy now", "buy now",
		// KIFF actions are Company's alone (the owner's choice A): Solo is tafs, in credits.
		"500 KIFF actions, then", "500 KIFF actions a person",
		// Monthly only in v1.
		"Yearly", "yearly", "two months free",
		// Claims the product doesn't make.
		"any MCP server", "at once", "immediately", "unhackable", "SOC 2",
		// Implementation jargon.
		"Merkle", "Sepolia", "on-chain", "kiff-verify", "Base mainnet",
		// Self-hosted fonts only.
		"fonts.googleapis.com", "fonts.gstatic.com",
		// The prices before the owner's rise of 8 November 2026.
		"€10.99", "€8.99",
		// The pack prices before the owner's volume discount of 10 November 2026.
		"€34.50", "€115.00",
	}
	// Terms §8's own sentence on a store's plan change is quoted as it is; "at once" stays banned everywhere else.
	claims := strings.Replace(html.UnescapeString(body), "moving up takes effect at once", "", 1)
	for _, banned := range mustNotContain {
		if strings.Contains(claims, banned) {
			t.Errorf("body contains banned token %q", banned)
		}
	}

	// No app link until one is configured.
	if strings.Contains(body, "Download on the App Store") || strings.Contains(body, "TestFlight") {
		t.Error("an app button without an app link")
	}

	// Superseded per-control / legacy-plan framing must not reappear.
	mustNotContainOldPricing := []string{
		"Launch Pilot",
		"protected controls for money-moving",
		"production protected control",
		"One Protected Control.",
		"Builder",
		"Agency / Team",
		"per workspace",
		"Pay when KIFF protects",
		// Legacy tier names and a link into the private repo.
		"Cloud Growth",
		"Free Developer",
		"github.com/kiff/kiff-cloud",
		// The per-task price and the owner's ceiling, retired by
		// packs.
		"€0.39",
		"set your ceiling",
	}
	for _, banned := range mustNotContainOldPricing {
		if strings.Contains(body, banned) {
			t.Errorf("body contains superseded pricing phrase %q", banned)
		}
	}
}

func TestPricing_ConfiguredIntakeLinksRender(t *testing.T) {
	t.Parallel()

	links := PricingLinks{
		Offer: OfferLinks{
			AppURL: "https://testflight.apple.com/join/abc123",
		},
		LaunchPilotCheckoutURL: "https://cal.com/kiff/growth-access",
		TeamCheckoutURL:        "https://cal.com/kiff/scale",
		BusinessIntakeURL:      "https://cal.com/kiff/enterprise",
	}

	req := httptest.NewRequest(http.MethodGet, "/pricing", nil)
	rec := httptest.NewRecorder()

	Pricing(links).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d, want %d", rec.Code, http.StatusOK)
	}

	body := rec.Body.String()

	mustContain := []string{
		// The intake URL now drives the boundary-review booking. The
		// founder mailto stays alongside it rather than being replaced:
		// at this stage a direct line to a person is the offer, and a
		// booking link is the lower-friction path to the same place.
		`href="https://cal.com/kiff/enterprise"`,
		`href="https://testflight.apple.com/join/abc123"`,
		"Try the app on TestFlight",
		"Book a 30-minute review",
		"gabriel@kiff.dev",
	}
	for _, want := range mustContain {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q (configured-URL path)", want)
		}
	}

	mustNotContainHrefs := []string{
		// The tier CTAs are gone with the tiers. The site footer still
		// carries hello@kiff.dev, so this bans the specific tier subjects
		// rather than the address.
		`mailto:hello@kiff.dev?subject=KIFF%20Cloud%20Growth%20access`,
		`mailto:hello@kiff.dev?subject=KIFF%20Cloud%20Scale%20commitment`,
		`mailto:hello@kiff.dev?subject=KIFF%20Enterprise`,
	}
	for _, banned := range mustNotContainHrefs {
		if strings.Contains(body, banned) {
			t.Errorf("body still renders fallback mailto CTA %q despite intake URL being configured", banned)
		}
	}
}

// /de/pricing is the page in German, saying so; a language the page isn't
// written in is not found.
func TestPricingLang(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	PricingLang("de", PricingLinks{}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/de/pricing", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Language") != "de" {
		t.Fatalf("status %d, Content-Language %q", rec.Code, rec.Header().Get("Content-Language"))
	}
	if body := rec.Body.String(); !strings.Contains(body, `<html lang="de"`) || !strings.Contains(body, "Anbieterangaben") {
		t.Fatalf("not the German page: %.400s", body)
	}
	rec = httptest.NewRecorder()
	PricingLang("ko", PricingLinks{}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ko/pricing", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("ko: %d", rec.Code)
	}
}
