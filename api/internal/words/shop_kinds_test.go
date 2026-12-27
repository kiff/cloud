package words

import (
	"strings"
	"testing"

	"github.com/kiff/cloud/contract"
)

// Every kind a Card may name has its words in every language a Card is read in, each its own: two kinds that read alike would
// be signed as one.
func TestEveryKindOfShopIsSaidInEveryLanguage(t *testing.T) {
	langs := []Lang{EN, DE, FR, ES, IT, PT, NL, PL}
	for tag := range EmailMore {
		langs = append(langs, Lang(tag))
	}
	for _, l := range langs {
		w, seen := Of(l), map[string]string{}
		for _, code := range contract.ShopKindCodes() {
			said := w.ShopKinds[code]
			if strings.TrimSpace(said) == "" || strings.ContainsAny(said, "{}\n") || strings.Contains(said, "_") {
				t.Errorf("%s: %s reads %q", l, code, said)
			}
			if l != EN && said == en.ShopKinds[code] && said != "" && !strings.EqualFold(said, "florists") {
				t.Errorf("%s: %s is in English: %q", l, code, said)
			}
			if other, twice := seen[said]; twice && said != "" {
				t.Errorf("%s: %s and %s both read %q", l, code, other, said)
			}
			seen[said] = code
		}
	}
}
