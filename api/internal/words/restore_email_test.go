package words

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/tenant"
)

// Every language written for the restore emails has every line, says
// "account" and never "workspace" or "KIFF Cloud", keeps KIFF's name in the
// subjects, and keeps {until} in the body, so the date is never lost.
func TestEveryRestoreEmailLanguageHasEveryLine(t *testing.T) {
	check := func(code string, e RestoreEmail) {
		lines := map[string]string{
			"LinkSubject": e.LinkSubject, "LinkBody": e.LinkBody, "LinkOnce": e.LinkOnce, "LinkButton": e.LinkButton,
			"LinkNotYou": e.LinkNotYou, "RestoredSubject": e.RestoredSubject, "RestoredBody": e.RestoredBody,
			"RestoredNotYou": e.RestoredNotYou,
		}
		for name, line := range lines {
			if strings.TrimSpace(line) == "" {
				t.Errorf("%s: %s is empty", code, name)
			}
			if strings.Contains(line, "orkspace") || strings.Contains(line, "KIFF Cloud") {
				t.Errorf("%s: %s says workspace or KIFF Cloud: %q", code, name, line)
			}
		}
		if strings.Count(e.LinkBody, "{until}") != 1 {
			t.Errorf("%s: LinkBody must say {until} once: %q", code, e.LinkBody)
		}
		for _, name := range []string{"LinkSubject", "RestoredSubject"} {
			if !strings.Contains(lines[name], "KIFF") {
				t.Errorf("%s: %s lost the name KIFF", code, name)
			}
		}
	}
	check("en", restoreEmailEN)
	for code, e := range RestoreEmails {
		check(code, e)
	}
	// What stopped at once, as the delete card, /account/deleted and the restore page say it.
	if got := restoreEmailEN.RestoreLinkBody("2 January 2027"); !strings.Contains(got, "its connections are signed out") {
		t.Errorf("the link email should say the connections are signed out: %q", got)
	}
	if got := restoreEmailEN.RestoreLinkBody("2 January 2027"); !strings.Contains(got, "until 2 January 2027,") || strings.Contains(got, "{") {
		t.Fatalf("the date isn't in the body: %q", got)
	}
}

// The deletion email's subject and body say how long the account can be
// restored as the store keeps it: the subject's days are the grace period's,
// and the body doesn't say the deletion came from the dashboard, since a
// deletion with an API key sends the same email.
func TestRestoreEmailSaysTheGracePeriodAndNoRoute(t *testing.T) {
	en := RestoreEmailFor(EN)
	if want := fmt.Sprintf("for %d days", tenant.GracePeriodDays); !strings.Contains(en.LinkSubject, want) {
		t.Errorf("LinkSubject %q should say %q", en.LinkSubject, want)
	}
	if strings.Contains(en.LinkBody, "dashboard") {
		t.Errorf("LinkBody %q names the dashboard; a key's deletion sends it too", en.LinkBody)
	}
}

// Every language KIFF's other account emails are written in has the restore
// emails too, so a deleted account's owner reads what stopped, the day its
// data is erased and how to restore it in the language the rest of their
// mail is in, never English alone. And each keeps the grace period's days in
// its subject, as the English does.
func TestEveryAccountEmailLanguageHasTheRestoreEmails(t *testing.T) {
	days := fmt.Sprintf("%d", tenant.GracePeriodDays)
	for code := range accountEmailMore {
		e, ok := RestoreEmails[code]
		if !ok {
			t.Errorf("%s: account emails are written in it, the restore emails aren't", code)
			continue
		}
		if !strings.Contains(e.LinkSubject, days) {
			t.Errorf("%s: LinkSubject doesn't say the %s days: %q", code, days, e.LinkSubject)
		}
	}
}

// A language that writes the year first writes the restore email's date that
// way: "2027年1月6日", never "6 1月 2027". Plant: a language's pattern
// removed fails.
func TestADateWithItsYearIsInTheLanguagesOrder(t *testing.T) {
	at := time.Date(2027, 1, 6, 10, 0, 0, 0, time.UTC)
	for l, want := range map[Lang]string{
		"ja": "2027年1月6日 10:00 UTC", "zh": "2027年1月6日 10:00 UTC", "ko": "2027년 1월 6일 10:00 UTC",
		"hu": "2027. jan. 6. 10:00 UTC", "lt": "2027 m. saus. 6 d. 10:00 UTC", "lv": "2027. gada 6. janv. 10:00 UTC",
		"mn": "2027 оны 1-р сарын 6 10:00 UTC", EN: "6 Jan 2027 10:00 UTC", DE: "6. Jan. 2027 10:00 UTC",
	} {
		if got := Of(l).DateTime(at); got != want {
			t.Errorf("%s: %q, want %q", l, got, want)
		}
	}
}

