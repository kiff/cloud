package cardwords

import (
	"slices"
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
		if err != nil || !slices.Equal(got, []string{want}) {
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
