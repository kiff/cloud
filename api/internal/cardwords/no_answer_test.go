package cardwords

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// A Card that asks past its limits says how long the owner has to answer
// when its asks wait other than KIFF's default, in the largest whole unit
// and never longer than the wait is; KIFF's default, and a Card that
// refuses, say nothing of it.
func TestACardThatAsksSaysAWaitTheOwnerChose(t *testing.T) {
	card := func(on string, d time.Duration) Card {
		return Card{OnExceed: on, HoldFor: d,
			Grants:     []Grant{{Action: "refund_payment"}},
			Aggregates: []Aggregate{{Quantity: "count", Limit: 5, Window: "calendar_day"}}}
	}
	for _, c := range []struct {
		on   string
		d    time.Duration
		want string
	}{
		{mandate.OnExceedOwner, time.Hour, "If you don't answer within 1 hour, nothing is done."},
		{mandate.OnExceedOwner, 3 * time.Hour, "If you don't answer within 3 hours, nothing is done."},
		{mandate.OnExceedOwner, 90 * time.Minute, "If you don't answer within 90 minutes, nothing is done."},
		{mandate.OnExceedOwner, time.Minute, "If you don't answer within 1 minute, nothing is done."},
		{mandate.OnExceedOwner, 150 * time.Second, "If you don't answer within 2 minutes, nothing is done."},
		{mandate.OnExceedOwner, 24 * time.Hour, "If you don't answer within 1 day, nothing is done."},
		{mandate.OnExceedOwner, mandate.MaxHoldExpiry, "If you don't answer within 7 days, nothing is done."},
		// One that names none was signed under ten minutes, and says so; KIFF's
		// default for a new Card is said too: the owner always knows the wait.
		{mandate.OnExceedOwner, 0, "If you don't answer within 10 minutes, nothing is done."},
		{mandate.OnExceedOwner, mandate.DefaultHoldExpiry, "If you don't answer within 1 day, nothing is done."},
		{"refuse", time.Hour, ""},
	} {
		lines, err := Lines(card(c.on, c.d), nil, en)
		if err != nil {
			t.Fatal(err)
		}
		said := slices.ContainsFunc(lines, func(l string) bool { return strings.Contains(l, "answer within") })
		if c.want == "" {
			if said {
				t.Errorf("%s %v: %q says a wait", c.on, c.d, lines)
			}
			continue
		}
		if lines[len(lines)-1] != c.want {
			t.Errorf("%s %v: %q, want last %q", c.on, c.d, lines, c.want)
		}
	}
}

// Each language says the wait in its own words and plural: none reads
// English, and a count takes the language's form for it.
func TestTheWaitInEveryLanguage(t *testing.T) {
	for _, c := range []struct {
		lang words.Lang
		d    time.Duration
		want string
	}{
		{words.FR, 2 * time.Hour, "Sans réponse de votre part sous 2 heures, rien n'est fait."},
		{words.DE, 24 * time.Hour, "Wenn du nicht innerhalb von 1 Tag antwortest, passiert nichts."},
		{words.PL, 5 * time.Hour, "Jeśli nie odpowiesz w ciągu 5 godzin, nic się nie dzieje."},
		{"cs", 3 * time.Hour, "Pokud neodpovíte do 3 hodin, nic se neprovede."},
		{"lt", 2 * time.Hour, "Jei neatsakote per 2 valandas, nieko nedaroma."},
		{"lt", 12 * time.Hour, "Jei neatsakote per 12 valandų, nieko nedaroma."},
		{"ja", 30 * time.Minute, "30 分以内に回答がないと、何も実行されません。"},
	} {
		w := words.Of(c.lang)
		lines, err := Lines(Card{OnExceed: mandate.OnExceedOwner, HoldFor: c.d, Grants: []Grant{{Action: "refund_payment"}}}, nil, w)
		if err != nil {
			t.Fatal(err)
		}
		if got := lines[len(lines)-1]; got != c.want {
			t.Errorf("%s %v: %q, want %q", c.lang, c.d, got, c.want)
		}
	}
	for _, l := range words.All {
		w := words.Of(l)
		if w == words.Of(words.EN) || l == words.EN {
			continue
		}
		for _, f := range []func(int64) string{w.NoAnswerMinutes, w.NoAnswerHours, w.NoAnswerDays} {
			for _, n := range []int64{1, 2, 5, 21} {
				got := f(n)
				if strings.Contains(got, "answer within") {
					t.Errorf("%s: %q is English", l, got)
				}
				if !strings.Contains(got, w.Count(n)) {
					t.Errorf("%s: %q lacks its count %s", l, got, w.Count(n))
				}
			}
		}
	}
}

// pt-BR says "você" on the wait as on its other ask lines.
func TestTheWaitInBrazil(t *testing.T) {
	lines, err := Lines(Card{OnExceed: mandate.OnExceedOwner, HoldFor: 2 * time.Hour, Grants: []Grant{{Action: "refund_payment"}}}, nil, words.Of("pt-BR"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := lines[len(lines)-1], "Se você não responder em 2 horas, nada é feito."; got != want {
		t.Errorf("pt-BR: %q, want %q", got, want)
	}
}
