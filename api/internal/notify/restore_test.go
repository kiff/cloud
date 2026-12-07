package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/words"
)

func restoreResend(t *testing.T) (*ResendNotifier, *resendRequest) {
	t.Helper()
	got := &resendRequest{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, got)
		_, _ = w.Write([]byte(`{"id":"email_1"}`))
	}))
	t.Cleanup(srv.Close)
	n, err := NewResendNotifier(ResendConfig{APIKey: testKey, From: "KIFF <hello@kiff.dev>", Endpoint: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	return n, got
}

// The deletion email carries the restore link as a button and in the text,
// with the window's last day, to the one address it's given.
func TestRestoreLinkEmailCarriesTheLinkAndTheDay(t *testing.T) {
	n, got := restoreResend(t)
	const link = "https://kiff.dev/account/restore/01jtenant.c2VjcmV0"
	until := time.Date(2027, 1, 6, 10, 0, 0, 0, time.UTC)
	if err := n.RestoreLink(context.Background(), "owner@example.com", RestoreLink{URL: link, Until: until, Lang: words.EN}); err != nil {
		t.Fatal(err)
	}
	e := words.RestoreEmailFor(words.EN)
	if got.Subject != e.LinkSubject {
		t.Errorf("subject %q", got.Subject)
	}
	if len(got.To) != 1 || got.To[0] != "owner@example.com" {
		t.Errorf("to %v", got.To)
	}
	for part, s := range map[string]string{"text": got.Text, "html": got.HTML} {
		if !strings.Contains(s, link) {
			t.Errorf("%s has no link", part)
		}
		if !strings.Contains(s, "6 Jan 2027 10:00 UTC") {
			t.Errorf("%s doesn't say the day and hour the link stops", part)
		}
		if strings.Contains(s, "{until}") {
			t.Errorf("%s left the placeholder in", part)
		}
	}
	if !strings.Contains(got.HTML, e.LinkButton) {
		t.Error("html has no button")
	}
}

// A language with no restore lines reads English, and the page says it's
// English, so its direction matches its words: Persian, written right to
// left, has none.
func TestRestoreEmailInALanguageWithoutLinesIsEnglish(t *testing.T) {
	if _, ok := words.RestoreEmails["fa"]; ok {
		t.Fatal("Persian has restore lines now: pick a language without them")
	}
	n, got := restoreResend(t)
	if err := n.AccountRestored(context.Background(), "owner@example.com", words.Lang("fa")); err != nil {
		t.Fatal(err)
	}
	if got.Subject != words.RestoreEmailFor(words.EN).RestoredSubject {
		t.Errorf("subject %q", got.Subject)
	}
	if strings.Contains(got.HTML, `dir="rtl"`) {
		t.Error("English words drawn right to left")
	}
}

// The link email says the hour the link stops in its own language's words,
// as the page does: each language with restore lines gives words.Of(lang)'s
// date and hour, never English's where the two differ.
func TestRestoreLinkEmailSaysTheHourInItsOwnLanguage(t *testing.T) {
	until := time.Date(2027, 1, 6, 10, 0, 0, 0, time.UTC)
	english := words.Of(words.EN).DateTime(until)
	checked := 0
	for l := range words.RestoreEmails {
		lang := words.Lang(l)
		if lang == words.EN {
			continue
		}
		n, got := restoreResend(t)
		if err := n.RestoreLink(context.Background(), "owner@example.com", RestoreLink{URL: "https://kiff.dev/account/restore/x", Until: until, Lang: lang}); err != nil {
			t.Fatal(err)
		}
		own := words.Of(lang).DateTime(until)
		if !strings.Contains(got.Text, own) {
			t.Errorf("%s: the text doesn't say %q: %q", l, own, got.Text)
		}
		if own != english && strings.Contains(got.Text, english) {
			t.Errorf("%s: the text says the English hour %q", l, english)
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("no language besides English has restore lines to check")
	}
}
