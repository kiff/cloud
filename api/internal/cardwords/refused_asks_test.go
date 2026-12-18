package cardwords

import (
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/words"
)

// Invariant: an opening's ask says what KIFF does with the call on this Card: on a Card that refuses past its limits, KIFF's ask is a breach that Card refuses, so the line says refused
// Category: truth
// Attack: a Card that refuses past its limits reads "May do what can't be undone · Each call asks you first" (or "A call that would give someone access asks you first") while every such call is refused and never reaches the owner
// Refused: EachAsks and AccessAsks draw EachCallRefused and AccessCallRefused on a refusing Card, and the asks words only on one that holds for the owner, in every Cards language
func TestAnOpeningsAskOnARefusingCardSaysRefused(t *testing.T) {
	langs := []words.Lang{words.EN, words.DE, words.FR, words.ES, words.IT, words.PT, words.NL, words.PL, "pt-BR"}
	for tag := range words.EmailMore {
		if words.EmailGroupComplete(words.Lang(tag), "cardlines") {
			langs = append(langs, words.Lang(tag))
		}
	}
	card := func(onExceed string, o Opening) Card {
		o.Class = "irreversible"
		return Card{OnExceed: onExceed, Grants: []Grant{{Action: "share_file", Title: "Share a file", Opens: []Opening{o}}}}
	}
	for _, l := range langs {
		w := words.Of(l)
		if w.AccessCallRefused == "" || w.AccessCallRefused == w.AccessCallAsks || w.AccessCallRefused == w.EachCallRefused {
			t.Fatalf("%s: the access refusal's line is %q", l, w.AccessCallRefused)
		}
		for _, c := range []struct {
			onExceed     string
			o            Opening
			want, absent string
		}{
			{"refuse", Opening{EachAsks: true}, w.EachCallRefused, w.EachCallAsks},
			{"refuse", Opening{AccessAsks: true}, w.AccessCallRefused, w.AccessCallAsks},
			{"", Opening{AccessAsks: true}, w.AccessCallRefused, w.AccessCallAsks},
			{"owner", Opening{EachAsks: true}, w.EachCallAsks, w.EachCallRefused},
			{"owner", Opening{AccessAsks: true}, w.AccessCallAsks, w.AccessCallRefused},
		} {
			got, err := Lines(card(c.onExceed, c.o), nil, w)
			if err != nil {
				t.Fatalf("%s: %v", l, err)
			}
			if !slices.Contains(got, w.OpensIrreversible+" · "+c.want) {
				t.Errorf("%s, on_exceed %q: no %q in %q", l, c.onExceed, w.OpensIrreversible+" · "+c.want, got)
			}
			if slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, c.absent) }) {
				t.Errorf("%s, on_exceed %q: %q in %q", l, c.onExceed, c.absent, got)
			}
		}
	}
}
