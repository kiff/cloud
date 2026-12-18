package pages

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/a-h/templ"
)

// §6 (Claude AI) says what goes to the AI, and that includes what connected
// apps return to Coach for the reads the owner approves (Coach's setup reads,
// approved with a sign-in), not only what they return to a taf.
func TestTafsPrivacyAINamesCoachReads(t *testing.T) {
	pages := map[string]struct {
		page templ.Component
		line string
	}{
		"en": {TafsPrivacy(), "what your connected apps return to Coach for the reads you approve and to a taf while it works"},
		"de": {TafsPrivacyDE(), "was deine verbundenen Apps Coach bei den Lesezugriffen, die du bestätigst, und einem taf bei der Arbeit zurückgeben"},
		"es": {TafsPrivacyES(), "lo que tus apps conectadas devuelven a Coach en las lecturas que apruebas y a un taf mientras trabaja"},
		"fr": {TafsPrivacyFR(), "ce que vos apps connectées renvoient à Coach pour les lectures que vous approuvez et à un taf pendant qu'il travaille"},
		"it": {TafsPrivacyIT(), "ciò che le tue app collegate restituiscono a Coach per le letture che approvi e a un taf mentre lavora"},
		"nl": {TafsPrivacyNL(), "wat je gekoppelde apps teruggeven aan Coach bij de leesacties die je goedkeurt en aan een taf terwijl het werkt"},
		"pl": {TafsPrivacyPL(), "to, co Twoje połączone aplikacje zwracają Coachowi przy zatwierdzonych przez Ciebie odczytach i tafowi podczas pracy"},
		"pt": {TafsPrivacyPT(), "o que as suas apps ligadas devolvem ao Coach nas leituras que aprova e a um taf enquanto trabalha"},
	}
	for lang, p := range pages {
		var b bytes.Buffer
		if err := p.page.Render(context.Background(), &b); err != nil {
			t.Fatal(err)
		}
		s := strings.ReplaceAll(b.String(), "&#39;", "'")
		start := strings.Index(s, `id="ai"`)
		if start < 0 {
			t.Fatalf("%s: no #ai section", lang)
		}
		sec := s[start : start+strings.Index(s[start:], "</section>")]
		if !strings.Contains(sec, p.line) {
			t.Errorf("%s: §6 doesn't name what connected apps return to Coach: want %q", lang, p.line)
		}
	}
}
