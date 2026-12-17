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

func refunds(t *testing.T) domain.Spec {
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

var coach = Context{PreparedBy: PreparedByCoach, Currency: "EUR"}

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
	if len(langs) < 8 {
		t.Fatalf("%d domain languages, want at least the eight", len(langs))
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
	you, err := Lines(spec, words.EN, Context{PreparedBy: PreparedByPerson, Currency: "EUR"})
	if err != nil || you[0] != "You wrote these rules. Nothing in them applies until you sign." {
		t.Fatalf("person: %q, %v", you, err)
	}
	if slices.Contains(you, "Signing replaces the rules in use now.") {
		t.Error("replaces drawn with nothing active")
	}
	rep, err := Lines(spec, words.EN, Context{PreparedBy: PreparedByCoach, Replaces: true, Currency: "EUR"})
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
		"approval":       func(s *domain.Spec, _ *Context) { s.Actions[0].Approval = "sometimes" },
		"untrusted":      func(s *domain.Spec, _ *Context) { s.Actions[0].RunContext = &domain.RunContextSpec{OnUntrustedInput: "warn"} },
		"private read":   func(s *domain.Spec, _ *Context) { s.Actions[0].RunContext = &domain.RunContextSpec{OnUntrustedInput: "block", OnUntrustedSensitiveRead: "log"} },
		"state name":     func(s *domain.Spec, _ *Context) { s.Actions[0].AllowedStates = []string{"DISPUTED"} },
		"action name":    func(s *domain.Spec, _ *Context) { s.Actions[0].Name = "VOID_ORDER" },
		"role name":      func(s *domain.Spec, _ *Context) { s.Permissions.Roles["finance"] = []string{"refund.issue"} },
		"no names":       func(s *domain.Spec, _ *Context) { s.Domain = "my-own-domain" },
		"who wrote it":   func(_ *domain.Spec, c *Context) { c.PreparedBy = "" },
		"money currency": func(_ *domain.Spec, c *Context) { c.Currency = "" },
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

// Invariant: an amount in cents reads in its currency's units, whether or not the domain names the unit or the scale
// Category: truth
// Attack: amount_cents with unit EUR and no scale reads 8000 as €8,000 on the screen the person signs, a hundred times its value
// Refused: a cents parameter is hundredths: an unset scale is 2, and a scale that contradicts the name is ErrUnworded
func TestCentsReadAsHundredths(t *testing.T) {
	max := int64(8000)
	for name, tc := range map[string]struct {
		unit  string
		scale int
		want  string
	}{
		"no unit":         {"", 0, "the amount up to €80"},
		"unit, no scale":  {"EUR", 0, "the amount up to €80"},
		"unit and scale":  {"EUR", 2, "the amount up to €80"},
		"a contradiction": {"EUR", 3, ""},
	} {
		spec := refunds(t)
		spec.Actions = slices.Clone(spec.Actions)
		a := spec.Actions[0]
		a.Parameters = []domain.ParameterSpec{{Name: "amount_cents", Type: "int", Max: &max, Unit: tc.unit, Scale: tc.scale}}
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
}
