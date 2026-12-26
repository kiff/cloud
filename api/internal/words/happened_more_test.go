package words

import (
	"reflect"
	"strings"
	"testing"
)

// Every language's card is whole: the lines English has, by the names Words' fields give, with the same parts.
func TestHappenedMoreWhole(t *testing.T) {
	for lang, lines := range emailHappenedMore {
		if _, ok := EmailMore[lang]; !ok {
			t.Errorf("%s: no emails' lines, so its card would never be read", lang)
		}
		for _, p := range happenedProblems(lines) {
			t.Errorf("%s: %s", lang, p)
		}
	}
}

// A line added to the card's fields is asked of every language: the names come from the structs.
func TestHappenedTemplatesFollowTheFields(t *testing.T) {
	keys := happenedTemplates(en)
	for _, want := range []string{"HappenedYes", "HappenedNoAfter", "WhyLost.read", "WhyLost.unread.empty", "WhyRefused.read.empty",
		"StatusRefused.empty", "StatusProbation", "HappenedAgain.Why", "HappenedAgain.AfterTheNo.empty", "HappenedWaits.Again.empty", "YourTaf"} {
		if _, ok := keys[want]; !ok {
			t.Errorf("no %s among %d lines", want, len(keys))
		}
	}
	for _, f := range happenedFields() {
		if f.Type.Kind() == reflect.Struct {
			if _, ok := happenedEnglish[f.Type]; !ok {
				t.Errorf("%s: no English for a language that leaves it unset", f.Name)
			}
		}
	}
	if _, ok := keys["HappenedAgain.Why.empty"]; ok {
		t.Error("a taf's missing name has no sentence of its own: it reads as YourTaf")
	}
}

// happenedTafParts names the taf parts, and only them: English's missing taf reads "Your taf", its missing vendor never does.
func TestHappenedTafPartsAreEnglishs(t *testing.T) {
	english := happenedTemplates(en)
	for k, line := range english {
		if strings.HasSuffix(k, ".empty") && strings.Contains(line, yourTafEN) {
			t.Errorf("%s: a missing vendor reads %q", k, line)
		}
	}
	w := en
	if got := w.Again().Why(""); !strings.HasPrefix(got, yourTafEN) {
		t.Errorf("Again().Why(\"\") = %q", got)
	}
	if got := w.Waits().Again("", "Stripe"); !strings.HasPrefix(got, yourTafEN) {
		t.Errorf("Waits().Again(\"\", vendor) = %q", got)
	}
}

// Where English's two reads differ, each language's do: a reader learns whether KIFF could look at the records.
func TestHappenedReadAndUnreadDiffer(t *testing.T) {
	english := happenedTemplates(en)
	for k, e := range english {
		if !strings.Contains(k, ".read") {
			continue
		}
		other := strings.Replace(k, ".read", ".unread", 1)
		if e == english[other] {
			continue
		}
		for lang, lines := range emailHappenedMore {
			if lines[k] == lines[other] {
				t.Errorf("%s: %s and %s are the same line", lang, k, other)
			}
		}
	}
}

// What a person reads is the language's own line, every field set: each line read back through Of is the one written,
// with the parts filled.
func TestHappenedMoreRoundTrip(t *testing.T) {
	for lang, lines := range emailHappenedMore {
		w := Of(Lang(lang))
		got := happenedTemplates(*w)
		for k, want := range lines {
			if k == "YourTaf" {
				continue
			}
			if got[k] != want {
				t.Errorf("%s %s:\n got %q\nwant %q", lang, k, got[k], want)
			}
		}
		if got, want := w.Again().Why(""), fill(lines["HappenedAgain.Why"], []string{lines["YourTaf"]}); got != want {
			t.Errorf("%s: a taf with no name reads %q, want %q", lang, got, want)
		}
		if got, want := w.WhyLost("", true), lines["WhyLost.read.empty"]; got != want {
			t.Errorf("%s: no vendor reads %q, want %q", lang, got, want)
		}
		if got := w.StatusRefused("Stripe"); !strings.Contains(got, "Stripe") || got == en.StatusRefused("Stripe") {
			t.Errorf("%s: StatusRefused(Stripe) = %q", lang, got)
		}
	}
}

// A language that isn't whole reads the card in English, never half of each.
func TestHappenedMoreHalfReadsEnglish(t *testing.T) {
	const lang = "nn"
	EmailMore[lang] = EmailMore["sl"]
	emailHappenedMore[lang] = EmailLines{}
	for k, v := range emailHappenedMore["sl"] {
		emailHappenedMore[lang][k] = v
	}
	delete(emailHappenedMore[lang], "HappenedWaits.No.empty")
	defer func() {
		delete(EmailMore, lang)
		delete(emailHappenedMore, lang)
		forgetEmailWords(lang)
	}()
	forgetEmailWords(lang)
	w := Of(Lang(lang))
	if w.HappenedYes != en.HappenedYes || w.Waits().No("") != en.Waits().No("") || w.WhyLost("x", false) != en.WhyLost("x", false) {
		t.Errorf("half a card was laid over: %q", w.HappenedYes)
	}
}
