package notify

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/words"
)

// TestWriteEmailSamples writes one HTML file per email and language into the
// directory named by KIFF_EMAIL_SAMPLES, to look at them in a browser or
// screenshot them for the email design guide. It does nothing when the variable is unset.
func TestWriteEmailSamples(t *testing.T) {
	dir := os.Getenv("KIFF_EMAIL_SAMPLES")
	if dir == "" {
		t.Skip("KIFF_EMAIL_SAMPLES is not set")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, html string, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+".html"), []byte(html), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// text writes a mail's subject and plain text beside its HTML.
	text := func(name, subject, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name+".txt"), []byte(subject+"\n\n"+body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Date(2026, 11, 10, 20, 34, 0, 0, time.UTC)
	asked := CodeAsked{At: at, Browser: "Chrome", Country: "FR"}
	for _, lang := range sampleLangs {
		l := string(lang)
		sub, txt, h, err := renderSignInCode("483 920", lang, asked)
		write(l+"-code", h, err)
		text(l+"-code", sub, txt)
		sub, txt, h, err = renderSignInCodeOff(lang, asked)
		write(l+"-code-off", h, err)
		text(l+"-code-off", sub, txt)
		sub, txt, h, err = renderSignInCodeChanged(false, lang, at)
		write(l+"-code-changed", h, err)
		text(l+"-code-changed", sub, txt)
	}
	for _, lang := range sampleLangs {
		l := string(lang)
		nd := sampleNewDevice(t)
		nd.Lang = lang
		sub, txt, h, err := renderNewDevice(nd)
		write(l+"-new-device", h, err)
		text(l+"-new-device", sub, txt)
		held := heldForTest()
		held.Lang = lang
		held.Agent = "Refund bot"
		held.Zone, _ = time.LoadLocation("Europe/Paris")
		if lang == words.FR {
			held.ActionWords, held.AmountText, held.Reason = "Rembourser un paiement", "47,00 €", "47,00 € dépasse la limite de 40,00 € pour un appel"
		} else {
			held.ActionWords, held.AmountText, held.Reason = "Refund a payment", "€47.00", "€47.00 is over the €40.00 limit for one call"
		}
		sub, txt, h, err = renderHeld(held)
		write(l+"-held", h, err)
		text(l+"-held", sub, txt)
		sub, txt, h2 := renderInvite(MemberInvite{Account: "Acme", Role: "admin", InvitedBy: "", AcceptURL: "https://app.kiff.dev/invite/abc", ExpiresAt: at.Add(72 * time.Hour), Lang: lang})
		write(l+"-invite", h2, nil)
		text(l+"-invite", sub, txt)
	}
	for _, lang := range sampleLangs {
		l := string(lang)
		e := words.AccountEmailFor(lang)
		for name, m := range map[string]mail{
			"-suspended":   {Lang: lang, Title: e.SuspendedSubject, Lead: e.SuspendedBody},
			"-unsuspended": {Lang: lang, Title: e.UnsuspendedSubject, Lead: e.UnsuspendedBody},
			"-support": {Lang: lang, Title: e.SupportSubject, Lead: e.SupportBody,
				Buttons: []mailButton{{Label: e.SupportView, URL: "https://app.kiff.dev/dashboard/support/tkt_1"}}},
		} {
			h, err := renderLayout(m)
			write(l+name, h, err)
		}
	}
}

// sampleLangs are the languages the samples are written in: English as the
// reference, French, and the right-to-left languages.
var sampleLangs = []words.Lang{words.EN, words.FR, "ar", "he", "ur", "fa"}
