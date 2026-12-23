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
		{mandate.OnExceedOwner, time.Hour, "A call that asks you is refused if you don't answer within 1 hour"},
		{mandate.OnExceedOwner, 3 * time.Hour, "A call that asks you is refused if you don't answer within 3 hours"},
		{mandate.OnExceedOwner, 90 * time.Minute, "A call that asks you is refused if you don't answer within 90 minutes"},
		{mandate.OnExceedOwner, time.Minute, "A call that asks you is refused if you don't answer within 1 minute"},
		{mandate.OnExceedOwner, 150 * time.Second, "A call that asks you is refused if you don't answer within 2 minutes"},
		{mandate.OnExceedOwner, 24 * time.Hour, "A call that asks you is refused if you don't answer within 1 day"},
		{mandate.OnExceedOwner, mandate.MaxHoldExpiry, "A call that asks you is refused if you don't answer within 7 days"},
		// One that names none was signed under ten minutes, and says so; KIFF's
		// default for a new Card is said too: the owner always knows the wait.
		{mandate.OnExceedOwner, 0, "A call that asks you is refused if you don't answer within 10 minutes"},
		{mandate.OnExceedOwner, mandate.DefaultHoldExpiry, "A call that asks you is refused if you don't answer within 1 day"},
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
		{words.FR, 2 * time.Hour, "Un appel qui attend votre accord est refusé si vous ne répondez pas dans un délai de 2 heures"},
		{words.DE, 24 * time.Hour, "Ein Aufruf, der dich fragt, wird abgelehnt, wenn du nicht innerhalb von 1 Tag antwortest"},
		{words.PL, 5 * time.Hour, "Wywołanie, które wymaga Twojej zgody, jest odrzucane, jeśli nie odpowiesz w ciągu 5 godzin"},
		{"cs", 3 * time.Hour, "Volání, které se vás zeptá, je odmítnuto, pokud neodpovíte do 3 hodin"},
		{"lt", 2 * time.Hour, "Iškvietimas, kuris klausia jūsų, atmetamas, jei neatsakote per 2 valandas"},
		{"lt", 12 * time.Hour, "Iškvietimas, kuris klausia jūsų, atmetamas, jei neatsakote per 12 valandų"},
		{"ja", 30 * time.Minute, "確認を求める呼び出しは、30 分以内に回答がないと拒否されます"},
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
	if got, want := lines[len(lines)-1], "Uma chamada que pergunta a você é recusada se você não responder em 2 horas"; got != want {
		t.Errorf("pt-BR: %q, want %q", got, want)
	}
}
