package domainwords

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/executors"
	"github.com/kiff/cloud/api/internal/templates"
	"github.com/kiff/cloud/api/internal/words"
)

func template(t *testing.T) domain.Spec {
	t.Helper()
	tmpl, err := templates.Get("card-refund")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := domain.ParseAndBuild(tmpl.YAML, executors.DefaultRegistry())
	if err != nil {
		t.Fatal(err)
	}
	return parsed.Spec
}

// refunds is the refunds domain as Coach saves it for an account in euros:
// the template, with its amount's unit and scale written into the draft, so
// the bytes the person signs carry the currency.
func refunds(t *testing.T) domain.Spec {
	t.Helper()
	spec := template(t)
	spec.Actions = slices.Clone(spec.Actions)
	for i, a := range spec.Actions {
		a.Parameters = slices.Clone(a.Parameters)
		for j := range a.Parameters {
			if a.Parameters[j].Name == "amount_cents" {
				a.Parameters[j].Unit, a.Parameters[j].Scale = "EUR", 2
			}
		}
		spec.Actions[i] = a
	}
	return spec
}

var coach = Context{PreparedBy: PreparedByCoach}

// Invariant: the refunds domain reads in plain words, consent first, every name the person's language gives, never an identifier
// Category: truth
// Attack: a person signs a domain whose screen shows PAID, REFUND_ORDER or refund.issue, or nothing about who wrote it
// Refused: the lines are pinned word for word in English and in German
func TestTheRefundsDomainReads(t *testing.T) {
	for _, tc := range []struct {
		l    words.Lang
		want []string
	}{
		{words.EN, []string{
			"Coach prepared these rules from KIFF's refunds rules. Nothing in them applies until you sign.",
			"An order goes: new → paid → partly refunded → fully refunded",
			"Refund an order · only when the order is paid or partly refunded · the amount at least €0.01 · only with a Card that allows it",
			"Give a credit · only when the order is paid or partly refunded",
			"Admins may: refund an order, give a credit",
			"Support may: refund an order, give a credit",
		}},
		{words.DE, []string{
			"Coach hat diese Regeln aus KIFFs Regeln für Erstattungen vorbereitet. Nichts davon gilt, bevor du unterschreibst.",
			"Ablauf einer Bestellung: neu → bezahlt → teilweise erstattet → vollständig erstattet",
		}},
	} {
		got, err := Lines(refunds(t), tc.l, coach)
		if err != nil {
			t.Fatalf("%s: %v", tc.l, err)
		}
		if len(got) < len(tc.want) || !slices.Equal(got[:len(tc.want)], tc.want) {
			t.Errorf("%s:\n got %q\nwant %q", tc.l, got, tc.want)
		}
		for _, line := range got {
			for _, id := range []string{"PAID", "REFUND_ORDER", "ISSUE_CREDIT", "refund.issue", "amount_cents", "cloud.proxy", "high"} {
				if strings.Contains(line, id) {
					t.Errorf("%s: %q shows %s", tc.l, line, id)
				}
			}
		}
	}
}

// Invariant: every language KIFF has domain words in reads the refunds domain whole
// Category: truth
// Attack: a language with a missing key or name reads a domain half in English, or reads nothing and blocks the signature
// Refused: each language's templates are whole and its refunds lines have no error
func TestEveryDomainLanguageReadsTheRefundsDomain(t *testing.T) {
	langs := words.DomainLanguages()
	if len(langs) < 44 {
		t.Fatalf("%d domain languages, want the 44 Card languages", len(langs))
	}
	for _, l := range words.All {
		if !slices.Contains(langs, string(l)) {
			t.Errorf("%s: no domain lines", l)
		}
	}
	for _, l := range langs {
		if _, err := Lines(refunds(t), words.Lang(l), coach); err != nil {
			t.Errorf("%s: %v", l, err)
		}
	}
}