// The account emails' hour in the reader's zone (DateTimeIn) and the phone's
// day-and-month line (DayMonth) keep the same order: "2027年1月6日、19:00" and
// "1월 6일 10:00", never the day before the month. Plant: a language's pattern
// removed fails both.
func TestADateInTheReadersZoneIsInTheLanguagesOrder(t *testing.T) {
	at := time.Date(2027, 1, 6, 10, 0, 0, 0, time.UTC)
	tokyo := time.FixedZone("JST", 9*3600)
	for l, want := range map[Lang]string{
		"ja": "2027年1月6日" + Of("ja").Comma() + "19:00", "ko": "2027년 1월 6일" + Of("ko").Comma() + "19:00",
		"hu": "2027. jan. 6." + Of("hu").Comma() + "19:00", "lv": "2027. gada 6. janv." + Of("lv").Comma() + "19:00",
	} {
		if got := Of(l).DateTimeIn(at, tokyo); got != want {
			t.Errorf("DateTimeIn %s: %q, want %q", l, got, want)
		}
	}
	for l, want := range map[Lang]string{
		"ja": "1月6日 10:00", "zh": "1月6日 10:00", "ko": "1월 6일 10:00", "lt": "saus. 6 d. 10:00", "mn": "1-р сарын 6 10:00",
	} {
		if got := Of(l).DayMonth(6, time.January, "10:00"); got != want {
			t.Errorf("DayMonth %s: %q, want %q", l, got, want)
		}
	}
}

// The plan-change line's date keeps the language's order too: lv's downgrade
// reads "2027. gada 6. janv.", as its emails do, never "6. janv. 2027". And a
// day-first language keeps day first. Plant: monthsDate ignoring YearFirst
// fails.
func TestAPlanChangeDateIsInTheLanguagesOrder(t *testing.T) {
	at := time.Date(2027, 1, 6, 10, 0, 0, 0, time.UTC)
	for tag, want := range map[string]string{"lv": "2027. gada 6. janv.", "mk": "6 јан 2027", "ja": "2027年1月6日"} {
		if got := PlanWordsFor(tag).Downgrade("Pro", at); !strings.Contains(got, want) {
			t.Errorf("%s: %q, want it to say %q", tag, got, want)
		}
	}
}

// The first of a month and the words before a date read as each language
// writes them: French "1er", Italian "1°", German "bis zum", and Italian and
// Catalan say "the day" before a date, so no article needs eliding before
// 1, 8 or 11 ("al 8", "el 11"). Plant: fr's FirstDay removed fails.
func TestTheFirstOfAMonthAndWhatComesBeforeADate(t *testing.T) {
	at := time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)
	for l, want := range map[Lang]string{"fr": "jusqu’au 1er janv. 2027", "it": "fino al giorno 1° gen 2027", "de": "bis zum 1. Jan. 2027", "ca": "fins al dia 1 gen 2027"} {
		if got := RestoreEmailFor(l).RestoreLinkBody(Of(l).DateTime(at)); !strings.Contains(got, want) {
			t.Errorf("%s: %q, want it to say %q", l, got, want)
		}
	}
	for tag, want := range map[string]string{"fr": "le 1er janv. 2027", "it": "il 1° gen 2027", "ca": "el dia 1 gen 2027"} {
		if got := PlanWordsFor(tag).Downgrade("Pro", at); !strings.Contains(got, want) {
			t.Errorf("plan %s: %q, want it to say %q", tag, got, want)
		}
	}
	if got := Of("fr").DateTime(at.AddDate(0, 0, 1)); got != "2 janv. 2027 10:00 UTC" {
		t.Errorf("fr's second of the month: %q", got)
	}
}

// Which languages write a date's year first is CLDR's, not a hand list: every
// language KIFF writes dates in has its row in cldr_year_first.go (generated
// by scripts/cldr_year_first.mjs from ICU), and writes the year first exactly
// where that row says so. A language added later without its row, or without
// its pattern where CLDR puts the year first, fails. Plant: ne's pattern
// removed fails.
func TestYearFirstIsCLDRs(t *testing.T) {
	at := time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC)
	langs := map[string]bool{}
	for l := range catalogs {
		langs[string(l)] = true
	}
	for l := range accountEmailMore {
		langs[l] = true
	}
	for l := range langs {
		first, ok := cldrYearFirst[l]
		if !ok {
			t.Errorf("%s: no row in cldr_year_first.go; run scripts/cldr_year_first.mjs with it", l)
			continue
		}
		w := Of(Lang(l))
		if l != string(EN) && w == catalogs[EN] {
			continue // no words of its own yet (dz): its emails are English
		}
		got := w.DateTime(at)
		if (w.YearFirst.withYear != "") != first || strings.HasPrefix(got, "2027") != first {
			t.Errorf("%s: %q; CLDR writes the year first: %v", l, got, first)
		}
	}
}
