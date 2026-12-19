package pages

import (
	"bytes"
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/web/internal/apiclient"
	"github.com/kiff/cloud/web/internal/components"
)

// Design book page 01: each readable limit says what is left and what is
// used, both in words, with the period in KIFF's words for its window. The
// bar's name is the same words, so a screen reader hears what the eye reads.
func TestEachLimitSaysWhatIsLeftAndWhatIsUsed(t *testing.T) {
	b := CardBalance{Limits: []apiclient.MandateLimit{
		{Quantity: "count", Limit: 100, Used: 77, Remaining: 23, Window: "calendar_day", Status: "ok"},
		{Quantity: "count", Limit: 10, Used: 5, Remaining: 5, Window: "rolling_7d", Status: "ok"},
		{Quantity: "count", Limit: 4, Used: 1, Remaining: 3, Window: "fortnight", Status: "ok"},
	}}
	got := rendered(t, kUsage(b))
	for _, want := range []string{
		`aria-label="77% used today"`, `<span class="k-usage-used">77% used today</span>`,
		`aria-label="50% used over the last 7 days"`, `<span class="k-usage-used">50% used over the last 7 days</span>`,
		// A window KIFF has no period for says none rather than a guessed one.
		`<span class="k-usage-used">25% used</span>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("kUsage lacks %q:\n%s", want, got)
		}
	}
	if n := strings.Count(got, `class="k-usage-left"`); n != 3 {
		t.Errorf("%d left lines, want one per limit", n)
	}
	if n := strings.Count(got, "k-usage-more"); n != 2 {
		t.Errorf("%d later blocks, want every limit after the first", n)
	}
	for w, p := range map[string]string{"rolling_1h": "over the last hour", "rolling_24h": "over the last 24 hours", "lifetime": "so far", "": ""} {
		if got := usedPeriod(w); got != p {
			t.Errorf("usedPeriod(%q) = %q, want %q", w, got, p)
		}
	}
}

// Design book page 02: beside the balance, the per-call rule, only where
// every grant caps one call on that same quantity, in the Card's route.
func TestOverviewNamesThePerCallRuleOnlyWhereTheCardTiesIt(t *testing.T) {
	const q = "sum(amount_cents)"
	limit := apiclient.MandateLimit{Quantity: q, Limit: 50000, Used: 12000, Remaining: 38000, Window: "calendar_day", Status: "ok", Unit: "EUR", Scale: 2}
	capped := func(qs ...apiclient.MandatePerAction) apiclient.MandateGrant {
		return apiclient.MandateGrant{Action: "refund.create", PerActionMax: qs}
	}
	at := func(max int64) apiclient.MandatePerAction { return apiclient.MandatePerAction{Quantity: q, Max: max} }
	render := func(m apiclient.Mandate) string {
		t.Helper()
		var b bytes.Buffer
		v := CardDetailView{Card: &m, Balance: CardBalance{Limits: []apiclient.MandateLimit{limit}}, Tab: "overview"}
		if err := cardOverview(v).Render(context.Background(), &b); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	rule := regexp.MustCompile(`<p class="ac-balance-rule"><strong>([^<]*)</strong>\s*([^<]*?)\s*</p>`)
	for _, c := range []struct {
		name   string
		m      apiclient.Mandate
		strong string
		words  string
	}{
		{"ask", apiclient.Mandate{ID: "m_a", OnExceed: "owner", HoldExpirySeconds: 3600, Grants: []apiclient.MandateGrant{capped(at(15000))}}, "150.00 EUR each", "A call above it waits for you, whatever is left."},
		{"stop", apiclient.Mandate{ID: "m_s", OnExceed: "refuse", Grants: []apiclient.MandateGrant{capped(at(15000))}}, "150.00 EUR each", "A call above it is refused, whatever is left."},
		{"two grants, one cap", apiclient.Mandate{ID: "m_t", OnExceed: "refuse", Grants: []apiclient.MandateGrant{capped(at(15000)), capped(at(15000))}}, "150.00 EUR each", "A call above it is refused, whatever is left."},
		{"grants differ", apiclient.Mandate{ID: "m_d", OnExceed: "refuse", Grants: []apiclient.MandateGrant{capped(at(15000)), capped(at(9000))}}, "", ""},
		{"a grant uncapped", apiclient.Mandate{ID: "m_u", OnExceed: "refuse", Grants: []apiclient.MandateGrant{capped(at(15000)), capped()}}, "", ""},
		{"cap on another quantity", apiclient.Mandate{ID: "m_o", OnExceed: "refuse", Grants: []apiclient.MandateGrant{capped(apiclient.MandatePerAction{Quantity: "count", Max: 1})}}, "", ""},
		{"two caps on one grant", apiclient.Mandate{ID: "m_2", OnExceed: "refuse", Grants: []apiclient.MandateGrant{capped(at(15000), at(9000))}}, "", ""},
		{"no grants", apiclient.Mandate{ID: "m_n", OnExceed: "refuse"}, "", ""},
	} {
		got := render(c.m)
		ms := rule.FindAllStringSubmatch(got, -1)
		if c.strong == "" {
			if len(ms) != 0 || strings.Contains(got, "ac-balance-rule") {
				t.Errorf("%s: shows a per-call rule %q where the Card ties none", c.name, ms)
			}
			continue
		}
		if len(ms) != 1 || ms[0][1] != c.strong || ms[0][2] != c.words {
			t.Errorf("%s: rule %q, want %q then %q", c.name, ms, c.strong, c.words)
		}
		if !strings.Contains(got, `aria-label="24% used today"`) || !strings.Contains(got, `<span class="ac-balance-used">24% used today</span>`) {
			t.Errorf("%s: the balance doesn't say what is used in words", c.name)
		}
	}
}

// Design book page 09: a personal account's first visit names the real
// first step, one link to Tools, beside an example Card that says it is one
// and does nothing. A workspace keeps its issuance as it was.
func TestPersonalFirstVisitStartsWithATool(t *testing.T) {
	render := func(kind string) string {
		t.Helper()
		var b bytes.Buffer
		if err := cardsEmpty().Render(components.WithAccountKind(context.Background(), kind), &b); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	personal := render("personal")
	for _, want := range []string{
		"No Cards yet", "Start with a tool.",
		"Connect the tool first. Then give an agent a Card that says what it can do and how much.",
		"Until the agent holds a Card, those actions are refused. Nothing is issued automatically.",
		`<a class="btn btn-primary" href="/tools">Choose a tool →</a>`,
		`<figcaption class="eyebrow">Example only</figcaption>`,
	} {
		if !strings.Contains(personal, want) {
			t.Errorf("personal first visit lacks %q:\n%s", want, personal)
		}
	}
	if n := strings.Count(personal, "<a "); n != 1 {
		t.Errorf("personal first visit has %d links, want the one to Tools", n)
	}
	for _, unwanted := range []string{"Give an agent a Card</a>", "/cards/new", "Issue a card"} {
		if strings.Contains(personal, unwanted) {
			t.Errorf("personal first visit shows %q", unwanted)
		}
	}
	// The example creates nothing: no link, form, button, input or id in it.
	fig := personal[strings.Index(personal, "<figure"):]
	fig = fig[:strings.Index(fig, "</figure>")]
	for _, unwanted := range []string{"<a ", "<form", "<button", "<input", "href=", " id=", "m_"} {
		if strings.Contains(fig, unwanted) {
			t.Errorf("the example Card holds %q: %s", unwanted, fig)
		}
	}
	for _, kind := range []string{"company", ""} {
		ws := render(kind)
		for _, want := range []string{"<h2>No Cards yet</h2>", `<a class="btn btn-primary" href="/cards/new">Issue a card</a>`} {
			if !strings.Contains(ws, want) {
				t.Errorf("%q account's empty Cards lacks %q", kind, want)
			}
		}
		for _, unwanted := range []string{"Example only", "Choose a tool", `href="/tools"`} {
			if strings.Contains(ws, unwanted) {
				t.Errorf("%q account's empty Cards shows %q", kind, unwanted)
			}
		}
	}
}

// An agent and an action name are what the agent sent, so Activity prints
// them as text: markup in either is escaped on the row and on the call's page.
func TestActivityEscapesTheAgentAndActionNames(t *testing.T) {
	at := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	const agent, action = `<script>alert(1)</script>`, `credit.issue"><img src=x onerror=alert(2)>`
	call := apiclient.ActivityCall{ProposalDecision: apiclient.ProposalDecision{ProposalID: "p-x", ActorID: agent, ActionName: action, Outcome: "allowed", CreatedAt: at}}
	var list, one bytes.Buffer
	if err := Activity(ActivityView{Rows: JoinActivity([]apiclient.ActivityCall{call}, nil), Agents: []string{agent}, Now: at}).Render(context.Background(), &list); err != nil {
		t.Fatal(err)
	}
	if err := ActivityCall(ActivityCallView{Call: &call}).Render(context.Background(), &one); err != nil {
		t.Fatal(err)
	}
	for name, page := range map[string]string{"list": list.String(), "call": one.String()} {
		for _, raw := range []string{"<script>alert(1)", "<img src=x", "onerror=alert(2)>"} {
			if strings.Contains(page, raw) {
				t.Errorf("%s page prints %q unescaped", name, raw)
			}
		}
		for _, escaped := range []string{"&lt;script&gt;alert(1)&lt;/script&gt;", "&lt;img src=x onerror=alert(2)&gt;"} {
			if !strings.Contains(page, escaped) {
				t.Errorf("%s page lacks the escaped %q", name, escaped)
			}
		}
	}
}
