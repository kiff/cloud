package main

import (
	"strings"
	"testing"

	"github.com/kiff/cloud/web/internal/content/docs"
)

// A revision captures every docs page, or exactly the ones -pages names, in
// the docs' order; a slug no page has, or one named twice, is refused.
func TestChoosePagesCapturesExactlyWhatItNames(t *testing.T) {
	all := []docs.Page{{Slug: "quickstart"}, {Slug: "what-kiff-is"}, {Slug: "kiff-cards"}}
	slugs := func(ps []docs.Page) string {
		var s []string
		for _, p := range ps {
			s = append(s, p.Slug)
		}
		return strings.Join(s, ",")
	}
	if got, err := choosePages(all, ""); err != nil || slugs(got) != "quickstart,what-kiff-is,kiff-cards" {
		t.Fatalf("empty: %q, %v", slugs(got), err)
	}
	if got, err := choosePages(all, " kiff-cards, quickstart ,"); err != nil || slugs(got) != "quickstart,kiff-cards" {
		t.Fatalf("named: %q, %v", slugs(got), err)
	}
	if _, err := choosePages(all, "quickstart,no-such-page"); err == nil || !strings.Contains(err.Error(), "no-such-page") {
		t.Fatalf("an unknown slug: %v", err)
	}
	if _, err := choosePages(all, "quickstart,quickstart"); err == nil {
		t.Fatal("a slug named twice was taken")
	}
}
