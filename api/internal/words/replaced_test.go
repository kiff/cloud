package words

import (
	"strings"
	"testing"
)

// The mail sent when a phone replaces another names both phones in every language that has
// the notices, and when both carry the same name the removed one is told apart by the day it
// was added, so the subject never reads "Pixel 8 replaced Pixel 8".
func TestTheReplacedMailNamesBothPhones(t *testing.T) {
	tags := []string{"en", "de", "fr", "es", "it", "pt", "nl", "pl", "pt-BR"}
	for tag, lines := range EmailMore {
		if _, ok := lines["ReplacedSubject"]; ok {
			tags = append(tags, tag)
		}
	}
	if len(tags) < 48 {
		t.Fatalf("the replaced mail speaks %d languages, want 48", len(tags))
	}
	const phone, old, day = "Qa7 Phone", "Zx9 Phone", "31.12"
	for _, tag := range tags {
		w := OfNotice(Lang(tag))
		subject, body := w.ReplacedSubject(phone, old), w.ReplacedBody(phone, old)
		if !strings.Contains(subject, phone) || !strings.Contains(subject, old) {
			t.Errorf("%s: the subject %q leaves out a phone", tag, subject)
		}
		if strings.Count(body, phone) != 2 || !strings.Contains(body, old) || !strings.Contains(body, "KIFF") {
			t.Errorf("%s: the body %q must name the new phone twice (what can approve, what to remove) and the removed one once", tag, body)
		}
		same := w.ReplacedSubject(phone, w.OldPhoneAdded(phone, day))
		if strings.Count(same, phone) != 2 || !strings.Contains(same, day) {
			t.Errorf("%s: with one name for both, the subject %q must tell the removed phone by its day", tag, same)
		}
		if tag != "en" && (subject == Of(EN).ReplacedSubject(phone, old) || body == Of(EN).ReplacedBody(phone, old)) {
			t.Errorf("%s: the replaced mail reads English", tag)
		}
	}
}