// Invariant: a domain's lines say who wrote it first, and what signing replaces only when something is active
// Category: consent
// Attack: the person signs rules Coach wrote believing they wrote them, or doesn't learn their rules in use are replaced
// Refused: the first line names who prepared it; the replace line follows exactly when Replaces is set
func TestConsentLinesComeFirst(t *testing.T) {
	spec := refunds(t)
	you, err := Lines(spec, words.EN, Context{PreparedBy: PreparedByPerson})
	if err != nil || you[0] != "You wrote these rules. Nothing in them applies until you sign." {
		t.Fatalf("person: %q, %v", you, err)
	}
	app, err := Lines(spec, words.EN, Context{PreparedBy: PreparedByObserved})
	if err != nil || app[0] != "An app using your account's key saved these rules. Nothing in them applies until you sign." {
		t.Fatalf("app: %q, %v", app, err)
	}
	if slices.Contains(you, "Signing replaces the rules in use now.") {
		t.Error("replaces drawn with nothing active")
	}
	rep, err := Lines(spec, words.EN, Context{PreparedBy: PreparedByCoach, Replaces: true})
	if err != nil || rep[1] != "Signing replaces the rules in use now." {
		t.Errorf("replaces: %q, %v", rep, err)
	}
}

// Invariant: an action that needs approval says it with the Card's own words
// Category: truth
// Attack: the domain and the Card word the same rule two ways, and drift
// Refused: approval required reads as cardwords' EachCallAsks, byte for byte, in every language
func TestApprovalReadsAsTheCardsLine(t *testing.T) {
	spec := refunds(t)
	spec.Actions[1].Approval = "required"
	for _, l := range words.All {
		got, err := Lines(spec, l, coach)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(got[3], " · "+words.Of(l).EachCallAsks) {
			t.Errorf("%s: %q", l, got[3])
		}
	}
}

