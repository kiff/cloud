package cardwords

import (
	"testing"

	"github.com/kiff/cloud/api/internal/words"
)

// Invariant: a grant's line joins its name and its caps as the reader's language writes them, never with English punctuation in every language
// Category: truth
// Attack: a French, Japanese or Arabic Card reads "Rembourser: …, …" with English marks, as a line no one in that language wrote
// Refused: the grant line takes the language's LabelSep and ListSep, pinned in English, French, Japanese, Arabic, Khmer and Thai
func TestAGrantLineIsPunctuatedInItsLanguage(t *testing.T) {
	c := Card{OnExceed: "owner", Grants: []Grant{{Action: "create_refund", Title: "Refund a payment", PerAction: []PerAction{
		{Quantity: "sum(amount)", Max: 4000, Unit: "EUR", Scale: 2},
		{Quantity: "sum(fee)", Max: 500, Unit: "EUR", Scale: 2},
	}}}}
	for l, want := range map[words.Lang]string{
		words.EN: "Refund a payment: up to €40 each, up to €5 each; more asks you first",
		words.FR: "Refund a payment : jusqu'à 40\u00a0€ par appel, jusqu'à 5\u00a0€ par appel ; au-delà, votre accord est demandé d'abord",
		"ja":     "Refund a payment：1件あたり最大€40、1件あたり最大€5、それ以上はまずあなたに確認します",
		"ar":     "Refund a payment: حتى 40\u00a0€ لكل استدعاء، حتى 5\u00a0€ لكل استدعاء؛ وما زاد يسألك أولًا",
		"km":     "Refund a payment៖ រហូតដល់ 40\u00a0€ ក្នុងមួយ, រហូតដល់ 5\u00a0€ ក្នុងមួយ; លើសពីនេះសួរអ្នកជាមុន",
		"th":     "Refund a payment: สูงสุด €40 ต่อครั้ง สูงสุด €5 ต่อครั้ง; มากกว่านั้นจะถามคุณก่อน",
	} {
		got, err := Lines(c, Alike(c.Grants), words.Of(l))
		// The grant line alone: the Card's wait line follows it, pinned in no_answer_test.go.
		if err != nil || len(got) == 0 || got[0] != want {
			t.Errorf("%s:\n got %q (%v)\nwant %q", l, got, err, want)
		}
	}
}

// Invariant: every Card language has both separators, and a separator is never a word
// Category: truth
// Attack: a language without a separator joins a grant's caps with nothing, or a separator carries letters that read as a term
// Refused: LabelSep and ListSep are set in each language and hold no letter or digit
func TestEveryCardLanguageHasItsSeparators(t *testing.T) {
	for _, l := range words.All {
		w := words.Of(l)
		for name, s := range map[string]string{"LabelSep": w.LabelSep, "ListSep": w.ListSep} {
			if s == "" {
				t.Errorf("%s: %s is empty", l, name)
			}
			for _, r := range s {
				if ('a' <= r && r <= 'z') || ('A' <= r && r <= 'Z') || ('0' <= r && r <= '9') {
					t.Errorf("%s: %s %q holds a letter or digit", l, name, s)
				}
			}
		}
	}
}

// Invariant: a total for some actions joins their names, and its line, as the reader's language writes them
// Category: truth
// Attack: a total scoped to two actions reads "Refund a payment, Look up an order: …" with English marks in a French or Japanese Card
// Refused: the names take ListSep and the label LabelSep, pinned in French and Japanese against the separators themselves
func TestATotalForSomeActionsIsPunctuatedInItsLanguage(t *testing.T) {
	grants := []Grant{{Action: "create_refund", Title: "Refund a payment"}, {Action: "lookup", Title: "Look up an order"}}
	c := Card{Grants: grants, Aggregates: []Aggregate{{Quantity: "count", Limit: 3, Window: "calendar_day", Actions: []string{"create_refund", "lookup"}}}}
	for _, l := range []words.Lang{words.FR, "ja"} {
		w := words.Of(l)
		got, err := Lines(c, Alike(c.Grants), w)
		if err != nil || len(got) != 3 {
			t.Fatalf("%s: %q (%v)", l, got, err)
		}
		prefix := "Refund a payment" + w.ListSep + "Look up an order" + w.LabelSep
		if len(got[2]) <= len(prefix) || got[2][:len(prefix)] != prefix {
			t.Errorf("%s: %q doesn't start with %q", l, got[2], prefix)
		}
	}
}

// Invariant: a grant line with only caps beside the amount it moves joins them as the reader's language writes them too
// Category: truth
// Attack: a money grant whose only caps are on a fee and a tip reads "Refund a payment: fee …, tip …" with English marks in French or Japanese
// Refused: the side caps alone take the language's LabelSep and ListSep, as caps on the amount do
func TestAGrantLineWithOnlySideCapsIsPunctuatedInItsLanguage(t *testing.T) {
	c := Card{OnExceed: "owner", Grants: []Grant{{Action: "create_refund", Title: "Refund a payment", Amount: "amount",
		Opens: []Opening{{Class: "money"}}, PerAction: []PerAction{
			{Quantity: "sum(fee)", Max: 500, Unit: "EUR", Scale: 2},
			{Quantity: "sum(tip)", Max: 200, Unit: "EUR", Scale: 2},
		}}}}
	for _, l := range []words.Lang{words.EN, words.FR, "ja", "km", "th"} {
		w := words.Of(l)
		got, err := Lines(c, Alike(c.Grants), w)
		if err != nil || len(got) == 0 {
			t.Fatalf("%s: %q (%v)", l, got, err)
		}
		fee, tip := "fee "+w.UpToEach(Money(500, "EUR", 2, w)), "tip "+w.UpToEach(Money(200, "EUR", 2, w))
		if want := "Refund a payment" + w.LabelSep + fee + w.ListSep + tip; got[0] != want {
			t.Errorf("%s:\n got %q\nwant %q", l, got[0], want)
		}
	}
}