// Invariant: a value KIFF can't word truly leaves the domain with no lines, so it can't be signed unread
// Category: truth
// Attack: an unknown approval, disposition, name, author or currency is drawn as a guess, as an identifier, or not at all
// Refused: each is ErrUnworded
func TestWhatCantBeWordedHasNoLines(t *testing.T) {
	for name, change := range map[string]func(*domain.Spec, *Context){
		"approval": func(s *domain.Spec, _ *Context) { s.Actions[0].Approval = "sometimes" },
		"untrusted": func(s *domain.Spec, _ *Context) {
			s.Actions[0].RunContext = &domain.RunContextSpec{OnUntrustedInput: "warn"}
		},
		"private read": func(s *domain.Spec, _ *Context) {
			s.Actions[0].RunContext = &domain.RunContextSpec{OnUntrustedInput: "block", OnUntrustedSensitiveRead: "log"}
		},
		"state name":   func(s *domain.Spec, _ *Context) { s.Actions[0].AllowedStates = []string{"DISPUTED"} },
		"action name":  func(s *domain.Spec, _ *Context) { s.Actions[0].Name = "VOID_ORDER" },
		"role name":    func(s *domain.Spec, _ *Context) { s.Permissions.Roles["finance"] = []string{"refund.issue"} },
		"no names":     func(s *domain.Spec, _ *Context) { s.Domain = "my-own-domain" },
		"who wrote it": func(_ *domain.Spec, c *Context) { c.PreparedBy = "" },
	} {
		spec, c := refunds(t), coach
		roles := map[string][]string{}
		for k, v := range spec.Permissions.Roles {
			roles[k] = v
		}
		spec.Permissions.Roles = roles
		actions := slices.Clone(spec.Actions)
		spec.Actions = actions
		change(&spec, &c)
		if got, err := Lines(spec, words.EN, c); !errors.Is(err, ErrUnworded) {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	// The template as published names no currency: its amount isn't read in
	// one KIFF supplies, so it has no lines until a draft names it.
	if got, err := Lines(template(t), words.EN, coach); !errors.Is(err, ErrUnworded) {
		t.Errorf("template with no unit: %q, %v", got, err)
	}
}

// Invariant: an untrusted-input rule says it covers the case KIFF can't tell, and each disposition reads as what KIFF does
// Category: truth
// Attack: "after untrusted input" promises less than KIFF enforces, or a block reads as an ask
// Refused: approval and block read their own clauses, with the private-read clause after
func TestRunContextReadsWhatKIFFDoes(t *testing.T) {
	spec := refunds(t)
	spec.Actions = slices.Clone(spec.Actions)
	spec.Actions[1].RunContext = &domain.RunContextSpec{OnUntrustedInput: "approval", OnUntrustedSensitiveRead: "block"}
	got, err := Lines(spec, words.EN, coach)
	if err != nil {
		t.Fatal(err)
	}
	want := "Give a credit · only when the order is paid or partly refunded · if the agent read something someone else wrote, or KIFF can't tell, each call asks you first · if it also read your private records, it's refused"
	if got[3] != want {
		t.Errorf("got %q\nwant %q", got[3], want)
	}
}

// Invariant: an amount reads in the unit and scale the signed domain declares, as KIFF's other lines show it, and never a hundred times off
// Category: truth
// Attack: amount_cents with unit EUR and a whole-euro scale reads 8000 as €80 or €8,000 on the screen the person signs; ¥0.01; or a currency KIFF supplied
// Refused: the declared scale is used as KIFF uses it elsewhere; cents need scale 2 in a currency; a scale finer than the currency, or no unit on cents, is ErrUnworded
func TestAmountsReadInTheDomainsOwnUnit(t *testing.T) {
	max := int64(8000)
	for name, tc := range map[string]struct {
		param, unit string
		scale       int
		want        string
	}{
		"cents, EUR, scale 2": {"amount_cents", "EUR", 2, "the amount up to €80"},
		"cents, EUR, scale 0": {"amount_cents", "EUR", 0, ""},
		"cents, EUR, scale 3": {"amount_cents", "EUR", 3, ""},
		"cents in JPY":        {"amount_cents", "JPY", 2, ""},
		"cents, no unit":      {"amount_cents", "", 0, ""},
		"cents of points":     {"amount_cents", "points", 2, ""},
	} {
		spec := refunds(t)
		a := spec.Actions[0]
		a.Parameters = []domain.ParameterSpec{{Name: tc.param, Type: "int", Max: &max, Unit: tc.unit, Scale: tc.scale}}
		spec.Actions[0] = a
		got, err := Lines(spec, words.EN, coach)
		if tc.want == "" {
			if !errors.Is(err, ErrUnworded) {
				t.Errorf("%s: %q, %v", name, got, err)
			}
			continue
		}
		if err != nil || !strings.Contains(got[2], tc.want) {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	// A parameter that isn't cents reads at its declared scale, as KIFF's
	// other lines show it.
	for name, tc := range map[string]struct {
		p    domain.ParameterSpec
		want string
	}{
		"a count":      {domain.ParameterSpec{Name: "items"}, "8000"},
		"whole euros":  {domain.ParameterSpec{Name: "amount", Unit: "EUR"}, "€8,000"},
		"whole yen":    {domain.ParameterSpec{Name: "amount", Unit: "JPY"}, "¥8,000"},
		"points":       {domain.ParameterSpec{Name: "amount", Unit: "points"}, "8,000 points"},
		"yen, scale 2": {domain.ParameterSpec{Name: "amount", Unit: "JPY", Scale: 2}, ""},
	} {
		got, err := figure(tc.p, max, words.EN)
		if tc.want == "" {
			if !errors.Is(err, ErrUnworded) {
				t.Errorf("%s: %q, %v", name, got, err)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}

// Invariant: a list of actions is joined as the reader's language lists, never with an ASCII comma in a script that has its own
// Category: truth
// Attack: Arabic and Japanese read "a, b" with a Latin comma on the screen the person signs
// Refused: DomainListSep joins the actions: "، " in ar, "、" in ja
func TestActionsAreListedInTheLanguagesOwnWay(t *testing.T) {
	for l, sep := range map[words.Lang]string{"ar": "، ", "ja": "、", words.EN: ", "} {
		got, err := Lines(refunds(t), l, coach)
		if err != nil {
			t.Fatalf("%s: %v", l, err)
		}
		last := got[len(got)-1]
		if !strings.Contains(last, sep) || (l != words.EN && strings.Contains(last, ", ")) {
			t.Errorf("%s: %q", l, last)
		}
	}
}

// Invariant: the invoices and support-desk standard domains read in plain words, with a held action said as the Card says it and listed under the roles that may propose it
// Category: truth
// Attack: a void that asks first reads as if it ran alone, or the billing role isn't shown as able to void because the approver's permission was counted as its own
// Refused: both domains are pinned word for word in English
func TestTheStandardDomainsRead(t *testing.T) {
	read := func(slug string) []string {
		got, err := Lines(standard(t, slug), words.EN, coach)
		if err != nil {
			t.Fatalf("%s: %v", slug, err)
		}
		return got
	}
	for slug, want := range map[string][]string{
		"invoices": {
			"Coach prepared these rules from KIFF's invoices rules. Nothing in them applies until you sign.",
			"An invoice goes: new → draft → sent → paid",
			"An invoice goes: draft → voided",
			"An invoice goes: sent → voided",
			"Send an invoice · only when the invoice is draft · the amount at least €0.01 · only with a Card that allows it",
			"Send a reminder · only when the invoice is sent",
			"Void an invoice · only when the invoice is draft or sent · Each call asks you first",
			"Admins may: send an invoice, send a reminder, void an invoice",
			"Billing may: send an invoice, send a reminder, void an invoice",
		},
		"support-desk": {
			"Coach prepared these rules from KIFF's support desk rules. Nothing in them applies until you sign.",
			"A ticket goes: new → open → answered → closed",
			"A ticket goes: answered → open",
			"Reply to a ticket · only when the ticket is open or answered",
			"Close a ticket · only when the ticket is answered",
			"Give a goodwill credit · only when the ticket is open or answered · the amount at least €0.01 · only with a Card that allows it",
			"Admins may: reply to a ticket, close a ticket, give a goodwill credit",
			"Support may: reply to a ticket, close a ticket",
		},
	} {
		if got := read(slug); !slices.Equal(got, want) {
			t.Errorf("%s:\n got %q\nwant %q", slug, got, want)
		}
	}
}

// standard is the parsed spec of a standard template, its amounts in euros.
func standard(t *testing.T, slug string) domain.Spec {
	t.Helper()
	tmpl, err := templates.Get(slug)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := domain.ParseAndBuild(tmpl.YAML, executors.DefaultRegistry())
	if err != nil {
		t.Fatal(err)
	}
	spec := parsed.Spec
	for i, a := range spec.Actions {
		for j := range a.Parameters {
			if a.Parameters[j].Name == "amount_cents" {
				spec.Actions[i].Parameters[j].Unit, spec.Actions[i].Parameters[j].Scale = "EUR", 2
			}
		}
	}
	return spec
}

// Invariant: every language KIFF has domain words in reads the standard domains whole
// Category: truth
// Attack: a person whose language lacks a standard domain's names can't read or sign it, or reads it half in English
// Refused: invoices, support-desk and the quick task Card's retention-credit and subscription-plan-change read with no error in each domain language, and the invoices' Arabic only-when line agrees with its feminine noun
func TestEveryDomainLanguageReadsTheStandardDomains(t *testing.T) {
	for _, slug := range []string{"invoices", "support-desk", "retention-credit", "subscription-plan-change"} {
		spec := standard(t, slug)
		for _, l := range words.DomainLanguages() {
			if _, err := Lines(spec, words.Lang(l), coach); err != nil {
				t.Errorf("%s in %s: %v", slug, l, err)
			}
		}
	}
	if en, err := Lines(standard(t, "subscription-plan-change"), words.EN, coach); err != nil || !slices.Contains(en, "A subscription goes: new → active → cancelled") {
		t.Errorf("subscription-plan-change in en: %q, %v", en, err)
	}
	ar, err := Lines(standard(t, "invoices"), words.Lang("ar"), coach)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(ar, func(s string) bool {
		return strings.Contains(s, "فقط عندما تكون حالة الفاتورة: ")
	}) {
		t.Errorf("ar: no only-when line agreeing with حالة: %q", ar)
	}
}
